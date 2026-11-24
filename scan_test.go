package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/ota-calendar-sync-guard/internal/calsync"
)

// calendar is a small .ics with CRLF endings, as every channel writes them.
func calendar(events ...string) string {
	lines := append([]string{"BEGIN:VCALENDAR", "VERSION:2.0"}, events...)
	lines = append(lines, "END:VCALENDAR")
	return strings.Join(lines, "\r\n") + "\r\n"
}

func vevent(uid, arrive, depart string) string {
	return strings.Join([]string{
		"BEGIN:VEVENT",
		"UID:" + uid,
		"DTSTART;VALUE=DATE:" + strings.ReplaceAll(arrive, "-", ""),
		"DTEND;VALUE=DATE:" + strings.ReplaceAll(depart, "-", ""),
		"SUMMARY:CLOSED - Not available",
		"END:VEVENT",
	}, "\r\n")
}

// write puts a calendar file in the test's own directory and gives back its
// path. age is how many days old the file should look.
func write(t *testing.T, name, body string, age int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("writing %s: %v", name, err)
	}
	if age > 0 {
		when := time.Now().AddDate(0, 0, -age)
		if err := os.Chtimes(path, when, when); err != nil {
			t.Fatalf("ageing %s: %v", name, err)
		}
	}
	return path
}

func bookWith(t *testing.T, feeds ...calsync.FeedRef) *calsync.Book {
	t.Helper()
	book := calsync.NewBook()
	for _, feed := range feeds {
		if err := book.UpsertRoom(calsync.Room{Name: feed.Room}); err != nil {
			t.Fatalf("UpsertRoom: %v", err)
		}
		if err := book.UpsertChannel(calsync.Channel{Name: feed.Channel}); err != nil {
			t.Fatalf("UpsertChannel: %v", err)
		}
		if _, err := book.UpsertFeed(feed); err != nil {
			t.Fatalf("UpsertFeed: %v", err)
		}
	}
	return book
}

func TestScanFindsTheClashAcrossTwoFiles(t *testing.T) {
	booking := write(t, "booking.ics", calendar(vevent("bk-1", "2026-03-07", "2026-03-11")), 0)
	airbnb := write(t, "airbnb.ics", calendar(vevent("ab-1", "2026-03-10", "2026-03-13")), 0)

	book := bookWith(t,
		calsync.FeedRef{Channel: "Booking.com", Room: "Garden Room", Path: booking},
		calsync.FeedRef{Channel: "Airbnb", Room: "Garden Room", Path: airbnb},
	)

	report := Scan(book, calsync.MustDate("2026-03-01"), nil)

	if report.Totals.DoubleBookedNights != 1 {
		t.Fatalf("double-booked nights = %d, want 1: %s", report.Totals.DoubleBookedNights, report.Verdict)
	}
	if report.Totals.FeedsRead != 2 || report.Totals.FeedsFailed != 0 {
		t.Errorf("feed totals = %+v", report.Totals)
	}
	if len(report.Conflicts) != 1 {
		t.Fatalf("conflicts = %d", len(report.Conflicts))
	}
	clash := report.Conflicts[0]
	if clash.Nights.From.String() != "2026-03-10" || clash.Nights.To.String() != "2026-03-11" {
		t.Errorf("the clash is %s to %s, want the night of the 10th", clash.Nights.From, clash.Nights.To)
	}
	// Each side has to be traceable back to a real file on disk.
	for _, side := range []calsync.Stay{clash.A, clash.B} {
		if _, err := os.Stat(side.Source.File); err != nil {
			t.Errorf("a clash points at %q, which cannot be opened: %v", side.Source.File, err)
		}
	}
}

func TestScanTheSameDayTurnaroundIsNotAClash(t *testing.T) {
	out := write(t, "booking.ics", calendar(vevent("bk-1", "2026-03-07", "2026-03-10")), 0)
	in := write(t, "airbnb.ics", calendar(vevent("ab-1", "2026-03-10", "2026-03-13")), 0)

	book := bookWith(t,
		calsync.FeedRef{Channel: "Booking.com", Room: "Garden Room", Path: out},
		calsync.FeedRef{Channel: "Airbnb", Room: "Garden Room", Path: in},
	)
	report := Scan(book, calsync.MustDate("2026-03-01"), nil)

	if report.Totals.Conflicts != 0 {
		t.Fatalf("a same-day handover was called a clash: %v", report.Conflicts)
	}
	if report.Totals.Turnarounds != 1 {
		t.Fatalf("handovers = %d, want 1", report.Totals.Turnarounds)
	}
}

