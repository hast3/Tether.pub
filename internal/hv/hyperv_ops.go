package hv

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Hyper-V actions (group 7). Every script is fixed text here: the VM name and checkpoint name travel as base64 and are
// matched exactly (-ceq, never a wildcard), numbers are formatted by Go. Nothing the user types is ever PowerShell code.
const hvPre = `$ErrorActionPreference='Stop'
function D($b){[Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($b))}
$n=D '%s'
$vm=@(Get-VM | Where-Object {$_.Name -ceq $n})
if($vm.Count -ne 1){throw 'no single VM with that name'}
$vm=$vm[0]
`

const hvInfoBody = `@{state=[string]$vm.State; cpus=$vm.ProcessorCount; memMB=[int64]($vm.MemoryStartup/1MB); dynamic=$vm.DynamicMemoryEnabled
disks=@($vm.HardDrives | ForEach-Object { $v=Get-VHD -Path $_.Path -ErrorAction SilentlyContinue; @{path=$_.Path; gb=[int64]($(if($v){$v.Size}else{0})/1GB)} })
snaps=@(Get-VMSnapshot -VM $vm | ForEach-Object { @{name=$_.Name; created=[int64](([DateTimeOffset]$_.CreationTime).ToUnixTimeSeconds())} })} | ConvertTo-Json -Compress -Depth 5`

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

// script is the fixed preamble (find the one VM) plus a body; body holds only fixed text and numbers made by Go.
func hvScript(vm, body string) string { return fmt.Sprintf(hvPre, b64(vm)) + body }

func (h *hyperv) Info(ctx context.Context, name string) (VMInfo, error) {
	out, err := h.run(ctx, h.cfg, hvScript(name, hvInfoBody))
	if err != nil {
		return VMInfo{}, errText(err, h.cfg.Secret)
	}
	var in struct {
		State   string
		Cpus    int32
		MemMB   int64
		Dynamic bool
		Disks   []struct {
			Path string
			GB   int64
		}
		Snaps []struct {
			Name    string
			Created int64
		}
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &in); err != nil {
		return VMInfo{}, fmt.Errorf("unexpected answer from the host: %v", err)
	}
	i := VMInfo{Power: map[string]string{"Running": "on", "Off": "off", "Paused": "suspended", "Saved": "suspended"}[in.State], MemMB: in.MemMB, CPUs: in.Cpus,
		Disks: []DiskInfo{}, Snapshots: []string{}, Snaps: []SnapInfo{}, Nets: []NetInfo{}, Networks: []string{},
		Caps: []string{"restart", "power", "poweroff", "reset", "snap", "memory", "cpu", "disk-grow", "suspend"}}
	if i.Power == "" {
		i.Power = "unknown"
	}
	for _, d := range in.Disks {
		i.Disks = append(i.Disks, DiskInfo{Label: d.Path, GB: d.GB})
	}
	for _, s := range in.Snaps {
		i.Snapshots = append(i.Snapshots, s.Name)
		i.Snaps = append(i.Snaps, SnapInfo{Name: s.Name, Created: s.Created})
	}
	return i, nil
}

