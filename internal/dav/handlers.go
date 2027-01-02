package dav

import (
	"bytes"
	"database/sql"
	"encoding/xml"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Top-Ranger/whitegopher/internal/index"
	"github.com/Top-Ranger/whitegopher/internal/sched"
	"github.com/Top-Ranger/whitegopher/internal/store"
)

// etagMatcher implements If-Match list semantics (strong comparison).
func etagMatcher(header string) func(string) bool {
	return func(etag string) bool {
		for _, v := range strings.Split(header, ",") {
			v = strings.TrimSpace(v)
			if v == "*" {
				return true
			}
			if v == `"`+etag+`"` {
				return true
			}
		}
		return false
	}
}

// weakETagMatcher implements If-None-Match list semantics (weak comparison):
// a W/ prefix on either side is ignored. So are the "-gzip", "-br" and
// "-zstd" suffixes a compressing proxy adds to the ETag it hands out: the
// client echoes that validator back, so without stripping them
// If-None-Match would never match behind such a proxy.
func weakETagMatcher(header string) func(string) bool {
	return func(etag string) bool {
		want := `"` + etag + `"`
		for _, v := range strings.Split(header, ",") {
			v = stripProxyETagSuffix(strings.TrimPrefix(strings.TrimSpace(v), "W/"))
			if v == "*" || v == want {
				return true
			}
		}
		return false
	}
}

// stripProxyETagSuffix removes the "-gzip", "-br" or "-zstd" a compressing
// proxy appends to an ETag. Caddy rewrites "abc" to "abc-gzip", the suffix
// inside the closing quote (RFC 9110 8.8.3.3: the ETag of the compressed
// variant must differ); other setups append it after the closing quote.
func stripProxyETagSuffix(v string) string {
	for _, s := range []string{"-gzip", "-br", "-zstd"} {
		if strings.HasSuffix(v, s+`"`) {
			return strings.TrimSuffix(strings.TrimSuffix(v, `"`), s) + `"`
		}
		if strings.HasSuffix(v, s) {
			return strings.TrimSuffix(v, s)
		}
	}
	return v
}

