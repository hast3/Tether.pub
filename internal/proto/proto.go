// Package proto holds the messages agents and the server exchange over the WebSocket.
package proto

import "github.com/hast3/tether/internal/storage"

// Msg is one JSON frame. Type selects which field is set.
type Msg struct {
	Type    string          `json:"type"` // "hello", "stats", "task" (server to agent) or "taskresult"
	Hello   *Hello          `json:"hello,omitempty"`
	Stats   *Stats          `json:"stats,omitempty"`
	Task    *Task           `json:"task,omitempty"`
	Result  *TaskResult     `json:"result,omitempty"`
	Inv     *Inventory      `json:"inv,omitempty"`     // type "inventory" (agent to server)
	Watch   []Watch         `json:"watch,omitempty"`   // type "watch" (server to agent): folders whose newest file age to report
	Backup  []BackupRep     `json:"backup,omitempty"`  // type "backup" (agent to server)
	Note    string          `json:"note,omitempty"`    // type "migrated" (agent to server): outcome of the one-time migration step
	Level   int             `json:"level,omitempty"`   // type "migrate" (server to agent): highest migration step the agent may run
	Patches *Patches        `json:"patches,omitempty"` // type "patches" (agent to server); type "patchcheck" (server to agent) asks for a fresh one
	Storage *storage.Result `json:"storage,omitempty"` // type "storage" (agent to server, Note says why it is empty); type "storagecheck" (server to agent) asks for it
}

// Patches: what is waiting to be installed. Counts are complete; Updates is capped.
type Patches struct {
	Manager  string   `json:"manager"` // windows, apt, dnf, yum, zypper or pacman
	Pending  int      `json:"pending"`
	Security int      `json:"security"`
	Reboot   bool     `json:"reboot"` // a restart is already waiting
	Users    *int     `json:"users,omitempty"` // people logged in right now; nil = this agent cannot tell (scheduled restarts then refuse)
	Err      string   `json:"err,omitempty"`
	Updates  []Update `json:"updates,omitempty"`
}

type Update struct {
	Name     string `json:"name"`
	Version  string `json:"version,omitempty"`
	Security bool   `json:"security,omitempty"`
}

// Inventory is what the agent knows about its machine; sent after hello and every few hours.
type Inventory struct {
	OSVersion string `json:"osVersion"`
	Kernel    string `json:"kernel"`
	CPUModel  string `json:"cpuModel"`
	CPUCores  int    `json:"cpuCores"`
	IP        string `json:"ip"`
	MemTotal  uint64 `json:"memTotal"`
	Disks     []Disk `json:"disks"`
	Boot      int64  `json:"boot"` // unix time of last boot
}

type Watch struct {
	Path string `json:"path"`
}

// BackupRep: newest regular file under Path (unix seconds, 0 = none found); Err when the folder cannot be read.
type BackupRep struct {
	Path   string `json:"path"`
	Newest int64  `json:"newest"`
	Files  int    `json:"files"`
	Err    string `json:"err,omitempty"`
}

// Task asks the agent to install RustDesk (only when it is missing). Password may be empty.
type Task struct {
	Kind     string `json:"kind"` // "rustdesk"
	Server   string `json:"server"`
	Key      string `json:"key"`
	Password string `json:"password,omitempty"`
	// Kind "exec": run Cmd in the machine's shell; ID pairs the result with the request.
	ID      string `json:"id,omitempty"`
	Cmd     string `json:"cmd,omitempty"`
	Timeout int    `json:"timeout,omitempty"` // seconds
	Shell   string `json:"shell,omitempty"`   // "" = default (powershell on Windows, sh on Linux); also "cmd" or "bash"
}

type TaskResult struct {
	State  string `json:"state"` // "running", "installed" or "failed"; for exec: "done" or "failed"
	Detail string `json:"detail,omitempty"`
	// Exec results (ID set):
	ID     string `json:"id,omitempty"`
	Exit   int    `json:"exit"`
	Stdout string `json:"stdout,omitempty"`
	Stderr string `json:"stderr,omitempty"`
}

type Hello struct {
	Hostname    string `json:"hostname"`
	OS          string `json:"os"`
	Arch        string `json:"arch"`
	Version     string `json:"version"`
	RustDesk    string `json:"rustdesk,omitempty"`    // RustDesk ID if the client is installed
	RDInstalled bool   `json:"rdInstalled,omitempty"` // RustDesk binary is present (ID may not be known yet)
	RolledBack  string `json:"rolledBack,omitempty"`  // version this agent tried and rolled back from in the last day
	RunAs       string `json:"runAs,omitempty"`       // account the agent (and every command it runs) runs as
	Migration   string `json:"migration,omitempty"`   // last migration outcome, e.g. "1 ok" or "1 skipped: reason"
	Kind        string `json:"kind,omitempty"`        // laptop, tablet, desktop, vm, server or unknown; empty = an older agent
	Virt        string `json:"virt,omitempty"`        // VM platform the machine runs on (vmware, kvm, hyperv...); empty = looks physical or unknown
}

type Disk struct {
	Mount string `json:"mount"`
	Used  uint64 `json:"used"`
	Total uint64 `json:"total"`
}

type Stats struct {
	CPU      float64 `json:"cpu"` // percent, 0-100
	MemUsed  uint64  `json:"memUsed"`
	MemTotal uint64  `json:"memTotal"`
	Disks    []Disk  `json:"disks"`
	Uptime   uint64  `json:"uptime"` // seconds
	// Players: established inbound TCP connections from outside the LAN (nil = agent does not report it).
	Players *int `json:"players,omitempty"`
}

// EnrollRequest / EnrollResponse: POST /api/agent/enroll.
type EnrollRequest struct {
	Token    string `json:"token"`
	Hostname string `json:"hostname"`
	OS       string `json:"os"`
}

// SetupMagic ends a downloaded tether-setup.exe: [JSON {server,token}][4-byte little-endian JSON length][SetupMagic].
const SetupMagic = "TETHERSETUP1"

type EnrollResponse struct {
	AgentID string `json:"agentId"`
	Key     string `json:"key"`
}
