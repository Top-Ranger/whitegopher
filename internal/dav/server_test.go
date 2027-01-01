package dav_test

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Top-Ranger/whitegopher/internal/auth"
	"github.com/Top-Ranger/whitegopher/internal/dav"
	"github.com/Top-Ranger/whitegopher/internal/obs"
	"github.com/Top-Ranger/whitegopher/internal/store"
	"github.com/Top-Ranger/whitegopher/internal/storetest"
)

func newServer(t *testing.T) *httptest.Server {
	t.Helper()
	return newTestServer(t, nil)
}

func newServerWithMetrics(t *testing.T) (*httptest.Server, *obs.Metrics) {
	t.Helper()
	metrics := obs.New()
	return newTestServer(t, metrics), metrics
}

func newTestServer(t *testing.T, metrics *obs.Metrics) *httptest.Server {
	t.Helper()
	st := storetest.New(t)
	// Imported-style account: only an HA1, no argon2 hash.
	if _, err := st.CreateUser(store.User{Username: "alice", DigestHA1: auth.HA1("alice", "R", "secret")}); err != nil {
		t.Fatal(err)
	}
	s := &dav.Server{Store: st, Auth: &auth.Authenticator{Store: st, Realm: "R"}, Metrics: metrics, BasePath: "/dav"}
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return ts
}

