package dav

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-ical"

	"github.com/Top-Ranger/whitegopher/internal/icaltime"
	"github.com/Top-Ranger/whitegopher/internal/sharing"
	"github.com/Top-Ranger/whitegopher/internal/store"
)

func dav(local string) xml.Name  { return xml.Name{Space: nsDAV, Local: local} }
func cal(local string) xml.Name  { return xml.Name{Space: nsCal, Local: local} }
func card(local string) xml.Name { return xml.Name{Space: nsCard, Local: local} }
func cs(local string) xml.Name   { return xml.Name{Space: nsCS, Local: local} }
func apl(local string) xml.Name  { return xml.Name{Space: nsApl, Local: local} }

func (s *Server) principalHref(user string) string { return s.BasePath + "/principals/" + user + "/" }
func (s *Server) homeHref(area, user string) string {
	return s.BasePath + "/" + area + "/" + user + "/"
}
func (s *Server) collHref(area, user, slug string) string {
	return s.homeHref(area, user) + slug + "/"
}

func areaOf(kind string) string {
	if kind == store.KindCalendar {
		return "calendars"
	}
	return "addressbooks"
}

// syncTokenPrefix is the tag: URI prefix for sync tokens (RFC 4151).
// The authority is msoll.eu, the date is 2027, and "whitegopher:sync"
// namespaces the tokens within the tag space to avoid collisions with
// other tag: URIs minted under the same authority.
const syncTokenPrefix = "tag:msoll.eu,2027:whitegopher:sync:"

// syncToken returns the sync token for a collection at a change sequence.
// The collection id is part of the token so a token issued for one
// collection is never valid for another (RFC 6578 3.4: the token must have
// been returned for the collection targeted by the request).
func syncToken(collectionID, seq int64) string {
	return fmt.Sprintf("%s%d:%d", syncTokenPrefix, collectionID, seq)
}

const (
	privAll = "<D:privilege><D:read/></D:privilege><D:privilege><D:write/></D:privilege>" +
		"<D:privilege><D:read-current-user-privilege-set/></D:privilege>"
)

func (s *Server) rootRes(u store.User) resource {
	return resource{href: s.BasePath + "/", props: map[xml.Name]string{
		dav("resourcetype"):           "<D:collection/>",
		dav("displayname"):            "root",
		dav("current-user-principal"): hrefXML(s.principalHref(u.Username)),
	}}
}

func (s *Server) containerRes(area string) resource {
	return resource{href: s.BasePath + "/" + area + "/", props: map[xml.Name]string{
		dav("resourcetype"): "<D:collection/>",
		dav("displayname"):  esc(area),
	}}
}

func (s *Server) principalRes(u store.User) resource {
	name := u.DisplayName
	if name == "" {
		name = u.Username
	}
	return resource{href: s.principalHref(u.Username), props: map[xml.Name]string{
		dav("resourcetype"):              "<D:collection/><D:principal/>",
		dav("displayname"):               esc(name),
		dav("current-user-principal"):    hrefXML(s.principalHref(u.Username)),
		dav("principal-URL"):             hrefXML(s.principalHref(u.Username)),
		cal("calendar-home-set"):         hrefXML(s.homeHref("calendars", u.Username)),
		cal("schedule-inbox-URL"):        hrefXML(s.collHref("calendars", u.Username, "inbox")),
		cal("schedule-outbox-URL"):       hrefXML(s.collHref("calendars", u.Username, "outbox")),
		cs("notification-URL"):           hrefXML(s.collHref("calendars", u.Username, store.SpecialNotification)),
		cal("calendar-user-type"):        "INDIVIDUAL",
		cal("calendar-user-address-set"): addressSet(s.sched().Addresses(u)),
		card("addressbook-home-set"):     hrefXML(s.homeHref("addressbooks", u.Username)),
	}}
}

func addressSet(addrs []string) string {
	var b strings.Builder
	for _, a := range addrs {
		b.WriteString("<D:href>" + esc(a) + "</D:href>")
	}
	return b.String()
}

