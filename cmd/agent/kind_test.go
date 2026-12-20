package main

import "testing"

func TestClassifyKind(t *testing.T) {
	for _, c := range []struct {
		chassis []int
		battery, srvOS  bool
		virt            bool
		model, want     string
	}{
		{[]int{10}, true, false, false, "", "laptop"},
		{[]int{31}, true, false, false, "", "laptop"},
		{[]int{30}, true, false, false, "", "tablet"},
		{[]int{3}, false, false, false, "", "desktop"},
		{[]int{23}, false, false, false, "", "server"},
		{[]int{3}, false, true, false, "", "server"},
		{[]int{1}, false, false, true, "", "vm"},
		{[]int{23}, false, false, true, "", "vm"},
		{[]int{2}, true, false, false, "", "laptop"},
		{nil, false, false, false, "MacBookPro18,1", "laptop"},
		{nil, false, false, false, "Macmini9,1", "desktop"},
		{[]int{2}, false, false, false, "", "unknown"},
		{nil, false, false, false, "", "unknown"},
	} {
		if got := classifyKind(c.chassis, c.battery, c.srvOS, c.virt, c.model); got != c.want {
			t.Errorf("%+v: got %s", c, got)
		}
	}
}

func TestVMFromIDs(t *testing.T) {
	for _, c := range [][3]string{
		{"VMware, Inc.", "VMware7,1", "vmware"},
		{"Microsoft Corporation", "Virtual Machine", "hyperv"},
		{"QEMU", "Standard PC (Q35 + ICH9, 2009)", "kvm"},
		{"Xen", "HVM domU", "xen"},
		{"innotek GmbH", "VirtualBox", "virtualbox"},
		{"Dell Inc.", "PowerEdge R740", ""},
		{"Microsoft Corporation", "Surface Laptop 4", ""},
		{"", "", ""},
	} {
		if got := vmFromIDs(c[0], c[1]); got != c[2] {
			t.Errorf("%v: got %q", c[:2], got)
		}
	}
}
