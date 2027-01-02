package dav

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"math"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-ical"

	"github.com/Top-Ranger/whitegopher/internal/icaltime"
	"github.com/Top-Ranger/whitegopher/internal/index"
	"github.com/Top-Ranger/whitegopher/internal/obs"
	"github.com/Top-Ranger/whitegopher/internal/sched"
	"github.com/Top-Ranger/whitegopher/internal/store"
)

type propList struct {
	Items []struct {
		XMLName xml.Name
		// Children of calendar-data (ignored for other properties).
		Comp          *compXML `xml:"urn:ietf:params:xml:ns:caldav comp"`
		Expand        *spanXML `xml:"urn:ietf:params:xml:ns:caldav expand"`
		Limit         *spanXML `xml:"urn:ietf:params:xml:ns:caldav limit-recurrence-set"`
		LimitFreeBusy *spanXML `xml:"urn:ietf:params:xml:ns:caldav limit-freebusy-set"`
		// content-type and version attributes of address-data (RFC 6352
		// 6.2); calendar-data carries a content-type attribute too, which
		// is captured here but not acted on.
		ContentType string `xml:"content-type,attr"`
		Version     string `xml:"version,attr"`
		// Children of address-data (RFC 6352 10.4): allprop or prop
		// selectors narrowing the returned vCard properties.
		AddrAllProp *struct{}     `xml:"urn:ietf:params:xml:ns:carddav allprop"`
		AddrProps   []addrPropXML `xml:"urn:ietf:params:xml:ns:carddav prop"`
		// Any other child of calendar-data is a spec error (RFC 4791 9.6
		// defines the complete content model).
		Extra []struct {
			XMLName xml.Name
		} `xml:",any"`
	} `xml:",any"`
}

func (p *propList) propfind() (propfind, error) {
	var pf propfind
	if p != nil {
		for _, it := range p.Items {
			pf.props = append(pf.props, it.XMLName)
			if it.XMLName == cal("calendar-data") {
				if len(it.Extra) > 0 {
					return pf, errUnexpectedCalDataChild
				}
				cd, err := newCalData(it.Comp, it.Expand, it.Limit, it.LimitFreeBusy)
				if err != nil {
					return pf, err
				}
				pf.calData = cd
			}
			if it.XMLName == card("address-data") {
				ad, err := newAddrDataSpec(it.ContentType, it.Version)
				if err != nil {
					return pf, err
				}
				pf.addrData = ad
				sel, err := newAddrDataSel(it.AddrAllProp, it.AddrProps, len(it.Extra))
				if err != nil {
					return pf, err
				}
				pf.addrSel = sel
			}
		}
	}
	return pf, nil
}

// addrDataSpec is the format a REPORT asks address-data to be returned in:
// the content-type and version attributes of the address-data element
// (RFC 6352 6.2). An empty version means any version is acceptable.
type addrDataSpec struct {
	contentType string
	version     string
}

// errUnsupportedAddressData marks an address-data request for a format the
// server does not support at all; it fails the supported-address-data
// precondition for the whole report (RFC 6352 6.3.2.1).
var errUnsupportedAddressData = errors.New("unsupported address-data format")

func newAddrDataSpec(contentType, version string) (*addrDataSpec, error) {
	if contentType != "" {
		mt, _, err := mime.ParseMediaType(contentType)
		if err != nil || !strings.EqualFold(mt, "text/vcard") {
			return nil, errUnsupportedAddressData
		}
	}
	switch version {
	case "", "2.1", "3.0", "4.0":
	default:
		return nil, errUnsupportedAddressData
	}
	return &addrDataSpec{contentType: contentType, version: version}, nil
}

type multigetReq struct {
	Prop  *propList `xml:"DAV: prop"`
	Hrefs []string  `xml:"DAV: href"`
}

type syncReq struct {
	Token string    `xml:"DAV: sync-token"`
	Level *string   `xml:"DAV: sync-level"`
	Prop  *propList `xml:"DAV: prop"`
}