func (h *hyperv) Do(ctx context.Context, name string, a Action) (string, error) {
	i, err := h.Info(ctx, name)
	if err != nil {
		return "", err
	}
	off := func() error {
		if i.Power != "off" {
			return errors.New("the VM must be powered off first")
		}
		return nil
	}
	var body, done string
	switch a.Kind {
	case "poweron":
		if i.Power == "on" {
			return "", errors.New("it is already on")
		}
		body, done = "Start-VM -VM $vm", "powered on"
	case "shutdown":
		if i.Power != "on" {
			return "", errors.New("it is not on")
		}
		body, done = "Stop-VM -VM $vm -Confirm:$false", "guest shut down requested (needs the Hyper-V integration services in the guest)"
	case "restart":
		if i.Power != "on" {
			return "", errors.New("it is not on")
		}
		body, done = "Restart-VM -VM $vm -Confirm:$false", "restart requested"
	case "poweroff":
		if i.Power == "off" {
			return "", errors.New("it is already off")
		}
		body, done = "Stop-VM -VM $vm -TurnOff -Force -Confirm:$false", "powered off now (not a clean shut down)"
	case "reset":
		if i.Power != "on" {
			return "", errors.New("it is not on")
		}
		body, done = "Restart-VM -VM $vm -Force -Confirm:$false", "hard reset"
	case "suspend":
		if i.Power != "on" {
			return "", errors.New("it is not on")
		}
		body, done = "Save-VM -VM $vm", "saved to disk (Power on resumes it)"
	case "snap-create":
		if strings.TrimSpace(a.Name) == "" {
			return "", errors.New("a checkpoint name is required")
		}
		body, done = "Checkpoint-VM -VM $vm -SnapshotName (D '"+b64(a.Name)+"')", "checkpoint "+a.Name+" created"
	case "snap-revert", "snap-delete":
		if !slices.Contains(i.Snapshots, a.Name) {
			return "", errors.New("no checkpoint with that name")
		}
		sn := "Get-VMSnapshot -VM $vm | Where-Object {$_.Name -ceq (D '" + b64(a.Name) + "')} | "
		if a.Kind == "snap-delete" {
			body, done = sn+"Remove-VMSnapshot", "checkpoint "+a.Name+" deleted"
		} else {
			body, done = sn+"Restore-VMSnapshot -Confirm:$false", "reverted to checkpoint "+a.Name+" (everything since it was taken is gone)"
		}
	case "snap-delete-all":
		if len(i.Snapshots) == 0 {
			return "", errors.New("it has no checkpoints")
		}
		body, done = "Get-VMSnapshot -VM $vm | Remove-VMSnapshot", fmt.Sprintf("all %d checkpoints deleted", len(i.Snapshots))
	case "cpu":
		if err := off(); err != nil {
			return "", err
		}
		if a.CPUs < 1 || a.CPUs > 128 {
			return "", errors.New("CPU count must be 1 to 128")
		}
		body, done = fmt.Sprintf("Set-VMProcessor -VM $vm -Count %d", a.CPUs), fmt.Sprintf("CPU count set to %d", a.CPUs)
	case "memory":
		if err := off(); err != nil {
			return "", err
		}
		if a.MB < 512 {
			return "", errors.New("memory must be at least 512 MB")
		}
		body, done = fmt.Sprintf("Set-VMMemory -VM $vm -StartupBytes %dMB", a.MB), fmt.Sprintf("startup memory set to %d MB", a.MB)
	case "disk-grow":
		if err := off(); err != nil {
			return "", err
		}
		if a.Disk < 0 || a.Disk >= len(i.Disks) {
			return "", errors.New("no such disk")
		}
		if a.GB <= i.Disks[a.Disk].GB {
			return "", fmt.Errorf("new size must be larger than %d GB (disks are never shrunk)", i.Disks[a.Disk].GB)
		}
		body, done = fmt.Sprintf("Resize-VHD -Path @($vm.HardDrives)[%d].Path -SizeBytes %dGB", a.Disk, a.GB), "disk grown; the partition inside the guest still has to be extended"
	default:
		return "", errors.New("this action is not available on Hyper-V")
	}
	if _, err := h.run(ctx, h.cfg, hvScript(name, body)); err != nil {
		return "", errText(err, h.cfg.Secret)
	}
	return done, nil
}

// View: "hv-storage" = volumes with free space and the VHD files; "hv-network" = virtual switches and each VM's adapters. Fixed read-only scripts.
func (h *hyperv) View(ctx context.Context, kind, arg string) (any, error) {
	var script string
	switch kind {
	case "hv-storage":
		script = `$ErrorActionPreference='Stop'
@{volumes=@(Get-Volume | Where-Object {$_.DriveLetter} | ForEach-Object {@{drive=[string]$_.DriveLetter; label=$_.FileSystemLabel; sizeGB=[int64]($_.Size/1GB); freeGB=[int64]($_.SizeRemaining/1GB); health=[string]$_.HealthStatus}})
vhds=@(Get-VM | ForEach-Object { $vn=$_.Name; $_.HardDrives | ForEach-Object { $v=Get-VHD -Path $_.Path -ErrorAction SilentlyContinue; @{vm=$vn; path=$_.Path; sizeGB=[int64]($(if($v){$v.Size}else{0})/1GB); usedGB=[int64]($(if($v){$v.FileSize}else{0})/1GB)} } })} | ConvertTo-Json -Compress -Depth 5`
	case "hv-network":
		script = `$ErrorActionPreference='Stop'
@{switches=@(Get-VMSwitch | ForEach-Object {@{name=$_.Name; type=[string]$_.SwitchType; nic=$_.NetAdapterInterfaceDescription}})
adapters=@(Get-VM | ForEach-Object { $vn=$_.Name; $_.NetworkAdapters | ForEach-Object {@{vm=$vn; switch=$_.SwitchName; mac=$_.MacAddress; vlan=$(if($_.VlanSetting.AccessVlanId){[int]$_.VlanSetting.AccessVlanId}else{0}); connected=[bool]$_.Connected}} })} | ConvertTo-Json -Compress -Depth 5`
	default:
		return nil, errors.New("unknown view")
	}
	out, err := h.run(ctx, h.cfg, script)
	if err != nil {
		return nil, errText(err, h.cfg.Secret)
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &v); err != nil {
		return nil, fmt.Errorf("unexpected answer from the host: %v", err)
	}
	return v, nil
}
