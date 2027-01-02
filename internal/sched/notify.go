package sched

import (
	"fmt"
	"log/slog"
	"strings"

	"github.com/emersion/go-ical"

	"github.com/Top-Ranger/whitegopher/internal/icaltime"
	"github.com/Top-Ranger/whitegopher/internal/store"
)

// TextMailer sends a plain-text email. *SMTP implements it.
type TextMailer interface {
	SendText(to, subject, text string) error
}

// notifyLocal emails a local user about a new invitation or a cancellation,
// for calendar apps that do not surface the scheduling inbox. had says the
// user already had a copy of the event before the message was applied.
// Updates to events they already know are not mailed.
func (s *Service) notifyLocal(to store.User, fromAddr, method string, itip *ical.Calendar, had bool) {
	if !to.NotifyInvites || to.Email == "" {
		return
	}
	tm, ok := s.Mail.(TextMailer)
	if !ok {
		return
	}
	var verb string
	switch {
	case method == "REQUEST" && !had:
		verb = "Invitation"
	case method == "CANCEL" && had:
		verb = "Cancelled"
	default:
		return
	}
	comps := schedulable(itip)
	if len(comps) == 0 {
		return
	}
	if !s.mailAllowed(fromAddr) {
		slog.Warn("notification mail not sent: sender over the hourly email limit", "from", fromAddr, "to", to.Email)
		return
	}
	evaluator, _ := icaltime.NewEvaluator(itip, nil)
	subject, body := notifyText(verb, comps[0], to.Email, evaluator)
	// Sent in the background: a slow relay must not stall the organizer's request.
	go func() {
		if err := tm.SendText(to.Email, subject, body); err != nil {
			slog.Error("notification mail", "to", to.Email, "err", err)
		}
	}()
}

func notifyText(verb string, c *ical.Component, self string, evaluators ...*icaltime.Evaluator) (subject, body string) {
	title := getValue(c, ical.PropSummary)
	if title == "" {
		title = "(no title)"
	}
	subject = verb + ": " + title
	var b strings.Builder
	if verb == "Cancelled" {
		fmt.Fprintf(&b, "An event was cancelled.\n\n")
	} else {
		fmt.Fprintf(&b, "You have been invited to a new event.\n\n")
	}
	fmt.Fprintf(&b, "Title:     %s\n", title)
	if when := whenText(c, evaluators...); when != "" {
		fmt.Fprintf(&b, "When:      %s\n", when)
	}
	if org := organizerText(c); org != "" {
		fmt.Fprintf(&b, "Organizer: %s\n", org)
	}
	if loc := getValue(c, ical.PropLocation); loc != "" {
		fmt.Fprintf(&b, "Where:     %s\n", loc)
	}
	if verb == "Cancelled" {
		b.WriteString("\nYour calendar has been updated.\n")
	} else {
		b.WriteString("\nThe event is already in your calendar.\n")
	}
	return subject, b.String()
}

func organizerText(c *ical.Component) string {
	p := c.Props.Get(ical.PropOrganizer)
	if p == nil {
		return ""
	}
	addr := strings.TrimPrefix(normAddr(p.Value), "mailto:")
	if cn := p.Params.Get(ical.ParamCommonName); cn != "" {
		if strings.HasPrefix(addr, "/") || strings.HasPrefix(addr, "http") {
			return cn
		}
		return cn + " <" + addr + ">"
	}
	return addr
}

// whenText renders the start (and end) of c, in the zone the event names.
func whenText(c *ical.Component, evaluators ...*icaltime.Evaluator) string {
	sp := c.Props.Get(ical.PropDateTimeStart)
	if sp == nil {
		return ""
	}
	var evaluator *icaltime.Evaluator
	if len(evaluators) != 0 {
		evaluator = evaluators[0]
	}
	if evaluator == nil {
		cal := ical.NewCalendar()
		cal.Children = []*ical.Component{c}
		evaluator, _ = icaltime.NewEvaluator(cal, nil)
	}
	if evaluator == nil {
		return ""
	}
	startWall, err := icaltime.ParseWallTime(sp)
	if err != nil {
		return ""
	}
	instance, err := evaluator.InstanceForStart(c, startWall)
	if err != nil {
		return ""
	}
	start := instance.Start
	end := instance.End
	startNaive := instance.StartWall.Naive()
	endNaive := instance.EndWall.Naive()
	hasEnd := end.After(start) && (startWall.Form == icaltime.FormDate || c.Props.Get(ical.PropDateTimeEnd) != nil || c.Props.Get(ical.PropDue) != nil || c.Props.Get(ical.PropDuration) != nil)
	const dayFmt = "Monday, 2 January 2006"
	if startWall.Form == icaltime.FormDate {
		startDate := startWall.Naive()
		out := startDate.Format(dayFmt) + " (all day)"
		if hasEnd {
			lastDay := instance.EndWall.AddDate(0, 0, -1).Naive()
			if lastDay.After(startDate) {
				out = startDate.Format(dayFmt) + " – " + lastDay.Format(dayFmt) + " (all day)"
			}
		}
		return out
	}
	out := startNaive.Format(dayFmt + ", 15:04")
	if hasEnd {
		if endNaive.Format("2006-01-02") == startNaive.Format("2006-01-02") {
			out += "–" + endNaive.Format("15:04")
		} else {
			out += " – " + endNaive.Format(dayFmt+", 15:04")
		}
	}
	if sp.Params.Get(ical.ParamTimezoneID) != "" || strings.HasSuffix(sp.Value, "Z") {
		if abbr, err := evaluator.ZoneAbbreviation(start, startWall); err == nil && abbr != "" {
			out += " " + abbr
		}
	}
	if c.Props.Get(ical.PropRecurrenceRule) != nil {
		out += " (repeats)"
	}
	return out
}
