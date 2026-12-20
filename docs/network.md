# Network (UniFi, OPNsense)

Tether reads devices, internet status and client counts from a UniFi controller or an OPNsense firewall. It only sends read
requests; it cannot change anything. Network page > "Add a network connection". Tether tests the key before saving it, and the key is
saved encrypted and never shown again.

## UniFi (Network 9.0 or newer)
In UniFi Network: Settings, Control Plane, Integrations, create an API key just for Tether and keep it private. UniFi keys cannot be
limited to read-only; Tether only ever sends read requests. Add: address of the console, optional site name, the API key, and tick
"Accept a self-signed certificate" (usual).

## OPNsense
System, Access, Users: create a user for Tether and an API key and secret for it. Give the user only the read pages it needs
(Status, Firmware, Gateways). Add: address, key, secret. Not yet tried on a real firewall.

## What you get
Devices (online/offline, firmware waiting, uptime, PoE), internet status, client count, and an Overview node per connection.
Alerts every 5 minutes: not reachable, a device offline, internet down, PoE nearly full. Firmware waiting is shown but does not alert.
Design and status: docs/network-spec.md.
