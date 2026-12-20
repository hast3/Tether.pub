#!/bin/sh
# Creates the ESXi login Tether uses for VM actions: role "tether-ops" (only the privileges below),
# user "tether-ops", and the permission on the datacenter. Run it ONCE with an admin login in the
# GOVC_* variables; Tether itself never holds that admin login. See docs/hypervisors.md.
#
#   export GOVC_URL=esx.example.org GOVC_USERNAME=root GOVC_PASSWORD=... GOVC_INSECURE=1
#   OPS_PASSWORD='a-long-password' sh tools/esxi-ops-setup.sh
#
# Set DRY_RUN=1 to print what it would do. On vCenter set SSO=1 (user is tether-ops@vsphere.local).
set -eu
: "${GOVC_URL:?set GOVC_URL}" "${OPS_PASSWORD:?set OPS_PASSWORD}"
ROLE=tether-ops USER=tether-ops
PATHS="${OPS_PATH:-/ha-datacenter}"   # ESXi host; for vCenter use e.g. OPS_PATH=/MyDatacenter
run() { echo "+ $*" | sed "s/$OPS_PASSWORD/***/g"; [ "${DRY_RUN:-}" = 1 ] || "$@"; }

PRIVS="System.Anonymous System.View System.Read
VirtualMachine.Interact.PowerOn VirtualMachine.Interact.PowerOff VirtualMachine.Interact.Reset VirtualMachine.Interact.ConsoleInteract
VirtualMachine.State.CreateSnapshot VirtualMachine.State.RemoveSnapshot VirtualMachine.State.RevertToSnapshot
VirtualMachine.Config.Memory VirtualMachine.Config.DiskExtend VirtualMachine.Config.AddNewDisk VirtualMachine.Config.AddRemoveDevice
VirtualMachine.Config.EditDevice Network.Assign
VirtualMachine.GuestOperations.Query VirtualMachine.GuestOperations.Modify VirtualMachine.GuestOperations.Execute
Datastore.AllocateSpace
VirtualMachine.Interact.SetCDMedia VirtualMachine.Interact.DeviceConnection Datastore.Browse Datastore.FileManagement
VirtualMachine.Provisioning.MarkAsTemplate VirtualMachine.Provisioning.MarkAsVM Resource.AssignVMToPool"
# CLONE=1: also what "New VM from template" needs (vCenter, or a host that allows cloning)
[ "${CLONE:-}" = 1 ] && PRIVS="$PRIVS
VirtualMachine.Provisioning.Clone VirtualMachine.Provisioning.CloneTemplate VirtualMachine.Provisioning.DeployTemplate
VirtualMachine.Inventory.CreateFromExisting VirtualMachine.Inventory.Create Resource.AssignVMToPool Network.Assign VirtualMachine.Config.CPUCount VirtualMachine.Provisioning.Customize VirtualMachine.Provisioning.ReadCustSpecs"

# shellcheck disable=SC2086
run govc role.create "$ROLE" $PRIVS
if [ "${SSO:-}" = 1 ]; then
  run govc sso.user.create -p "$OPS_PASSWORD" -d "Tether VM actions" "$USER"
  PRINCIPAL="$USER@vsphere.local"
else
  run govc host.account.create -id "$USER" -password "$OPS_PASSWORD" -description "Tether VM actions"
  PRINCIPAL="$USER"
fi
for p in $PATHS; do run govc permissions.set -principal "$PRINCIPAL" -role "$ROLE" -propagate=true "$p"; done
echo "Done. In Tether: Hypervisors, the connection, VM actions login: $PRINCIPAL and the password."
