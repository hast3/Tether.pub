Tether agent installers (no secrets in this folder)
Replace http://SERVER:8080 below with your Tether address (the one you open the dashboard on).
Make a batch token in the dashboard (valid 24 hours).

WINDOWS (administrator PowerShell, from this folder or a copy of it):
  .\install-windows.ps1 -Server http://SERVER:8080 -Token <token>
  or from the server:  & ([scriptblock]::Create((irm http://SERVER:8080/install.ps1))) -Token <token>

LINUX (64-bit x86 or ARM, systemd):
  curl -fsSL http://SERVER:8080/install.sh | sudo sh -s -- --token <token>
  or from this folder: sudo install -m 755 tether-agent-linux-amd64 /opt/tether-agent/tether-agent (mkdir first), then
  sudo /opt/tether-agent/tether-agent --server http://SERVER:8080 --token <token> --install

Files: tether-agent-windows-amd64.exe, tether-agent-linux-amd64 (version in VERSION.txt).
Agents update themselves from the server after install. Refreshed on each release.
