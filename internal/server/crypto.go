package server

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"
)

const (
	argonTime    = 2
	argonMemKiB  = 64 * 1024
	argonThreads = 2
)

func hashPassword(pw string) string {
	salt := make([]byte, 16)
	rand.Read(salt)
	h := argon2.IDKey([]byte(pw), salt, argonTime, argonMemKiB, argonThreads, 32)
	return fmt.Sprintf("argon2id$%d$%d$%d$%s$%s", argonTime, argonMemKiB, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(h))
}

func checkPassword(pw, enc string) bool {
	var t, m uint32
	var p uint8
	var saltB, hashB string
	parts := strings.Split(enc, "$")
	if len(parts) != 6 || parts[0] != "argon2id" {
		return false
	}
	if _, err := fmt.Sscanf(strings.Join(parts[1:4], " "), "%d %d %d", &t, &m, &p); err != nil {
		return false
	}
	saltB, hashB = parts[4], parts[5]
	salt, e1 := base64.RawStdEncoding.DecodeString(saltB)
	want, e2 := base64.RawStdEncoding.DecodeString(hashB)
	if e1 != nil || e2 != nil {
		return false
	}
	got := argon2.IDKey([]byte(pw), salt, t, m, p, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

func newTOTPSecret() string {
	b := make([]byte, 20)
	rand.Read(b)
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b)
}

func totpAt(secret string, step int64) (string, bool) {
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
	if err != nil {
		return "", false
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	mac := hmac.New(sha1.New, key)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	o := sum[len(sum)-1] & 0xf
	code := (binary.BigEndian.Uint32(sum[o:o+4]) & 0x7fffffff) % 1000000
	return fmt.Sprintf("%06d", code), true
}

// verifyTOTP accepts the current step +-1 and returns the matched step.
// Steps at or below lastStep are refused so a code cannot be replayed.
func verifyTOTP(secret, code string, lastStep int64) (int64, bool) {
	cur := time.Now().Unix() / 30
	for _, st := range []int64{cur, cur - 1, cur + 1} {
		want, ok := totpAt(secret, st)
		if ok && st > lastStep && subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			return st, true
		}
	}
	return 0, false
}