func TestScanFileProblems(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good.ics")
	if err := os.WriteFile(good, []byte(calendar(vevent("a", "2026-03-10", "2026-03-13"))), 0o600); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(dir, "empty.ics")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	notCalendar := filepath.Join(dir, "signin.ics")
	if err := os.WriteFile(notCalendar, []byte("<!DOCTYPE html><html>Sign in</html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(dir, "afolder")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		path string
		says string
	}{
		{name: "a path that is not there", path: filepath.Join(dir, "missing.ics"), says: "there is no file at"},
		{name: "an empty file", path: empty, says: "is empty"},
		{name: "a sign-in page", path: notCalendar, says: "export link"},
		{name: "a folder", path: folder, says: "is a folder"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			book := bookWith(t,
				calsync.FeedRef{Channel: "Airbnb", Room: "Garden Room", Path: good},
				calsync.FeedRef{Channel: "Booking.com", Room: "Garden Room", Path: c.path},
			)
			report := Scan(book, calsync.MustDate("2026-03-01"), nil)

			if report.Totals.FeedsFailed != 1 {
				t.Fatalf("failed feeds = %d, want 1", report.Totals.FeedsFailed)
			}
			if report.Totals.FeedsRead != 1 {
				t.Errorf("the good file was not read: %+v", report.Totals)
			}
			if report.Totals.Serious == 0 {
				t.Error("a file that could not be read raised no serious issue")
			}
			// The verdict must never read as an all-clear while a channel is
			// missing from the check.
			if strings.Contains(report.Verdict, "Every registered calendar was read") {
				t.Errorf("verdict claims a clean check: %q", report.Verdict)
			}

			var failed *calsync.FeedStatus
			for i := range report.Feeds {
				if report.Feeds[i].Channel == "Booking.com" {
					failed = &report.Feeds[i]
				}
			}
			if failed == nil {
				t.Fatal("the failed file is missing from the list")
			}
			if !strings.Contains(failed.Error, c.says) {
				t.Errorf("the message is %q, want it to mention %q", failed.Error, c.says)
			}
		})
	}
}

func TestScanReportsFileAge(t *testing.T) {
	fresh := write(t, "fresh.ics", calendar(vevent("a", "2026-03-10", "2026-03-13")), 0)
	old := write(t, "old.ics", calendar(vevent("b", "2026-04-10", "2026-04-13")), 9)

	book := bookWith(t,
		calsync.FeedRef{Channel: "Airbnb", Room: "Garden Room", Path: fresh},
		calsync.FeedRef{Channel: "Agoda", Room: "Garden Room", Path: old},
	)
	report := Scan(book, calsync.Today(), nil)

	if report.Totals.StaleFeeds != 1 {
		t.Fatalf("stale feeds = %d, want 1 with the default of %d days", report.Totals.StaleFeeds, calsync.DefaultStaleDays)
	}
	for _, feed := range report.Feeds {
		if !feed.Dated {
			t.Errorf("%s has no age", feed.Path)
		}
		if feed.Channel == "Agoda" {
			if feed.AgeDays < 8 || feed.AgeDays > 10 {
				t.Errorf("the nine-day-old file reads as %d days", feed.AgeDays)
			}
			if !feed.Stale {
				t.Error("the nine-day-old file is not marked out of date")
			}
		}
		if feed.Channel == "Airbnb" && feed.Stale {
			t.Error("a file saved today is marked out of date")
		}
	}
	if !strings.Contains(report.Verdict, "older than the age you set") {
		t.Errorf("verdict = %q", report.Verdict)
	}
}

func TestScanPastedCalendars(t *testing.T) {
	registered := write(t, "booking.ics", calendar(vevent("bk-1", "2026-03-07", "2026-03-11")), 0)
	book := bookWith(t, calsync.FeedRef{Channel: "Booking.com", Room: "Garden Room", Path: registered})
	if err := book.UpsertChannel(calsync.Channel{Name: "Airbnb"}); err != nil {
		t.Fatal(err)
	}

	report := Scan(book, calsync.MustDate("2026-03-01"), []Pasted{{
		Channel: "airbnb", // the stored spelling should win
		Room:    "garden room",
		Name:    "attachment.ics",
		Text:    calendar(vevent("ab-1", "2026-03-10", "2026-03-13")),
	}})

	if report.Totals.DoubleBookedNights != 1 {
		t.Fatalf("a pasted calendar did not take part in the check: %+v", report.Totals)
	}
	if report.Totals.CrossConflicts != 1 {
		t.Errorf("the clash was not counted as crossing channels: %+v", report.Totals)
	}
	if len(report.Conflicts) != 1 {
		t.Fatalf("conflicts = %d", len(report.Conflicts))
	}
	channels := []string{report.Conflicts[0].A.Channel, report.Conflicts[0].B.Channel}
	if channels[0] != "Booking.com" && channels[1] != "Booking.com" {
		t.Errorf("channels = %v", channels)
	}
	for _, name := range channels {
		if name == "airbnb" {
			t.Error("the pasted channel kept its own spelling instead of the one already set up")
		}
	}

	// The pasted file shows up as its own row, named so it cannot be mistaken
	// for a registered one.
	found := false
	for _, feed := range report.Feeds {
		if feed.Path == "attachment.ics" {
			found = true
			if feed.Note == "" {
				t.Error("the pasted row does not say it was not saved")
			}
		}
	}
	if !found {
		t.Error("the pasted calendar is not in the file list")
	}
	// Nothing about it was kept.
	if len(book.Feeds) != 1 {
		t.Errorf("the book now holds %d feeds; a pasted calendar must not be saved", len(book.Feeds))
	}
}

