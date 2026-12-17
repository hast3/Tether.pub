//go:build windows

package main

import (
	"strings"

	"golang.org/x/sys/windows/registry"
)

// rustdeskServiceExe is the exe the RustDesk Windows service runs, for installs outside Program Files.
func rustdeskServiceExe() string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\RustDesk`, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	p, _, err := k.GetStringValue("ImagePath")
	if err != nil {
		return ""
	}
	if p = strings.TrimSpace(p); strings.HasPrefix(p, `"`) {
		if i := strings.Index(p[1:], `"`); i >= 0 {
			return p[1 : i+1]
		}
	}
	if i := strings.Index(strings.ToLower(p), ".exe"); i >= 0 {
		return p[:i+4]
	}
	return ""
}