func (s *Server) report(w http.ResponseWriter, r *http.Request, u store.User, t target) {
	if t.n != 3 && t.n != 4 {
		writeError(w, http.StatusForbidden, "<D:supported-report/>")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	root, err := rootElement(body)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	c, ok := s.lookupCollection(w, r, u, t)
	if !ok {
		return
	}
	isCal := c.Kind == store.KindCalendar
	switch {
	case root == cal("free-busy-query") && isCal && c.Special == "":
		// RFC 4791 7.10: the report targets a collection or a single
		// calendar object resource.
		s.freeBusyQuery(w, r, u, c, t, body)
	case t.n != 3:
		writeError(w, http.StatusForbidden, "<D:supported-report/>")
	case root == cal("calendar-multiget") && isCal, root == card("addressbook-multiget") && !isCal:
		s.multiget(w, r, u, c, body)
	case root == cal("calendar-query") && isCal:
		s.calendarQuery(w, r, u, c, body)
	case root == card("addressbook-query") && !isCal:
		// RFC 6352 8.6: the request MUST include a Depth header of 0 or 1.
		switch strings.ToLower(strings.TrimSpace(r.Header.Get("Depth"))) {
		case "0", "1":
		default:
			http.Error(w, "addressbook-query requires Depth 0 or 1", http.StatusBadRequest)
			return
		}
		s.addressbookQuery(w, r, u, c, body)
	case root == dav("sync-collection"):
		// RFC 6578 3.6: only defined for Depth 0; a missing header defaults to 0.
		if d := strings.ToLower(strings.TrimSpace(r.Header.Get("Depth"))); d != "" && d != "0" {
			http.Error(w, "sync-collection requires Depth 0", http.StatusBadRequest)
			return
		}
		s.syncCollection(w, r, u, c, body)
	default:
		writeError(w, http.StatusForbidden, "<D:supported-report/>")
	}
}

// rootElement returns the root element of body, but only after checking the
// whole body is well-formed XML: a syntactically malformed request must be
// a 400, not fall through to 403 supported-report (RFC 4918 9.1).
func rootElement(body []byte) (xml.Name, error) {
	dec := xml.NewDecoder(bytes.NewReader(body))
	var root xml.Name
	depth := 0
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return xml.Name{}, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if depth == 0 {
				if root.Local != "" {
					return xml.Name{}, errors.New("multiple root elements")
				}
				root = t.Name
			}
			depth++
		case xml.EndElement:
			depth--
		}
	}
	if root.Local == "" {
		return xml.Name{}, errors.New("no root element")
	}
	return root, nil
}

