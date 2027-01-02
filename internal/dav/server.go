// Package dav implements the WebDAV, CalDAV and CardDAV HTTP handlers.
package dav

import (
	"encoding/xml"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Top-Ranger/whitegopher/internal/auth"
	"github.com/Top-Ranger/whitegopher/internal/netx"
	"github.com/Top-Ranger/whitegopher/internal/obs"
	"github.com/Top-Ranger/whitegopher/internal/sched"
	"github.com/Top-Ranger/whitegopher/internal/sharing"
	"github.com/Top-Ranger/whitegopher/internal/store"
)

type Server struct {
	Store    *store.Store
	Auth     *auth.Authenticator
	Metrics  *obs.Metrics
	BasePath string // e.g. "/dav", no trailing slash
	// BaseURL is the public origin of this server (e.g.
	// "https://cal.example.com"), used for the absolute redirect Location.
	// Empty means a relative redirect; the Host header is never trusted.
	BaseURL string
	// Sched performs scheduling; if nil, a service without email delivery
	// is created on first use.
	Sched *sched.Service
	once  sync.Once
	// publicLimiter slows guessing of public-link tokens, per client address.
	publicLimiter *netx.Limiter
	// publicGenMu guards publicGen, one mutex per collection serializing
	// regeneration of its cached public feed.
	publicGenMu sync.Mutex
	publicGen   map[int64]*sync.Mutex
	// Sharing manages share invitations; if nil, shares are accepted at once.
	Sharing *sharing.Service
	// MaxBody caps a request body; 0 means 10 MiB.
	MaxBody int64
	// DefaultQuota caps the object data each user owns, unless the user has
	// a quota of their own. 0 means unlimited.
	DefaultQuota int64
}

func (s *Server) sharing() *sharing.Service {
	s.once.Do(s.initDefaults)
	return s.Sharing
}

// quotaFor returns the byte limit for u's data (0 = unlimited).
func (s *Server) quotaFor(u store.User) int64 {
	if u.QuotaBytes != nil {
		return *u.QuotaBytes
	}
	return s.DefaultQuota
}

// initDefaults fills in the optional services on first use.
func (s *Server) initDefaults() {
	if s.Sched == nil {
		s.Sched = sched.New(s.Store, s.BasePath, nil)
		s.Sched.BaseURL = s.BaseURL
	}
	s.publicLimiter = netx.NewLimiter(30, 15*time.Minute)
	if s.Sharing == nil {
		s.Sharing = &sharing.Service{Store: s.Store, BasePath: s.BasePath}
	}
}

func (s *Server) sched() *sched.Service {
	s.once.Do(s.initDefaults)
	return s.Sched
}

const defaultMaxBody = 10 << 20

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	redirect := func(w http.ResponseWriter, r *http.Request) {
		// Built from the configured public URL only; without one the
		// Location is relative (RFC 7231 allows both).
		loc := s.BasePath + "/"
		if s.BaseURL != "" {
			loc = strings.TrimRight(s.BaseURL, "/") + loc
		}
		http.Redirect(w, r, loc, http.StatusMovedPermanently)
	}
	mux.HandleFunc("GET /public/{token}", s.servePublic)
	mux.HandleFunc("HEAD /public/{token}", s.servePublic)
	mux.HandleFunc("/.well-known/caldav", redirect)
	mux.HandleFunc("/.well-known/carddav", redirect)
	mux.HandleFunc("/.well-known/caldav/", redirect)
	mux.HandleFunc("/.well-known/carddav/", redirect)
	mux.Handle(s.BasePath+"/", s.Auth.Middleware(http.HandlerFunc(s.serveDAV)))
	if s.BasePath != "" {
		// Some clients start discovery at the site root.
		authed := s.Auth.Middleware(http.HandlerFunc(s.serveSiteRoot))
		mux.HandleFunc("/{$}", func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "PROPFIND" || r.Method == http.MethodOptions {
				authed.ServeHTTP(w, r)
				return
			}
			// RFC 9110 15.5.2/15.5.6: an unrecognized method token gets 405
			// with an Allow header here (501 would also be defensible, but
			// some clients mishandle 5xx); recognized methods this root
			// does not serve stay 404 (documented).
			if !knownMethod(r.Method) {
				w.Header().Set("Allow", "OPTIONS, PROPFIND")
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			http.NotFound(w, r)
		})
	}
	// RFC 9110 9.3.7: OPTIONS with the asterisk-form targets the server as a
	// whole and is answered like OPTIONS on the root, with 200 (OK).
	return securityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions && (r.RequestURI == "*" || r.URL.Path == "*" || r.URL.Opaque == "*") {
			w.Header().Set("DAV", davHeader)
			w.Header().Set("Allow", "OPTIONS, PROPFIND")
			w.WriteHeader(http.StatusOK)
			return
		}
		mux.ServeHTTP(w, r)
	}))
}