// privReadOnly is the privilege set of a collection shared read-only.
const privReadOnly = "<D:privilege><D:read/></D:privilege><D:privilege><D:read-current-user-privilege-set/></D:privilege>"

// privFor returns the current-user privileges on c.
func privFor(c store.Collection) string {
	if c.Access == store.AccessRead {
		return privReadOnly
	}
	return privAll
}

const (
	privInbox  = privAll + "<D:privilege><C:schedule-deliver/></D:privilege><D:privilege><C:schedule-deliver-invite/></D:privilege><D:privilege><C:schedule-deliver-reply/></D:privilege><D:privilege><C:schedule-query-freebusy/></D:privilege>"
	privOutbox = privAll + "<D:privilege><C:schedule-send/></D:privilege><D:privilege><C:schedule-send-invite/></D:privilege><D:privilege><C:schedule-send-reply/></D:privilege><D:privilege><C:schedule-send-freebusy/></D:privilege>"
)

// outboxRes is the virtual scheduling outbox: it holds nothing and only
// accepts POSTs.
func (s *Server) outboxRes(u store.User) resource {
	return resource{href: s.collHref("calendars", u.Username, "outbox"), props: map[xml.Name]string{
		dav("resourcetype"):               "<D:collection/><C:schedule-outbox/>",
		dav("displayname"):                "Outbox",
		dav("owner"):                      hrefXML(s.principalHref(u.Username)),
		dav("current-user-principal"):     hrefXML(s.principalHref(u.Username)),
		dav("current-user-privilege-set"): privOutbox,
	}}
}

func (s *Server) homeRes(area string, u store.User) resource {
	r := s.homeResBase(area, u)
	if limit := s.quotaFor(u); limit > 0 {
		if used, err := s.Store.UsageBytes(u.ID); err == nil {
			r.props[dav("quota-used-bytes")] = strconv.FormatInt(used, 10)
			r.props[dav("quota-available-bytes")] = strconv.FormatInt(max(limit-used, 0), 10)
		}
	}
	return r
}

func (s *Server) homeResBase(area string, u store.User) resource {
	name := "Calendars"
	if area == "addressbooks" {
		name = "Address books"
	}
	return resource{href: s.homeHref(area, u.Username), props: map[xml.Name]string{
		dav("resourcetype"):           "<D:collection/>",
		dav("displayname"):            name,
		dav("current-user-principal"): hrefXML(s.principalHref(u.Username)),
		dav("owner"):                  hrefXML(s.principalHref(u.Username)),
	}}
}

