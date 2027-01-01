package sched

import (
	"testing"

	"github.com/Top-Ranger/whitegopher/internal/index"
	"github.com/Top-Ranger/whitegopher/internal/store"
	"github.com/Top-Ranger/whitegopher/internal/storetest"
)

func TestSchedulingWritesTimeIndexMetadata(t *testing.T) {
	st := storetest.New(t)
	ownerID, err := st.CreateUser(store.User{Username: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	inbox, err := st.Inbox(ownerID)
	if err != nil {
		t.Fatal(err)
	}
	inbox.Components = "VEVENT"
	svc := &Service{Store: st}
	valid := []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VEVENT\r\nUID:event\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260301T100000Z\r\nDTEND:20260301T110000Z\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
	invalid := []byte("not a calendar")
	if err := svc.putRaw(inbox, "raw-valid.ics", "event", "VEVENT", valid); err != nil {
		t.Fatal(err)
	}
	if err := svc.putRaw(inbox, "raw-invalid.ics", "event", "VEVENT", invalid); err != nil {
		t.Fatal(err)
	}
	if err := svc.putScheduled(inbox, "scheduled-valid.ics", "event", "VEVENT", valid, true); err != nil {
		t.Fatal(err)
	}
	if err := svc.putScheduled(inbox, "scheduled-invalid.ics", "event", "VEVENT", invalid, true); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		uri        string
		wantBounds bool
	}{
		{"raw-valid.ics", true},
		{"raw-invalid.ics", false},
		{"scheduled-valid.ics", true},
		{"scheduled-invalid.ics", false},
	} {
		object, err := st.GetObject(inbox.ID, test.uri)
		if err != nil {
			t.Fatal(err)
		}
		if object.TimeIndexVersion != index.CurrentIndexVersion || object.FirstOcc.Valid != test.wantBounds || object.LastOcc.Valid != test.wantBounds {
			t.Errorf("%s: object = %+v, want bounds %v", test.uri, object, test.wantBounds)
		}
	}
}