func do(t *testing.T, method, url, user, pass, body string, hdr map[string]string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	if user != "" {
		req.SetBasicAuth(user, pass)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	// PUT/POST default to the content type implied by the path, so tests can
	// omit it; pass "Content-Type", "" explicitly to send none.
	if _, ok := hdr["Content-Type"]; !ok && (method == "PUT" || method == "POST") {
		ct := "text/calendar"
		if strings.HasSuffix(url, ".vcf") {
			ct = "text/vcard"
		}
		req.Header.Set("Content-Type", ct)
	}
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return resp, string(b)
}

func TestWellKnown(t *testing.T) {
	ts := newServer(t)
	// Without a configured BaseURL the redirect is relative; the Host
	// header is never trusted.
	for _, p := range []string{"/.well-known/caldav", "/.well-known/caldav/", "/.well-known/carddav", "/.well-known/carddav/"} {
		resp, _ := do(t, "GET", ts.URL+p, "", "", "", nil)
		if resp.StatusCode != 301 || resp.Header.Get("Location") != "/dav/" {
			t.Fatalf("%s: got %d %q, want 301 %q", p, resp.StatusCode, resp.Header.Get("Location"), "/dav/")
		}
	}
	// With a configured BaseURL the redirect is absolute and built from it.
	st := storetest.New(t)
	s := &dav.Server{Store: st, Auth: &auth.Authenticator{Store: st, Realm: "R"}, BasePath: "/dav", BaseURL: "https://cal.example.com"}
	ts2 := httptest.NewServer(s.Handler())
	t.Cleanup(ts2.Close)
	resp, _ := do(t, "GET", ts2.URL+"/.well-known/caldav", "", "", "", nil)
	if resp.StatusCode != 301 || resp.Header.Get("Location") != "https://cal.example.com/dav/" {
		t.Fatalf("got %d %q, want 301 %q", resp.StatusCode, resp.Header.Get("Location"), "https://cal.example.com/dav/")
	}
}

func TestAuth(t *testing.T) {
	ts := newServer(t)
	if resp, _ := do(t, "PROPFIND", ts.URL+"/dav/", "", "", "", nil); resp.StatusCode != 401 {
		t.Fatalf("no creds: %d", resp.StatusCode)
	}
	if resp, _ := do(t, "PROPFIND", ts.URL+"/dav/", "alice", "wrong", "", nil); resp.StatusCode != 401 {
		t.Fatalf("bad creds: %d", resp.StatusCode)
	}
	// Works twice: first via HA1 (then upgraded), second via argon2id.
	for i := 0; i < 2; i++ {
		if resp, _ := do(t, "PROPFIND", ts.URL+"/dav/", "alice", "secret", "", map[string]string{"Depth": "0"}); resp.StatusCode != 207 {
			t.Fatalf("login %d: %d", i, resp.StatusCode)
		}
	}
}

func checkSecurityHeaders(t *testing.T, resp *http.Response) {
	t.Helper()
	for key, want := range map[string]string{
		"Content-Security-Policy": "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'",
		"X-Content-Type-Options":  "nosniff",
		"Referrer-Policy":         "same-origin",
		"Cache-Control":           "no-cache, no-store",
	} {
		if got := resp.Header.Get(key); got != want {
			method := ""
			if resp.Request != nil {
				method = resp.Request.Method
			}
			t.Errorf("%s: %s = %q, want %q", method, key, got, want)
		}
	}
}

func TestSecurityHeaders(t *testing.T) {
	s := &dav.Server{Auth: &auth.Authenticator{}, BasePath: "/dav"}
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	for _, tc := range []struct {
		method, path, user, pass string
	}{
		{"PROPFIND", "/dav/", "", ""},
		{http.MethodGet, "/.well-known/caldav", "", ""},
		{http.MethodGet, "/public/not-a-token", "", ""},
	} {
		resp, _ := do(t, tc.method, ts.URL+tc.path, tc.user, tc.pass, "", nil)
		checkSecurityHeaders(t, resp)
	}

	rec := httptest.NewRecorder()
	dav.OptionsStar(rec)
	checkSecurityHeaders(t, rec.Result())
}

func TestDiscovery(t *testing.T) {
	ts := newServer(t)
	body := `<propfind xmlns="DAV:"><prop><current-user-principal/></prop></propfind>`
	resp, out := do(t, "PROPFIND", ts.URL+"/dav/", "alice", "secret", body, map[string]string{"Depth": "0"})
	if resp.StatusCode != 207 || !strings.Contains(out, "/dav/principals/alice/") {
		t.Fatalf("%d %s", resp.StatusCode, out)
	}
	body = `<propfind xmlns="DAV:" xmlns:c="urn:ietf:params:xml:ns:caldav"><prop><c:calendar-home-set/><getetag/></prop></propfind>`
	_, out = do(t, "PROPFIND", ts.URL+"/dav/principals/alice/", "alice", "secret", body, map[string]string{"Depth": "0"})
	if !strings.Contains(out, "/dav/calendars/alice/") || !strings.Contains(out, "404 Not Found") {
		t.Fatalf("%s", out)
	}
	if resp, _ := do(t, "PROPFIND", ts.URL+"/dav/principals/bob/", "alice", "secret", "", nil); resp.StatusCode != 403 {
		t.Fatalf("other user: %d", resp.StatusCode)
	}
}

func TestSiteRoot(t *testing.T) {
	ts := newServer(t)
	body := `<propfind xmlns="DAV:"><prop><current-user-principal/></prop></propfind>`
	if resp, _ := do(t, "PROPFIND", ts.URL+"/", "", "", body, map[string]string{"Depth": "0"}); resp.StatusCode != 401 {
		t.Fatalf("anonymous: %d", resp.StatusCode)
	}
	resp, out := do(t, "PROPFIND", ts.URL+"/", "alice", "secret", body, map[string]string{"Depth": "0"})
	if resp.StatusCode != 207 || !strings.Contains(out, "/dav/principals/alice/") || !strings.Contains(out, "<D:href>/</D:href>") {
		t.Fatalf("%d %s", resp.StatusCode, out)
	}
	resp, out = do(t, "PROPFIND", ts.URL+"/", "alice", "secret", "", map[string]string{"Depth": "1"})
	if resp.StatusCode != 207 || !strings.Contains(out, "<D:href>/dav/</D:href>") {
		t.Fatalf("depth 1: %d %s", resp.StatusCode, out)
	}
	resp, _ = do(t, "OPTIONS", ts.URL+"/", "alice", "secret", "", nil)
	if resp.StatusCode != 204 || !strings.Contains(resp.Header.Get("DAV"), "calendar-access") {
		t.Fatalf("options: %d %v", resp.StatusCode, resp.Header)
	}
	if resp, _ := do(t, "GET", ts.URL+"/", "alice", "secret", "", nil); resp.StatusCode != 404 {
		t.Fatalf("GET /: %d", resp.StatusCode)
	}
}

func TestOptionsStar(t *testing.T) {
	st := storetest.New(t)
	if _, err := st.CreateUser(store.User{Username: "alice", DigestHA1: auth.HA1("alice", "R", "secret")}); err != nil {
		t.Fatal(err)
	}
	s := &dav.Server{Store: st, Auth: &auth.Authenticator{Store: st, Realm: "R"}, BasePath: "/dav"}
	// DisableGeneralOptionsHandler is required so the handler (not the
	// bare 200 from net/http) answers OPTIONS * — as in production.
	ts := httptest.NewUnstartedServer(s.Handler())
	ts.Config.DisableGeneralOptionsHandler = true
	ts.Start()
	t.Cleanup(ts.Close)
	// RFC 9110 9.3.7: OPTIONS * answers 200 with DAV and Allow headers.
	// Go's http.Client cannot send an asterisk-form request-target, so use
	// a raw TCP connection.
	u, _ := url.Parse(ts.URL)
	conn, err := net.Dial("tcp", u.Host)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprintf(conn, "OPTIONS * HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", u.Host)
	resp, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: "OPTIONS"})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("OPTIONS *: status %d, want 200", resp.StatusCode)
	}
	if !strings.Contains(resp.Header.Get("DAV"), "calendar-access") {
		t.Fatalf("OPTIONS *: DAV header %q", resp.Header.Get("DAV"))
	}
	if resp.Header.Get("Allow") == "" {
		t.Fatal("OPTIONS *: no Allow header")
	}
	checkSecurityHeaders(t, resp)
}

