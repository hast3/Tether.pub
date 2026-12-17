set -e
export DEBIAN_FRONTEND=noninteractive
command -v rustdesk >/dev/null && { echo already-installed; exit 0; }  # never touch an existing install or its password
curl -fsSL -o /tmp/rustdesk.deb "https://github.com/rustdesk/rustdesk/releases/download/1.5.5/rustdesk-1.5.5-$(uname -m).deb"
while pgrep -x apt-get >/dev/null || pgrep -x dpkg >/dev/null; do sleep 5; done  # Tether's own patch scan can hold the apt lock at connect
apt-get update -qq
apt-get install -y -qq /tmp/rustdesk.deb lightdm xfce4-session xfwm4 xfce4-panel xserver-xorg-core xserver-xorg-video-vmware xserver-xorg-input-libinput dbus-x11
rm -f /tmp/rustdesk.deb
systemctl stop rustdesk || true
U=$(getent passwd 1000 | cut -d: -f1)
for d in /root ${U:+"/home/$U"}; do
  mkdir -p "$d/.config/rustdesk"
  cat > "$d/.config/rustdesk/RustDesk2.toml" <<T
rendezvous_server = '$RD_SERVER:21116'
nat_type = 1
serial = 0

[options]
allow-linux-headless = 'Y'
custom-rendezvous-server = '$RD_SERVER'
relay-server = '$RD_SERVER'
key = '$RD_KEY'
T
done
[ -n "$U" ] && chown -R "$U:$U" "/home/$U/.config"  # mkdir -p above made ~/.config as root when it was new; xfconfd then cannot start and XFCE shows "failsafe session" errors
systemctl enable lightdm rustdesk
systemctl start lightdm || true
systemctl start rustdesk
sleep 15
[ -n "$RD_PW" ] && rustdesk --password "$RD_PW" >/dev/null 2>&1
echo installed
