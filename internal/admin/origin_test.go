package admin_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Top-Ranger/whitegopher/internal/admin"
	"github.com/Top-Ranger/whitegopher/internal/auth"
	"github.com/Top-Ranger/whitegopher/internal/storetest"
)

func TestSameOriginCheck(t *testing.T) {
	st := storetest.New(t)
	a := &auth.Authenticator{Store: st, Realm: "R"}
	build := func(base string) *httptest.Server {
		ui, err := (&admin.Server{Store: st, Auth: a, DAVPath: "/dav", BaseURL: base}).Handler()
		if err != nil {
			t.Fatal(err)
		}
		ts := httptest.NewServer(ui)
		t.Cleanup(ts.Close)
		return ts
	}
	post := func(ts *httptest.Server, hdr ...string) int {
		req, _ := http.NewRequest("POST", ts.URL+"/admin/login", strings.NewReader(url.Values{"username": {"x"}, "password": {"y"}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		for i := 0; i+1 < len(hdr); i += 2 {
			req.Header.Set(hdr[i], hdr[i+1])
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}

	// With base_url, scheme and host must both match it.
	ts := build("https://cal.example.com")
	for _, c := range []struct {
		hdr    []string
		reject bool
	}{
		{[]string{"Origin", "https://cal.example.com"}, false},
		{[]string{"Origin", "HTTPS://Cal.Example.com"}, false},
		{[]string{"Referer", "https://cal.example.com/admin/login"}, false},
		{nil, false}, // non-browser clients send neither
		{[]string{"Origin", "http://cal.example.com"}, true},
		{[]string{"Origin", "https://evil.example"}, true},
		{[]string{"Origin", "null"}, true},
		{[]string{"Referer", "https://evil.example/cal.example.com"}, true},
	} {
		if got := post(ts, c.hdr...) == http.StatusForbidden; got != c.reject {
			t.Errorf("%v: rejected=%v, want %v", c.hdr, got, c.reject)
		}
	}

	// Without base_url, the host must match the request's Host.
	ts = build("")
	host := strings.TrimPrefix(ts.URL, "http://")
	if post(ts, "Origin", "http://"+host) == http.StatusForbidden {
		t.Error("same host rejected")
	}
	if post(ts, "Origin", "http://evil.example") != http.StatusForbidden {
		t.Error("foreign host accepted")
	}
	if post(ts, "Origin", "null") != http.StatusForbidden {
		t.Error("opaque origin accepted")
	}
}
