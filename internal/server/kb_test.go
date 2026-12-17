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
