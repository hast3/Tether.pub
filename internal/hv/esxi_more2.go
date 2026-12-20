package hv

import (
	"context"
	"errors"
	"fmt"

	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/vim25"
)

// The later groups' actions and views: one case each, the code in its own file.
func esxiMore2(ctx context.Context, vm *object.VirtualMachine, i VMInfo, a Action) (string, error) {
	switch a.Kind {
	case "iso-attach", "iso-detach":
		return esxiISO(ctx, vm, a)
	case "rename", "notes", "cores-per-socket", "hotadd", "disk-remove", "unregister", "vm-delete":
		return esxiEdit(ctx, vm, i, a)
	case "snap-delete-all":
		if len(i.Snapshots) == 0 {
			return "", errors.New("it has no snapshots")
		}
		t, err := vm.RemoveAllSnapshot(ctx, nil)
		return fmt.Sprintf("all %d snapshots deleted", len(i.Snapshots)), task(ctx, t, err)
	case "suspend":
		if i.Power != "on" {
			return "", errors.New("it is not on")
		}
		t, err := vm.Suspend(ctx)
		return "suspended (its memory is saved to disk; power on resumes it)", task(ctx, t, err)
	case "to-template", "from-template":
		return esxiTemplate(ctx, vm, i, a)
	}
	return "", errors.New("unknown action")
}

func esxiView2(ctx context.Context, c *vim25.Client, kind, arg string) (any, error) {
	switch kind {
	case "health":
		return esxiHealth(ctx, c)
	case "isos":
		return esxiISOs(ctx, c)
	}
	return nil, errors.New("unknown view")
}
