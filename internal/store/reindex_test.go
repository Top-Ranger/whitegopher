package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

const reindexPureEvent = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VEVENT\r\nUID:reindex\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260301T100000Z\r\nDTEND:20260301T110000Z\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"

func TestTimeIndexReindexMetadata(t *testing.T) {
	unknown := strings.NewReplacer(
		"DTSTART:20260301T100000Z", "DTSTART;TZID=Custom/Unknown:20260301T100000",
		"DTEND:20260301T110000Z", "DTEND;TZID=Custom/Unknown:20260301T110000").Replace(reindexPureEvent)
	floating := strings.NewReplacer(
		"DTSTART:20260301T100000Z", "DTSTART:20260301T100000",
		"DTEND:20260301T110000Z", "DTEND:20260301T110000").Replace(reindexPureEvent)
	start := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC).Unix()
	end := time.Date(2026, 3, 1, 11, 0, 0, 0, time.UTC).Unix()
	for _, test := range []struct {
		name      string
		row       timeIndexReindexRow
		wantOK    bool
		wantFirst int64
		wantLast  int64
	}{
		{name: "valid calendar", row: timeIndexReindexRow{kind: KindCalendar, components: "VEVENT", data: []byte(reindexPureEvent)}, wantOK: true, wantFirst: start, wantLast: end},
		{name: "unknown zone is conservatively current", row: timeIndexReindexRow{kind: KindCalendar, components: "VEVENT", data: []byte(unknown)}, wantOK: true},
		{name: "floating is conservatively current", row: timeIndexReindexRow{kind: KindCalendar, components: "VEVENT", data: []byte(floating)}, wantOK: true},
		{name: "invalid calendar fails", row: timeIndexReindexRow{kind: KindCalendar, components: "VEVENT", data: []byte("not a calendar")}},
		{name: "address book is not occurrence indexed", row: timeIndexReindexRow{kind: KindAddressBook, data: []byte("not a calendar")}, wantOK: true},
		{name: "notification is not occurrence indexed", row: timeIndexReindexRow{kind: KindCalendar, special: SpecialNotification, data: []byte("not a calendar")}, wantOK: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			first, last, ok := timeIndexReindexMetadata(test.row)
			if ok != test.wantOK {
				t.Fatalf("ok = %v, want %v", ok, test.wantOK)
			}
			if test.wantFirst == 0 {
				if first.Valid {
					t.Fatalf("first = %+v, want NULL", first)
				}
			} else if !first.Valid || first.Int64 != test.wantFirst {
				t.Fatalf("first = %+v, want %d", first, test.wantFirst)
			}
			if test.wantLast == 0 {
				if last.Valid {
					t.Fatalf("last = %+v, want NULL", last)
				}
			} else if !last.Valid || last.Int64 != test.wantLast {
				t.Fatalf("last = %+v, want %d", last, test.wantLast)
			}
		})
	}
}

func TestReindexTimeIndexBatchRejectsInvalidLimit(t *testing.T) {
	s := &Store{}
	if _, _, err := s.ReindexTimeIndexBatch(context.Background(), 0, 0); err == nil {
		t.Fatal("zero batch limit accepted")
	}
}

func TestWaitTimeIndexReindexCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := waitTimeIndexReindex(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Fatalf("wait error = %v, want context.Canceled", err)
	}
}