func TestDAVHeader(t *testing.T) {
	ts := newServer(t)
	resp, _ := do(t, "OPTIONS", ts.URL+"/dav/", "alice", "secret", "", nil)
	checkSecurityHeaders(t, resp)
	dav := resp.Header.Get("DAV")
	classes := map[string]bool{}
	for _, c := range strings.Split(dav, ",") {
		classes[strings.TrimSpace(c)] = true
	}
	// Every implemented compliance class must be advertised (RFC 4918 10.1).
	for _, want := range []string{"1", "calendar-access", "calendar-auto-schedule", "addressbook", "extended-mkcol", "calendarserver-sharing", "sync-collection", "quota"} {
		if !classes[want] {
			t.Errorf("DAV header %q missing %q", dav, want)
		}
	}
	// Locking (class 2/3), access-control and the removed resource-sharing
	// draft are not implemented and must stay unadvertised.
	for _, unwanted := range []string{"2", "3", "access-control", "resource-sharing"} {
		if classes[unwanted] {
			t.Errorf("DAV header %q unexpectedly advertises %q", dav, unwanted)
		}
	}
}

func TestUnknownMethod405(t *testing.T) {
	ts := newServer(t)
	// RFC 9110 15.5.6: an unrecognized method token gets 405 + Allow.
	for _, path := range []string{"/", "/dav/"} {
		req, _ := http.NewRequest("FROBNICATE", ts.URL+path, nil)
		req.SetBasicAuth("alice", "secret")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 405 {
			t.Errorf("FROBNICATE %s: status %d, want 405", path, resp.StatusCode)
		}
		if resp.Header.Get("Allow") == "" {
			t.Errorf("FROBNICATE %s: no Allow header", path)
		}
	}
	// A known WebDAV method that is not served on a collection also gets 405.
	resp, _ := do(t, "LOCK", ts.URL+"/dav/", "alice", "secret", "", nil)
	if resp.StatusCode != 405 || resp.Header.Get("Allow") == "" {
		t.Fatalf("LOCK /dav/: %d Allow=%q", resp.StatusCode, resp.Header.Get("Allow"))
	}
}

func TestMkCalendarResourcetype(t *testing.T) {
	c := &client{t, newServer(t).URL}
	// RFC 4791 5.3.1: MKCALENDAR with a body resourcetype lacking
	// CALDAV:calendar is rejected with 403 initialize-calendar-collection.
	st, b, _ := c.req("MKCALENDAR", "/dav/calendars/alice/bad/", `<c:mkcalendar xmlns:c="urn:ietf:params:xml:ns:caldav" xmlns:d="DAV:"><d:set><d:prop>
		<d:resourcetype><d:collection/></d:resourcetype></d:prop></d:set></c:mkcalendar>`)
	expect(t, st, 403, b)
	has(t, b, "initialize-calendar-collection")
	// The collection must not have been created.
	st, b, _ = c.req("PROPFIND", "/dav/calendars/alice/bad/", "", "Depth", "0")
	expect(t, st, 404, b)
	// MKCALENDAR with a proper resourcetype including calendar succeeds.
	st, b, _ = c.req("MKCALENDAR", "/dav/calendars/alice/good/", `<c:mkcalendar xmlns:c="urn:ietf:params:xml:ns:caldav" xmlns:d="DAV:"><d:set><d:prop>
		<d:resourcetype><d:collection/><c:calendar/></d:resourcetype></d:prop></d:set></c:mkcalendar>`)
	expect(t, st, 201, b)
	// MKCALENDAR with a body that has no resourcetype at all defaults to calendar.
	st, b, _ = c.req("MKCALENDAR", "/dav/calendars/alice/nodefault/", `<c:mkcalendar xmlns:c="urn:ietf:params:xml:ns:caldav" xmlns:d="DAV:"><d:set><d:prop>
		<d:displayname>NoRT</d:displayname></d:prop></d:set></c:mkcalendar>`)
	expect(t, st, 201, b)
}