func (s *Server) collectionRes(u store.User, c store.Collection, seq int64) resource {
	name := c.DisplayName
	if name == "" {
		name = c.Slug
	}
	owner := u.Username
	if c.OwnerName != "" {
		owner = c.OwnerName
	}
	p := map[xml.Name]string{
		dav("displayname"):                esc(name),
		dav("owner"):                      hrefXML(s.principalHref(owner)),
		dav("current-user-principal"):     hrefXML(s.principalHref(u.Username)),
		dav("current-user-privilege-set"): privFor(c),
		dav("sync-token"):                 syncToken(c.ID, seq),
		cs("getctag"):                     syncToken(c.ID, seq),
	}
	if c.Special == store.SpecialInbox {
		p[dav("resourcetype")] = "<D:collection/><C:schedule-inbox/>"
		p[dav("current-user-privilege-set")] = privInbox
		p[dav("supported-report-set")] = collectionReportSet("<C:calendar-multiget/>", "<C:calendar-query/>")
		p[cal("supported-collation-set")] = collationsCal
		// RFC 6638 9.2: the property is published only when the user has
		// explicitly chosen a default calendar; the server's internal
		// delivery fallback is not advertised as the property.
		if u.DefaultCalendar != "" {
			if def, err := s.Store.GetCollection(u.ID, store.KindCalendar, u.DefaultCalendar); err == nil && def.Special == "" {
				p[cal("schedule-default-calendar-URL")] = hrefXML(s.collHref("calendars", u.Username, def.Slug))
			}
		}
	} else if c.Special == store.SpecialNotification {
		p[dav("resourcetype")] = "<D:collection/><S:notification/>"
		p[dav("supported-report-set")] = collectionReportSet()
	} else if c.Kind == store.KindCalendar {
		p[dav("resourcetype")] = "<D:collection/><C:calendar/>"
		if c.Transparent {
			p[cal("schedule-calendar-transp")] = "<C:transparent/>"
		} else {
			p[cal("schedule-calendar-transp")] = "<C:opaque/>"
		}
		p[cal("calendar-description")] = esc(c.Description)
		p[apl("calendar-order")] = strconv.Itoa(c.SortOrder)
		if c.Color != "" {
			p[apl("calendar-color")] = esc(c.Color)
		}
		if c.Timezone != "" {
			p[cal("calendar-timezone")] = esc(c.Timezone)
		}
		var comps strings.Builder
		for _, n := range strings.Split(c.Components, ",") {
			comps.WriteString(`<C:comp name="` + esc(n) + `"/>`)
		}
		p[cal("supported-calendar-component-set")] = comps.String()
		p[dav("supported-report-set")] = collectionReportSet("<C:calendar-multiget/>", "<C:calendar-query/>", "<C:free-busy-query/>")
		p[cal("supported-calendar-data")] = `<C:calendar-data content-type="text/calendar" version="2.0"/>`
		p[cal("supported-collation-set")] = collationsCal
	} else {
		p[dav("resourcetype")] = "<D:collection/><A:addressbook/>"
		p[dav("supported-report-set")] = collectionReportSet("<A:addressbook-multiget/>", "<A:addressbook-query/>")
		p[card("addressbook-description")] = esc(c.Description)
		p[card("supported-address-data")] = `<A:address-data-type content-type="text/vcard" version="3.0"/>` +
			`<A:address-data-type content-type="text/vcard" version="4.0"/>`
		p[card("supported-collation-set")] = collationsCard
	}
	if c.Special == "" && c.Kind == store.KindCalendar {
		if present, enabled, err := s.Store.NotifyChanges(c.ID, u.ID); err == nil && present {
			if enabled {
				p[cs("notify-changes")] = "<S:true/>"
			} else {
				p[cs("notify-changes")] = "<S:false/>"
			}
		}
	}
	s.sharingProps(u, c, p)
	return resource{href: s.collHref(areaOf(c.Kind), u.Username, c.Slug), props: p}
}

// sharingProps adds the CalendarServer-style sharing properties: whether the
// collection can be shared, who it is shared with (to its owner), and the
// shared markers in its resourcetype.
func (s *Server) sharingProps(u store.User, c store.Collection, p map[xml.Name]string) {
	if c.Special != "" {
		return
	}
	owner := u
	if c.Access != "" {
		var err error
		owner, err = s.Store.UserByID(c.OwnerID)
		if err != nil {
			return
		}
		ownerHref := s.collHref(areaOf(c.Kind), c.OwnerName, c.OwnerSlug)
		p[dav("resourcetype")] += "<S:shared/>"
		p[dav("owner")] = hrefXML(s.principalHref(owner.Username))
		p[cs("shared-url")] = hrefXML(ownerHref)
	} else {
		p[cs("allowed-sharing-modes")] = "<S:can-be-shared/>"
	}
	sharees, err := s.Store.Sharees(c.ID)
	if err != nil || len(sharees) == 0 {
		return
	}
	if c.Access == "" {
		p[dav("resourcetype")] += "<S:shared-owner/>"
	}
	name := owner.DisplayName
	if name == "" {
		name = owner.Username
	}
	organizer := s.principalHref(owner.Username)
	if addresses := s.sched().Addresses(owner); len(addresses) != 0 {
		organizer = addresses[0]
	}
	var b strings.Builder
	b.WriteString("<S:organizer><D:href>" + esc(organizer) + "</D:href><S:common-name>" + esc(name) + "</S:common-name></S:organizer>")
	for _, sh := range sharees {
		addr := s.principalHref(sh.Username)
		if sh.Email != "" {
			addr = "mailto:" + sh.Email
		}
		cn := sh.UserDisplay
		if cn == "" {
			cn = sh.Username
		}
		access := "<S:read/>"
		if sh.Access == store.AccessReadWrite {
			access = "<S:read-write/>"
		}
		status := "<S:invite-accepted/>"
		switch sh.State {
		case store.SharePending:
			status = "<S:invite-noresponse/>"
		case store.ShareDeclined, store.ShareExpired:
			status = "<S:invite-declined/>"
		}
		b.WriteString("<S:user><D:href>" + esc(addr) + "</D:href><S:common-name>" + esc(cn) + "</S:common-name>" + status + "<S:access>" + access + "</S:access></S:user>")
	}
	p[cs("invite")] = b.String()
}

