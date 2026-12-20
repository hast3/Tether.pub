package hv

import (
	"context"
	"strings"
	"testing"

	"github.com/vmware/govmomi/simulator"
	"github.com/vmware/govmomi/vim25"
)

// Networking view and the card actions, against VMware's simulator.
func TestESXiNetworkSimulator(t *testing.T) {
	simulator.Test(func(ctx context.Context, c *vim25.Client) {
		v, err := esxiView(ctx, c, "network", "")
		if err != nil {
			t.Fatal(err)
		}
		hs := v.([]NetHost)
		if len(hs) == 0 || len(hs[0].Switches) == 0 || len(hs[0].Groups) == 0 {
			t.Fatalf("network view %+v", hs)
		}
		found := false
		for _, g := range hs[0].Groups {
			found = found || g.Name == "VM Network"
		}
		if !found {
			t.Fatalf("no VM Network group: %+v", hs[0].Groups)
		}
		if _, err := esxiView(ctx, c, "nonsense", ""); err == nil {
			t.Fatal("an unknown view must be refused")
		}
		r, _ := esxiRead(ctx, c)
		vm, _ := esxiVM(ctx, c, r.VMs[0].Name)
		do := func(a Action) (string, error) { return esxiDo(ctx, vm, a) }
		i, _ := esxiInfo(ctx, vm)
		if _, err := do(Action{Kind: "net-connect", Disk: 9, Flag: true}); err == nil {
			t.Fatal("an unknown card must be refused")
		}
		if _, err := do(Action{Kind: "net-connect", Disk: 0, Flag: false}); err != nil {
			t.Fatal(err)
		}
		if n, _ := esxiInfo(ctx, vm); n.Nets[0].Connected {
			t.Fatal("card still connected")
		}
		if _, err := do(Action{Kind: "net-add", Net: "nope"}); err == nil || !strings.Contains(err.Error(), "no port group") {
			t.Fatalf("unknown port group must be refused: %v", err)
		}
		if _, err := do(Action{Kind: "net-add", Net: i.Networks[0]}); err != nil {
			t.Fatal(err)
		}
		if n, _ := esxiInfo(ctx, vm); len(n.Nets) != len(i.Nets)+1 {
			t.Fatalf("cards %+v", n.Nets)
		}
	})
}
