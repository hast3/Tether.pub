package server

import (
	"testing"
	"time"
)

func TestPasswordRoundTrip(t *testing.T) {
	h := hashPassword("correct horse")
	if !checkPassword("correct horse", h) || checkPassword("wrong", h) {
		t.Fatal("password check wrong")
	}
}

// RFC 6238 test vector: secret "12345678901234567890", T=59s -> 94287082 (8 digits), so 287082 in 6.
func TestTOTPVector(t *testing.T) {
	secret := "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	if c, _ := totpAt(secret, 59/30); c != "287082" {
		t.Fatalf("got %s", c)
	}
	cur := time.Now().Unix() / 30
	c, _ := totpAt(secret, cur)
	if st, ok := verifyTOTP(secret, c, 0); !ok || st != cur {
		t.Fatal("current code rejected")
	}
	if _, ok := verifyTOTP(secret, c, cur); ok {
		t.Fatal("replay accepted")
	}
}
