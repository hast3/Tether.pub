package server

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"strings"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// Fails when someone adds a table and forgets to decide whether export carries it.
func TestExportCoversEveryTable(t *testing.T) {
	s := testServer(t)
	rows, err := s.db.Query(`SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	in := map[string]bool{}
	for _, n := range exportTables {
		in[n] = true
	}
	for rows.Next() {
		var n string
		rows.Scan(&n)
		if _, skip := exportSkip[n]; !in[n] && !skip {
			t.Errorf("table %q is neither in exportTables nor exportSkip (export.go)", n)
		}
		delete(in, n)
	}
	for n := range in {
		t.Errorf("exportTables lists %q, which is not a table", n)
	}
}

func TestExportImportRoundTrip(t *testing.T) {
	a := testServer(t)
	a.db.Exec(`INSERT INTO machines(id,name,key_hash,created) VALUES('m1','box','h',1)`)
	enc, _ := a.seal("hunter2")
	a.db.Exec(`INSERT INTO credentials(machine,name,user_enc,secret_enc,updated) VALUES('global','x',?,?,1)`, enc, enc)
	a.db.Exec(`INSERT INTO sessions(token_hash,user_id,created,last_seen) VALUES('t',1,1,1)`)
	file, err := a.buildExport("a long password")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := openExport(file, "wrong password"); err == nil {
		t.Fatal("wrong password accepted")
	}
	// a second server with a different key, as a new machine would be
	t.Setenv("TETHER_SECRET_KEY", "")
	b, err := New(filepath.Join(t.TempDir(), "b.db"), false)
	if err != nil {
		t.Fatal(err)
	}
	defer b.db.Close()
	if !b.isFresh() {
		t.Fatal("new server should be fresh")
	}
	w := httptest.NewRecorder()
	b.importFile(t, w, file, "a long password")
	if _, p, ok := b.credential("global", "x"); !ok || p != "hunter2" {
		t.Fatalf("credential does not decrypt after import: %v", ok)
	}
	for _, tb := range []string{"machines", "credentials", "users"} {
		var x, y int
		a.db.QueryRow(`SELECT COUNT(*) FROM `+tb).Scan(&x)
		b.db.QueryRow(`SELECT COUNT(*) FROM `+tb).Scan(&y)
		if x != y || x == 0 {
			t.Errorf("%s: %d vs %d", tb, x, y)
		}
	}
	var n int
	b.db.QueryRow(`SELECT COUNT(*) FROM sessions`).Scan(&n)
	if n != 0 {
		t.Error("sessions carried over")
	}
	if _, err := os.Stat(filepath.Join(b.dir, "secret.key")); err != nil {
		t.Error("secret.key not written")
	}
}

// importFile runs preview then apply the way the pages do.
func (s *Server) importFile(t *testing.T, w *httptest.ResponseRecorder, file []byte, pw string) {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	mw.WriteField("password", pw)
	fw, _ := mw.CreateFormFile("file", "x.tether")
	fw.Write(file)
	mw.Close()
	r := httptest.NewRequest("POST", "/api/import/preview", &body)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	s.handleImportPreview(w, r)
	var pv struct{ ID string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &pv) != nil {
		t.Fatalf("preview: %d %s", w.Code, w.Body)
	}
	w2 := httptest.NewRecorder()
	s.handleImportApply(w2, httptest.NewRequest("POST", "/api/import/apply", strings.NewReader(`{"id":"`+pv.ID+`","apply":[]}`)))
	if w2.Code != 200 {
		t.Fatalf("apply: %d %s", w2.Code, w2.Body)
	}
}
