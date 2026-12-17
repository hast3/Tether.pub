package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// machineKind is what this machine is: laptop, tablet, desktop, vm, server, or "unknown" (never a guess). Worked out once per run.
var machineKind = sync.OnceValue(func() string {
	var chassis []int
	var battery, winServer bool
	var model string
	switch runtime.GOOS {
	case "windows": // SMBIOS chassis type, battery present, OS product type (2 or 3 = a server edition)
		out := strings.Split(strings.TrimSpace(psOut(`$e=(Get-CimInstance Win32_SystemEnclosure).ChassisTypes -join ','; $b=@(Get-CimInstance Win32_Battery).Count; $p=(Get-CimInstance Win32_OperatingSystem).ProductType; "$e|$b|$p"`)), "|")
		if len(out) == 3 {
			chassis, battery, winServer = ints(out[0]), out[1] != "0", out[2] == "2" || out[2] == "3"
		}
	case "linux":
		b, _ := os.ReadFile("/sys/class/dmi/id/chassis_type")
		chassis = ints(string(b))
		m, _ := filepath.Glob("/sys/class/power_supply/BAT*")
		battery = len(m) > 0
	case "darwin":
		b, _ := exec.Command("sysctl", "-n", "hw.model").Output()
		model = string(b)
	}
	return classifyKind(chassis, battery, winServer, virtName() != "", model)
})

// classifyKind turns the platform's signals into one kind. A VM guest is "vm" first; a server OS or server chassis is "server".
func classifyKind(chassis []int, battery, winServer, virt bool, model string) string {
	switch {
	case virt:
		return "vm"
	case winServer:
		return "server"
	}
	for _, c := range chassis {
		switch c {
		case 17, 23, 25, 28, 29: // server, rack mount, multi-system, blade, blade enclosure
			return "server"
		case 30, 32: // tablet, detachable
			return "tablet"
		case 8, 9, 10, 11, 14, 31: // portable, laptop, notebook, handheld, sub-notebook, convertible
			return "laptop"
		case 3, 4, 5, 6, 7, 13, 15, 16, 24, 34, 35, 36: // desktop, tower, all-in-one, mini PC, compute stick...
			return "desktop"
		}
	}
	if m := strings.ToLower(model); m != "" { // macOS hw.model, e.g. MacBookPro18,1 or Macmini9,1
		switch {
		case strings.Contains(m, "book"):
			return "laptop"
		case strings.Contains(m, "imac"), strings.Contains(m, "mini"), strings.Contains(m, "macpro"), strings.Contains(m, "studio"):
			return "desktop"
		}
	}
	if battery { // chassis said "other" or unknown, but it runs on a battery
		return "laptop"
	}
	return "unknown"
}

func ints(s string) (out []int) {
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' }) {
		if n, err := strconv.Atoi(f); err == nil {
			out = append(out, n)
		}
	}
	return
}

func psOut(script string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	b, _ := exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command", script).Output()
	return string(b)
}
