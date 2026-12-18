# Uninstall Tether

**Tested status:** read from the `--uninstall` code for both systems (`cmd/agent/service_other.go`, `service_windows.go`). Not run end to end on clean machines while writing this guide.

Removing an agent is two jobs: take the program off the machine, then tell the server to forget it.

## Remove an agent from a Linux machine
    sudo /opt/tether-agent/tether-agent --uninstall

You should see `service removed (config and binary left in place)`. That stops and disables the `tether-agent` service and deletes its service file. To remove the program and its saved key as well:

    sudo rm -rf /opt/tether-agent

Check: `systemctl status tether-agent` now says `could not be found`.

## Remove an agent from a Windows PC
In an administrator PowerShell:

    & "C:\Program Files\Tether\tether-agent.exe" --uninstall
    Remove-Item -Recurse -Force "C:\Program Files\Tether"

You should see `service removed (config and binary left in place)`, then no error from the second line. Check: `Get-Service TetherAgent` says it cannot find the service.

## Tell the server (both systems)
On the dashboard open the machine's card, scroll to the bottom and click **Revoke this machine**, then OK. Its key stops working at once, the card goes away and its history is no longer shown. If you skip this, the card stays "Offline" forever.

## Remove the server
**Docker:**

    cd Tether.pub
    docker compose down

This stops and removes the container. Your `data/` folder and `.env` stay. To delete everything Tether stored (all machines, users, history; this cannot be undone): `sudo rm -rf data` and then delete the `Tether.pub` folder. Before deleting, make a backup if there is any chance you want it: [configuration.md](../configuration.md#back-up).

**Without Docker:** stop the server (Ctrl+C, `sudo systemctl disable --now tether` and delete `/etc/systemd/system/tether.service`, or delete the Task Scheduler task), then delete the code folder and the data folder you chose.

After the server is gone, any agents left running keep retrying every minute. Uninstall them as above.