// cardVersion returns the VERSION value of a stored vCard, defaulting to
// 3.0 when the property is absent (the vCard default).
func cardVersion(data []byte) string {
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" || line[0] == ' ' || line[0] == '\t' {
			continue
		}
		if len(line) > 8 && strings.EqualFold(line[:8], "VERSION:") {
			if v := strings.TrimSpace(line[8:]); v != "" {
				return v
			}
		}
	}
	return "3.0"
}

func contentType(c store.Collection, o store.Object) string {
	if c.Special == store.SpecialNotification {
		return "text/xml; charset=utf-8"
	}
	if c.Kind == store.KindCalendar {
		return "text/calendar; charset=utf-8; component=" + o.Component
	}
	return "text/vcard; charset=utf-8; version=" + cardVersion(o.Data)
}

func (s *Server) objectRes(u store.User, c store.Collection, o store.Object) resource {
	owner := u.Username
	if c.OwnerName != "" {
		owner = c.OwnerName
	}
	r := resource{href: s.collHref(areaOf(c.Kind), u.Username, c.Slug) + o.URI, props: map[xml.Name]string{
		dav("resourcetype"):               "",
		dav("getetag"):                    `"` + o.ETag + `"`,
		dav("getcontenttype"):             esc(contentType(c, o)),
		dav("getcontentlength"):           strconv.FormatInt(o.Size, 10),
		dav("owner"):                      hrefXML(s.principalHref(owner)),
		dav("current-user-privilege-set"): privFor(c),
	}}
	// RFC 4791 2 / RFC 6352 3: the reports supported on calendar and address
	// object resources MUST be advertised in supported-report-set.
	if c.Special != store.SpecialNotification {
		if c.Kind == store.KindCalendar {
			// RFC 4791 7.1: the calendaring reports are advertised on
			// calendar object resources as well as collections.
			r.props[dav("supported-report-set")] = reportSet("<C:calendar-multiget/>", "<C:calendar-query/>", "<C:free-busy-query/>")
		} else {
			r.props[dav("supported-report-set")] = reportSet("<A:addressbook-multiget/>", "<A:addressbook-query/>")
		}
	}
	if o.Modified > 0 {
		r.props[dav("getlastmodified")] = time.Unix(o.Modified, 0).UTC().Format(http.TimeFormat)
	}
	if o.ScheduleTag != "" {
		r.props[cal("schedule-tag")] = `"` + o.ScheduleTag + `"`
	}
	if c.Special == store.SpecialNotification {
		// o.Component is "<kind>:<calendar|addressbook>".
		kind, shared, _ := strings.Cut(o.Component, ":")
		el := "<S:" + kind + "/>"
		if kind == sharing.KindInvite {
			el = `<S:` + kind + ` shared-type="` + esc(shared) + `"/>`
		}
		r.props[cs("notificationtype")] = el
	}
	return r
}

