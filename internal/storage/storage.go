// Package storage reads pools, volumes and disks from a NAS, read-only. One Provider per platform;
// adding a platform means adding a file here and one line in New (same shape as internal/hv).
package storage

import (
	"context"
	"fmt"
	"strings"
)

// Config is one saved connection. User and Secret come from Tether's encrypted credential store.
type Config struct {
	Type, Host, User, Secret string
	Insecure                 bool // accept a self-signed certificate
}

// Health is ok, warn or bad everywhere. Sizes are bytes, 0 when unknown.
type Pool struct {
	Name   string `json:"name"`
	Kind   string `json:"kind,omitempty"` // RAID type, as the NAS words it
	Status string `json:"status"`
	Health string `json:"health"`
	Detail string `json:"detail,omitempty"`
	Total  int64  `json:"total"`
	Used   int64  `json:"used"`
}
type Volume struct {
	Name   string `json:"name"`
	Pool   string `json:"pool,omitempty"`
	FS     string `json:"fs,omitempty"`
	Status string `json:"status"`
	Health string `json:"health"`
	Detail string `json:"detail,omitempty"`
	Total  int64  `json:"total"`
	Used   int64  `json:"used"`
}
type Disk struct {
	Name   string `json:"name"`
	Slot   int    `json:"slot,omitempty"` // bay number, 0 = unknown (Synology only)
	Model  string `json:"model,omitempty"`
	Health string `json:"health"`
	Detail string `json:"detail,omitempty"`
	TempC  int    `json:"tempC"` // 0 = unknown
	Size   int64  `json:"size"`
}
// The next three are filled by Synology only and stay absent for other platforms, so the page hides them.
type Share struct {
	Name      string `json:"name"`
	Volume    string `json:"volume,omitempty"`
	Used      int64  `json:"used"` // bytes, 0 when DSM does not say
	Recycle   bool   `json:"recycle"`
	Encrypted bool   `json:"encrypted"`
}

// Service is an installed package or a container. Running false = stopped.
type Service struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"` // package or container
	Version string `json:"version,omitempty"`
	Running bool   `json:"running"`
}
type System struct {
	Model         string `json:"model"`
	Version       string `json:"version"`
	UptimeSec     int64  `json:"uptimeSec"`
	TempC         int    `json:"tempC"`
	CPUPct        int    `json:"cpuPct"`
	MemPct        int    `json:"memPct"`
	NetRx         int64  `json:"netRx"` // bytes per second
	NetTx         int64  `json:"netTx"`
	Connections   int    `json:"connections"`
	UpdateWaiting bool   `json:"updateWaiting"`
	UPS           *UPS   `json:"ups,omitempty"`
}
type UPS struct {
	Status    string `json:"status"`
	ChargePct int    `json:"chargePct"`
	OnBattery bool   `json:"onBattery"`
}
type Result struct {
	Pools    []Pool    `json:"pools"`
	Volumes  []Volume  `json:"volumes"`
	Disks    []Disk    `json:"disks"`
	Shares   []Share   `json:"shares,omitempty"`
	Services []Service `json:"services,omitempty"`
	System   *System   `json:"system,omitempty"`
}

type Provider interface {
	List(ctx context.Context) (Result, error)
}

// "agent" is a Linux host reporting through its Tether agent (no login; Host is the machine id).
var Types = []string{"synology", "agent", "snmp", "truenas"}

func New(c Config) (Provider, error) {
	switch c.Type {
	case "synology":
		return &synology{c}, nil
	case "truenas":
		return &truenas{c}, nil
	case "snmp":
		return &snmpSource{c}, nil
	}
	return nil, fmt.Errorf("unknown type %q", c.Type)
}

// Worse returns the worse of two health words.
func Worse(a, b string) string {
	rank := map[string]int{"bad": 3, "warn": 2, "ok": 1}
	if rank[b] > rank[a] {
		return b
	}
	return a
}

// Overall is the worst health among pools, volumes and disks.
func (r Result) Overall() string {
	h := "ok"
	for _, p := range r.Pools {
		h = Worse(h, p.Health)
	}
	for _, v := range r.Volumes {
		h = Worse(h, v.Health)
	}
	for _, d := range r.Disks {
		h = Worse(h, d.Health)
	}
	return h
}

// errText keeps the secret out of any error shown to the page.
func errText(err error, secret string) error {
	s := err.Error()
	if secret != "" {
		s = strings.ReplaceAll(s, secret, "***")
	}
	return fmt.Errorf("%s", s)
}