func (s *Server) mkcol(w http.ResponseWriter, r *http.Request, u store.User, t target) {
	kind := t.kind()
	if t.n != 3 || kind == "" {
		http.Error(w, "collections can only be created directly in a home set", http.StatusForbidden)
		return
	}
	if r.Method == "MKCALENDAR" && kind != store.KindCalendar {
		http.Error(w, "MKCALENDAR only creates calendars", http.StatusForbidden)
		return
	}
	if !ValidSlug(t.slug) {
		http.Error(w, "invalid collection name", http.StatusForbidden)
		return
	}
	if taken, err := s.Store.SlugTaken(u.ID, kind, t.slug); err != nil {
		s.fail(w, r, err)
		return
	} else if taken {
		// RFC 4791 5.3.1 lists DAV:resource-must-be-null as a precondition
		// of MKCALENDAR, and RFC 4791 1.3 maps failed preconditions to
		// 403/409; plain MKCOL keeps RFC 4918 9.3.1's 405.
		if r.Method == "MKCALENDAR" {
			writeError(w, http.StatusForbidden, "<D:resource-must-be-null/>")
		} else {
			http.Error(w, "already exists", http.StatusMethodNotAllowed)
		}
		return
	}
	pu, root, err := parsePropUpdate(r.Body)
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			s.fail(w, r, err)
			return
		}
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	// An empty body is allowed; otherwise the root element must match the
	// method (RFC 4918 9.3 for MKCOL, RFC 4791 5.3.1 for MKCALENDAR).
	want := dav("mkcol")
	if r.Method == "MKCALENDAR" {
		want = cal("mkcalendar")
	}
	if root != (xml.Name{}) && root != want {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	c := store.Collection{OwnerID: u.ID, Kind: kind, Slug: t.slug}
	// The resource type must be stated in the body for MKCOL; MKCALENDAR
	// defaults to a calendar when the body is empty or states no
	// resourcetype, but a resourcetype that lacks CALDAV:calendar is rejected
	// (RFC 4791 5.3.1, RFC 4918 9.3).
	typed := r.Method == "MKCALENDAR" && root == (xml.Name{})
	sawResourcetype := false
	type unsettableProp struct {
		name   xml.Name
		errXML string
		failed bool
	}
	var unsettable []unsettableProp
	var requested []unsettableProp
	for _, set := range pu.Set {
		for _, it := range set.Prop.Items {
			requested = append(requested, unsettableProp{name: it.XMLName})
			resultIndex := len(requested) - 1
			fail := func(up unsettableProp) {
				up.failed = true
				requested[resultIndex] = up
				unsettable = append(unsettable, up)
			}
			switch it.XMLName {
			case dav("resourcetype"):
				sawResourcetype = true
				for _, ch := range it.Children {
					typed = typed || (kind == store.KindCalendar && ch.XMLName == cal("calendar")) ||
						(kind == store.KindAddressBook && ch.XMLName == card("addressbook"))
				}
			case cal("supported-calendar-component-set"):
				if kind != store.KindCalendar {
					fail(unsettableProp{name: it.XMLName})
					continue
				}
				// Every requested component must be one this server can
				// honor; anything else fails the whole property instead of
				// being silently dropped (RFC 4791 5.2.3, 5.3.1).
				// Non-standard (X-) components are honored per RFC 4791
				// 5.3.3, which requires servers to support them.
				var names []string
				unknown := len(it.Children) == 0
				for _, ch := range it.Children {
					n := strings.ToUpper(ch.Name)
					switch n {
					case "VEVENT", "VTODO", "VJOURNAL", "VFREEBUSY":
						names = append(names, n)
					default:
						if strings.HasPrefix(n, "X-") {
							names = append(names, n)
						} else {
							unknown = true
						}
					}
				}
				if unknown || len(names) == 0 {
					fail(unsettableProp{name: it.XMLName})
					continue
				}
				c.Components = strings.Join(names, ",")
			default:
				// Both properties we do not store and values we reject
				// (e.g. a calendar-timezone that is not a valid
				// VTIMEZONE, RFC 4791 5.2.2) fail with 403 in a 207,
				// and nothing is created.
				if known, ok := applyProp(&c, it, false); !known || !ok {
					up := unsettableProp{name: it.XMLName}
					if known && !ok && it.XMLName == cal("calendar-timezone") {
						// RFC 4791 5.3.2.1: an invalid calendar-timezone
						// value fails the valid-calendar-data precondition.
						up.errXML = "<C:valid-calendar-data/>"
					}
					if it.XMLName == dav("getetag") || it.XMLName == dav("sync-token") {
						up.errXML = "<D:cannot-modify-protected-property/>"
					}
					fail(up)
				}
			}
		}
	}
	if !typed && r.Method == "MKCALENDAR" && !sawResourcetype {
		typed = true // body without resourcetype: default calendar
	}
	if !typed {
		// RFC 4791 5.3.1 postcondition CALDAV:initialize-calendar-collection:
		// the created collection's resourcetype MUST contain CALDAV:calendar;
		// a request that would create one without it fails with 403/409 per
		// RFC 4791 1.3. Plain MKCOL keeps DAV:valid-resourcetype.
		if r.Method == "MKCALENDAR" {
			writeError(w, http.StatusForbidden, "<C:initialize-calendar-collection/>")
			return
		}
		if !sawResourcetype {
			writeError(w, http.StatusForbidden, "<D:valid-resourcetype/>")
			return
		}
		up := unsettableProp{name: dav("resourcetype"), errXML: "<D:valid-resourcetype/>", failed: true}
		unsettable = append(unsettable, up)
		for i := range requested {
			if requested[i].name == up.name {
				requested[i] = up
				break
			}
		}
	}
	if len(unsettable) > 0 {
		if r.Method == "MKCOL" {
			failed := false
			var b strings.Builder
			b.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n<D:mkcol-response" + nsDecl + ">")
			for _, up := range requested {
				status := http.StatusFailedDependency
				errXML := ""
				if up.failed && !failed {
					failed = true
					status = http.StatusForbidden
					errXML = up.errXML
				}
				b.WriteString("<D:propstat><D:prop><" + qname(up.name) + "/></D:prop><D:status>HTTP/1.1 " + strconv.Itoa(status) + " " + http.StatusText(status) + "</D:status>")
				if errXML != "" {
					b.WriteString("<D:error>" + errXML + "</D:error>")
				}
				b.WriteString("</D:propstat>")
			}
			b.WriteString("</D:mkcol-response>")
			w.Header().Set("Content-Type", `application/xml; charset="utf-8"`)
			w.WriteHeader(http.StatusMultiStatus)
			io.WriteString(w, b.String())
			return
		}
		// RFC 4918 9.3: properties that cannot be set fail with 403 in a 207,
		// and nothing is created. Properties rejected by a precondition
		// (RFC 4791 5.3.2.1 valid-calendar-data) carry the precondition
		// element in their own propstat.
		type group struct {
			errXML string
			names  []xml.Name
		}
		var groups []group
		byErr := map[string]int{}
		for _, up := range unsettable {
			if i, seen := byErr[up.errXML]; seen {
				groups[i].names = append(groups[i].names, up.name)
			} else {
				byErr[up.errXML] = len(groups)
				groups = append(groups, group{errXML: up.errXML, names: []xml.Name{up.name}})
			}
		}
		var b strings.Builder
		b.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n<D:multistatus" + nsDecl + "><D:response>")
		b.WriteString(hrefXML(s.collHref(areaOf(kind), u.Username, t.slug)))
		for _, g := range groups {
			b.WriteString("<D:propstat><D:prop>")
			for _, n := range g.names {
				b.WriteString("<" + qname(n) + "/>")
			}
			b.WriteString("</D:prop><D:status>HTTP/1.1 403 Forbidden</D:status>")
			if g.errXML != "" {
				b.WriteString("<D:error>" + g.errXML + "</D:error>")
			}
			b.WriteString("</D:propstat>")
		}
		b.WriteString("</D:response></D:multistatus>")
		w.Header().Set("Content-Type", `application/xml; charset="utf-8"`)
		w.WriteHeader(http.StatusMultiStatus)
		io.WriteString(w, b.String())
		return
	}
	if kind == store.KindAddressBook {
		c.Components = ""
	}
	if _, err := s.Store.CreateCollection(c); errors.Is(err, store.ErrExists) {
		if r.Method == "MKCALENDAR" {
			writeError(w, http.StatusForbidden, "<D:resource-must-be-null/>")
		} else {
			http.Error(w, "already exists", http.StatusMethodNotAllowed)
		}
		return
	} else if err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

func (s *Server) proppatch(w http.ResponseWriter, r *http.Request, u store.User, t target) {
	if t.n != 3 {
		http.Error(w, "properties of this resource are read-only", http.StatusForbidden)
		return
	}
	c, ok := s.lookupCollection(w, r, u, t)
	if !ok {
		return
	}
	pu, root, err := parsePropUpdate(r.Body)
	if err != nil || root != dav("propertyupdate") {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	type change struct {
		name   xml.Name
		status int
		errXML string
	}
	var changes []change
	updated, failed := c, false
	var newDefault *string
	notifyChanged := false
	var notifyEnabled *bool
	apply := func(items []propItem, remove bool) {
		for _, it := range items {
			known, ok := applyProp(&updated, it, remove)
			errXML := ""
			st := http.StatusOK
			if it.XMLName == dav("sync-token") {
				known = false
				errXML = "<D:cannot-modify-protected-property/>"
				st = http.StatusForbidden
			} else if c.Special == "" && c.Kind == store.KindCalendar && it.XMLName == cs("notify-changes") {
				known, ok = true, true
				notifyChanged = true
				notifyEnabled = nil
				if !remove {
					ok = strings.TrimSpace(it.Text) == "" && len(it.Children) == 1 && (it.Children[0].XMLName == cs("true") || it.Children[0].XMLName == cs("false")) && strings.TrimSpace(it.Children[0].Text) == ""
					if ok {
						enabled := it.Children[0].XMLName == cs("true")
						notifyEnabled = &enabled
					}
				}
			} else if c.Special == store.SpecialInbox && it.XMLName == cal("schedule-default-calendar-URL") {
				// RFC 6638 9.2: an href that does not reference a valid
				// calendar collection fails valid-schedule-default-calendar-URL
				// with 403.
				var derr string
				known, ok, derr = s.inboxDefault(u, it, remove, &newDefault)
				if derr != "" {
					errXML = derr
					st = http.StatusForbidden
				}
			} else if c.Special != "" {
				known = false // nothing else on the inbox is settable
			} else if c.Access != "" && !shareeSettable(it) {
				known = false // sharees may only change their own presentation
			}
			if errXML == "" {
				if !known {
					st = http.StatusForbidden
				} else if !ok {
					st = http.StatusConflict
					if it.XMLName == cal("calendar-timezone") && !remove {
						// RFC 4791 5.3.2.1: a calendar-timezone value
						// that is not a valid iCalendar object with a
						// single valid VTIMEZONE fails the
						// valid-calendar-data precondition.
						errXML = "<C:valid-calendar-data/>"
					}
				}
			}
			failed = failed || st != http.StatusOK
			changes = append(changes, change{it.XMLName, st, errXML})
		}
	}
	for _, x := range pu.Set {
		apply(x.Prop.Items, false)
	}
	for _, x := range pu.Remove {
		apply(x.Prop.Items, true)
	}
	if failed {
		// All-or-nothing: successful ones become 424 Failed Dependency.
		for i := range changes {
			if changes[i].status == http.StatusOK {
				changes[i].status = http.StatusFailedDependency
			}
		}
	} else {
		var err error
		if newDefault != nil {
			err = s.Store.SetDefaultCalendar(u.ID, *newDefault)
		} else {
			if notifyChanged {
				err = s.Store.SetNotifyChanges(c.ID, u.ID, notifyEnabled)
			}
			if err == nil && c.Access != "" {
				err = s.Store.UpdateShareProps(c.ShareID, updated.DisplayName, updated.Description, updated.Color, updated.SortOrder, updated.Transparent)
			} else if err == nil && c.Special == "" {
				err = s.Store.UpdateCollection(updated)
			}
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
	}

	type group struct {
		status int
		errXML string
	}
	byStatus := map[group][]xml.Name{}
	var order []group
	for _, ch := range changes {
		g := group{ch.status, ch.errXML}
		if _, seen := byStatus[g]; !seen {
			order = append(order, g)
		}
		byStatus[g] = append(byStatus[g], ch.name)
	}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n<D:multistatus" + nsDecl + "><D:response>")
	b.WriteString(hrefXML(s.collHref(areaOf(c.Kind), u.Username, c.Slug)))
	for _, g := range order {
		b.WriteString("<D:propstat><D:prop>")
		for _, n := range byStatus[g] {
			b.WriteString("<" + qname(n) + "/>")
		}
		b.WriteString("</D:prop><D:status>HTTP/1.1 " + strconv.Itoa(g.status) + " " + http.StatusText(g.status) + "</D:status>")
		if g.errXML != "" {
			b.WriteString("<D:error>" + g.errXML + "</D:error>")
		}
		b.WriteString("</D:propstat>")
	}
	b.WriteString("</D:response></D:multistatus>")
	w.Header().Set("Content-Type", `application/xml; charset="utf-8"`)
	w.WriteHeader(http.StatusMultiStatus)
	io.WriteString(w, b.String())
}

// acceptsVCardVersion reports whether an Accept header permits serving a
// card of the given stored version. An absent header, a text/vcard range
// without a version parameter, or a range naming the stored version all
// permit it; a header that constrains text/vcard to other versions only
// does not, because the server cannot convert between vCard versions.
func acceptsVCardVersion(accept, stored string) bool {
	if accept == "" {
		return true
	}
	constrained := false
	for _, part := range strings.Split(accept, ",") {
		mt, params, err := mime.ParseMediaType(strings.TrimSpace(part))
		if err != nil {
			continue
		}
		if !strings.EqualFold(mt, "text/vcard") && !strings.EqualFold(mt, "text/x-vcard") {
			continue
		}
		v := params["version"]
		if v == "" || v == stored {
			return true
		}
		constrained = true
	}
	return !constrained
}

func (s *Server) get(w http.ResponseWriter, r *http.Request, u store.User, t target) {
	if t.n != 4 {
		http.Error(w, "not an object", http.StatusMethodNotAllowed)
		return
	}
	c, ok := s.lookupCollection(w, r, u, t)
	if !ok {
		return
	}
	o, err := s.Store.GetObject(c.ID, t.uri)
	if errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	o, err = s.objectForUser(u, c, o)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if c.Kind == store.KindAddressBook && c.Special == "" &&
		!acceptsVCardVersion(r.Header.Get("Accept"), cardVersion(o.Data)) {
		// RFC 6352 5.1: the requested version cannot be converted from
		// the stored one, so the GET fails with the
		// supported-address-data-conversion precondition.
		writeError(w, http.StatusForbidden, "<A:supported-address-data-conversion/>")
		return
	}
	h := w.Header()
	h.Set("ETag", `"`+o.ETag+`"`)
	if o.ScheduleTag != "" {
		h.Set("Schedule-Tag", `"`+o.ScheduleTag+`"`)
	}
	// RFC 9110 13.1.2: a GET/HEAD whose If-None-Match matches the current
	// entity tag MUST be answered with 304 (carrying the ETag).
	if weakETagMatcher(r.Header.Get("If-None-Match"))(o.ETag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if o.Modified > 0 {
		mod := time.Unix(o.Modified, 0).UTC()
		h.Set("Last-Modified", mod.Format(http.TimeFormat))
		// RFC 9110 13.1.3: If-Modified-Since is ignored when If-None-Match is present.
		if ims, err := http.ParseTime(r.Header.Get("If-Modified-Since")); err == nil &&
			r.Header.Get("If-None-Match") == "" && !mod.After(ims) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	h.Set("Content-Type", contentType(c, o))
	h.Set("Content-Length", strconv.Itoa(len(o.Data)))
	if r.Method != http.MethodHead {
		w.Write(o.Data)
	}
}

func (s *Server) put(w http.ResponseWriter, r *http.Request, u store.User, t target) {
	if t.n != 4 {
		http.Error(w, "PUT is only allowed on objects", http.StatusMethodNotAllowed)
		return
	}
	c, ok := s.collectionForWrite(w, r, u, t)
	if !ok {
		return
	}
	if c.Special != "" {
		http.Error(w, "this collection is filled by the server", http.StatusForbidden)
		return
	}
	isCal := c.Kind == store.KindCalendar
	sharedCalendar := isCal && c.Access != ""
	// Read-only shares are rejected up front for address books, which have
	// no per-user variants. Calendar shares are gated once, below, after the
	// existing object is loaded: a read-only sharee may still PUT when the
	// shared data is unchanged, because that write only updates their own
	// private variant (TRANSP/VALARM) in object_user_data. Every path that
	// creates an object or changes shared data is stopped by that gate.
	if c.Access == store.AccessRead && !isCal {
		writeError(w, http.StatusForbidden, "<D:need-privileges/>")
		return
	}
	// The Content-Type is required: without it the media type is unknown, so
	// the supported-calendar-data / supported-address-data precondition cannot
	// be verified. text/x-vcard is accepted as a legacy alias for vCard.
	// The version parameter is part of the media type (RFC 4791 5.3.2.1,
	// RFC 6352 6.3.2.1): an unsupported version violates supported-calendar-data
	// / supported-address-data, not valid-calendar-data.
	mediaType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	ct := strings.ToLower(strings.TrimSpace(mediaType))
	if err != nil {
		ct = ""
	}
	okType := (isCal && ct == "text/calendar") || (!isCal && (ct == "text/vcard" || ct == "text/x-vcard"))
	if !okType {
		if isCal {
			writeError(w, http.StatusForbidden, "<C:supported-calendar-data/>")
		} else {
			writeError(w, http.StatusForbidden, "<A:supported-address-data/>")
		}
		return
	}
	if v := params["version"]; v != "" {
		supported := v == "2.0"
		if !isCal {
			supported = v == "3.0" || v == "4.0" || v == "2.1"
		}
		if !supported {
			if isCal {
				writeError(w, http.StatusForbidden, "<C:supported-calendar-data/>")
			} else {
				writeError(w, http.StatusForbidden, "<A:supported-address-data/>")
			}
			return
		}
	}
	// RFC 5545 3.1.4/6: iCalendar streams are UTF-8 and applications
	// MUST accept UTF-8 or US-ASCII; any other declared charset is
	// deprecated. Objects are stored and returned verbatim as
	// charset=utf-8, so a body declared in another charset cannot be
	// honored: the media type is unsupported for this method
	// (RFC 9110 15.5.16). The same holds for vCard.
	if ch := params["charset"]; ch != "" && !strings.EqualFold(ch, "utf-8") && !strings.EqualFold(ch, "us-ascii") {
		w.WriteHeader(http.StatusUnsupportedMediaType)
		return
	}
	data, err := io.ReadAll(r.Body)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !s.withinQuota(w, r, u, c, t.uri, int64(len(data))) {
		return
	}
	var p index.Parsed
	var bad string
	if isCal {
		p, bad = index.Calendar(data, strings.Split(c.Components, ","))
	} else {
		p, bad = index.Card(data)
	}
	if bad != "" && isCal {
		if actor, actorErr := s.actorFor(u, c); actorErr == nil {
			if existing, getErr := s.Store.GetObject(c.ID, t.uri); getErr == nil && s.sched().AllowsMissingDTSTAMP(actor, existing.Data, data) {
				p, bad = index.CalendarWithOptionalDTSTAMP(data, strings.Split(c.Components, ","))
			}
		}
	}
	if bad != "" {
		writeError(w, http.StatusForbidden, bad)
		return
	}

	var cond store.PutCond
	// RFC 9110 13.1.2: If-None-Match uses weak comparison and covers "*" as
	// well as explicit ETag lists.
	if h := strings.TrimSpace(r.Header.Get("If-None-Match")); h != "" {
		cond.IfNoneMatch = weakETagMatcher(h)
	}
	if h := r.Header.Get("If-Match"); h != "" {
		cond.IfMatch = etagMatcher(h)
	}
	o := store.Object{
		CollectionID: c.ID, URI: t.uri, UID: p.UID, ETag: index.ETag(data), Data: data,
		Component: p.Component, FirstOcc: p.First, LastOcc: p.Last, TimeIndexVersion: p.TimeIndexVersion,
	}
	// Scheduling acts for the owner: a read-write sharee edits on the owner's
	// behalf, so invitations and replies go out as the owner.
	actor, err := s.actorFor(u, c)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if c.Access != "" && isCal && !s.sharedOrganizerValid(actor, data) {
		writeError(w, http.StatusForbidden, "<C:valid-organizer/>")
		return
	}
	var oldData []byte
	var prev store.Object
	variantData := data
	existing, getErr := s.Store.GetObject(c.ID, t.uri)
	if getErr == nil {
		prev, oldData = existing, existing.Data
		if existing.UID != "" && p.UID != "" && existing.UID != p.UID {
			ns := "C"
			if !isCal {
				ns = "A"
			}
			href := s.collHref(areaOf(c.Kind), u.Username, c.Slug) + t.uri
			writeError(w, http.StatusConflict, "<"+ns+":no-uid-conflict>"+hrefXML(href)+"</"+ns+":no-uid-conflict>")
			return
		}
	} else if !errors.Is(getErr, store.ErrNotFound) {
		s.fail(w, r, getErr)
		return
	}
	if sharedCalendar {
		var current store.Object
		if getErr == nil {
			var currentErr error
			current, currentErr = s.objectForUser(u, c, existing)
			if currentErr != nil {
				s.fail(w, r, currentErr)
				return
			}
			if sharedCalendarDataEqual(current.Data, data) {
				// Only the caller's private data (TRANSP, VALARM) changes:
				// store it as their own variant and leave the shared object
				// untouched. This is the one write a read-only sharee may
				// make, and it returns before the gate below.
				if cond.IfNoneMatch != nil && cond.IfNoneMatch(current.ETag) || cond.IfMatch != nil && !cond.IfMatch(current.ETag) {
					w.WriteHeader(http.StatusPreconditionFailed)
					return
				}
				if h := r.Header.Get("If-Schedule-Tag-Match"); h != "" && !etagMatcher(h)(current.ScheduleTag) {
					w.WriteHeader(http.StatusPreconditionFailed)
					return
				}
				etag := index.ETag(data)
				if err := s.Store.PutUserObject(c.ID, t.uri, u.ID, etag, data); err != nil {
					s.fail(w, r, err)
					return
				}
				w.Header().Set("ETag", `"`+etag+`"`)
				if current.ScheduleTag != "" {
					w.Header().Set("Schedule-Tag", `"`+current.ScheduleTag+`"`)
				}
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		// Single read-only gate for shared calendars. Everything that is not
		// the private-variant update above reaches it: creating an object
		// (getErr != nil) or changing shared data. Both are forbidden for
		// read-only sharees; read-write sharees continue.
		if c.Access == store.AccessRead {
			writeError(w, http.StatusForbidden, "<D:need-privileges/>")
			return
		}
		if getErr == nil && (cond.IfNoneMatch != nil || cond.IfMatch != nil) {
			// The client holds the variant ETag (GET, PROPFIND and REPORT
			// all return it), so its preconditions apply to the variant,
			// not the base object. Evaluate them here and let the store
			// guard on the base ETag instead: a concurrent change to the
			// shared object still fails with 412.
			if cond.IfNoneMatch != nil && cond.IfNoneMatch(current.ETag) || cond.IfMatch != nil && !cond.IfMatch(current.ETag) {
				w.WriteHeader(http.StatusPreconditionFailed)
				return
			}
			baseETag := existing.ETag
			cond.IfMatch = func(etag string) bool { return etag == baseETag }
			cond.IfNoneMatch = nil
		}
	}
	var variants []store.UserObject
	if isCal {
		variants, err = s.Store.ListUserObjects(c.ID, t.uri)
		if err != nil {
			s.fail(w, r, err)
			return
		}
	}
	if sharedCalendar {
		data, err = mergeSharingPrivate(data, oldData)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		o.Data = data
		o.ETag = index.ETag(data)
	}
	// Schedule-Tag (RFC 6638): RFC 6638 3.2.10 requires the tag to change
	// whenever a scheduling object resource is changed directly via an HTTP
	// request, so any direct write that alters the stored data advances it
	// (automatic server-side updates do not come through this path).
	cond.KeepScheduleTag = true
	schedulingObject := false
	if isCal {
		schedulingObject, _ = s.sched().Classify(actor, oldData, data)
		switch {
		case !schedulingObject:
			cond.KeepScheduleTag = false
		case oldData == nil || prev.ScheduleTag == "" || !bytes.Equal(oldData, data):
			tag, terr := sched.NewScheduleTag()
			if terr != nil {
				s.fail(w, r, terr)
				return
			}
			o.ScheduleTag = tag
			cond.KeepScheduleTag = false
		}
	}
	if h := r.Header.Get("If-Schedule-Tag-Match"); h != "" {
		cond.IfScheduleTag = etagMatcher(h)
		if isCal && (schedulingObject || prev.ScheduleTag != "") {
			cond.MergeScheduleTag = func(current store.Object) store.Object {
				o.Data = s.sched().MergeScheduleTag(actor, current.Data, o.Data)
				if sharedCalendar {
					if merged, err := mergeSharingPrivate(o.Data, variantData); err == nil {
						variantData = merged
					}
				}
				o.ETag = index.ETag(o.Data)
				o.TimeIndexVersion = index.CurrentIndexVersion
				o.FirstOcc, o.LastOcc = sql.NullInt64{}, sql.NullInt64{}
				if merged, bad := index.Calendar(o.Data, strings.Split(c.Components, ",")); bad == "" {
					o.UID, o.Component = merged.UID, merged.Component
					o.FirstOcc, o.LastOcc = merged.First, merged.Last
					o.TimeIndexVersion = merged.TimeIndexVersion
				}
				oldData, prev = current.Data, current
				return o
			}
		}
	}
	created, err := s.Store.PutObject(o, cond)
	var conflict *store.UIDConflictError
	switch {
	case errors.Is(err, store.ErrPrecondition):
		w.WriteHeader(http.StatusPreconditionFailed)
		return
	case errors.As(err, &conflict):
		// RFC 4791 1.3/5.3.2.1: a failed precondition is 403 or 409; this
		// server reports the UID collision as 409 with CALDAV/A:no-uid-conflict.
		ns := "C"
		if !isCal {
			ns = "A"
		}
		href := s.collHref(areaOf(c.Kind), u.Username, c.Slug) + conflict.URI
		writeError(w, http.StatusConflict, "<"+ns+":no-uid-conflict>"+hrefXML(href)+"</"+ns+":no-uid-conflict>")
		return
	case err != nil:
		s.fail(w, r, err)
		return
	}
	if isCal {
		// Implicit scheduling. It may rewrite the stored copy to record
		// delivery status; then the ETag we would report is stale, so omit it.
		noReply := strings.EqualFold(strings.TrimSpace(r.Header.Get("Schedule-Reply")), "F")
		if rewritten := s.sched().ProcessPut(actor, oldData, o.Data, noReply); rewritten != nil {
			o.Data, o.ETag = rewritten, index.ETag(rewritten)
			o.TimeIndexVersion = index.CurrentIndexVersion
			o.FirstOcc, o.LastOcc = sql.NullInt64{}, sql.NullInt64{}
			if p, bad := index.Calendar(rewritten, strings.Split(c.Components, ",")); bad == "" {
				o.FirstOcc, o.LastOcc = p.First, p.Last
				o.TimeIndexVersion = p.TimeIndexVersion
			}
			if _, err := s.Store.PutObject(o, store.PutCond{KeepScheduleTag: true}); err != nil {
				s.fail(w, r, err)
				return
			}
			o.ETag = ""
		}
	}
	if isCal {
		if sharedCalendar {
			variantData, err = mergeSharingPrivate(o.Data, variantData)
			if err != nil {
				s.fail(w, r, err)
				return
			}
		}
		if err := s.storeSharingVariants(u, c, t.uri, o.Data, variantData, variants); err != nil {
			s.fail(w, r, err)
			return
		}
		if sharedCalendar {
			o.ETag = index.ETag(variantData)
		}
		operation := "updated"
		if created {
			operation = "created"
		}
		if created || !sharedCalendarDataEqual(oldData, o.Data) {
			if err := s.sharing().NotifyResourceChange(u, c, t.uri, operation); err != nil {
				s.fail(w, r, err)
				return
			}
		}
	}
	if tag := o.ScheduleTag; tag != "" || (cond.KeepScheduleTag && prev.ScheduleTag != "") {
		if tag == "" {
			tag = prev.ScheduleTag
		}
		w.Header().Set("Schedule-Tag", `"`+tag+`"`)
	}
	if o.ETag != "" {
		w.Header().Set("ETag", `"`+o.ETag+`"`)
	}
	if created {
		w.WriteHeader(http.StatusCreated)
	} else {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server) sharedOrganizerValid(owner store.User, data []byte) bool {
	cal, err := index.Parse(data)
	if err != nil {
		return false
	}
	for _, component := range cal.Children {
		for _, property := range component.Props.Values("ORGANIZER") {
			valid := false
			for _, address := range s.sched().Addresses(owner) {
				valid = valid || strings.EqualFold(strings.TrimSpace(property.Value), strings.TrimSpace(address))
			}
			if user, ok := s.sched().Lookup(property.Value); ok && user.ID == owner.ID {
				valid = true
			}
			if !valid {
				return false
			}
		}
	}
	return true
}

// actorFor returns the user scheduling acts for when u writes to c: the
// owner for a shared collection, else u.
func (s *Server) actorFor(u store.User, c store.Collection) (store.User, error) {
	if c.Access == "" {
		return u, nil
	}
	return s.Store.UserByID(c.OwnerID)
}

// withinQuota checks that storing size bytes at uri in c keeps the collection
// owner within their quota, answering 507 (RFC 4331) otherwise. The check is
// not atomic with the write, so concurrent uploads can overshoot slightly.
func (s *Server) withinQuota(w http.ResponseWriter, r *http.Request, u store.User, c store.Collection, uri string, size int64) bool {
	owner := u
	if c.Access != "" {
		var err error
		if owner, err = s.Store.UserByID(c.OwnerID); err != nil {
			s.fail(w, r, err)
			return false
		}
	}
	limit := s.quotaFor(owner)
	if limit <= 0 {
		return true
	}
	used, err := s.Store.UsageBytes(owner.ID)
	if err == nil {
		var old int64
		if old, err = s.Store.ObjectSize(c.ID, uri); err == nil {
			used -= old
		}
	}
	if err != nil {
		s.fail(w, r, err)
		return false
	}
	if used+size > limit {
		writeError(w, http.StatusInsufficientStorage, "<D:quota-not-exceeded/>")
		return false
	}
	return true
}

// collectionForWrite is lookupCollection with 409 for a missing parent.
func (s *Server) collectionForWrite(w http.ResponseWriter, r *http.Request, u store.User, t target) (store.Collection, bool) {
	c, err := s.Store.ResolveCollection(u.ID, t.kind(), t.slug)
	if errors.Is(err, store.ErrNotFound) {
		http.Error(w, "collection does not exist", http.StatusConflict)
		return c, false
	}
	if err != nil {
		s.fail(w, r, err)
		return c, false
	}
	return c, true
}

func (s *Server) delete(w http.ResponseWriter, r *http.Request, u store.User, t target) {
	switch t.n {
	case 3:
		c, ok := s.lookupCollection(w, r, u, t)
		if !ok {
			return
		}
		if c.Special != "" {
			http.Error(w, "the scheduling inbox cannot be deleted", http.StatusForbidden)
			return
		}
		if c.Access != "" {
			sh, err := s.Store.ShareFor(c.ID, u.ID)
			if err != nil {
				s.fail(w, r, err)
				return
			}
			if err := s.sharing().Answer(u, sh, false); err != nil {
				s.fail(w, r, err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		// RFC 6638 9.2: deleting the calendar collection referenced by the
		// user's schedule-default-calendar-URL fails default-calendar-needed.
		if c.Kind == store.KindCalendar && u.DefaultCalendar == c.Slug {
			writeError(w, http.StatusForbidden, "<C:default-calendar-needed/>")
			return
		}
		if err := s.Store.DeleteCollection(c.ID); err != nil {
			s.fail(w, r, err)
			return
		}
	case 4:
		c, ok := s.lookupCollection(w, r, u, t)
		if !ok {
			return
		}
		if c.Access == store.AccessRead {
			writeError(w, http.StatusForbidden, "<D:need-privileges/>")
			return
		}
		var m func(string) bool
		if h := r.Header.Get("If-Match"); h != "" {
			m = etagMatcher(h)
		}
		var oldData []byte
		if c.Kind == store.KindCalendar && c.Special == "" {
			if prev, err := s.Store.GetObject(c.ID, t.uri); err == nil {
				if h := r.Header.Get("If-Schedule-Tag-Match"); h != "" && !etagMatcher(h)(prev.ScheduleTag) {
					w.WriteHeader(http.StatusPreconditionFailed)
					return
				}
				oldData = prev.Data
				if c.Access != "" && m != nil {
					// A shared calendar serves a per-user variant whose ETag
					// differs from the base object's, and GET/PROPFIND/REPORT
					// all return the variant ETag. If-Match must therefore be
					// evaluated against the variant the client holds; the
					// store still guards on the base ETag read above, so a
					// concurrent change to the shared object fails too.
					cur, cerr := s.objectForUser(u, c, prev)
					if cerr != nil {
						s.fail(w, r, cerr)
						return
					}
					if !m(cur.ETag) {
						w.WriteHeader(http.StatusPreconditionFailed)
						return
					}
					baseETag := prev.ETag
					m = func(etag string) bool { return etag == baseETag }
				}
			}
		}
		err := s.Store.DeleteObject(c.ID, t.uri, m)
		switch {
		case errors.Is(err, store.ErrNotFound):
			http.NotFound(w, r)
			return
		case errors.Is(err, store.ErrPrecondition):
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		case err != nil:
			s.fail(w, r, err)
			return
		}
		if oldData != nil {
			actor, aerr := s.actorFor(u, c)
			if aerr != nil {
				s.fail(w, r, aerr)
				return
			}
			s.sched().ProcessDelete(actor, oldData, strings.EqualFold(strings.TrimSpace(r.Header.Get("Schedule-Reply")), "F"))
			if err := s.sharing().NotifyResourceChange(u, c, t.uri, "deleted"); err != nil {
				s.fail(w, r, err)
				return
			}
		}
	default:
		http.Error(w, "cannot delete this resource", http.StatusForbidden)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// copyMove implements COPY and MOVE (RFC 4918 9.8/9.9) for object resources
// and ordinary flat collections.
func (s *Server) copyMove(w http.ResponseWriter, r *http.Request, u store.User, t target) {
	if t.n == 3 {
		s.copyMoveFlatCollection(w, r, u, t)
		return
	}
	if t.n != 4 {
		setDAVAllow(w, acceptPostFor(r.URL.Path))
		http.Error(w, "COPY/MOVE is only implemented for objects and flat collections", http.StatusMethodNotAllowed)
		return
	}
	src, ok := s.lookupCollection(w, r, u, t)
	if !ok {
		return
	}
	obj, err := s.Store.GetObject(src.ID, t.uri)
	if errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	sourceObj := obj
	if src.Kind == store.KindCalendar && src.Special == "" {
		sourceObj, err = s.objectForUser(u, src, obj)
		if err != nil {
			s.fail(w, r, err)
			return
		}
	}
	// RFC 6638 3.2.10: If-Schedule-Tag-Match is a precondition on COPY and
	// MOVE too, not only on PUT and DELETE.
	if h := r.Header.Get("If-Schedule-Tag-Match"); h != "" && !etagMatcher(h)(obj.ScheduleTag) {
		w.WriteHeader(http.StatusPreconditionFailed)
		return
	}

	// Destination (RFC 4918 10.3): an absolute URI on this origin or an
	// absolute path; anything else is a bad request.
	dstHdr := strings.TrimSpace(r.Header.Get("Destination"))
	if dstHdr == "" {
		http.Error(w, "missing Destination header", http.StatusBadRequest)
		return
	}
	dstURL, err := url.Parse(dstHdr)
	if err != nil || dstURL.Path == "" {
		http.Error(w, "bad Destination header", http.StatusBadRequest)
		return
	}
	if dstURL.Host != "" && !strings.EqualFold(dstURL.Host, r.Host) {
		http.Error(w, "Destination on another origin", http.StatusBadRequest)
		return
	}
	rel := strings.Trim(strings.TrimPrefix(dstURL.Path, s.BasePath), "/")
	parts := strings.Split(rel, "/")
	if len(parts) != 4 || parts[0] == "" {
		http.Error(w, "Destination must name an object in a collection", http.StatusBadRequest)
		return
	}
	dt := target{n: 4, area: parts[0], user: parts[1], slug: parts[2], uri: parts[3]}
	if dt.area != t.area || dt.user != u.Username || !validURI(dt.slug) || !validURI(dt.uri) {
		http.Error(w, "Destination outside this user's tree", http.StatusForbidden)
		return
	}
	if dt.slug == t.slug && dt.uri == t.uri {
		// RFC 4918 9.9.4: source and destination identical is a 403.
		http.Error(w, "source and destination are the same", http.StatusForbidden)
		return
	}
	dc, ok := s.collectionForWrite(w, r, u, dt)
	if !ok {
		return
	}
	// The destination collection must be of the same kind: an event cannot
	// live in an address book and vice versa (RFC 4791 4.1, RFC 6352 5.1).
	notificationTransfer := src.Special == store.SpecialNotification && dc.Special == store.SpecialNotification
	if dc.Kind != src.Kind || (src.Special != "" || dc.Special != "") && !notificationTransfer {
		http.Error(w, "destination collection has a different resource type", http.StatusForbidden)
		return
	}
	if dc.Access == store.AccessRead {
		writeError(w, http.StatusForbidden, "<D:need-privileges/>")
		return
	}
	if r.Method == "MOVE" && src.Access != "" && dc.ID != src.ID {
		writeError(w, http.StatusForbidden, "<D:need-privileges/>")
		return
	}

	calendarTransfer := dc.Kind == store.KindCalendar && src.Special == "" && dc.Special == ""
	sameCollectionMove := r.Method == "MOVE" && dc.ID == src.ID
	data := sourceObj.Data
	actorVariant := sourceObj.Data
	if calendarTransfer && sameCollectionMove {
		data = obj.Data
	} else if calendarTransfer && dc.Access != "" {
		data, err = stripSharingPrivateData(sourceObj.Data)
		if err != nil {
			s.fail(w, r, err)
			return
		}
	}

	overwrite := true
	if ov := strings.TrimSpace(r.Header.Get("Overwrite")); ov != "" {
		overwrite = strings.EqualFold(ov, "T")
	}
	dstObj, dstErr := s.Store.GetObject(dc.ID, dt.uri)
	dstExists := dstErr == nil
	if dstErr != nil && !errors.Is(dstErr, store.ErrNotFound) {
		s.fail(w, r, dstErr)
		return
	}
	if dstExists && !overwrite {
		// RFC 4918 10.6: Overwrite: F on an existing destination is 412.
		w.WriteHeader(http.StatusPreconditionFailed)
		return
	}
	if !s.withinQuota(w, r, u, dc, dt.uri, int64(len(data))) {
		return
	}

	// Re-validate the payload against the destination's component set.
	var p index.Parsed
	var bad string
	if notificationTransfer {
		p = index.Parsed{UID: obj.UID, Component: obj.Component, TimeIndexVersion: index.CurrentIndexVersion}
	} else if dc.Kind == store.KindCalendar {
		p, bad = index.Calendar(data, strings.Split(dc.Components, ","))
	} else {
		p, bad = index.Card(data)
	}
	if bad != "" {
		writeError(w, http.StatusForbidden, bad)
		return
	}
	if !notificationTransfer && dstExists && dstObj.UID != "" && p.UID != "" && dstObj.UID != p.UID {
		// RFC 4791 5.3.2.1: overwriting an existing calendar object resource
		// with one that has a different UID fails no-uid-conflict.
		ns := "C"
		if dc.Kind != store.KindCalendar {
			ns = "A"
		}
		href := s.collHref(areaOf(dc.Kind), u.Username, dc.Slug) + dt.uri
		writeError(w, http.StatusConflict, "<"+ns+":no-uid-conflict>"+hrefXML(href)+"</"+ns+":no-uid-conflict>")
		return
	}

	var sourceVariants, destinationVariants []store.UserObject
	if calendarTransfer {
		if r.Method == "MOVE" {
			sourceVariants, err = s.Store.ListUserObjects(src.ID, t.uri)
			if err != nil {
				s.fail(w, r, err)
				return
			}
		}
		destinationVariants, err = s.Store.ListUserObjects(dc.ID, dt.uri)
		if err != nil {
			s.fail(w, r, err)
			return
		}
	}
	no := store.Object{
		CollectionID: dc.ID, URI: dt.uri, UID: p.UID, ETag: index.ETag(data), Data: data,
		Component: p.Component, FirstOcc: p.First, LastOcc: p.Last, TimeIndexVersion: p.TimeIndexVersion,
	}
	if obj.ScheduleTag != "" {
		// RFC 6638 3.2.10: copying or moving a scheduling object resource
		// creates a new scheduling object resource, which gets its own tag.
		tag, terr := sched.NewScheduleTag()
		if terr != nil {
			s.fail(w, r, terr)
			return
		}
		no.ScheduleTag = tag
	}
	cond := store.PutCond{AllowDupUID: notificationTransfer}
	if r.Method == "MOVE" && dc.ID == src.ID {
		// Renaming within one collection: the source URI stops existing, so
		// it must not count as a UID conflict.
		cond.IgnoreUIDURI = t.uri
	}
	// If-Match on a MOVE names the source the client last saw. On a shared
	// calendar that is the per-user variant, not the base object: evaluate
	// it against the variant ETag before anything is written, and let the
	// store guard the source delete on the base ETag read above.
	var moveIfMatch func(string) bool
	if r.Method == "MOVE" {
		if h := r.Header.Get("If-Match"); h != "" {
			moveIfMatch = etagMatcher(h)
			if src.Access != "" && src.Kind == store.KindCalendar && src.Special == "" {
				if !moveIfMatch(sourceObj.ETag) {
					w.WriteHeader(http.StatusPreconditionFailed)
					return
				}
				baseETag := obj.ETag
				moveIfMatch = func(etag string) bool { return etag == baseETag }
			}
		}
	}
	created, err := s.Store.PutObject(no, cond)
	var conflict *store.UIDConflictError
	switch {
	case errors.As(err, &conflict):
		ns := "C"
		if dc.Kind != store.KindCalendar {
			ns = "A"
		}
		href := s.collHref(areaOf(dc.Kind), u.Username, dc.Slug) + conflict.URI
		writeError(w, http.StatusConflict, "<"+ns+":no-uid-conflict>"+hrefXML(href)+"</"+ns+":no-uid-conflict>")
		return
	case err != nil:
		s.fail(w, r, err)
		return
	}

	if r.Method == "MOVE" {
		if err := s.Store.DeleteObject(src.ID, t.uri, moveIfMatch); errors.Is(err, store.ErrPrecondition) {
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		} else if err != nil && !errors.Is(err, store.ErrNotFound) {
			s.fail(w, r, err)
			return
		}
	}
	if calendarTransfer {
		if r.Method == "MOVE" {
			if err := s.Store.DeleteUserObjects(dc.ID, dt.uri); err != nil {
				s.fail(w, r, err)
				return
			}
			for _, variant := range sourceVariants {
				merged, mergeErr := mergeSharingPrivate(data, variant.Data)
				if mergeErr != nil {
					s.fail(w, r, mergeErr)
					return
				}
				if err := s.Store.PutUserObject(dc.ID, dt.uri, variant.UserID, index.ETag(merged), merged); err != nil {
					s.fail(w, r, err)
					return
				}
			}
			if dc.Access != "" {
				merged, mergeErr := mergeSharingPrivate(data, actorVariant)
				if mergeErr != nil {
					s.fail(w, r, mergeErr)
					return
				}
				if err := s.Store.PutUserObject(dc.ID, dt.uri, u.ID, index.ETag(merged), merged); err != nil {
					s.fail(w, r, err)
					return
				}
			}
		} else if err := s.storeSharingVariants(u, dc, dt.uri, data, actorVariant, destinationVariants); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	if no.ScheduleTag != "" {
		w.Header().Set("Schedule-Tag", `"`+no.ScheduleTag+`"`)
	}
	if !created {
		w.WriteHeader(http.StatusNoContent)
	} else {
		w.WriteHeader(http.StatusCreated)
	}
}

// inboxDefault validates a schedule-default-calendar-URL update; the new
// calendar slug is recorded in out and applied if the whole PROPPATCH succeeds.
// An href that does not reference a valid calendar collection of the user
// fails the valid-schedule-default-calendar-URL precondition (RFC 6638 9.2),
// reported via errXML.
func (s *Server) inboxDefault(u store.User, it propItem, remove bool, out **string) (known, ok bool, errXML string) {
	const precondition = "<C:valid-schedule-default-calendar-URL/>"
	slug := ""
	if !remove {
		if len(it.Children) == 0 {
			return true, false, precondition
		}
		pu, err := url.Parse(strings.TrimSpace(it.Children[0].Text))
		base := s.homeHref("calendars", u.Username)
		if err != nil || !strings.HasPrefix(pu.Path, base) {
			return true, false, precondition
		}
		slug = strings.Trim(strings.TrimPrefix(pu.Path, base), "/")
		// The href must name a collection itself, not an object in one.
		if slug == "" || strings.Contains(slug, "/") {
			return true, false, precondition
		}
		c, err := s.Store.GetCollection(u.ID, store.KindCalendar, slug)
		if err != nil || c.Special != "" {
			return true, false, precondition
		}
	}
	*out = &slug
	return true, true, ""
}

// outbox serves the virtual scheduling outbox at calendars/<user>/outbox/.
func (s *Server) outbox(w http.ResponseWriter, r *http.Request, u store.User, t target) {
	switch {
	case r.Method == "PROPFIND" && t.n == 3:
		pf, err := parsePropfind(r.Body)
		if err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		writeMultistatus(w, pf, []resource{s.outboxRes(u)}, "")
	case r.Method == http.MethodPost && t.n == 3:
		s.outboxPost(w, r, u)
	case t.n > 3:
		http.NotFound(w, r)
	default:
		http.Error(w, "the outbox only accepts POST and PROPFIND", http.StatusMethodNotAllowed)
	}
}

func (s *Server) outboxPost(w http.ResponseWriter, r *http.Request, u store.User) {
	// The outbox takes iTIP messages: Content-Type text/calendar is required.
	if ct := strings.ToLower(r.Header.Get("Content-Type")); !strings.HasPrefix(ct, "text/calendar") {
		writeError(w, http.StatusForbidden, "<C:supported-calendar-data/>")
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var recipients []string
	for _, h := range r.Header.Values("Recipient") {
		for _, v := range strings.Split(h, ",") {
			if v = strings.Trim(strings.TrimSpace(v), "<>\""); v != "" {
				recipients = append(recipients, v)
			}
		}
	}
	results, err := s.sched().HandleOutbox(u, body, recipients)
	switch {
	case errors.Is(err, sched.ErrInvalidData):
		// RFC 6638 5.2 reuses CALDAV:valid-calendar-data (RFC 4791), whose
		// precondition failures are 403/409 per RFC 4791 1.3.
		writeError(w, http.StatusForbidden, "<C:valid-calendar-data/>")
		return
	case errors.Is(err, sched.ErrInvalidMessage):
		// RFC 6638 5.1/5.2.1: valid-scheduling-message is used with
		// 400 Bad Request ("The client has provided an invalid scheduling
		// message").
		writeError(w, http.StatusBadRequest, "<C:valid-scheduling-message/>")
		return
	case errors.Is(err, sched.ErrInvalidOrganizer):
		// RFC 6638 5.2.2: valid-organizer is used with 403 Forbidden.
		writeError(w, http.StatusForbidden, "<C:valid-organizer/>")
		return
	case err != nil:
		s.fail(w, r, err)
		return
	}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n<C:schedule-response" + nsDecl + ">")
	for _, res := range results {
		b.WriteString("<C:response><C:recipient>" + hrefXMLRaw(res.Recipient) + "</C:recipient>")
		b.WriteString("<C:request-status>" + res.Status + ";" + esc(sched.StatusText[res.Status]) + "</C:request-status>")
		if res.Data != nil {
			b.WriteString("<C:calendar-data>" + esc(string(res.Data)) + "</C:calendar-data>")
		}
		b.WriteString("</C:response>")
	}
	b.WriteString("</C:schedule-response>")
	w.Header().Set("Content-Type", `application/xml; charset="utf-8"`)
	w.WriteHeader(http.StatusOK)
	io.WriteString(w, b.String())
}

// shareeSettable reports whether a sharee may change the property: only the
// ones that are stored per user.
func shareeSettable(it propItem) bool {
	switch it.XMLName {
	case dav("displayname"), apl("calendar-color"), apl("calendar-order"), cal("calendar-description"), cal("schedule-calendar-transp"), cs("notify-changes"):
		return true
	}
	return false
}

// postCollection handles POST on a collection or home set: CalendarServer
// sharing, by which owners invite users (CS:share) and invitees answer
// (CS:invite-reply).
func (s *Server) postCollection(w http.ResponseWriter, r *http.Request, u store.User, t target) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	root, rerr := rootElement(body)
	if t.n == 2 && t.area != "principals" {
		if rerr != nil || root != cs("invite-reply") {
			http.Error(w, "unsupported POST body", http.StatusForbidden)
			return
		}
		s.inviteReply(w, r, u, t, body)
		return
	}
	if t.n != 3 {
		http.Error(w, "POST is not supported here", http.StatusMethodNotAllowed)
		return
	}
	c, ok := s.lookupCollection(w, r, u, t)
	if !ok {
		return
	}
	if rerr != nil || root != cs("share") {
		http.Error(w, "unsupported POST body", http.StatusForbidden)
		return
	}
	if c.Access != "" || c.Special != "" {
		writeError(w, http.StatusForbidden, "<D:need-privileges/>")
		return
	}

	type change struct {
		href   string
		access string // "" removes
	}
	var changes []change
	var req struct {
		Set []struct {
			Hrefs []string  `xml:"DAV: href"`
			Read  *struct{} `xml:"http://calendarserver.org/ns/ read"`
			RW    *struct{} `xml:"http://calendarserver.org/ns/ read-write"`
		} `xml:"http://calendarserver.org/ns/ set"`
		Remove []struct {
			Hrefs []string `xml:"DAV: href"`
		} `xml:"http://calendarserver.org/ns/ remove"`
	}
	if err := xml.Unmarshal(body, &req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	for _, x := range req.Set {
		if len(x.Hrefs) != 1 || (x.Read == nil) == (x.RW == nil) {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		access := store.AccessRead
		if x.RW != nil {
			access = store.AccessReadWrite
		}
		changes = append(changes, change{x.Hrefs[0], access})
	}
	for _, x := range req.Remove {
		if len(x.Hrefs) != 1 {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		changes = append(changes, change{x.Hrefs[0], ""})
	}

	// Resolve everything first so a bad entry changes nothing.
	type resolved struct {
		user   store.User
		access string
	}
	var todo []resolved
	for _, ch := range changes {
		target, ok := s.sched().Lookup(strings.TrimSpace(ch.href))
		if !ok || target.ID == u.ID {
			// One generic answer: neither the message nor the status may
			// confirm which principal names exist.
			http.Error(w, "invalid sharee", http.StatusBadRequest)
			return
		}
		todo = append(todo, resolved{target, ch.access})
	}
	for _, ch := range todo {
		var err error
		if ch.access == "" {
			err = s.sharing().Unshare(u, c, ch.user)
		} else {
			_, err = s.sharing().Share(u, c, ch.user, ch.access)
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
	}
	w.WriteHeader(http.StatusOK)
}

// inviteReply handles CS:invite-reply POSTed to a home set: the invitee's
// answer to a sharing invitation (RFC-less, as defined by CalendarServer).
func (s *Server) inviteReply(w http.ResponseWriter, r *http.Request, u store.User, t target, body []byte) {
	var req struct {
		Accepted  *struct{} `xml:"http://calendarserver.org/ns/ invite-accepted"`
		Declined  *struct{} `xml:"http://calendarserver.org/ns/ invite-declined"`
		InReplyTo string    `xml:"http://calendarserver.org/ns/ in-reply-to"`
		HostURL   struct {
			Href string `xml:"DAV: href"`
		} `xml:"http://calendarserver.org/ns/ hosturl"`
	}
	if err := xml.Unmarshal(body, &req); err != nil || (req.Accepted == nil) == (req.Declined == nil) {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	sh, err := s.Store.ShareByInvite(u.ID, strings.TrimSpace(req.InReplyTo))
	if errors.Is(err, store.ErrNotFound) {
		sh, err = s.shareByHost(u, t, req.HostURL.Href)
	}
	if errors.Is(err, store.ErrNotFound) {
		http.Error(w, "no such invitation", http.StatusNotFound)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.sharing().Answer(u, sh, req.Accepted != nil); err != nil {
		s.fail(w, r, err)
		return
	}
	if req.Accepted != nil {
		w.Header().Set("Content-Type", `application/xml; charset="utf-8"`)
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `<?xml version="1.0" encoding="utf-8"?>`+"\n<S:shared-as"+nsDecl+`>`+hrefXML(s.collHref(areaOf(sh.Kind), u.Username, sh.Slug))+`</S:shared-as>`)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// shareByHost finds the user's share of the collection named by a hosturl
// (/dav/calendars/<owner>/<slug>/).
func (s *Server) shareByHost(u store.User, t target, host string) (store.Share, error) {
	pu, err := url.Parse(strings.TrimSpace(host))
	if err != nil {
		return store.Share{}, store.ErrNotFound
	}
	parts := strings.Split(strings.Trim(strings.TrimPrefix(pu.Path, s.BasePath), "/"), "/")
	if len(parts) != 3 || parts[0] != t.area {
		return store.Share{}, store.ErrNotFound
	}
	owner, err := s.Store.UserByName(parts[1])
	if err != nil {
		return store.Share{}, err
	}
	kind := store.KindCalendar
	if t.area == "addressbooks" {
		kind = store.KindAddressBook
	}
	c, err := s.Store.GetCollection(owner.ID, kind, parts[2])
	if err != nil {
		return store.Share{}, err
	}
	return s.Store.ShareFor(c.ID, u.ID)
}
