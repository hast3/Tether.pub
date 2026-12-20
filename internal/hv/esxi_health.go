package hv

import (
	"context"
	"reflect"
	"strings"
	"time"

	"github.com/vmware/govmomi/event"
	"github.com/vmware/govmomi/view"
	"github.com/vmware/govmomi/vim25"
	"github.com/vmware/govmomi/vim25/mo"
	"github.com/vmware/govmomi/vim25/types"
)

// HealthView is the "health" picture: host facts, datastores, VMs that need a look, and recent warnings. Read-only login.
type HealthView struct {
	Hosts      []HealthHost  `json:"hosts"`
	Datastores []HealthStore `json:"datastores"`
	VMs        []HealthVM    `json:"vms"`
	Events     []HealthEvent `json:"events"`
}
type HealthHost struct {
	Name        string `json:"name"`
	Version     string `json:"version"`
	UptimeDays  int    `json:"uptimeDays"`
	Maintenance bool   `json:"maintenance"`
	Status      string `json:"status"` // green, yellow, red, gray
	Alarms      int    `json:"alarms"`
	ExpiresIn   string `json:"license,omitempty"`
}
type HealthStore struct {
	Name       string `json:"name"`
	CapGB      int64  `json:"capGB"`
	FreeGB     int64  `json:"freeGB"`
	ProvGB     int64  `json:"provisionedGB"` // thin-provisioned promises: more than CapGB is an overcommit
	Accessible bool   `json:"accessible"`
}
type HealthVM struct {
	Name     string   `json:"name"`
	Problems []string `json:"problems"` // plain sentences
}
type HealthEvent struct {
	Time int64  `json:"time"`
	Kind string `json:"kind"` // warning or error
	Text string `json:"text"`
}

func esxiHealth(ctx context.Context, c *vim25.Client) (any, error) {
	m := view.NewManager(c)
	v, err := m.CreateContainerView(ctx, c.ServiceContent.RootFolder, nil, true)
	if err != nil {
		return nil, err
	}
	defer v.Destroy(ctx)
	var hosts []mo.HostSystem
	var stores []mo.Datastore
	var vms []mo.VirtualMachine
	if err := v.Retrieve(ctx, []string{"HostSystem"}, []string{"name", "summary", "runtime", "overallStatus", "triggeredAlarmState"}, &hosts); err != nil {
		return nil, err
	}
	if err := v.Retrieve(ctx, []string{"Datastore"}, []string{"name", "summary"}, &stores); err != nil {
		return nil, err
	}
	if err := v.Retrieve(ctx, []string{"VirtualMachine"}, []string{"name", "guest", "runtime", "summary.storage", "triggeredAlarmState"}, &vms); err != nil {
		return nil, err
	}
	out := HealthView{}
	for _, h := range hosts {
		x := HealthHost{Name: h.Name, Status: string(h.OverallStatus), Alarms: len(h.TriggeredAlarmState), Maintenance: h.Runtime.InMaintenanceMode}
		if s := h.Summary.Config.Product; s != nil {
			x.Version = s.FullName
		}
		if b := h.Runtime.BootTime; b != nil {
			x.UptimeDays = int(time.Since(*b).Hours() / 24)
		}
		out.Hosts = append(out.Hosts, x)
	}
	for _, d := range stores {
		s := d.Summary
		x := HealthStore{Name: d.Name, CapGB: s.Capacity >> 30, FreeGB: s.FreeSpace >> 30, Accessible: s.Accessible}
		x.ProvGB = (s.Capacity - s.FreeSpace + s.Uncommitted) >> 30
		out.Datastores = append(out.Datastores, x)
	}
	for _, vm := range vms {
		var p []string
		if q := vm.Runtime.Question; q != nil {
			p = append(p, "It is waiting for an answer to a question (open it in the host's own page)")
		}
		if vm.Runtime.PowerState == types.VirtualMachinePowerStatePoweredOn && vm.Guest != nil {
			switch vm.Guest.ToolsRunningStatus {
			case "guestToolsNotRunning":
				p = append(p, "VMware Tools is not running")
			}
			for _, d := range vm.Guest.Disk {
				if d.Capacity > 0 && d.FreeSpace*10 < d.Capacity {
					p = append(p, "Guest disk "+d.DiskPath+" is over 90% full")
				}
			}
		}
		if n := len(vm.TriggeredAlarmState); n > 0 {
			p = append(p, "It has an active alarm")
		}
		if len(p) > 0 {
			out.VMs = append(out.VMs, HealthVM{Name: vm.Name, Problems: p})
		}
	}
	// Recent warnings and errors: what ran or failed, including changes made in the host's own page.
	em := event.NewManager(c)
	evs, err := em.QueryEvents(ctx, types.EventFilterSpec{MaxCount: 100})
	if err == nil {
		for _, e := range evs {
			b := e.GetEvent()
			// the event has no severity field: judge by its type name (VmFailedToPowerOnEvent, HostConnectionLostEvent...)
			n := strings.ToLower(reflect.TypeOf(e).Elem().Name())
			if ex, ok := e.(*types.EventEx); ok && (ex.Severity == "warning" || ex.Severity == "error") {
				n = ex.Severity
			}
			if kind := healthKind(n); kind != "" {
				out.Events = append(out.Events, HealthEvent{Time: b.CreatedTime.Unix(), Kind: kind, Text: b.FullFormattedMessage})
			}
		}
	}
	return out, nil
}

func healthKind(n string) string {
	for _, w := range []string{"fail", "error", "lost", "unreachable", "alarm", "warning"} {
		if strings.Contains(n, w) {
			if w == "warning" || w == "alarm" {
				return "warning"
			}
			return "error"
		}
	}
	return ""
}
