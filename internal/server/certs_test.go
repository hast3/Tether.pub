package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCertLookupReadsExpiryAndRejectsBadKeys(t *testing.T) {
	ts := httptest.NewTLSServer(http.NotFoundHandler())
	defer ts.Close()
	key := strings.TrimPrefix(ts.URL, "https://")
	if !validCertKey(key) || validCertKey("nohost") || validCertKey("a:0") || validCertKey(":443") {
		t.Fatal("key validation wrong")
	}
	if r := certLookup(key); r.Expires == 0 {
		t.Fatal("expiry not read from a TLS server")
	}
	if r := certLookup("127.0.0.1:1"); r.Expires != 0 {
		t.Fatal("closed port must give no expiry")
	}
}
