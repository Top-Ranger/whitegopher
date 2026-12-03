package sched

import (
	"net/mail"
	"testing"
)

func TestAuthenticated(t *testing.T) {
	hdr := func(v string) mail.Header {
		return mail.Header{"Authentication-Results": {v}}
	}
	cases := []struct {
		v    string
		want bool
	}{
		{"", false},
		{"mx.example.com; dkim=pass header.d=from@example.com", true},
		{"mx.example.com; spf=pass smtp.mailfrom=example.com", true},
		{"mx.example.com; dmarc=pass header.from=example.com", true},
		{"mx.example.com; dkim=fail", false},
		{"mx.example.com; spf=passfail", false},     // substring must not match
		{"mx.example.com; x=dkim=pass", false},      // not a dkim token
		{"mx.example.com; header.dkim=pass", false}, // wrong method name
		{"mx.example.com; dkim=pass (comment)", true},
		{"mx.example.com; none", false},
	}
	for _, c := range cases {
		if got := authenticated(hdr(c.v)); got != c.want {
			t.Errorf("authenticated(%q) = %v, want %v", c.v, got, c.want)
		}
	}
}
