package sharing_test

import (
	"strings"
	"testing"

	"github.com/Top-Ranger/whitegopher/internal/index"
	"github.com/Top-Ranger/whitegopher/internal/sharing"
	"github.com/Top-Ranger/whitegopher/internal/store"
	"github.com/Top-Ranger/whitegopher/internal/storetest"
)

func TestResourceChangeNotifications(t *testing.T) {
	st := storetest.New(t)
	svc := &sharing.Service{Store: st, BasePath: "/dav"}
	alice := store.User{Username: "alice"}
	bob := store.User{Username: "bob"}
	alice.ID, _ = st.CreateUser(alice)
	bob.ID, _ = st.CreateUser(bob)
	c := store.Collection{OwnerID: alice.ID, Kind: store.KindCalendar, Slug: "shared", Components: "VEVENT"}
	c.ID, _ = st.CreateCollection(c)
	if _, err := svc.Share(alice, c, bob, store.AccessReadWrite); err != nil {
		t.Fatal(err)
	}
	if err := svc.NotifyResourceChange(alice, c, "event.ics", "updated"); err != nil {
		t.Fatal(err)
	}
	bobNotes, _ := st.Notifications(bob.ID)
	objects, err := st.ListObjects(bobNotes.ID)
	if err != nil {
		t.Fatal(err)
	}
	var changes []store.Object
	for _, o := range objects {
		if strings.HasPrefix(o.Component, sharing.KindResourceChange+":") {
			full, err := st.GetObject(bobNotes.ID, o.URI)
			if err != nil {
				t.Fatal(err)
			}
			changes = append(changes, full)
		}
	}
	if len(changes) != 1 {
		t.Fatalf("got %d resource changes, want 1", len(changes))
	}
	change := changes[0]
	if change.TimeIndexVersion != index.CurrentIndexVersion || change.FirstOcc.Valid || change.LastOcc.Valid {
		t.Fatalf("notification index metadata = %+v", change)
	}
	if !strings.Contains(string(change.Data), "<CS:updated><D:href>/dav/calendars/alice/shared/event.ics</D:href></CS:updated>") {
		t.Fatalf("unexpected resource-change document:\n%s", change.Data)
	}
	aliceNotes, _ := st.Notifications(alice.ID)
	aliceObjects, _ := st.ListObjects(aliceNotes.ID)
	if len(aliceObjects) != 0 {
		t.Fatalf("actor received self notifications: %+v", aliceObjects)
	}

	enabled := false
	if err := st.SetNotifyChanges(c.ID, bob.ID, &enabled); err != nil {
		t.Fatal(err)
	}
	if err := svc.NotifyResourceChange(alice, c, "event.ics", "deleted"); err != nil {
		t.Fatal(err)
	}
	objects, _ = st.ListObjects(bobNotes.ID)
	count := 0
	for _, o := range objects {
		if strings.HasPrefix(o.Component, sharing.KindResourceChange+":") {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("disabled recipient got %d resource changes, want 1", count)
	}
	if err := svc.NotifyResourceChange(bob, c, "event.ics", "deleted"); err != nil {
		t.Fatal(err)
	}
	aliceObjects, _ = st.ListObjects(aliceNotes.ID)
	if len(aliceObjects) != 1 || !strings.HasPrefix(aliceObjects[0].Component, sharing.KindResourceChange+":") {
		t.Fatalf("owner did not receive sharee change: %+v", aliceObjects)
	}
}