func (s *Server) multiget(w http.ResponseWriter, r *http.Request, u store.User, c store.Collection, body []byte) {
	var req multigetReq
	if err := xml.Unmarshal(body, &req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	// RFC 4791 7.9 / RFC 6352 8.7: the multiget element MUST contain one or
	// more DAV:href elements; an empty list is a bad request.
	if len(req.Hrefs) == 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	pf, err := req.Prop.propfind()
	if err != nil {
		if errors.Is(err, errUnsupportedAddressData) {
			writeError(w, http.StatusForbidden, "<A:supported-address-data/>")
		} else {
			http.Error(w, "invalid calendar-data spec", http.StatusBadRequest)
		}
		return
	}
	pf.fallback = collectionFallback(c)
	base := s.collHref(areaOf(c.Kind), u.Username, c.Slug)
	var out []resource
	for _, h := range req.Hrefs {
		pu, err := url.Parse(strings.TrimSpace(h))
		if err != nil || !strings.HasPrefix(pu.Path, base) || strings.Contains(strings.TrimPrefix(pu.Path, base), "/") {
			out = append(out, resource{href: h, status: http.StatusNotFound})
			continue
		}
		o, err := s.Store.GetObject(c.ID, strings.TrimPrefix(pu.Path, base))
		if errors.Is(err, store.ErrNotFound) {
			out = append(out, resource{href: pu.Path, status: http.StatusNotFound})
			continue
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
		out = append(out, withData(s.objectRes(u, c, o), c, o, pf))
	}
	writeMultistatus(w, pf, out, "")
}

func (s *Server) syncCollection(w http.ResponseWriter, r *http.Request, u store.User, c store.Collection, body []byte) {
	var req syncReq
	if err := xml.Unmarshal(body, &req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	// RFC 6578 6.1/6.3: the request MUST contain one sync-level element
	// whose text is "1" or "infinite"; a missing element or any other
	// text is a bad request. Collections are flat, so both levels
	// report the same member set.
	if req.Level == nil || (*req.Level != "1" && *req.Level != "infinite") {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	seq, err := s.Store.SyncSeq(c.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var since int64
	if tok := strings.TrimSpace(req.Token); tok != "" {
		// RFC 6578 3.4: the token must be one previously returned for
		// this collection; a token from another collection (or a forged
		// one) fails the valid-sync-token precondition.
		rest, ok := strings.CutPrefix(tok, "urn:whitegopher:sync:")
		collStr, numStr, found := strings.Cut(rest, ":")
		collID, errColl := strconv.ParseInt(collStr, 10, 64)
		n, errNum := strconv.ParseInt(numStr, 10, 64)
		if !ok || !found || errColl != nil || errNum != nil || collID != c.ID {
			writeError(w, http.StatusForbidden, "<D:valid-sync-token/>")
			return
		}
		since = n
		if since < 0 || since > seq {
			writeError(w, http.StatusForbidden, "<D:valid-sync-token/>")
			return
		}
	}
	pf, err := req.Prop.propfind()
	if err != nil {
		if errors.Is(err, errUnsupportedAddressData) {
			writeError(w, http.StatusForbidden, "<A:supported-address-data/>")
		} else {
			http.Error(w, "invalid calendar-data spec", http.StatusBadRequest)
		}
		return
	}
	pf.fallback = collectionFallback(c)
	wantData := false
	for _, n := range pf.props {
		wantData = wantData || n == cal("calendar-data") || n == card("address-data")
	}

	var out []resource
	base := s.collHref(areaOf(c.Kind), u.Username, c.Slug)
	emit := func(o store.Object) error {
		if wantData && c.Special != store.SpecialNotification && o.Data == nil {
			full, err := s.Store.GetObject(c.ID, o.URI)
			if err != nil {
				return err
			}
			o = full
		}
		o, err = s.objectForUser(u, c, o)
		if err != nil {
			return err
		}
		res := s.objectRes(u, c, o)
		if wantData {
			res = withData(res, c, o, pf)
		}
		out = append(out, res)
		return nil
	}
	objs, err := s.Store.ListObjects(c.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if since == 0 {
		for _, o := range objs {
			if err := emit(o); err != nil {
				s.fail(w, r, err)
				return
			}
		}
	} else {
		uris, err := s.Store.ChangedURIs(c.ID, since, seq)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		byURI := make(map[string]store.Object, len(objs))
		for _, o := range objs {
			byURI[o.URI] = o
		}
		for _, uri := range uris {
			if o, ok := byURI[uri]; ok {
				if err := emit(o); err != nil {
					s.fail(w, r, err)
					return
				}
			} else {
				out = append(out, resource{href: base + uri, status: http.StatusNotFound})
			}
		}
	}
	writeMultistatus(w, pf, out, "<D:sync-token>"+syncToken(c.ID, seq)+"</D:sync-token>")
}

// respondObjects writes the multistatus for query results.
func (s *Server) respondObjects(w http.ResponseWriter, u store.User, c store.Collection, pf propfind, objs []store.Object) error {
	out := make([]resource, 0, len(objs))
	for _, o := range objs {
		o, err := s.objectForUser(u, c, o)
		if err != nil {
			return err
		}
		out = append(out, withData(s.objectRes(u, c, o), c, o, pf))
	}
	writeMultistatus(w, pf, out, "")
	return nil
}

type timezoneXML struct {
	Text  string `xml:",chardata"`
	Extra []struct {
		XMLName xml.Name
	} `xml:",any"`
}

type calendarQueryReq struct {
	Prop      *propList     `xml:"DAV: prop"`
	Timezones []timezoneXML `xml:"urn:ietf:params:xml:ns:caldav timezone"`
	Filter    struct {
		Comps []compFilter `xml:"urn:ietf:params:xml:ns:caldav comp-filter"`
		// RFC 4791 9.7: the filter element holds exactly one
		// comp-filter and nothing else.
		Extra []struct {
			XMLName xml.Name
		} `xml:",any"`
	} `xml:"urn:ietf:params:xml:ns:caldav filter"`
	fallback *icaltime.Fallback
}

func (r *calendarQueryReq) resolveFallback(c store.Collection) bool {
	r.fallback = nil
	if len(r.Timezones) > 1 {
		return false
	}
	var query *icaltime.Fallback
	if len(r.Timezones) == 1 {
		if len(r.Timezones[0].Extra) > 0 {
			return false
		}
		zone, ok := parseTimezone(r.Timezones[0].Text)
		if !ok {
			return false
		}
		query = &icaltime.Fallback{Zone: zone, Source: icaltime.ZoneSourceQuery}
	}
	var collection *icaltime.Fallback
	if query == nil && c.Timezone != "" {
		zone, ok := parseTimezone(c.Timezone)
		if !ok {
			return false
		}
		collection = &icaltime.Fallback{Zone: zone, Source: icaltime.ZoneSourceCollection}
	}
	r.fallback = icaltime.SelectFallback(query, collection)
	return true
}

func (s *Server) calendarQuery(w http.ResponseWriter, r *http.Request, u store.User, c store.Collection, body []byte) {
	var req calendarQueryReq
	if err := xml.Unmarshal(body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "<C:valid-filter/>")
		return
	}
	if !req.resolveFallback(c) {
		writeError(w, http.StatusForbidden, "<C:valid-calendar-data/>")
		return
	}
	// RFC 4791 7.8 with 1.3: an invalid filter fails the valid-filter
	// precondition, which maps to 403 (or 409) with a DAV:error body.
	invalid := func() {
		writeError(w, http.StatusForbidden, "<C:valid-filter/>")
	}
	if len(req.Filter.Extra) > 0 || len(req.Filter.Comps) != 1 ||
		!strings.EqualFold(req.Filter.Comps[0].Name, ical.CompCalendar) {
		invalid()
		return
	}
	if err := req.Filter.Comps[0].validate(); err != nil {
		// RFC 4791 7.5: an unsupported collation gets the
		// supported-collation precondition instead.
		if errors.Is(err, errUnsupportedCollation) {
			writeError(w, http.StatusForbidden, "<C:supported-collation/>")
		} else {
			invalid()
		}
		return
	}
	pf, err := req.Prop.propfind()
	if err != nil {
		if errors.Is(err, errBadCalDataSpan) {
			// Malformed expand/limit-recurrence-set/limit-freebusy-set
			// attributes (RFC 4791 9.6.5-9.6.7) fail the same
			// valid-filter precondition as a bad filter.
			invalid()
		} else {
			http.Error(w, "invalid calendar-data spec", http.StatusBadRequest)
		}
		return
	}
	pf.fallback = req.fallback
	top := req.Filter.Comps[0]
	// SQL prefilter: valid only for a single, positive, direct child filter.
	var component string
	var from, to *int64
	if len(top.CompFilters) == 1 && top.CompFilters[0].IsNotDefined == nil && len(top.PropFilters) == 0 {
		cf := top.CompFilters[0]
		switch strings.ToUpper(cf.Name) {
		case ical.CompEvent, ical.CompToDo, ical.CompJournal, ical.CompFreeBusy:
			component = strings.ToUpper(cf.Name)
			if cf.TimeRange != nil {
				rs, re, err := cf.TimeRange.bounds()
				if err != nil {
					invalid()
					return
				}
				if !rs.IsZero() {
					v := rs.Unix()
					from = &v
				}
				if !re.IsZero() {
					v := re.Unix()
					to = &v
				}
			}
		}
	}
	cands, err := s.Store.QueryObjects(c.ID, component, from, to)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	filterStarted := time.Now()
	for i, o := range cands {
		o, err = s.objectForUser(u, c, o)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		cands[i] = o
	}
	var hits []store.Object
	var stats filterStats
	for _, o := range cands {
		parsed, err := index.Parse(o.Data)
		if err != nil {
			continue
		}
		evaluator, evalErr := icaltime.NewEvaluator(parsed, req.fallback)
		if evalErr != nil {
			stats.observe(evalErr)
			evaluator = nil
		}
		if matchCompObserved(parsed.Component, top, evaluator, &stats) {
			hits = append(hits, o)
		}
	}
	s.Metrics.ObserveCalendarQuery(obs.CalendarQueryStats{
		Candidates:   len(cands),
		UnknownZones: stats.unknownZones,
		Incomplete:   stats.incomplete,
		Duration:     time.Since(filterStarted),
	})
	if err := s.respondObjects(w, u, c, pf, hits); err != nil {
		s.fail(w, r, err)
	}
}

func (s *Server) addressbookQuery(w http.ResponseWriter, r *http.Request, u store.User, c store.Collection, body []byte) {
	var req struct {
		Prop   *propList      `xml:"DAV: prop"`
		Filter cardFilterSpec `xml:"urn:ietf:params:xml:ns:carddav filter"`
		Limit  *struct {
			// Kept as raw text: RFC 6352 8.6.1 defines nresults as a
			// non-negative integer, and values too large for a machine
			// int are still valid (they simply never truncate).
			NResults []string `xml:"urn:ietf:params:xml:ns:carddav nresults"`
		} `xml:"urn:ietf:params:xml:ns:carddav limit"`
	}
	if err := xml.Unmarshal(body, &req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if err := req.Filter.validate(); err != nil {
		// RFC 6352 8.3: an unsupported collation gets the supported-collation
		// precondition.
		if errors.Is(err, errUnsupportedCollation) {
			writeError(w, http.StatusForbidden, "<A:supported-collation/>")
		} else {
			http.Error(w, "invalid filter", http.StatusBadRequest)
		}
		return
	}
	limitN := 0
	if req.Limit != nil {
		// Exactly one nresults child, in the CardDAV namespace, holding
		// ASCII digits only (RFC 6352 8.6.1 / 10.6 DTD).
		if len(req.Limit.NResults) != 1 || !isASCIIDigits(req.Limit.NResults[0]) {
			http.Error(w, "invalid filter", http.StatusBadRequest)
			return
		}
		if n, err := strconv.ParseUint(req.Limit.NResults[0], 10, 64); err == nil && n < uint64(math.MaxInt) {
			limitN = int(n)
		}
		// An nresults too large for uint64 is valid and simply never
		// truncates; limitN stays 0 (no limit).
	}
	cands, err := s.Store.QueryObjects(c.ID, "", nil, nil)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var hits []store.Object
	for _, o := range cands {
		card, err := index.ParseCard(o.Data)
		if err != nil {
			continue
		}
		if req.Filter.match(card) {
			hits = append(hits, o)
		}
	}
	pf, err := req.Prop.propfind()
	if err != nil {
		if errors.Is(err, errUnsupportedAddressData) {
			writeError(w, http.StatusForbidden, "<A:supported-address-data/>")
		} else {
			http.Error(w, "invalid address-data request", http.StatusBadRequest)
		}
		return
	}
	if limitN > 0 && len(hits) > limitN {
		// RFC 6352 8.6.1: send the first nresults matches and flag the
		// request URI as truncated.
		hits = hits[:limitN]
		out := make([]resource, 0, len(hits)+1)
		for _, o := range hits {
			o, err = s.objectForUser(u, c, o)
			if err != nil {
				s.fail(w, r, err)
				return
			}
			out = append(out, withData(s.objectRes(u, c, o), c, o, pf))
		}
		out = append(out, resource{
			href:     s.collHref(areaOf(c.Kind), u.Username, c.Slug),
			status:   http.StatusInsufficientStorage,
			errorXML: "<D:number-of-matches-within-limits/>",
		})
		writeMultistatus(w, pf, out, "")
		return
	}
	if err := s.respondObjects(w, u, c, pf, hits); err != nil {
		s.fail(w, r, err)
	}
}

// freeBusyQuery answers a free-busy-query REPORT (RFC 4791 7.10) for one
// calendar collection or, when t names an object, a single calendar object
// resource, with a VFREEBUSY.
func (s *Server) freeBusyQuery(w http.ResponseWriter, r *http.Request, u store.User, c store.Collection, t target, body []byte) {
	var req struct {
		TimeRange timeRange `xml:"urn:ietf:params:xml:ns:caldav time-range"`
	}
	if err := xml.Unmarshal(body, &req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	start, end, err := req.TimeRange.bounds()
	if err != nil || start.IsZero() || end.IsZero() || !end.After(start) {
		// A malformed or inverted time-range is a bad request, as in
		// calendar-query (RFC 4791 9.9, 7.10.1).
		writeError(w, http.StatusBadRequest, "<C:valid-filter/>")
		return
	}
	uid := "fb-" + index.ETag([]byte(start.String()+end.String()+c.Slug+t.uri))
	var busy, tent []sched.Period
	if t.n == 4 {
		o, oerr := s.Store.GetObject(c.ID, t.uri)
		if errors.Is(oerr, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		if oerr != nil {
			s.fail(w, r, oerr)
			return
		}
		busy, tent, err = s.sched().FreeBusyObject(u, c, o, start, end)
	} else {
		c.Transparent = false // asked for explicitly
		busy, tent, err = s.sched().FreeBusy(u, []store.Collection{c}, start, end)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.Write(sched.RenderFreeBusy("", uid, "", "", start, end, time.Now(), busy, tent))
}
