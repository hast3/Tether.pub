package storage

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
)

// Parsers for the text a Linux host gives (zpool, /proc/mdstat, smartctl -j). They only read text: the agent runs the
// commands (cmd/agent/storage_linux.go), so these are testable with fake output.

// ParseZpool turns `zpool list -Hp -o name,size,alloc,health` and `zpool status` text into pools.
func ParseZpool(list, status string) []Pool {
	detail := map[string]string{}
	var cur string
	for _, ln := range strings.Split(status, "\n") {
		t := strings.TrimSpace(ln)
		switch {
		case strings.HasPrefix(t, "pool:"):
			cur = strings.TrimSpace(strings.TrimPrefix(t, "pool:"))
		case strings.HasPrefix(t, "status:") && cur != "":
			detail[cur] = strings.TrimSpace(strings.TrimPrefix(t, "status:"))
		case strings.HasPrefix(t, "scan:") && cur != "" && detail[cur] == "" && strings.Contains(t, "in progress"):
			detail[cur] = strings.TrimSpace(strings.TrimPrefix(t, "scan:"))
		}
	}
	var out []Pool
	for _, ln := range strings.Split(list, "\n") {
		f := strings.Split(strings.TrimSpace(ln), "\t")
		if len(f) < 4 {
			continue
		}
		size, _ := strconv.ParseInt(f[1], 10, 64)
		alloc, _ := strconv.ParseInt(f[2], 10, 64)
		h := "bad"
		switch f[3] {
		case "ONLINE":
			h = "ok"
		case "DEGRADED":
			h = "warn"
		}
		out = append(out, Pool{Name: f[0], Kind: "zfs", Status: strings.ToLower(f[3]), Health: h, Detail: detail[f[0]], Total: size, Used: alloc})
	}
	return out
}

var mdHead = regexp.MustCompile(`^(md\S+)\s*:\s*(\S+)(?:\s*\([^)]*\))?\s*(\S*)`)
var mdBlocks = regexp.MustCompile(`^\s*(\d+) blocks.*\[(\d+)/(\d+)\]\s*\[([U_]+)\]`)

// ParseMdstat turns /proc/mdstat into pools. Size is the array size; mdadm does not say how much is used.
func ParseMdstat(txt string) []Pool {
	var out []Pool
	for _, ln := range strings.Split(txt, "\n") {
		if m := mdHead.FindStringSubmatch(ln); m != nil {
			p := Pool{Name: m[1], Kind: "md " + m[3], Status: m[2], Health: "ok"}
			if m[2] != "active" {
				p.Health = "bad"
			}
			out = append(out, p)
		} else if m := mdBlocks.FindStringSubmatch(ln); m != nil && len(out) > 0 {
			p := &out[len(out)-1]
			kb, _ := strconv.ParseInt(m[1], 10, 64)
			p.Total = kb * 1024
			if strings.Contains(m[4], "_") {
				p.Health, p.Status, p.Detail = Worse(p.Health, "warn"), "degraded", m[3]+" of "+m[2]+" disks working"
			}
		} else if strings.Contains(ln, "recovery") || strings.Contains(ln, "resync") {
			if len(out) > 0 {
				out[len(out)-1].Health = Worse(out[len(out)-1].Health, "warn")
				out[len(out)-1].Detail = strings.TrimSpace(ln)
			}
		}
	}
	return out
}

// ParseSmart reads one `smartctl -j -H -A` answer. name is the device (/dev/sda).
func ParseSmart(name, js string) (Disk, bool) {
	var j struct {
		Model string `json:"model_name"`
		Cap   struct {
			Bytes int64 `json:"bytes"`
		} `json:"user_capacity"`
		Status *struct {
			Passed bool `json:"passed"`
		} `json:"smart_status"`
		Temp struct {
			Current int `json:"current"`
		} `json:"temperature"`
		Ata struct {
			Table []struct {
				ID  int `json:"id"`
				Raw struct {
					Value int64 `json:"value"`
				} `json:"raw"`
			} `json:"table"`
		} `json:"ata_smart_attributes"`
		Nvme struct {
			Media int64 `json:"media_errors"`
		} `json:"nvme_smart_health_information_log"`
	}
	if json.Unmarshal([]byte(js), &j) != nil || j.Status == nil {
		return Disk{}, false // not a smartctl answer, or the device gives no verdict (a virtual disk)
	}
	d := Disk{Name: name, Model: strings.TrimSpace(j.Model), Size: j.Cap.Bytes, TempC: j.Temp.Current, Health: "ok"}
	if !j.Status.Passed {
		d.Health, d.Detail = "bad", "SMART check failed"
		return d, true
	}
	for _, a := range j.Ata.Table {
		if (a.ID == 5 || a.ID == 197 || a.ID == 198) && a.Raw.Value > 0 {
			d.Health, d.Detail = "warn", "bad sectors: attribute "+strconv.Itoa(a.ID)+" = "+strconv.FormatInt(a.Raw.Value, 10)
		}
	}
	if j.Nvme.Media > 0 {
		d.Health, d.Detail = "warn", "media errors: "+strconv.FormatInt(j.Nvme.Media, 10)
	}
	return d, true
}
