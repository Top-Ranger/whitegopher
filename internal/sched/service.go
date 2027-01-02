package sched

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-ical"

	"github.com/Top-Ranger/whitegopher/internal/icaltime"
	"github.com/Top-Ranger/whitegopher/internal/index"
	"github.com/Top-Ranger/whitegopher/internal/netx"
	"github.com/Top-Ranger/whitegopher/internal/store"
)

// Service performs scheduling for the DAV server.
type Service struct {
	Store *store.Store
	// BasePath is the DAV URL prefix, e.g. "/dav".
	BasePath string
	// BaseURL is the public origin of the server, e.g.
	// "https://cal.example.com". When set, calendar user addresses returned
	// by Addresses are absolute URIs (RFC 5545 3.3.3); empty means relative
	// paths are returned.
	BaseURL string
	// Mail delivers iMIP messages to addresses without a local account; nil
	// disables email delivery.
	Mail Mailer
	// HideAttendeesDefault and HideAttendeesForce are the server-wide policy for
	// showing invitees only the organizer and themselves (see HidesAttendees).
	HideAttendeesDefault, HideAttendeesForce bool
	// MailLimit caps the emails (iMIP messages and invitation notices) that
	// one sender can cause per window, so an account cannot turn the server
	// into a spam relay. Nil means unlimited.
	MailLimit *netx.Limiter
	// Now is overridable in tests.
	Now func() time.Time
}

// mailAllowed counts one email caused by fromAddr against MailLimit and
// reports whether it may be sent. A local sender is counted per account,
// whichever of their addresses they use.
func (s *Service) mailAllowed(fromAddr string) bool {
	if s.MailLimit == nil {
		return true
	}
	key := "a:" + normAddr(fromAddr)
	if u, ok := s.lookup(fromAddr); ok {
		key = "u:" + strconv.FormatInt(u.ID, 10)
	}
	if !s.MailLimit.Allowed(key) {
		return false
	}
	s.MailLimit.Fail(key)
	return true
}

// HidesAttendees reports whether invitations sent by organizer omit the other
// attendees: forced by the server, else the organizer's choice, else the
// server default.
func HidesAttendees(organizer store.User, def, force bool) bool {
	if force {
		return true
	}
	if organizer.HideAttendees != nil {
		return *organizer.HideAttendees
	}
	return def
}

// forRecipient returns the iTIP message as to may see it. For an organizer
// who hides attendees, REQUEST and CANCEL keep only the organizer's and the
// recipient's own ATTENDEE lines; the organizer's own copy is never touched.
func (s *Service) forRecipient(fromAddr, toAddr, method string, itip *ical.Calendar) *ical.Calendar {
	if method != "REQUEST" && method != "CANCEL" {
		return itip
	}
	org, orgOK := s.lookup(fromAddr)
	hide := orgOK && HidesAttendees(org, s.HideAttendeesDefault, s.HideAttendeesForce)
	rcpt, local := s.lookup(toAddr)
	recipient := normAddr(toAddr)
	included := func(c *ical.Component) bool {
		for _, p := range c.Props.Values(ical.PropAttendee) {
			if normAddr(p.Value) == recipient || local && s.isUser(p.Value, rcpt) {
				return true
			}
		}
		return false
	}
	visible := func(a string) bool {
		a = normAddr(a)
		return a == recipient || a == normAddr(fromAddr) || orgOK && s.isUser(a, org) || local && s.isUser(a, rcpt)
	}
	out := ical.NewCalendar()
	out.Props = itip.Props
	var excluded []ical.Prop
	for _, c := range itip.Children {
		cc := cloneComp(c)
		if c.Name == ical.CompEvent || c.Name == ical.CompToDo {
			if !included(c) {
				if rid := c.Props.Get(ical.PropRecurrenceID); rid != nil {
					ex := *rid
					ex.Name = ical.PropExceptionDates
					ex.Params = cloneParams(rid.Params)
					ex.Params.Del("RANGE")
					excluded = append(excluded, ex)
				}
				continue
			}
			if hide {
				var keep []ical.Prop
				for _, p := range cc.Props[ical.PropAttendee] {
					if visible(p.Value) {
						keep = append(keep, p)
					}
				}
				cc.Props[ical.PropAttendee] = keep
			}
		}
		out.Children = append(out.Children, cc)
	}
	for _, master := range out.Children {
		if master.Name != ical.CompEvent && master.Name != ical.CompToDo || ridKey(master) != "" || !included(master) {
			continue
		}
		seen := map[string]bool{}
		for _, p := range master.Props.Values(ical.PropExceptionDates) {
			seen[p.Value] = true
		}
		for i := range excluded {
			ex := excluded[i]
			if !seen[ex.Value] {
				master.Props.Add(&ex)
				seen[ex.Value] = true
			}
		}
	}
	return out
}

