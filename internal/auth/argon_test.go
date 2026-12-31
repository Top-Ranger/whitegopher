package auth

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"golang.org/x/crypto/argon2"
)

func makePHC(m, t uint32, p uint8, salt, key []byte) string {
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s",
		m, t, p,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key))
}

func TestVerifyArgonRoundTrip(t *testing.T) {
	h, err := HashPassword("pw")
	if err != nil {
		t.Fatal(err)
	}
	if !verifyArgon(h, "pw") || verifyArgon(h, "no") {
		t.Fatal("round trip failed")
	}
	// A hash with parameters under the limits verifies.
	salt := []byte("0123456789abcdef")
	key := argon2.IDKey([]byte("pw"), salt, 3, 32*1024, 4, 32)
	if !verifyArgon(makePHC(32*1024, 3, 4, salt, key), "pw") {
		t.Fatal("valid custom parameters rejected")
	}
}

func TestVerifyArgonRejectsOutOfRangeParameters(t *testing.T) {
	salt := []byte("0123456789abcdef")
	key := make([]byte, 32)
	cases := []struct {
		name string
		phc  string
	}{
		{"zero memory", makePHC(0, 2, 2, salt, key)},
		{"memory over limit", makePHC(maxArgonMemory+1, 2, 2, salt, key)},
		{"zero time", makePHC(64*1024, 0, 2, salt, key)},
		{"time over limit", makePHC(64*1024, maxArgonTime+1, 2, salt, key)},
		{"zero parallelism", makePHC(64*1024, 2, 0, salt, key)},
		{"parallelism over limit", makePHC(64*1024, 2, maxArgonPar+1, salt, key)},
		{"oversized salt", makePHC(64*1024, 2, 2, make([]byte, maxArgonSalt+1), key)},
		{"empty key", makePHC(64*1024, 2, 2, salt, nil)},
		{"oversized key", makePHC(64*1024, 2, 2, salt, make([]byte, maxArgonKey+1))},
		{"garbage params", "$argon2id$v=19$m=abc$" + base64.RawStdEncoding.EncodeToString(salt) + "$" + base64.RawStdEncoding.EncodeToString(key)},
		{"not argon2id", strings.Replace(makePHC(64*1024, 2, 2, salt, key), "argon2id", "argon2i", 1)},
	}
	for _, c := range cases {
		if verifyArgon(c.phc, "pw") {
			t.Fatalf("%s: accepted", c.name)
		}
	}
}

func TestHashPasswordInsecureCheap(t *testing.T) {
	h, err := HashPasswordInsecureCheap("pw")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h, "$argon2id$v=19$m=8,t=1,p=1$") {
		t.Fatalf("unexpected parameters in %q", h)
	}
	if !verifyArgon(h, "pw") || verifyArgon(h, "no") {
		t.Fatal("round trip failed")
	}
	// Distinct salts, and the default cost is unchanged.
	h2, err := HashPasswordInsecureCheap("pw")
	if err != nil {
		t.Fatal(err)
	}
	if h == h2 {
		t.Fatal("two cheap hashes share a salt")
	}
	d, err := HashPassword("pw")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(d, "$argon2id$v=19$m=65536,t=2,p=2$") {
		t.Fatalf("default parameters changed: %q", d)
	}
}
