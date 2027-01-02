package dav_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func clientTimezoneFixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "client-testing", "fixtures", name))
	if err != nil {
		t.Fatal(err)
	}
	text := strings.NewReplacer(
		"@D1@", "20260325",
		"@D2@", "20260326",
		"@D3@", "20260307",
		"@D4@", "20260328",
		"@D5@", "20260329",
		"@D8@", "20260401",
		"@D15@", "20260408",
	).Replace(string(data))
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return strings.ReplaceAll(text, "\n", "\r\n")
}

func TestClientTimezoneFixtures(t *testing.T) {
	c := &client{t, newServer(t).URL}
	objects := map[string]string{
		"allday.ics":           clientTimezoneFixture(t, "allday.ics"),
		"weekly-berlin.ics":    clientTimezoneFixture(t, "weekly-berlin.ics"),
		"windows-exchange.ics": clientTimezoneFixture(t, "windows-exchange.ics"),
		"newyork.ics":          clientTimezoneFixture(t, "newyork.ics"),
		"floating.ics":         clientTimezoneFixture(t, "floating.ics"),
	}
	path := putTimezoneFilterCollection(t, c, "clienttzfixtures", "", objects)
	queryZone := timezoneFilterZone("Query", "+0200")

	got := queryTimezoneFilterHrefs(t, c, path, "20260328T100000Z", "20260328T110000Z", queryZone)
	requireTimezoneFilterHrefs(t, got, []string{"floating.ics"})
	got = queryTimezoneFilterHrefs(t, c, path, "20260326T000000Z", "20260328T000000Z", "")
	requireTimezoneFilterHrefs(t, got, []string{"allday.ics"})
	got = queryTimezoneFilterHrefs(t, c, path, "20260307T200000Z", "20260307T210000Z", "")
	requireTimezoneFilterHrefs(t, got, []string{"newyork.ics"})
	got = queryTimezoneFilterHrefs(t, c, path, "20260415T070000Z", "20260415T080000Z", "")
	requireTimezoneFilterHrefs(t, got, []string{"weekly-berlin.ics", "windows-exchange.ics"})
	got = queryTimezoneFilterHrefs(t, c, path, "20260401T070000Z", "20260401T080000Z", "")
	requireTimezoneFilterHrefs(t, got, []string{})
	got = queryTimezoneFilterHrefs(t, c, path, "20260401T090000Z", "20260401T100000Z", "")
	requireTimezoneFilterHrefs(t, got, []string{"weekly-berlin.ics", "windows-exchange.ics"})
	got = queryTimezoneFilterHrefs(t, c, path, "20260408T070000Z", "20260408T080000Z", "")
	requireTimezoneFilterHrefs(t, got, []string{})
}
