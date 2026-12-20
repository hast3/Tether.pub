package hv

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/vmware/govmomi/simulator"
	"github.com/vmware/govmomi/vim25"
)

// ISO attach/detach/upload/list, template conversion, and clone from a live VM with hostname and IP, on VMware's simulator.
func TestESXiMediaSimulator(t *testing.T) {
	simulator.Test(func(ctx context.Context, c *vim25.Client) {
		r, _ := esxiRead(ctx, c)
		name := r.VMs[0].Name
		vm, err := esxiVM(ctx, c, name)
		if err != nil {
			t.Fatal(err)
		}
		do := func(a Action) (string, error) { return esxiDo(ctx, vm, a) }
		for _, bad := range []string{"", "x.iso", "[ds] ../x.iso", "[ds] a.txt"} {
			if _, err := do(Action{Kind: "iso-attach", Arg: bad}); err == nil {
				t.Fatalf("must refuse ISO path %q", bad)
			}
		}
		ds := r.Datastores[0].Name
		if _, err := do(Action{Kind: "iso-attach", Arg: "[" + ds + "] ISO/a.iso"}); err != nil {
			t.Fatal(err)
		}
		if i, _ := esxiInfo(ctx, vm); !i.HasCD || i.CD != "["+ds+"] ISO/a.iso" {
			t.Fatalf("%+v", i)
		}
		if _, err := do(Action{Kind: "iso-detach"}); err != nil {
			t.Fatal(err)
		}
		if i, _ := esxiInfo(ctx, vm); i.CD != "" {
			t.Fatalf("drive must be empty: %+v", i)
		}
		// clone from a running VM: refused without Live, works with it, with bad then good hostname/IP
		if _, err := esxiClone(ctx, c, CloneSpec{Template: name, Name: "c1"}); err == nil {
			t.Fatal("a normal VM needs Live")
		}
		for _, bad := range []CloneSpec{{Hostname: "-bad"}, {Hostname: "ok", IP: "999.1.1.1", Netmask: "255.255.255.0"}, {Hostname: "ok", IP: "192.0.2.5"}, {IP: "192.0.2.5", Netmask: "255.255.255.0"}} {
			bad.Template, bad.Name, bad.Live = name, "c2", true
			if _, err := esxiClone(ctx, c, bad); err == nil {
				t.Fatalf("must refuse %+v", bad)
			}
		}
		if out, err := esxiClone(ctx, c, CloneSpec{Template: name, Name: "c3", Live: true, Hostname: "web3", IP: "192.0.2.5", Netmask: "255.255.255.0", Gateway: "192.0.2.1", DNS: "192.0.2.1"}); err != nil {
			t.Fatalf("%q %v", out, err)
		}
		// template conversion
		nv, _ := esxiVM(ctx, c, "c3")
		if i, _ := esxiInfo(ctx, nv); i.Power == "on" {
			t.Fatal("the clone must be off")
		}
		if _, err := esxiDo(ctx, nv, Action{Kind: "to-template"}); err != nil {
			t.Fatal(err)
		}
		if _, err := esxiDo(ctx, nv, Action{Kind: "from-template"}); err != nil {
			t.Fatal(err)
		}
		// upload, then it shows in the ISO list, and a second upload of the same name is refused
		body := bytes.Repeat([]byte("x"), 4096)
		p, err := esxiUpload(ctx, c, ds, "t.iso", bytes.NewReader(body), int64(len(body)))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := esxiUpload(ctx, c, ds, "t.iso", bytes.NewReader(body), 4096); err == nil || !strings.Contains(err.Error(), "already") {
			t.Fatalf("overwrite must be refused: %v", err)
		}
		for _, bad := range []string{"../x.iso", "a.txt", ""} {
			if _, err := esxiUpload(ctx, c, ds, bad, bytes.NewReader(body), 4096); err == nil {
				t.Fatalf("must refuse name %q", bad)
			}
		}
		v, err := esxiView(ctx, c, "isos", "")
		if err != nil || len(v.(ISOList).Files) != 1 || v.(ISOList).Files[0].Path != p {
			t.Fatalf("%v %v want %s", v, err, p)
		}
	})
}
