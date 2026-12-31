package dav

import (
	"bytes"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"sync"

	"github.com/emersion/go-ical"

	"github.com/Top-Ranger/whitegopher/internal/index"
	"github.com/Top-Ranger/whitegopher/internal/sched"
	"github.com/Top-Ranger/whitegopher/internal/store"
)

// textEscaper escapes an iCalendar TEXT value (RFC 5545 3.3.11).
var textEscaper = strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\r\n", `\n`, "\n", `\n`)

var publicRE = regexp.MustCompile(`^([0-9a-z]{5}(?:\-[0-9a-z]{5}){4})(\.ics|\.vcf)?$`)

// servePublic serves a collection by its public link (/public/<token>[.ics|.vcf]):
// a calendar as one iCalendar feed to subscribe to, an address book as one
// vCard file. No login; the unguessable token is the credential.
func (s *Server) servePublic(w http.ResponseWriter, r *http.Request) {
	s.once.Do(s.initDefaults)
	m := publicRE.FindStringSubmatch(r.PathValue("token"))
	ip := s.Auth.Proxies.ClientIP(r)
	if !s.publicLimiter.Allowed(ip) {
		w.Header().Set("Retry-After", "900")
		http.Error(w, "too many requests", http.StatusTooManyRequests)
		return
	}
	// Every guess counts towards the limit, even one with a malformed shape.
	if m == nil {
		s.publicLimiter.Fail(ip)
		http.NotFound(w, r)
		return
	}
	c, err := s.Store.CollectionByPublicToken(m[1])
	if errors.Is(err, store.ErrNotFound) {
		s.publicLimiter.Fail(ip)
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	isCal := c.Kind == store.KindCalendar
	if (m[2] == ".ics" && !isCal) || (m[2] == ".vcf" && isCal) || c.Special != "" {
		http.NotFound(w, r)
		return
	}
	seq, err := s.Store.SyncSeq(c.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	etag := `"` + index.ETag([]byte(c.Slug+"|"+c.DisplayName+"|"+syncToken(c.ID, seq))) + `"`
	h := w.Header()
	h.Set("ETag", etag)
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Robots-Tag", "noindex")
	h.Set("Referrer-Policy", "no-referrer")
	if weakETagMatcher(r.Header.Get("If-None-Match"))(strings.Trim(etag, `"`)) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	key := store.PublicCacheKey(c.Slug, c.DisplayName, c.Color, seq)
	out, err := s.publicFeed(c, key)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writePublicFeed(w, r, c, isCal, out)
}

// publicFeed returns the rendered public feed of c, served from the cache
// when possible. Concurrent requests for the same collection regenerate the
// feed at most once.
func (s *Server) publicFeed(c store.Collection, key string) ([]byte, error) {
	if out, err := s.Store.CachedPublicFeed(c.ID, key); err == nil {
		return out, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	mu := s.lockPublicGen(c.ID)
	mu.Lock()
	defer func() {
		mu.Unlock()
		s.publicGenMu.Lock()
		delete(s.publicGen, c.ID)
		s.publicGenMu.Unlock()
	}()

	// Another request may have regenerated the feed while we waited.
	if out, err := s.Store.CachedPublicFeed(c.ID, key); err == nil {
		return out, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	objs, err := s.Store.QueryObjects(c.ID, "", nil, nil)
	if err != nil {
		return nil, err
	}
	var out []byte
	if c.Kind == store.KindCalendar {
		out = publicCalendar(c, objs)
	} else {
		var b bytes.Buffer
		for _, o := range objs {
			b.Write(bytes.TrimRight(o.Data, "\r\n"))
			b.WriteString("\r\n")
		}
		out = b.Bytes()
	}
	// Best effort: a caching failure must not fail the request.
	s.Store.StorePublicFeed(c.ID, key, out)
	return out, nil
}

// writePublicFeed sends a rendered feed with its content headers.
func (s *Server) writePublicFeed(w http.ResponseWriter, r *http.Request, c store.Collection, isCal bool, out []byte) {
	h := w.Header()
	if isCal {
		h.Set("Content-Type", "text/calendar; charset=utf-8")
		h.Set("Content-Disposition", `inline; filename="`+c.Slug+`.ics"`)
	} else {
		h.Set("Content-Type", "text/vcard; charset=utf-8")
		h.Set("Content-Disposition", `inline; filename="`+c.Slug+`.vcf"`)
	}
	if r.Method != http.MethodHead {
		w.Write(out)
	}
}

// lockPublicGen returns the mutex serializing regeneration of one
// collection's public feed.
func (s *Server) lockPublicGen(collectionID int64) *sync.Mutex {
	s.publicGenMu.Lock()
	defer s.publicGenMu.Unlock()
	if s.publicGen == nil {
		s.publicGen = map[int64]*sync.Mutex{}
	}
	mu, ok := s.publicGen[collectionID]
	if !ok {
		mu = &sync.Mutex{}
		s.publicGen[collectionID] = mu
	}
	return mu
}

// publicCalendar merges a calendar's objects into one VCALENDAR: every
// event/task/journal, and each time zone definition once.
func publicCalendar(c store.Collection, objs []store.Object) []byte {
	cal := ical.NewCalendar()
	cal.Props.SetText(ical.PropVersion, "2.0")
	cal.Props.SetText(ical.PropProductID, "-//whitegopher//CalDAV//EN")
	name := c.DisplayName
	if name == "" {
		name = c.Slug
	}
	setText := func(prop, value string) {
		cal.Props.Set(&ical.Prop{Name: prop, Value: textEscaper.Replace(value), Params: ical.Params{}})
	}
	setText("X-WR-CALNAME", name)
	if c.Color != "" {
		setText("X-APPLE-CALENDAR-COLOR", c.Color)
	}
	zones := map[string]bool{}
	for _, o := range objs {
		parsed, err := index.Parse(o.Data)
		if err != nil {
			continue
		}
		for _, ch := range parsed.Children {
			if ch.Name == ical.CompTimezone {
				id := ""
				if p := ch.Props.Get(ical.PropTimezoneID); p != nil {
					id = p.Value
				}
				if zones[id] {
					continue
				}
				zones[id] = true
			}
			cal.Children = append(cal.Children, sched.CloneComponent(ch))
		}
	}
	return sched.Encode(cal)
}