func setSecurityHeaders(h http.Header) {
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "same-origin")
	// RFC 4791 5.3.1 requires MKCALENDAR responses to carry
	// Cache-Control: no-cache; no-store is kept as the stronger directive
	// for everything else, and both together satisfy the RFC letter.
	h.Set("Cache-Control", "no-cache, no-store")
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setSecurityHeaders(w.Header())
		next.ServeHTTP(w, r)
	})
}

// OptionsStar answers an "OPTIONS *" request (RFC 9110 9.3.7): 200 (OK) with
// the server's DAV compliance classes and Allow header, mirroring OPTIONS /.
func OptionsStar(w http.ResponseWriter) {
	setSecurityHeaders(w.Header())
	w.Header().Set("DAV", davHeader)
	setDAVAllow(w, acceptPostXML)
	w.WriteHeader(http.StatusOK)
}

// knownMethod reports whether m is a standardized HTTP method token
// (RFC 9110 9): unknown tokens get 501, known-but-disallowed get 405.
func knownMethod(m string) bool {
	switch m {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut,
		http.MethodDelete, http.MethodConnect, http.MethodOptions,
		http.MethodTrace, "PROPFIND", "PROPPATCH", "MKCOL", "COPY", "MOVE",
		"LOCK", "UNLOCK", "REPORT", "MKCALENDAR", "ORDERPATCH", "ACL", "PATCH",
		"SEARCH", "VERSION-CONTROL", "CHECKIN", "CHECKOUT", "UNCHECKOUT",
		"MKWORKSPACE", "UPDATE", "LABEL", "MERGE", "BASELINE-CONTROL", "MKACTIVITY":
		return true
	}
	return false
}

