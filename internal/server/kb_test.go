package server

import "testing"

func TestSecretLike(t *testing.T) {
	for _, s := range []string{"the password is hunter2", "Bearer abc", "-----BEGIN KEY", "AbCdEfGhIjKlMnOpQrStUvWxYz0123456789"} {
		if !secretLike.MatchString(s) {
			t.Fatalf("missed %q", s)
		}
	}
	if secretLike.MatchString("Renew the cert in NPM, then restart the proxy host") {
		t.Fatal("plain note flagged")
	}
}

func TestInfoQuestionsPassSecretScan(t *testing.T) {
	for _, q := range kbInfoQ {
		if secretLike.MatchString(q) {
			t.Fatalf("question %q would trip the secret scan", q)
		}
	}
}