func New(st *store.Store, basePath string, mail Mailer) *Service {
	return &Service{Store: st, BasePath: basePath, Mail: mail}
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// --- addresses --------------------------------------------------------------

func (s *Service) principalPath(username string) string {
	return s.BasePath + "/principals/" + url.PathEscape(username) + "/"
}

// Addresses returns u's calendar user addresses, preferred first.
func (s *Service) Addresses(u store.User) []string {
	var out []string
	if u.Email != "" {
		out = append(out, "mailto:"+u.Email)
	}
	path := s.principalPath(u.Username)
	if s.BaseURL != "" {
		path = strings.TrimRight(s.BaseURL, "/") + path
	}
	return append(out, path)
}

// pathOf extracts the path of an http(s) calendar address, or "".
func pathOf(addr string) string {
	if !strings.HasPrefix(addr, "/") && !strings.HasPrefix(strings.ToLower(addr), "http") {
		return ""
	}
	u, err := url.Parse(addr)
	if err != nil {
		return ""
	}
	return u.Path
}

// isUser reports whether addr is one of u's addresses.
func (s *Service) isUser(addr string, u store.User) bool {
	a := normAddr(addr)
	if strings.HasPrefix(a, "mailto:") {
		return u.Email != "" && a == "mailto:"+u.Email
	}
	return pathOf(a) == s.principalPath(u.Username)
}

// lookup finds the local user an address belongs to.
func (s *Service) lookup(addr string) (store.User, bool) {
	a := normAddr(addr)
	if rest, ok := strings.CutPrefix(a, "mailto:"); ok {
		u, err := s.Store.UserByEmail(rest)
		return u, err == nil
	}
	if p := pathOf(a); strings.HasPrefix(p, s.BasePath+"/principals/") {
		name, _ := url.PathUnescape(strings.Trim(strings.TrimPrefix(p, s.BasePath+"/principals/"), "/"))
		if name != "" && !strings.Contains(name, "/") {
			u, err := s.Store.UserByName(name)
			return u, err == nil
		}
	}
	return store.User{}, false
}

// Lookup finds the local user a calendar address (mailto: or principal URL)
// belongs to.
func (s *Service) Lookup(addr string) (store.User, bool) { return s.lookup(addr) }

// --- scheduling objects -----------------------------------------------------

// schedObject is a calendar object taking part in scheduling.
type schedObject struct {
	cal       *ical.Calendar
	comps     []*ical.Component // VEVENT/VTODO components
	uid       string
	organizer *ical.Prop
	evaluator *icaltime.Evaluator
}

// parseSched returns nil unless data holds a VEVENT/VTODO with an ORGANIZER
// and at least one ATTENDEE.
func parseSched(data []byte) *schedObject {
	cal, err := decode(data)
	if err != nil {
		return nil
	}
	evaluator, _ := icaltime.NewEvaluator(cal, nil)
	o := &schedObject{cal: cal, evaluator: evaluator}
	for _, c := range schedulable(cal) {
		if c.Name != ical.CompEvent && c.Name != ical.CompToDo {
			return nil
		}
		o.comps = append(o.comps, c)
		if o.uid == "" {
			o.uid = getValue(c, ical.PropUID)
		}
		if o.organizer == nil {
			o.organizer = c.Props.Get(ical.PropOrganizer)
		}
	}
	if o.uid == "" || o.organizer == nil || len(o.comps) == 0 {
		return nil
	}
	return o
}

// attendees returns the distinct attendee addresses in first-seen order,
// with the property that names each.
func (o *schedObject) attendees() (addrs []string, props map[string]*ical.Prop) {
	props = map[string]*ical.Prop{}
	for _, c := range o.comps {
		vals := c.Props.Values(ical.PropAttendee)
		for i := range vals {
			a := normAddr(vals[i].Value)
			if _, seen := props[a]; !seen {
				props[a] = &vals[i]
				addrs = append(addrs, a)
			}
		}
	}
	return addrs, props
}

func ridKey(c *ical.Component) string {
	property := c.Props.Get(ical.PropRecurrenceID)
	if property == nil {
		return ""
	}
	wall, err := icaltime.ParseWallTime(property)
	if err != nil {
		return property.Value
	}
	return wall.String()
}

func partstat(c *ical.Component, isMe func(string) bool) (string, bool) {
	for _, a := range c.Props.Values(ical.PropAttendee) {
		if isMe(a.Value) {
			if ps := strings.ToUpper(a.Params.Get(ical.ParamParticipationStatus)); ps != "" {
				return ps, true
			}
			return "NEEDS-ACTION", true
		}
	}
	return "", false
}

// --- implicit scheduling on PUT/DELETE --------------------------------------

// ProcessPut runs implicit scheduling after u stored newData, replacing
// oldData (nil for a new object). It returns replacement data when the
// stored copy must be rewritten (to record SCHEDULE-STATUS), else nil.
// noReply (Schedule-Reply: F) stops an attendee's change from being sent to
// the organizer.
func (s *Service) ProcessPut(u store.User, oldData, newData []byte, noReply bool) []byte {
	nw := parseSched(newData)
	if nw == nil {
		return nil
	}
	var old *schedObject
	if oldData != nil {
		if bytes.Equal(oldData, newData) {
			return nil
		}
		old = parseSched(oldData)
	}
	if s.isUser(nw.organizer.Value, u) {
		return s.organizerPut(u, old, nw)
	}
	if !noReply {
		return s.attendeePut(u, old, nw)
	}
	return nil
}

func (s *Service) organizerPut(u store.User, old, nw *schedObject) []byte {
	orgAddr := normAddr(nw.organizer.Value)
	sendable := func(o *schedObject) (addrs []string, props map[string]*ical.Prop) {
		all, ps := o.attendees()
		for _, a := range all {
			if a == orgAddr || s.isUser(a, u) || !scheduleAgentServer(ps[a]) {
				continue
			}
			addrs = append(addrs, a)
		}
		return addrs, ps
	}
	newAddrs, _ := sendable(nw)
	status := map[string]string{}

	// Attendees who are already invited hear about a change only if it is a
	// significant one (RFC 6638 3.2.8), so a typo fix in the title does not
	// send a new email. Local attendees are always updated: that is silent
	// for them and keeps their copy current. New attendees are always invited.
	significant := old == nil || significantChange(old, nw)
	var oldAddrs []string
	if old != nil {
		oldAddrs, _ = sendable(old)
	}
	invited := map[string]bool{}
	for _, a := range oldAddrs {
		invited[a] = true
	}
	// SCHEDULE-FORCE-SEND on an ATTENDEE property (RFC 6638 7.2): REQUEST
	// forces a new invitation even when the change is not significant; any
	// other value is ignored and reported back with status 2.3.
	force := map[string]string{}
	for _, c := range nw.comps {
		for i := range c.Props[ical.PropAttendee] {
			p := &c.Props[ical.PropAttendee][i]
			if v := strings.ToUpper(p.Params.Get("SCHEDULE-FORCE-SEND")); v != "" {
				force[normAddr(p.Value)] = v
			}
		}
	}
	var notify []string
	for _, a := range newAddrs {
		if _, local := s.lookup(a); force[a] == "REQUEST" || significant || !invited[a] || local {
			notify = append(notify, a)
		}
	}

	if len(notify) > 0 {
		req := newCalendar("REQUEST")
		for _, c := range nw.cal.Children {
			cc := cloneComp(c)
			for i := range cc.Props[ical.PropAttendee] {
				cc.Props[ical.PropAttendee][i].Params.Del("SCHEDULE-STATUS")
			}
			req.Children = append(req.Children, cc)
		}
		for _, a := range notify {
			status[a] = s.deliver(orgAddr, a, "REQUEST", req)
		}
	}
	for a, v := range force {
		if v != "REQUEST" {
			// An unrecognized force-send value is ignored but reported.
			status[a] = StatusIgnoredParam
		}
	}
	if old != nil {
		keep := map[string]bool{}
		for _, a := range newAddrs {
			keep[a] = true
		}
		var removed []string
		for _, a := range oldAddrs {
			if !keep[a] {
				removed = append(removed, a)
			}
		}
		if len(removed) > 0 {
			cancel := s.cancelCalendar(old, false)
			for _, a := range removed {
				s.deliver(orgAddr, a, "CANCEL", cancel)
			}
		}
	}

	changed := false
	for _, c := range nw.comps {
		for i := range c.Props[ical.PropAttendee] {
			p := &c.Props[ical.PropAttendee][i]
			if st, ok := status[normAddr(p.Value)]; ok && p.Params.Get("SCHEDULE-STATUS") != st {
				p.Params.Set("SCHEDULE-STATUS", st)
				changed = true
			}
			// RFC 6638 7.2: the server removes SCHEDULE-FORCE-SEND from the
			// stored resource once it has acted on it.
			if p.Params.Get("SCHEDULE-FORCE-SEND") != "" {
				p.Params.Del("SCHEDULE-FORCE-SEND")
				changed = true
			}
		}
	}
	if !changed {
		return nil
	}
	return encode(nw.cal)
}

// cancelCalendar builds a METHOD:CANCEL message for o.
func (s *Service) cancelCalendar(o *schedObject, whole bool) *ical.Calendar {
	cancel := newCalendar("CANCEL")
	for _, c := range o.cal.Children {
		cc := cloneComp(c)
		if cc.Name != ical.CompTimezone {
			if whole {
				setProp(cc, newProp(ical.PropStatus, "CANCELLED"))
			} else {
				cc.Props.Del(ical.PropStatus)
			}
			setProp(cc, newProp(ical.PropSequence, strconv.Itoa(sequenceOf(cc)+1)))
			setProp(cc, newProp(ical.PropDateTimeStamp, utc(s.now())))
		}
		cancel.Children = append(cancel.Children, cc)
	}
	return cancel
}

// declineInstance builds the component a REPLY uses to decline the
// recurrence instance identified by wall: RFC 6638 3.2.2.1 has the server report
// an Attendee's added EXDATE to the Organizer as a declined instance.
func declineInstance(c *ical.Component, wall icaltime.WallTime, evaluator *icaltime.Evaluator) *ical.Component {
	if evaluator == nil {
		return nil
	}
	o := cloneComp(c)
	for _, name := range []string{ical.PropRecurrenceRule, ical.PropRecurrenceDates, "EXRULE", ical.PropExceptionDates,
		ical.PropRecurrenceID, ical.PropDateTimeStart, ical.PropDateTimeEnd, ical.PropDue} {
		o.Props.Del(name)
	}
	setProp(o, *icaltime.FormatWallProperty(ical.PropRecurrenceID, wall))
	if c.Props.Get(ical.PropDateTimeStart) == nil {
		due := c.Props.Get(ical.PropDue)
		if due == nil {
			return nil
		}
		dueWall, err := icaltime.ParseWallTime(due)
		if err != nil || dueWall.Form != wall.Form || dueWall.TZID != wall.TZID {
			return nil
		}
		if _, err := evaluator.ResolveWallTime(wall); err != nil {
			return nil
		}
		setProp(o, *icaltime.FormatWallProperty(ical.PropDue, wall))
		return o
	}
	instance, err := evaluator.InstanceForStart(c, wall)
	if err != nil {
		return nil
	}
	setProp(o, *icaltime.FormatWallProperty(ical.PropDateTimeStart, instance.StartWall))
	if c.Props.Get(ical.PropDateTimeEnd) == nil && c.Props.Get(ical.PropDue) == nil && c.Props.Get(ical.PropDuration) == nil {
		return o
	}
	if c.Props.Get(ical.PropDuration) != nil {
		return o
	}
	name := ical.PropDateTimeEnd
	if c.Props.Get(ical.PropDue) != nil {
		name = ical.PropDue
	}
	setProp(o, *icaltime.FormatWallProperty(name, instance.EndWall))
	return o
}

// attendeePut processes an Attendee's direct edit of their copy and returns
// replacement data when the stored copy must be rewritten (to strip a
// consumed SCHEDULE-FORCE-SEND or record its status), else nil.
func (s *Service) attendeePut(u store.User, old, nw *schedObject) []byte {
	isMe := func(a string) bool { return s.isUser(a, u) }
	if !scheduleAgentServer(nw.organizer) {
		return nil
	}
	// SCHEDULE-FORCE-SEND on the ORGANIZER property (RFC 6638 7.2): REPLY
	// forces a reply even when no answer changed; any other value is
	// ignored and reported back with status 2.3.
	force := strings.ToUpper(nw.organizer.Params.Get("SCHEDULE-FORCE-SEND"))
	oldState := map[string]string{}
	if old != nil {
		for _, c := range old.comps {
			if ps, ok := partstat(c, isMe); ok {
				oldState[ridKey(c)] = ps
			}
		}
	}
	var changed []*ical.Component
	for _, c := range nw.comps {
		ps, ok := partstat(c, isMe)
		if !ok || ps == "NEEDS-ACTION" {
			continue
		}
		if prev, had := oldState[ridKey(c)]; !had || prev != ps {
			changed = append(changed, c)
		}
	}
	// An Attendee adding an EXDATE declines that recurrence instance
	// (RFC 6638 3.2.2.1), which the server reports with a REPLY.
	var declined []*ical.Component
	if old != nil {
		byRid := map[string]*ical.Component{}
		for _, c := range old.comps {
			byRid[ridKey(c)] = c
		}
		for _, c := range nw.comps {
			oc := byRid[ridKey(c)]
			if oc == nil {
				continue
			}
			oldExceptions, err := icaltime.ParseExceptionDates(oc.Props.Values(ical.PropExceptionDates))
			if err != nil {
				continue
			}
			seen := map[string]bool{}
			for _, wall := range oldExceptions {
				seen[wall.String()] = true
			}
			newExceptions, err := icaltime.ParseExceptionDates(c.Props.Values(ical.PropExceptionDates))
			if err != nil {
				continue
			}
			for _, wall := range newExceptions {
				if seen[wall.String()] {
					continue
				}
				if component := declineInstance(c, wall, nw.evaluator); component != nil {
					declined = append(declined, component)
				}
			}
		}
	}
	status := ""
	if len(changed) > 0 {
		status = s.sendReply(u, nw, changed, "")
	}
	if len(declined) > 0 {
		st := s.sendReply(u, nw, declined, "DECLINED")
		if status == "" {
			status = st
		}
	}
	if force == "REPLY" && status == "" {
		var all []*ical.Component
		for _, c := range nw.comps {
			if _, ok := partstat(c, isMe); ok {
				all = append(all, c)
			}
		}
		if len(all) > 0 {
			status = s.sendReply(u, nw, all, "")
		}
	}
	// Rewrite the stored copy: the force-send parameter is consumed, and an
	// unrecognized value is reported with status 2.3 (RFC 6638 7.2/7.3).
	if force != "" && force != "REPLY" {
		status = StatusIgnoredParam
	}
	changed2 := false
	for _, c := range nw.comps {
		for i := range c.Props[ical.PropOrganizer] {
			p := &c.Props[ical.PropOrganizer][i]
			if p.Params.Get("SCHEDULE-FORCE-SEND") != "" {
				p.Params.Del("SCHEDULE-FORCE-SEND")
				changed2 = true
			}
			if status != "" && p.Params.Get("SCHEDULE-STATUS") != status {
				p.Params.Set("SCHEDULE-STATUS", status)
				changed2 = true
			}
		}
	}
	if !changed2 {
		return nil
	}
	return encode(nw.cal)
}

// sendReply sends a METHOD:REPLY for comps to the organizer. A non-empty
// forced overrides the PARTSTAT. It returns the delivery status code, or ""
// when no reply could be addressed.
func (s *Service) sendReply(u store.User, o *schedObject, comps []*ical.Component, forced string) string {
	reply := newCalendar("REPLY")
	var from string
	for _, c := range comps {
		rc := ical.NewComponent(c.Name)
		for _, name := range []string{
			ical.PropUID, ical.PropSequence, ical.PropRecurrenceID, ical.PropOrganizer,
			ical.PropSummary, ical.PropDateTimeStart, ical.PropDateTimeEnd, ical.PropDuration, ical.PropDue,
			ical.PropClass, ical.PropDescription, ical.PropGeo, ical.PropLocation, ical.PropPriority,
			ical.PropRecurrenceRule, ical.PropStatus, ical.PropURL,
		} {
			for _, p := range c.Props.Values(name) {
				cp := p
				cp.Params = ical.Params{}
				for k, v := range p.Params {
					cp.Params[k] = append([]string(nil), v...)
				}
				rc.Props.Add(&cp)
			}
		}
		setProp(rc, newProp(ical.PropDateTimeStamp, utc(s.now())))
		for _, a := range c.Props.Values(ical.PropAttendee) {
			if !s.isUser(a.Value, u) {
				continue
			}
			ap := a
			ap.Params = ical.Params{}
			for k, v := range a.Params {
				ap.Params[k] = append([]string(nil), v...)
			}
			ap.Params.Del(ical.ParamRSVP)
			ap.Params.Del("SCHEDULE-STATUS")
			if forced != "" {
				ap.Params.Set(ical.ParamParticipationStatus, forced)
			}
			rc.Props.Set(&ap)
			from = normAddr(a.Value)
			break
		}
		reply.Children = append(reply.Children, rc)
	}
	if from == "" {
		return ""
	}
	return s.deliver(from, normAddr(o.organizer.Value), "REPLY", reply)
}

// ProcessDelete runs implicit scheduling after u deleted a calendar object.
func (s *Service) ProcessDelete(u store.User, oldData []byte, noReply bool) {
	old := parseSched(oldData)
	if old == nil {
		return
	}
	if s.isUser(old.organizer.Value, u) {
		orgAddr := normAddr(old.organizer.Value)
		addrs, props := old.attendees()
		cancel := s.cancelCalendar(old, true)
		for _, a := range addrs {
			if a == orgAddr || s.isUser(a, u) || !scheduleAgentServer(props[a]) {
				continue
			}
			s.deliver(orgAddr, a, "CANCEL", cancel)
		}
		return
	}
	if noReply || !scheduleAgentServer(old.organizer) {
		return
	}
	isMe := func(a string) bool { return s.isUser(a, u) }
	var comps []*ical.Component
	for _, c := range old.comps {
		if ps, ok := partstat(c, isMe); ok && ps != "DECLINED" {
			comps = append(comps, c)
		}
	}
	if len(comps) > 0 {
		s.sendReply(u, old, comps, "DECLINED")
	}
}

// --- delivery ---------------------------------------------------------------

// Request-status codes (RFC 5546 3.6 / RFC 6638 3.2.9).
const (
	StatusSent         = "1.1"
	StatusDelivered    = "1.2"
	StatusSuccess      = "2.0"
	StatusIgnoredParam = "2.3" // success, invalid property parameter ignored
	StatusInvalidUser  = "3.7"
	StatusNoAuthority  = "3.8"
	StatusUnavailable  = "5.1"
	StatusNoScheduler  = "5.3"
)

// StatusText gives the description that accompanies a status code in
// schedule-response elements.
var StatusText = map[string]string{
	StatusSent: "Sent", StatusDelivered: "Delivered", StatusSuccess: "Success",
	StatusInvalidUser: "Calendar user address not recognized", StatusNoAuthority: "No authority", StatusUnavailable: "Service unavailable",
	StatusNoScheduler: "Scheduling with this recipient is not allowed",
}

// Deliver sends an iTIP message and returns the request-status code.
func (s *Service) Deliver(fromAddr, toAddr, method string, itip *ical.Calendar) string {
	return s.deliver(normAddr(fromAddr), normAddr(toAddr), method, itip)
}

// errNotOrganizer refuses an iTIP message for an event that belongs to
// another organizer.
var errNotOrganizer = errors.New("sched: sender is not the organizer of the recipient's copy")

// stripSchedulingParams returns a copy of itip without the scheduling
// parameters that RFC 6638 keeps out of delivered messages: SCHEDULE-AGENT
// must never appear in a scheduling message (7.1), and SCHEDULE-STATUS /
// SCHEDULE-FORCE-SEND are local to the stored resource (7.2/7.3).
func stripSchedulingParams(itip *ical.Calendar) *ical.Calendar {
	out := &ical.Calendar{Component: cloneComp(itip.Component)}
	var strip func(c *ical.Component)
	strip = func(c *ical.Component) {
		for name, props := range c.Props {
			for i := range props {
				props[i].Params.Del("SCHEDULE-AGENT")
				props[i].Params.Del("SCHEDULE-STATUS")
				props[i].Params.Del("SCHEDULE-FORCE-SEND")
			}
			c.Props[name] = props
		}
		for _, ch := range c.Children {
			strip(ch)
		}
	}
	strip(out.Component)
	return out
}

func stampMessage(itip *ical.Calendar, now time.Time) *ical.Calendar {
	out := &ical.Calendar{Component: cloneComp(itip.Component)}
	for _, c := range schedulable(out) {
		setProp(c, newProp(ical.PropDateTimeStamp, utc(now)))
	}
	return out
}

func (s *Service) deliver(fromAddr, toAddr, method string, itip *ical.Calendar) string {
	itip = s.forRecipient(fromAddr, toAddr, method, stripSchedulingParams(itip))
	if to, ok := s.lookup(toAddr); ok {
		if err := s.deliverLocal(to, fromAddr, method, itip); errors.Is(err, errNotOrganizer) {
			slog.Warn("scheduling message refused: sender is not the organizer", "from", fromAddr, "to", toAddr, "method", method)
			return StatusNoAuthority
		} else if err != nil {
			slog.Error("scheduling delivery", "to", toAddr, "method", method, "err", err)
			return StatusUnavailable
		}
		return StatusDelivered
	}
	if strings.HasPrefix(toAddr, "mailto:") {
		if s.Mail == nil {
			// RFC 6638 3.2.9: 3.7 is "the server did not recognize the
			// calendar user address as a valid calendar user"; 5.3 is
			// reserved for policy rejections ("scheduling with that
			// recipient is not allowed").
			return StatusInvalidUser
		}
		if !s.mailAllowed(fromAddr) {
			slog.Warn("iMIP delivery refused: sender over the hourly email limit", "from", fromAddr, "to", toAddr)
			return StatusUnavailable
		}
		itip = stampMessage(itip, s.now())
		if err := s.Mail.Send(Message{To: strings.TrimPrefix(toAddr, "mailto:"), From: strings.TrimPrefix(fromAddr, "mailto:"),
			Method: method, ICS: encode(itip), Summary: summaryOf(itip)}); err != nil {
			slog.Error("iMIP delivery", "to", toAddr, "err", err)
			return StatusUnavailable
		}
		return StatusSent
	}
	return StatusInvalidUser
}

func decodeTextValue(value string) string {
	var out strings.Builder
	escaped := false
	for _, r := range value {
		if escaped {
			if r == 'n' || r == 'N' {
				out.WriteByte('\n')
			} else {
				out.WriteRune(r)
			}
			escaped = false
			continue
		}
		if r == '\\' {
			escaped = true
			continue
		}
		out.WriteRune(r)
	}
	if escaped {
		out.WriteByte('\\')
	}
	return out.String()
}

func summaryOf(cal *ical.Calendar) string {
	for _, c := range schedulable(cal) {
		if v := getValue(c, ical.PropSummary); v != "" {
			return decodeTextValue(v)
		}
	}
	return ""
}

func (s *Service) deliverLocal(to store.User, fromAddr, method string, itip *ical.Calendar) error {
	comps := schedulable(itip)
	if len(comps) == 0 {
		return errors.New("empty iTIP message")
	}
	uid := getValue(comps[0], ical.PropUID)
	// A REQUEST or CANCEL may only touch a copy that came from the same
	// organizer: otherwise anyone who knows a UID could rewrite or cancel
	// another user's event, including one that user organizes.
	if (method == "REQUEST" || method == "ADD" || method == "CANCEL") && !s.mayUpdateFrom(to, uid, fromAddr) {
		return errNotOrganizer
	}
	_, existing, ferr := s.Store.FindByUID(to.ID, uid)
	if ferr != nil && !errors.Is(ferr, store.ErrNotFound) {
		return ferr
	}
	if ferr == nil {
		if err := validateRevisionUpdate(existing.Data, itip); err != nil {
			return err
		}
	}
	if (method == "REQUEST" || method == "ADD" || method == "CANCEL") && errors.Is(ferr, store.ErrNotFound) {
		if _, err := s.Store.DefaultCalendar(to, comps[0].Name); err != nil {
			return err
		}
	}
	inbox, err := s.Store.Inbox(to.ID)
	if err != nil {
		return err
	}
	// Every delivery is stored as a new inbox message: earlier messages are
	// the record of what was sent and must not be overwritten.
	tag, err := NewScheduleTag()
	if err != nil {
		return err
	}
	sum := sha1.Sum([]byte(uid + "|" + fromAddr))
	data := encode(stampMessage(itip, s.now()))
	if err := s.putRaw(inbox, "itip-"+hex.EncodeToString(sum[:10])+"-"+tag+".ics", uid, comps[0].Name, data); err != nil {
		return err
	}
	had := ferr == nil
	switch method {
	case "REQUEST":
		err = s.applyRequest(to, itip)
	case "ADD":
		err = s.applyAdd(to, itip)
	case "CANCEL":
		err = s.applyCancel(to, itip)
	case "REPLY":
		return s.applyReply(to, itip)
	}
	if err == nil {
		s.notifyLocal(to, fromAddr, method, itip, had)
	}
	return err
}

// putRaw stores data without validation, indexing it when it parses.
func (s *Service) putRaw(c store.Collection, uri, uid, component string, data []byte) error {
	o := store.Object{CollectionID: c.ID, URI: uri, UID: uid, ETag: index.ETag(data), Data: data, Component: component, TimeIndexVersion: index.CurrentIndexVersion}
	if p, bad := index.Calendar(data, strings.Split(c.Components, ",")); bad == "" {
		o.FirstOcc, o.LastOcc = p.First, p.Last
		o.TimeIndexVersion = p.TimeIndexVersion
	}
	_, err := s.Store.PutObject(o, store.PutCond{AllowDupUID: true})
	return err
}

// putScheduled stores a scheduling object changed by the server.
func (s *Service) putScheduled(c store.Collection, uri, uid, component string, data []byte, keepTag bool) error {
	o := store.Object{CollectionID: c.ID, URI: uri, UID: uid, ETag: index.ETag(data), Data: data, Component: component, TimeIndexVersion: index.CurrentIndexVersion}
	if !keepTag {
		tag, err := NewScheduleTag()
		if err != nil {
			return err
		}
		o.ScheduleTag = tag
	}
	if p, bad := index.Calendar(data, strings.Split(c.Components, ",")); bad == "" {
		o.FirstOcc, o.LastOcc = p.First, p.Last
		o.TimeIndexVersion = p.TimeIndexVersion
	}
	_, err := s.Store.PutObject(o, store.PutCond{AllowDupUID: true, KeepScheduleTag: keepTag})
	return err
}

var plainUID = regexp.MustCompile(`^[A-Za-z0-9._@-]{1,100}$`)

func uidURI(uid string) string {
	if plainUID.MatchString(uid) {
		return uid + ".ics"
	}
	sum := sha1.Sum([]byte(uid))
	return "itip-" + hex.EncodeToString(sum[:10]) + ".ics"
}
