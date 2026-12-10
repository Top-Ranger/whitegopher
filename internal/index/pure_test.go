package index

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

func TestParseCardValid(t *testing.T) {
	card, err := ParseCard([]byte("BEGIN:VCARD\r\nVERSION:4.0\r\nFN:Test\r\nUID:123\r\nEND:VCARD\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if card.Value("FN") != "Test" {
		t.Fatalf("FN = %q", card.Value("FN"))
	}
}

func TestParseCardBOM(t *testing.T) {
	bom := []byte{0xEF, 0xBB, 0xBF}
	data := append(bom, []byte("BEGIN:VCARD\r\nVERSION:4.0\r\nFN:BOM Test\r\nUID:456\r\nEND:VCARD\r\n")...)
	card, err := ParseCard(data)
	if err != nil {
		t.Fatalf("BOM not stripped: %v", err)
	}
	if card.Value("FN") != "BOM Test" {
		t.Fatalf("FN = %q", card.Value("FN"))
	}
}

func TestParseCardInvalid(t *testing.T) {
	_, err := ParseCard([]byte("not a vcard"))
	if err == nil {
		t.Fatal("expected error for invalid vCard")
	}
}

func TestETagPure(t *testing.T) {
	data := []byte("hello world")
	got := ETag(data)
	sum := sha256.Sum256(data)
	want := hex.EncodeToString(sum[:16])
	if got != want {
		t.Fatalf("ETag = %q, want %q", got, want)
	}
	// Same data gives same tag.
	if ETag(data) != got {
		t.Fatal("ETag not deterministic")
	}
	// Different data gives different tag.
	if ETag([]byte("other")) == got {
		t.Fatal("ETag collision")
	}
	// Empty data still produces a tag.
	if ETag(nil) == "" {
		t.Fatal("ETag of nil is empty")
	}
}
