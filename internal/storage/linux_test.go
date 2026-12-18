package storage

import "testing"

func TestParseZpool(t *testing.T) {
	list := "tank\t7999413485568\t4000000000000\tONLINE\nbackup\t1000204886016\t900000000000\tDEGRADED\n"
	status := "  pool: tank\n state: ONLINE\n  scan: scrub repaired 0B\n\n  pool: backup\n state: DEGRADED\nstatus: One or more devices could not be opened.\n"
	p := ParseZpool(list, status)
	if len(p) != 2 || p[0].Health != "ok" || p[0].Used != 4000000000000 || p[0].Kind != "zfs" {
		t.Fatalf("healthy: %+v", p)
	}
	if p[1].Health != "warn" || p[1].Status != "degraded" || p[1].Detail != "One or more devices could not be opened." {
		t.Fatalf("degraded: %+v", p[1])
	}
	if p := ParseZpool("x\t1\t1\tFAULTED\n", ""); p[0].Health != "bad" {
		t.Fatal("faulted must be bad")
	}
	if len(ParseZpool("", "")) != 0 || len(ParseZpool("no pools available", "")) != 0 {
		t.Fatal("no pools means no rows")
	}
}

func TestParseMdstat(t *testing.T) {
	ok := "Personalities : [raid1]\nmd0 : active raid1 sdb1[1] sda1[0]\n      976630336 blocks super 1.2 [2/2] [UU]\n\nunused devices: <none>\n"
	p := ParseMdstat(ok)
	if len(p) != 1 || p[0].Name != "md0" || p[0].Kind != "md raid1" || p[0].Health != "ok" || p[0].Total != 976630336*1024 {
		t.Fatalf("clean: %+v", p)
	}
	bad := "md1 : active raid5 sdc1[2] sdb1[1]\n      1953260544 blocks level 5, 512k chunk [3/2] [_UU]\n      [=>...]  recovery = 8.0% (78/976) finish=60min\n"
	p = ParseMdstat(bad)
	if len(p) != 1 || p[0].Health != "warn" || p[0].Status != "degraded" {
		t.Fatalf("degraded: %+v", p)
	}
	if p := ParseMdstat("md2 : inactive sdd1[0](S)\n      1000 blocks super 1.2\n"); len(p) != 1 || p[0].Health != "bad" {
		t.Fatalf("inactive: %+v", p)
	}
	if len(ParseMdstat("Personalities :\nunused devices: <none>\n")) != 0 {
		t.Fatal("no arrays means no rows")
	}
}

func TestParseSmart(t *testing.T) {
	d, ok := ParseSmart("/dev/sda", `{"model_name":"WDC WD40 ","user_capacity":{"bytes":4000787030016},"smart_status":{"passed":true},"temperature":{"current":38},"ata_smart_attributes":{"table":[{"id":5,"raw":{"value":0}},{"id":197,"raw":{"value":0}}]}}`)
	if !ok || d.Health != "ok" || d.TempC != 38 || d.Model != "WDC WD40" || d.Size != 4000787030016 {
		t.Fatalf("ok: %+v", d)
	}
	d, _ = ParseSmart("/dev/sdb", `{"smart_status":{"passed":true},"ata_smart_attributes":{"table":[{"id":197,"raw":{"value":3}}]}}`)
	if d.Health != "warn" || d.Detail == "" {
		t.Fatalf("pending sectors: %+v", d)
	}
	d, _ = ParseSmart("/dev/sdc", `{"smart_status":{"passed":false}}`)
	if d.Health != "bad" {
		t.Fatalf("failed: %+v", d)
	}
	d, _ = ParseSmart("/dev/nvme0", `{"smart_status":{"passed":true},"temperature":{"current":45},"nvme_smart_health_information_log":{"media_errors":2}}`)
	if d.Health != "warn" {
		t.Fatalf("nvme: %+v", d)
	}
	if _, ok := ParseSmart("/dev/sdd", `{"smartctl":{"messages":[{"string":"no device"}]}}`); ok {
		t.Fatal("no verdict must not make a disk row")
	}
	if _, ok := ParseSmart("/dev/sde", `garbage`); ok {
		t.Fatal("garbage must not make a disk row")
	}
}
