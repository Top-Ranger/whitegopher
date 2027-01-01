package dav

import (
	"testing"

	"github.com/emersion/go-ical"
)

func TestTextMatchMultipleValuesAndNegation(t *testing.T) {
	property := ical.NewProp(ical.PropCategories)
	property.SetTextList([]string{"One", "Two,Three"})
	match := func(text, negate string) bool {
		return (&textMatch{Text: text, Collation: "i;octet", Negate: negate}).matchProperty(property)
	}
	if !match("Two,Three", "") {
		t.Fatal("decoded multi-value TEXT did not match")
	}
	if match("One,Two", "") {
		t.Fatal("TEXT match spanned separate values")
	}
	if match("Two", "yes") {
		t.Fatal("negated TEXT match ignored a matching value")
	}
	if !match("Missing", "yes") {
		t.Fatal("negated TEXT match rejected a missing value")
	}
}
