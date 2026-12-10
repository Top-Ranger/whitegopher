package auth

import (
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestHA1(t *testing.T) {
	got := HA1("alice", "realm", "password")
	sum := md5.Sum([]byte("alice:realm:password"))
	want := hex.EncodeToString(sum[:])
	if got != want {
		t.Fatalf("HA1 = %q, want %q", got, want)
	}
	// Different inputs give different hashes.
	if HA1("alice", "realm", "password") == HA1("bob", "realm", "password") {
		t.Fatal("HA1 collision for different users")
	}
}

func TestHashAppPassword(t *testing.T) {
	got := HashAppPassword("gdp-test-token")
	sum := sha256.Sum256([]byte("gdp-test-token"))
	want := hex.EncodeToString(sum[:])
	if got != want {
		t.Fatalf("HashAppPassword = %q, want %q", got, want)
	}
	if HashAppPassword("a") == HashAppPassword("b") {
		t.Fatal("hash collision")
	}
}

func TestValidUsernamePure(t *testing.T) {
	valid := []string{"a", "alice", "bob.smith", "user@example.com", "a_b-c.d", "A1", strings.Repeat("x", 64)}
	for _, name := range valid {
		if !ValidUsername(name) {
			t.Errorf("ValidUsername(%q) = false, want true", name)
		}
	}
	invalid := []string{"", "-bad", " bad", "bad name", "bad!name", "bad/name", strings.Repeat("x", 65), ".start"}
	for _, name := range invalid {
		if ValidUsername(name) {
			t.Errorf("ValidUsername(%q) = true, want false", name)
		}
	}
}

func TestUserFromContext(t *testing.T) {
	// Empty context: no user.
	if _, ok := UserFrom(context.Background()); ok {
		t.Fatal("UserFrom on empty context should return false")
	}
}

func TestOTPAuthURIPure(t *testing.T) {
	uri := OTPAuthURI("MyApp", "alice@example.com", "JBSWY3DPEHPK3PXP")
	if !strings.HasPrefix(uri, "otpauth://totp/") {
		t.Fatalf("bad prefix: %q", uri)
	}
	parsed, err := url.Parse(uri)
	if err != nil {
		t.Fatal(err)
	}
	q := parsed.Query()
	if q.Get("secret") != "JBSWY3DPEHPK3PXP" {
		t.Fatalf("secret param: %q", q.Get("secret"))
	}
	if q.Get("issuer") != "MyApp" {
		t.Fatalf("issuer param: %q", q.Get("issuer"))
	}
}

func TestNewRecoveryCodesPure(t *testing.T) {
	codes, hashes, err := NewRecoveryCodes(5)
	if err != nil {
		t.Fatal(err)
	}
	if len(codes) != 5 || len(hashes) != 5 {
		t.Fatalf("got %d codes, %d hashes", len(codes), len(hashes))
	}
	for i, c := range codes {
		if len(c) != 11 || c[5] != '-' {
			t.Errorf("code %d malformed: %q", i, c)
		}
		if hashes[i] != HashRecoveryCode(c) {
			t.Errorf("hash %d does not match code", i)
		}
	}
	// All codes should be unique.
	seen := map[string]bool{}
	for _, c := range codes {
		if seen[c] {
			t.Errorf("duplicate code: %q", c)
		}
		seen[c] = true
	}
}

func TestHashRecoveryCodeNormalization(t *testing.T) {
	// Case, dashes and spaces are normalized.
	a := HashRecoveryCode("ABCDE-FGHIJ")
	b := HashRecoveryCode("abcde-fghij")
	c := HashRecoveryCode("abcdefghij")
	d := HashRecoveryCode("abcde fghij")
	if a != b || a != c || a != d {
		t.Fatalf("normalization failed: %q %q %q %q", a, b, c, d)
	}
}

func TestTOTPCodePure(t *testing.T) {
	secret, err := NewTOTPSecret()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	code, ok := TOTPCode(secret, now)
	if !ok {
		t.Fatal("TOTPCode returned false")
	}
	if len(code) != 6 {
		t.Fatalf("code length = %d, want 6", len(code))
	}
	// Same time gives same code.
	code2, _ := TOTPCode(secret, now)
	if code != code2 {
		t.Fatal("same time gave different codes")
	}
	// ValidTOTP should accept it.
	if _, ok := ValidTOTP(secret, code, now, 0); !ok {
		t.Fatal("ValidTOTP rejected fresh code")
	}
}

func TestNewAppPasswordPure(t *testing.T) {
	token, hash, err := NewAppPassword()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(token, AppPasswordPrefix) {
		t.Fatalf("token missing prefix: %q", token)
	}
	if hash != HashAppPassword(token) {
		t.Fatal("hash does not match token")
	}
}
