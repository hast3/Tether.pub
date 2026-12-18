#!/bin/sh
# Tether agent installer for Linux (systemd). Run as root:
#   curl -fsSL @@SERVER@@/install.sh | sudo sh -s -- --token <token>
#   or, on the LAN, no token:  curl -fsS @@SERVER@@/i | sudo sh
set -e
case "$(uname -m)" in
  x86_64|amd64) ARCH=amd64; SHA='@@SHA_LINUX@@' ;;
  aarch64|arm64) ARCH=arm64; SHA='@@SHA_LINUX_ARM64@@' ;;
  *) echo "Tether has no agent for $(uname -m) yet (64-bit x86 and 64-bit ARM only): nothing was installed" >&2; exit 1 ;;
esac
[ -n "$SHA" ] || { echo "this Tether server has no $ARCH agent: nothing was installed" >&2; exit 1; }
command -v systemctl >/dev/null || { echo "systemd is needed (Alpine/OpenRC is not supported yet): nothing was installed" >&2; exit 1; }
SERVER='@@SERVER@@'; TOKEN='@@TOKEN@@'
while [ $# -gt 0 ]; do
  case "$1" in --token) TOKEN="$2"; shift ;; --server) SERVER="$2"; shift ;; esac
  shift
done
[ -n "$TOKEN" ] || { echo "usage: install.sh --token <token>" >&2; exit 1; }
[ "$(id -u)" = 0 ] || { echo "run as root (sudo)" >&2; exit 1; }
D=/opt/tether-agent
# The dedicated "tether" account: the service runs as it, root-level commands go through sudo, so the logs show the account name.
# A system user with no password and no login shell (locked: nothing to guess), with passwordless sudo.
if ! { command -v sudo >/dev/null && command -v visudo >/dev/null; }; then # fresh Debian has no sudo
  if command -v apt-get >/dev/null; then apt-get install -y sudo >/dev/null 2>&1
  elif command -v dnf >/dev/null; then dnf install -y sudo >/dev/null 2>&1
  elif command -v yum >/dev/null; then yum install -y sudo >/dev/null 2>&1; fi
fi
command -v sudo >/dev/null && command -v visudo >/dev/null || { echo "sudo is needed for the tether account: install it first" >&2; exit 1; }
id tether >/dev/null 2>&1 || useradd --system --no-create-home --home-dir "$D" --shell /usr/sbin/nologin --comment "Tether agent" tether
passwd -l tether >/dev/null 2>&1 || true
printf 'tether ALL=(ALL) NOPASSWD:ALL\n' > /etc/sudoers.d/.tether.tmp
visudo -cf /etc/sudoers.d/.tether.tmp >/dev/null || { rm -f /etc/sudoers.d/.tether.tmp; echo "sudoers check failed: nothing was installed" >&2; exit 1; }
chmod 440 /etc/sudoers.d/.tether.tmp && mv /etc/sudoers.d/.tether.tmp /etc/sudoers.d/tether
# Log every program the account starts (auditd, if present): filter with  ausearch -k tether-agent
if [ -d /etc/audit/rules.d ]; then
  echo '-a always,exit -F arch=b64 -S execve -F uid=tether -k tether-agent' > /etc/audit/rules.d/tether.rules
  augenrules --load >/dev/null 2>&1 || true
fi
mkdir -p "$D"
curl -fsSL "$SERVER/dl/tether-agent-linux-$ARCH" -o "$D/agent.download"
echo "$SHA  $D/agent.download" | sha256sum -c - >/dev/null || { rm -f "$D/agent.download"; echo "hash check failed: nothing was installed" >&2; exit 1; }
chmod 755 "$D/agent.download"
[ -e "$D/tether-agent" ] && "$D/tether-agent" --uninstall || true
mv "$D/agent.download" "$D/tether-agent"
TETHER_SVC_USER=tether "$D/tether-agent" --server "$SERVER" --token "$TOKEN" --install </dev/null
echo "Tether agent installed as the tether-agent service, running as the 'tether' account."