// applyProp sets or removes one live-settable collection property. known
// is false for properties we don't store; ok is false for invalid values.
func applyProp(c *store.Collection, it propItem, remove bool) (known, ok bool) {
	text := strings.TrimSpace(it.Text)
	if remove {
		text = ""
	}
	isCal := c.Kind == store.KindCalendar
	switch it.XMLName {
	case dav("displayname"):
		c.DisplayName = text
	case cal("calendar-description"):
		if !isCal {
			return false, false
		}
		c.Description = text
	case card("addressbook-description"):
		if isCal {
			return false, false
		}
		c.Description = text
	case apl("calendar-color"):
		if !isCal {
			return false, false
		}
		c.Color = text
	case apl("calendar-order"):
		if !isCal {
			return false, false
		}
		n := 0
		if text != "" {
			var err error
			if n, err = strconv.Atoi(text); err != nil {
				return true, false
			}
		}
		c.SortOrder = n
	case cal("calendar-timezone"):
		if !isCal {
			return false, false
		}
		// RFC 4791 5.2.2: the value must be an iCalendar object with a
		// single valid VTIMEZONE (the valid-calendar-data precondition,
		// RFC 4791 5.3.2.1).
		if !remove && !validTimezone(text) {
			return true, false
		}
		c.Timezone = text
		if remove {
			c.Timezone = ""
		}
	case cal("schedule-calendar-transp"):
		if !isCal || c.Special != "" {
			return false, false
		}
		c.Transparent = false
		if !remove && len(it.Children) > 0 {
			switch it.Children[0].XMLName.Local {
			case "transparent":
				c.Transparent = true
			case "opaque":
			default:
				return true, false
			}
		}
	default:
		return false, false
	}
	return true, true
}

func parseTimezone(data string) (*ical.Component, bool) {
	zone, err := icaltime.ParseTimezone([]byte(data))
	return zone, err == nil
}

func collectionFallback(c store.Collection) *icaltime.Fallback {
	if c.Timezone == "" {
		return nil
	}
	zone, ok := parseTimezone(c.Timezone)
	if !ok {
		return nil
	}
	return &icaltime.Fallback{Zone: zone, Source: icaltime.ZoneSourceCollection}
}

// validTimezone reports whether data is a valid CALDAV:calendar-timezone
// value (RFC 4791 5.2.2): an iCalendar object with exactly one VTIMEZONE
// component, which must carry a TZID.
func validTimezone(data string) bool {
	_, ok := parseTimezone(data)
	return ok
}

// The collations the server supports and therefore advertises on collections
// whose reports use text-match (RFC 4791 7.5.1, RFC 6352 8.3.1). CardDAV
// requires i;ascii-casemap and i;unicode-casemap; both are case-insensitive
// here, i;octet is case-sensitive.
const (
	collationsCal  = `<C:supported-collation>i;ascii-casemap</C:supported-collation><C:supported-collation>i;unicode-casemap</C:supported-collation><C:supported-collation>i;octet</C:supported-collation>`
	collationsCard = `<A:supported-collation>i;ascii-casemap</A:supported-collation><A:supported-collation>i;unicode-casemap</A:supported-collation><A:supported-collation>i;octet</A:supported-collation>`
)

func collectionReportSet(reports ...string) string {
	return reportSet(append(reports, "<D:sync-collection/>")...)
}

func reportSet(reports ...string) string {
	var b strings.Builder
	for _, r := range reports {
		b.WriteString("<D:supported-report><D:report>" + r + "</D:report></D:supported-report>")
	}
	return b.String()
}

// withData adds the calendar-data/address-data property to an object resource.
// Notification resources hold CalendarServer XML, not calendar data, so they
// never carry it (their body is served by GET).
func withData(r resource, c store.Collection, o store.Object, pf propfind) resource {
	if c.Special == store.SpecialNotification {
		return r
	}
	if c.Kind == store.KindCalendar {
		r.props[cal("calendar-data")] = esc(string(xmlSafeCalendarData(pf.calData.render(o.Data, pf.fallback))))
	} else {
		// RFC 6352 5.1: when the requested address-data version differs
		// from the stored one the server cannot convert, so the response
		// for this href carries the supported-address-data-conversion
		// precondition and no data.
		if pf.addrData != nil && pf.addrData.version != "" && cardVersion(o.Data) != pf.addrData.version {
			r.status = http.StatusForbidden
			r.errorXML = "<A:supported-address-data-conversion/>"
			return r
		}
		data := o.Data
		if pf.addrSel != nil {
			data = pf.addrSel.render(data)
		}
		r.props[card("address-data")] = esc(string(data))
		r.addrVersion = cardVersion(o.Data)
	}
	return r
}
