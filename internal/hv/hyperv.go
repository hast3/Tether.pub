package hv

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/masterzen/winrm"
)

// hyperv reads the host over WinRM (HTTPS, port 5986 unless the address has a port) with one
// fixed PowerShell script that only reads (Get-VM, Get-CimInstance). The user is a Windows
// account in the local "Hyper-V Administrators" group: Hyper-V has no read-only role (see docs).
type hyperv struct {
	cfg Config
	run func(ctx context.Context, c Config, script string) (string, error) // replaced in tests
}

const hypervScript = `$ErrorActionPreference='Stop'
$os=Get-CimInstance Win32_OperatingSystem
$cpu=(Get-CimInstance Win32_Processor | Measure-Object LoadPercentage -Average).Average
$vms=@(Get-VM | ForEach-Object { @{name=$_.Name; state=[string]$_.State; cpus=$_.ProcessorCount; memUsed=[int64]($_.MemoryAssigned/1MB); memTotal=[int64]($(if($_.MemoryAssigned -gt 0){$_.MemoryAssigned}else{$_.MemoryStartup})/1MB); cpu=$_.CPUUsage; ip=(@($_.NetworkAdapters.IPAddresses) | Where-Object {$_ -match '^\d+\.\d+\.\d+\.\d+$'} | Select-Object -First 1)} })
@{host=$env:COMPUTERNAME; cpu=$cpu; memTotal=[int64]($os.TotalVisibleMemorySize/1KB); memFree=[int64]($os.FreePhysicalMemory/1KB); vms=$vms} | ConvertTo-Json -Compress -Depth 4`

func (h *hyperv) List(ctx context.Context) (Result, error) {
	out, err := h.run(ctx, h.cfg, hypervScript)
	if err != nil {
		return Result{}, errText(err, h.cfg.Secret)
	}
	return parseHyperV(out)
}

func winrmRun(ctx context.Context, c Config, script string) (string, error) {
	host, port := c.Host, 5986
	if hh, p, err := net.SplitHostPort(c.Host); err == nil {
		host = hh
		port, _ = strconv.Atoi(p)
	}
	ep := winrm.NewEndpoint(host, port, true, c.Insecure, nil, nil, nil, 0)
	params := *winrm.DefaultParameters
	params.TransportDecorator = func() winrm.Transporter { return &winrm.ClientNTLM{} }
	cl, err := winrm.NewClientWithParameters(ep, c.User, c.Secret, &params)
	if err != nil {
		return "", err
	}
	out, errs, code, err := cl.RunPSWithContext(ctx, script)
	if err != nil {
		return "", err
	}
	if code != 0 {
		return "", fmt.Errorf("PowerShell failed: %s", firstLine(errs))
	}
	return out, nil
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "\r\n"); i > 0 {
		s = s[:i]
	}
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

func parseHyperV(out string) (Result, error) {
	var in struct {
		Host     string
		Cpu      *float64
		MemTotal int64
		MemFree  int64
		VMs      []struct {
			Name, State, IP   string
			Cpus              int
			MemUsed, MemTotal int64
			Cpu               *float64
		} `json:"vms"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &in); err != nil {
		return Result{}, fmt.Errorf("unexpected answer from the host: %v", err)
	}
	hi := HostInfo{Name: in.Host, MemTotal: in.MemTotal, MemUsed: in.MemTotal - in.MemFree, CPUPct: -1}
	if in.Cpu != nil {
		hi.CPUPct = *in.Cpu
	}
	hi.Health, hi.Detail = health(hi.CPUPct, hi.MemUsed, hi.MemTotal)
	r := Result{Hosts: []HostInfo{hi}}
	for _, v := range in.VMs {
		power := map[string]string{"Running": "on", "Off": "off", "Paused": "suspended", "Saved": "suspended"}[v.State]
		if power == "" {
			power = "unknown"
		}
		x := VM{Name: v.Name, Host: in.Host, Power: power, CPUs: v.Cpus, MemUsed: v.MemUsed, MemTotal: v.MemTotal, CPUPct: -1, IP: v.IP}
		if v.Cpu != nil && power == "on" {
			x.CPUPct = *v.Cpu
		}
		r.VMs = append(r.VMs, x)
	}
	return r, nil
}
