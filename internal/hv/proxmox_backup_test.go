package hv

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A fake Proxmox: vm 100 ok (single task), 101 failed in a multi-guest task log, 102 never backed up, 103 only an old backup.
func fakePVE(t *testing.T, now time.Time, tasks bool) *proxmox {
	n := now.Unix()
	mux := http.NewServeMux()
	mux.HandleFunc("/api2/json/cluster/resources", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":[{"type":"node","node":"pve1","status":"online"},
		{"type":"qemu","node":"pve1","vmid":100,"name":"web"},{"type":"lxc","node":"pve1","vmid":101,"name":"db"},
		{"type":"qemu","node":"pve1","vmid":102,"name":"new"},{"type":"qemu","node":"pve1","vmid":103,"name":"old"},
		{"type":"storage","node":"pve1","storage":"s1","content":"backup","status":"available"}]}`)
	})
	mux.HandleFunc("/api2/json/nodes/pve1/storage/s1/content", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"data":[{"vmid":100,"ctime":%d},{"vmid":103,"ctime":%d},{"vmid":999,"ctime":%d}]}`, n-3600, n-5*86400, n-60)
	})
	mux.HandleFunc("/api2/json/nodes/pve1/tasks", func(w http.ResponseWriter, r *http.Request) {
		if !tasks {
			fmt.Fprint(w, `{"data":[]}`)
			return
		}
		fmt.Fprintf(w, `{"data":[{"upid":"U1","id":"100","starttime":%d,"endtime":%d,"status":"OK"},{"upid":"U2","id":"","starttime":%d,"endtime":%d,"status":"command 'x' failed"}]}`, n-3700, n-3600, n-1000, n-900)
	})
	mux.HandleFunc("/api2/json/nodes/pve1/tasks/U2/log", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":[{"n":1,"t":"INFO: Finished Backup of VM 100 (00:00:09)"},{"n":2,"t":"ERROR: Backup of VM 101 failed - no space"}]}`)
	})
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return &proxmox{Config{Type: "proxmox", Host: ts.URL, User: "t@pve!ro", Secret: "s"}}
}

func TestProxmoxBackups(t *testing.T) {
	now := time.Now()
	r, err := fakePVE(t, now, true).Backups(context.Background(), now)
	if err != nil || len(r.Items) != 4 {
		t.Fatalf("items=%d err=%v", len(r.Items), err)
	}
	by := map[string]BackupItem{}
	for _, i := range r.Items {
		by[i.Name] = i
	}
	if by["web"].Result != "Success" || by["web"].Newest != now.Unix()-3600 || by["web"].Where != "s1" || by["web"].Days[6-pveDay(now.Unix()-3600, now.Unix())] != "ok" {
		t.Errorf("web: %+v", by["web"])
	}
	if by["db"].Result != "Failed" || by["db"].Newest != 0 || by["db"].Days[6-pveDay(now.Unix()-900, now.Unix())] != "bad" {
		t.Errorf("db: %+v", by["db"])
	}
	if by["new"].Result != "" || by["new"].Newest != 0 {
		t.Errorf("new: %+v", by["new"])
	}
	if by["old"].Newest != now.Unix()-5*86400 || len(r.Notes) != 0 {
		t.Errorf("old: %+v notes %v", by["old"], r.Notes)
	}
}

func TestProxmoxBackupsCannotTell(t *testing.T) {
	now := time.Now()
	r, err := fakePVE(t, now, false).Backups(context.Background(), now)
	if err != nil || len(r.Notes) != 1 || !strings.Contains(r.Notes[0], "Sys.Audit") {
		t.Fatalf("notes=%v err=%v", r.Notes, err)
	}
}

func TestParseVzdumpLog(t *testing.T) {
	m := parseVzdumpLog([]string{"INFO: Finished Backup of VM 5 (00:01:02)", "ERROR: Backup of VM 6 failed - x", "INFO: Finished Backup of CT 7 (00:00:01)"})
	if m[5] != "Success" || m[6] != "Failed" || m[7] != "Success" {
		t.Fatal(m)
	}
}