func TestScanPastedWithoutARoom(t *testing.T) {
	report := Scan(calsync.NewBook(), calsync.MustDate("2026-03-01"), []Pasted{{
		Channel: "Airbnb",
		Text:    calendar(vevent("a", "2026-03-10", "2026-03-13")),
	}})
	if report.Totals.FeedsFailed != 1 {
		t.Fatalf("a pasted calendar with no room was accepted: %+v", report.Totals)
	}
	if !strings.Contains(report.Feeds[0].Error, "which room") {
		t.Errorf("the message is %q", report.Feeds[0].Error)
	}
}

func TestScanPastedThatIsNotACalendar(t *testing.T) {
	book := calsync.NewBook()
	if err := book.UpsertRoom(calsync.Room{Name: "Garden Room"}); err != nil {
		t.Fatal(err)
	}
	report := Scan(book, calsync.MustDate("2026-03-01"), []Pasted{{
		Room: "Garden Room",
		Text: "I pasted the wrong thing",
	}})
	if report.Totals.FeedsFailed != 1 {
		t.Fatalf("totals = %+v", report.Totals)
	}
	if !strings.Contains(report.Feeds[0].Error, "not a calendar") {
		t.Errorf("the message is %q", report.Feeds[0].Error)
	}
	if report.Feeds[0].Channel != "Pasted" {
		t.Errorf("a pasted calendar with no channel reads as %q", report.Feeds[0].Channel)
	}
}

func TestScanWithNothingRegistered(t *testing.T) {
	report := Scan(calsync.NewBook(), calsync.MustDate("2026-03-01"), nil)
	if report.Totals.Feeds != 0 {
		t.Errorf("feeds = %d", report.Totals.Feeds)
	}
	if !strings.Contains(report.Verdict, "No calendar files are registered") {
		t.Errorf("verdict = %q", report.Verdict)
	}
}

func TestScanDefaultsToToday(t *testing.T) {
	report := Scan(calsync.NewBook(), calsync.Date{}, nil)
	if !report.AsOf.Equal(calsync.Today()) {
		t.Errorf("asOf = %s, want today", report.AsOf)
	}
}

func TestExpandPath(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory on this machine")
	}
	cases := []struct {
		in   string
		want string
	}{
		{in: "~/Downloads/a.ics", want: filepath.Join(home, "Downloads", "a.ics")},
		{in: "  ~/a.ics  ", want: filepath.Join(home, "a.ics")},
		{in: "~", want: home},
		{in: "/absolute/a.ics", want: "/absolute/a.ics"},
		{in: "relative/a.ics", want: "relative/a.ics"},
		// Only a leading ~ followed by a separator is a home directory. A
		// folder actually named "~something" is left alone.
		{in: "~tilde/a.ics", want: "~tilde/a.ics"},
		{in: "", want: ""},
	}
	for _, c := range cases {
		t.Run(c.in, func(t *testing.T) {
			if got := expandPath(c.in); got != c.want {
				t.Errorf("expandPath(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

func TestScanExpandsATildePath(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory on this machine")
	}
	// A path under the home directory, registered with a ~ as an owner would
	// type it into the form, where no shell has expanded it.
	file, err := os.CreateTemp(home, ".ota-calendar-sync-guard-test-*.ics")
	if err != nil {
		t.Skipf("cannot write to the home directory: %v", err)
	}
	defer os.Remove(file.Name())
	if _, err := file.WriteString(calendar(vevent("a", "2026-03-10", "2026-03-13"))); err != nil {
		t.Fatal(err)
	}
	file.Close()

	book := bookWith(t, calsync.FeedRef{
		Channel: "Airbnb", Room: "Garden Room",
		Path: "~/" + filepath.Base(file.Name()),
	})
	report := Scan(book, calsync.MustDate("2026-03-01"), nil)
	if report.Totals.FeedsRead != 1 {
		t.Fatalf("a ~ path was not expanded: %s", report.Feeds[0].Error)
	}
	if report.Totals.Stays != 1 {
		t.Errorf("stays = %d", report.Totals.Stays)
	}
}
