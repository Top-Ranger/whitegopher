package index

import "time"

// MaxRecurrenceInstances caps how many recurrence instances one computation
// may generate. A rule like FREQ=SECONDLY over a client-chosen 100-year
// window would otherwise iterate billions of times and stall the request.
const MaxRecurrenceInstances = 10000

// BetweenCapped is rrule's Between with a cap: it pulls at most max values
// from next (which must yield ascending times, as rrule.Set.Iterator does).
// ok is false when the cap was hit, meaning the rule generates more than max
// instances before the window ends or the iterator is exhausted.
func BetweenCapped(next func() (time.Time, bool), after, before time.Time, inc bool, max int) (out []time.Time, ok bool) {
	for i := 0; ; i++ {
		v, more := next()
		if !more {
			return out, true
		}
		if i >= max {
			return out, false
		}
		if inc && v.After(before) || !inc && !v.Before(before) {
			return out, true // past the window; the iterator is monotonic
		}
		if inc && !v.Before(after) || !inc && v.After(after) {
			out = append(out, v)
		}
	}
}

// AfterCapped is rrule's After with a cap on how many values are pulled from
// next. ok is false when the cap was hit before an occurrence at or after dt
// was found.
func AfterCapped(next func() (time.Time, bool), dt time.Time, inc bool, max int) (t time.Time, ok bool) {
	for i := 0; ; i++ {
		v, more := next()
		if !more {
			return time.Time{}, true
		}
		if i >= max {
			return time.Time{}, false
		}
		if inc && !v.Before(dt) || !inc && v.After(dt) {
			return v, true
		}
	}
}