// serveSiteRoot answers PROPFIND and OPTIONS on "/" so that clients which
// begin discovery there find the principal and the DAV tree.
func (s *Server) serveSiteRoot(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	if r.Method == http.MethodOptions {
		w.Header().Set("DAV", davHeader)
		w.Header().Set("Allow", "OPTIONS, PROPFIND")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	pf, err := parsePropfind(r.Body)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	deep, ok := propfindDepth(w, r)
	if !ok {
		return
	}
	site := resource{href: "/", props: map[xml.Name]string{
		dav("resourcetype"):           "<D:collection/>",
		dav("displayname"):            "whitegopher",
		dav("current-user-principal"): hrefXML(s.principalHref(u.Username)),
	}}
	out := []resource{site}
	if deep {
		out = append(out, s.rootRes(u))
	}
	writeMultistatus(w, pf, out, "")
}

// davHeader lists only the compliance classes the server actually supports:
// no class 2/3 (locking) and no access-control, since LOCK/UNLOCK/ACL are not
// implemented (RFC 4918 10.1).
const davHeader = "1, calendar-access, calendar-auto-schedule, addressbook, extended-mkcol, calendarserver-sharing, sync-collection, quota"

// allowDAV is the Allow header of DAV resources. POST is among the allowed
// methods, so responses carrying this header must also send Accept-Post.
const allowDAV = "OPTIONS, PROPFIND, PROPPATCH, REPORT, POST, MKCALENDAR, MKCOL, COPY, MOVE, GET, HEAD, PUT, DELETE"

// Media types a POST body may have on a DAV resource: XML for the sharing
// protocols, text/calendar (iTIP) on the scheduling outbox.
const (
	acceptPostXML    = "application/xml, text/xml"
	acceptPostOutbox = "text/calendar"
)

// setDAVAllow sets the Allow header of a DAV resource; because POST is
// allowed, it also sends Accept-Post with the media types POST accepts.
func setDAVAllow(w http.ResponseWriter, acceptPost string) {
	w.Header().Set("Allow", allowDAV)
	w.Header().Set("Accept-Post", acceptPost)
}

// acceptPostFor picks the Accept-Post value for a path: the scheduling outbox
// takes iTIP messages, everything else the XML sharing protocols.
func acceptPostFor(path string) string {
	if strings.HasSuffix(strings.TrimRight(path, "/"), "/outbox") {
		return acceptPostOutbox
	}
	return acceptPostXML
}

// propfindDepth validates the Depth header of a PROPFIND: RFC 4918 9.1 allows
// only "0", "1" and "infinity". infinity is refused (a documented limit), any
// other value is a bad request; a missing header means 0 here, not the RFC's
// infinity default (also documented).
func propfindDepth(w http.ResponseWriter, r *http.Request) (deep bool, ok bool) {
	switch d := strings.ToLower(strings.TrimSpace(r.Header.Get("Depth"))); d {
	case "infinity":
		writeError(w, http.StatusForbidden, "<D:propfind-finite-depth/>")
	case "", "0":
		return false, true
	case "1":
		return true, true
	default:
		http.Error(w, "invalid Depth header", http.StatusBadRequest)
	}
	return false, false
}

// target is a parsed request path: <base>/<area>/<user>/<slug>/<uri>.
type target struct {
	n    int    // number of path segments present (0..4)
	area string // principals, calendars or addressbooks
	user string
	slug string
	uri  string
}

func (t target) kind() string {
	switch t.area {
	case "calendars":
		return store.KindCalendar
	case "addressbooks":
		return store.KindAddressBook
	}
	return ""
}

var slugRE = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9._-]{0,127}$`)

// ValidSlug reports whether s may name a collection.
func ValidSlug(s string) bool { return slugRE.MatchString(s) && !reservedSlug(s) }

// reservedSlug names the scheduling collections, which are not user-creatable.
func reservedSlug(s string) bool {
	return s == "inbox" || s == "outbox" || s == store.SpecialNotification
}

func validURI(s string) bool {
	if s == "" || len(s) > 255 || s == "." || s == ".." {
		return false
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// locate parses the path and enforces that users only reach their own tree.
// It writes the error response itself and reports ok=false on failure.
func (s *Server) locate(w http.ResponseWriter, r *http.Request, u store.User) (t target, ok bool) {
	rel := strings.Trim(strings.TrimPrefix(r.URL.Path, s.BasePath), "/")
	var parts []string
	if rel != "" {
		parts = strings.Split(rel, "/")
	}
	t.n = len(parts)
	if t.n > 4 {
		http.NotFound(w, r)
		return t, false
	}
	if t.n >= 1 {
		t.area = parts[0]
		switch t.area {
		case "principals", "calendars", "addressbooks":
		default:
			http.NotFound(w, r)
			return t, false
		}
	}
	if t.n >= 2 {
		t.user = parts[1]
		if t.user != u.Username {
			http.Error(w, "forbidden", http.StatusForbidden)
			return t, false
		}
	}
	if t.n >= 3 {
		if t.area == "principals" {
			http.NotFound(w, r)
			return t, false
		}
		t.slug = parts[2]
		if !validURI(t.slug) {
			http.NotFound(w, r)
			return t, false
		}
	}
	if t.n == 4 {
		t.uri = parts[3]
		if !validURI(t.uri) {
			http.NotFound(w, r)
			return t, false
		}
	}
	return t, true
}

func (s *Server) serveDAV(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	maxBody := s.MaxBody
	if maxBody <= 0 {
		maxBody = defaultMaxBody
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	if r.Method == http.MethodOptions {
		w.Header().Set("DAV", davHeader)
		setDAVAllow(w, acceptPostFor(r.URL.Path))
		w.WriteHeader(http.StatusNoContent)
		return
	}
	t, ok := s.locate(w, r, u)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodPost, "PROPPATCH", "MKCALENDAR", "MKCOL",
		http.MethodPut, http.MethodDelete, "COPY", "MOVE":
		// RFC 6578 5: a stale sync-token in an If header fails the
		// precondition with 412 before any change is made.
		if s.ifSyncTokenStale(r, u) {
			writeError(w, http.StatusPreconditionFailed, "<D:valid-sync-token/>")
			return
		}
	}
	if t.n >= 3 && t.area == "calendars" && t.slug == "outbox" {
		s.outbox(w, r, u, t)
		return
	}
	switch r.Method {
	case "PROPFIND":
		s.propfind(w, r, u, t)
	case "REPORT":
		s.report(w, r, u, t)
	case http.MethodPost:
		s.postCollection(w, r, u, t)
	case "PROPPATCH":
		s.proppatch(w, r, u, t)
	case "MKCALENDAR", "MKCOL":
		s.mkcol(w, r, u, t)
	case http.MethodGet, http.MethodHead:
		s.get(w, r, u, t)
	case http.MethodPut:
		s.put(w, r, u, t)
	case http.MethodDelete:
		s.delete(w, r, u, t)
	case "COPY", "MOVE":
		s.copyMove(w, r, u, t)
	default:
		// RFC 9110 15.5.6: 405 with an Allow header (also for unknown
		// method tokens; some clients mishandle 501).
		setDAVAllow(w, acceptPostFor(r.URL.Path))
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// lookupCollection resolves t's collection, writing 404 on absence.
func (s *Server) lookupCollection(w http.ResponseWriter, r *http.Request, u store.User, t target) (store.Collection, bool) {
	if t.kind() == store.KindCalendar && (t.slug == store.SpecialInbox || t.slug == store.SpecialNotification) {
		var err error // created on first use
		if t.slug == store.SpecialInbox {
			_, err = s.Store.Inbox(u.ID)
		} else {
			_, err = s.Store.Notifications(u.ID)
		}
		if err != nil {
			s.fail(w, r, err)
			return store.Collection{}, false
		}
	}
	c, err := s.Store.ResolveCollection(u.ID, t.kind(), t.slug)
	if errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)
		return c, false
	}
	if err != nil {
		s.fail(w, r, err)
		return c, false
	}
	return c, true
}

func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	var mbe *http.MaxBytesError
	if errors.As(err, &mbe) {
		http.Error(w, "request too large", http.StatusRequestEntityTooLarge)
		return
	}
	slog.Error("dav", "method", r.Method, "path", r.URL.Path, "err", err)
	http.Error(w, "internal error", http.StatusInternalServerError)
}

func (s *Server) propfind(w http.ResponseWriter, r *http.Request, u store.User, t target) {
	pf, err := parsePropfind(r.Body)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	deep, ok := propfindDepth(w, r)
	if !ok {
		return
	}

	var out []resource
	switch t.n {
	case 0:
		out = []resource{s.rootRes(u)}
		if deep {
			out = append(out, s.containerRes("principals"), s.containerRes("calendars"), s.containerRes("addressbooks"))
		}
	case 1:
		out = []resource{s.containerRes(t.area)}
	case 2:
		if t.area == "principals" {
			out = []resource{s.principalRes(u)}
			break
		}
		out = []resource{s.homeRes(t.area, u)}
		if deep {
			cs, err := s.Store.ListCollections(u.ID, t.kind())
			if err != nil {
				s.fail(w, r, err)
				return
			}
			mounts, err := s.Store.ListMounts(u.ID, t.kind())
			if err != nil {
				s.fail(w, r, err)
				return
			}
			cs = append(cs, mounts...)
			for _, c := range cs {
				seq, err := s.Store.SyncSeq(c.ID)
				if err != nil {
					s.fail(w, r, err)
					return
				}
				out = append(out, s.collectionRes(u, c, seq))
			}
			if t.area == "calendars" {
				inbox, err := s.Store.Inbox(u.ID)
				if err != nil {
					s.fail(w, r, err)
					return
				}
				seq, _ := s.Store.SyncSeq(inbox.ID)
				out = append(out, s.collectionRes(u, inbox, seq), s.outboxRes(u))
			}
		}
	case 3:
		c, ok := s.lookupCollection(w, r, u, t)
		if !ok {
			return
		}
		seq, err := s.Store.SyncSeq(c.ID)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		out = []resource{s.collectionRes(u, c, seq)}
		if deep {
			objs, err := s.Store.ListObjects(c.ID)
			if err != nil {
				s.fail(w, r, err)
				return
			}
			for _, o := range objs {
				if o, err = s.objectForUser(u, c, o); err != nil {
					s.fail(w, r, err)
					return
				}
				out = append(out, s.objectRes(u, c, o))
			}
		}
	case 4:
		c, ok := s.lookupCollection(w, r, u, t)
		if !ok {
			return
		}
		objs, err := s.Store.ListObjects(c.ID)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		for _, o := range objs {
			if o.URI == t.uri {
				if o, err = s.objectForUser(u, c, o); err != nil {
					s.fail(w, r, err)
					return
				}
				out = []resource{s.objectRes(u, c, o)}
			}
		}
		if out == nil {
			http.NotFound(w, r)
			return
		}
	}
	writeMultistatus(w, pf, out, "")
}
