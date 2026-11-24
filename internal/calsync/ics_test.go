package calsync

import (
	"errors"
	"strings"
	"testing"
)

// crlf joins lines the way a calendar file really ends them. Every channel's
// exporter uses CRLF, and a reader that only copes with LF fails on all of
// them, so the fixtures below are built this way on purpose.
func crlf(lines ...string) []byte { return []byte(strings.Join(lines, "\r\n") + "\r\n") }

func testSource() FeedSource {
	return FeedSource{File: "booking.ics", Channel: "Booking.com", Room: "Garden Room"}
}

// parse is the happy-path helper: it fails the test if the file could not be
// read at all, because every table below is about what is inside a readable
// file.
func parse(t *testing.T, data []byte) Feed {
	t.Helper()
	feed, err := ParseICS(data, testSource())
	if err != nil {
		t.Fatalf("ParseICS: %v", err)
	}
	return feed
}

func TestParseICSReadsAnOrdinaryFeed(t *testing.T) {
	data := crlf(
		"BEGIN:VCALENDAR",
		"VERSION:2.0",
		"PRODID:-//Booking.com//Calendar//EN",
		"CALSCALE:GREGORIAN",
		"X-WR-CALNAME:Garden Room availability",
		"BEGIN:VEVENT",
		"DTSTAMP:20260301T090000Z",
		"UID:bk-991188@booking.example",
		"DTSTART;VALUE=DATE:20260310",
		"DTEND;VALUE=DATE:20260313",
		"SUMMARY:CLOSED - Not available",
		"END:VEVENT",
		"BEGIN:VEVENT",
		"UID:bk-991189@booking.example",
		"DTSTART;VALUE=DATE:20260401",
		"DTEND;VALUE=DATE:20260402",
		"SUMMARY:CLOSED - Not available",
		"END:VEVENT",
		"END:VCALENDAR",
	)

	feed := parse(t, data)
	if feed.Name != "Garden Room availability" {
		t.Errorf("calendar name = %q", feed.Name)
	}
	if feed.Events != 2 {
		t.Errorf("saw %d events, want 2", feed.Events)
	}
	if len(feed.Stays) != 2 {
		t.Fatalf("read %d stays, want 2: %v", len(feed.Stays), feed.Issues)
	}
	if n := feed.Serious(); n != 0 {
		t.Errorf("an ordinary feed raised %d serious issues: %v", n, feed.Issues)
	}

	first := feed.Stays[0]
	// DTEND is exclusive: 10 to 13 March is the nights of the 10th, 11th and
	// 12th, and the guest is gone before the night of the 13th.
	if first.Arrive.String() != "2026-03-10" || first.Depart.String() != "2026-03-13" {
		t.Errorf("first stay = %s to %s, want 2026-03-10 to 2026-03-13", first.Arrive, first.Depart)
	}
	if first.Nights() != 3 {
		t.Errorf("first stay = %d nights, want 3", first.Nights())
	}
	if first.Channel != "Booking.com" || first.Room != "Garden Room" {
		t.Errorf("the stay did not take its channel and room from the source: %+v", first)
	}
	if first.UID != "bk-991188@booking.example" {
		t.Errorf("UID = %q", first.UID)
	}
	if first.Label != "CLOSED - Not available" {
		t.Errorf("label = %q", first.Label)
	}
	if first.Source.File != "booking.ics" || first.Source.Line != 6 {
		t.Errorf("source = %s, want booking.ics line 6 (the BEGIN:VEVENT)", first.Source.Where())
	}
	if len(first.Notes) != 0 {
		t.Errorf("an ordinary stay carried notes: %v", first.Notes)
	}

	if second := feed.Stays[1]; second.Nights() != 1 {
		t.Errorf("a one-night booking read as %d nights", second.Nights())
	}
}

func TestParseICSLineEndingsAndBOM(t *testing.T) {
	body := []string{
		"BEGIN:VCALENDAR",
		"BEGIN:VEVENT",
		"UID:a",
		"DTSTART;VALUE=DATE:20260310",
		"DTEND;VALUE=DATE:20260312",
		"END:VEVENT",
		"END:VCALENDAR",
	}
	cases := []struct {
		name string
		data []byte
	}{
		{name: "CRLF, as every exporter writes", data: []byte(strings.Join(body, "\r\n"))},
		{name: "bare LF", data: []byte(strings.Join(body, "\n"))},
		{name: "bare CR, as an old exporter writes", data: []byte(strings.Join(body, "\r"))},
		{name: "a byte-order mark from a Windows export", data: append([]byte{0xEF, 0xBB, 0xBF}, []byte(strings.Join(body, "\r\n"))...)},
		{name: "no final line ending", data: []byte(strings.Join(body, "\r\n"))},
		{name: "a trailing blank line", data: []byte(strings.Join(body, "\r\n") + "\r\n\r\n")},
		{name: "blank lines in the middle", data: []byte(strings.Join(body, "\r\n\r\n"))},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			feed := parse(t, c.data)
			if len(feed.Stays) != 1 {
				t.Fatalf("read %d stays, want 1: %v", len(feed.Stays), feed.Issues)
			}
			if feed.Stays[0].Nights() != 2 {
				t.Errorf("read %d nights, want 2", feed.Stays[0].Nights())
			}
		})
	}
}

func TestParseICSUnfoldsLongLines(t *testing.T) {
	// RFC 5545 breaks a long line and begins the continuation with one space
	// or one tab. The line number reported stays the first of the group,
	// because that is the line the owner will find in the file.
	data := crlf(
		"BEGIN:VCALENDAR",
		"BEGIN:VEVENT",
		"UID:bk-7781",
		"SUMMARY:Reserved for A. Nair — arriving on the late bus from Mangalur",
		" u, two adults and one infant, cot requested, paying at the property",
		"\tand asking for a 6am breakfast",
		"DTSTART;VALUE=DATE:20260310",
		"DTEND;VALUE=DATE:20260312",
		"END:VEVENT",
		"END:VCALENDAR",
	)

	feed := parse(t, data)
	if len(feed.Stays) != 1 {
		t.Fatalf("read %d stays: %v", len(feed.Stays), feed.Issues)
	}
	want := "Reserved for A. Nair — arriving on the late bus from Mangaluru, two adults and one infant, cot requested, paying at the property" +
		"and asking for a 6am breakfast"
	if got := feed.Stays[0].Label; got != want {
		t.Errorf("unfolded label:\n got %q\nwant %q", got, want)
	}
	if got := feed.Stays[0].Source.Line; got != 2 {
		t.Errorf("the stay is reported on line %d, want 2", got)
	}
}

func TestParseICSReportsTheLineOfABrokenDate(t *testing.T) {
	// A folded line must not throw the line numbers off, because an Issue the
	// owner cannot find in the file is no use to them.
	data := crlf(
		"BEGIN:VCALENDAR",             // 1
		"X-WR-CALNAME:A room",         // 2
		"BEGIN:VEVENT",                // 3
		"UID:one",                     // 4
		"DESCRIPTION:a long d",        // 5
		" escription folded",          // 6
		"DTSTART;VALUE=DATE:20261345", // 7
		"DTEND;VALUE=DATE:20261350",   // 8
		"END:VEVENT",                  // 9
		"END:VCALENDAR",               // 10
	)

	feed := parse(t, data)
	if len(feed.Stays) != 0 {
		t.Fatalf("a booking with an unreadable arrival date was kept: %+v", feed.Stays)
	}
	if len(feed.Issues) != 1 {
		t.Fatalf("got %d issues, want 1: %v", len(feed.Issues), feed.Issues)
	}
	issue := feed.Issues[0]
	if issue.Line != 7 {
		t.Errorf("the broken DTSTART is reported on line %d, want 7", issue.Line)
	}
	if issue.File != "booking.ics" {
		t.Errorf("issue file = %q", issue.File)
	}
	if issue.Kind != IssueBroken || !issue.Kind.Serious() {
		t.Errorf("a booking that could not be read is kind %q; it has to count as serious", issue.Kind)
	}
	if !strings.Contains(issue.String(), "booking.ics line 7") {
		t.Errorf("the issue does not name the file and line: %s", issue.String())
	}
}

func TestParseICSDateAndDateTimeValues(t *testing.T) {
	cases := []struct {
		name       string
		dtstart    string
		dtend      string
		wantArrive string
		wantDepart string
		wantNote   bool
	}{
		{
			name:    "all-day values, which is what a channel sends",
			dtstart: "DTSTART;VALUE=DATE:20260310", dtend: "DTEND;VALUE=DATE:20260313",
			wantArrive: "2026-03-10", wantDepart: "2026-03-13",
		},
		{
			name:    "a bare eight-digit value with no VALUE parameter",
			dtstart: "DTSTART:20260310", dtend: "DTEND:20260313",
			wantArrive: "2026-03-10", wantDepart: "2026-03-13",
		},
		{
			name:    "UTC clock times: the date is taken as written and never shifted",
			dtstart: "DTSTART:20260310T230000Z", dtend: "DTEND:20260313T050000Z",
			wantArrive: "2026-03-10", wantDepart: "2026-03-13", wantNote: true,
		},
		{
			name:    "a local clock time with a zone named",
			dtstart: "DTSTART;TZID=Asia/Manila:20260310T140000", dtend: "DTEND;TZID=Asia/Manila:20260313T100000",
			wantArrive: "2026-03-10", wantDepart: "2026-03-13", wantNote: true,
		},
		{
			name:    "a floating clock time with no zone at all",
			dtstart: "DTSTART:20260310T140000", dtend: "DTEND:20260313T100000",
			wantArrive: "2026-03-10", wantDepart: "2026-03-13", wantNote: true,
		},
		{
			name:    "a departure at midnight ends the night before",
			dtstart: "DTSTART:20260310T140000Z", dtend: "DTEND:20260313T000000Z",
			wantArrive: "2026-03-10", wantDepart: "2026-03-13", wantNote: true,
		},
		{
			name:    "lower-case date-time separators",
			dtstart: "DTSTART:20260310t140000z", dtend: "DTEND:20260313t100000z",
			wantArrive: "2026-03-10", wantDepart: "2026-03-13", wantNote: true,
		},
		{
			name:    "VALUE=DATE-TIME spelled out",
			dtstart: "DTSTART;VALUE=DATE-TIME:20260310T140000Z", dtend: "DTEND;VALUE=DATE-TIME:20260313T100000Z",
			wantArrive: "2026-03-10", wantDepart: "2026-03-13", wantNote: true,
		},
		{
			name:    "values padded with spaces",
			dtstart: "DTSTART;VALUE=DATE: 20260310 ", dtend: "DTEND;VALUE=DATE: 20260313 ",
			wantArrive: "2026-03-10", wantDepart: "2026-03-13",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			feed := parse(t, crlf(
				"BEGIN:VCALENDAR", "BEGIN:VEVENT", "UID:x", c.dtstart, c.dtend, "END:VEVENT", "END:VCALENDAR",
			))
			if len(feed.Stays) != 1 {
				t.Fatalf("read %d stays: %v", len(feed.Stays), feed.Issues)
			}
			stay := feed.Stays[0]
			if stay.Arrive.String() != c.wantArrive || stay.Depart.String() != c.wantDepart {
				t.Errorf("read %s to %s, want %s to %s", stay.Arrive, stay.Depart, c.wantArrive, c.wantDepart)
			}
			hasClockNote := false
			for _, note := range stay.Notes {
				if strings.Contains(note, "time zone") {
					hasClockNote = true
				}
			}
			if hasClockNote != c.wantNote {
				t.Errorf("clock-time note present = %v, want %v (notes: %v)", hasClockNote, c.wantNote, stay.Notes)
			}
		})
	}
}

// TestParseICSFillsInAMissingEnd covers the fail-safe rule: a stay always
// holds at least one night, because a stay of no nights clashes with nothing
// and blocks nothing, and would vanish out of a report whose whole job is to
// find the clash.
func TestParseICSFillsInAMissingEnd(t *testing.T) {
	cases := []struct {
		name       string
		lines      []string
		wantDepart string
		wantKind   IssueKind
		wantIssue  string
	}{
		{
			name:       "no DTEND and no DURATION: one night, which is what iCalendar says an all-day event lasts",
			lines:      []string{"DTSTART;VALUE=DATE:20260310"},
			wantDepart: "2026-03-11", wantKind: IssueAssumed, wantIssue: "no DTEND and no DURATION",
		},
		{
			name:       "no DTEND on a timed event: one night as well, rather than a stay of no nights",
			lines:      []string{"DTSTART:20260310T140000Z"},
			wantDepart: "2026-03-11", wantKind: IssueAssumed, wantIssue: "no DTEND",
		},
		{
			name:       "a DTEND equal to the DTSTART holds no night as written",
			lines:      []string{"DTSTART;VALUE=DATE:20260310", "DTEND;VALUE=DATE:20260310"},
			wantDepart: "2026-03-11", wantKind: IssueAssumed, wantIssue: "not after the arrival",
		},
		{
			name:       "a DTEND before the DTSTART",
			lines:      []string{"DTSTART;VALUE=DATE:20260310", "DTEND;VALUE=DATE:20260305"},
			wantDepart: "2026-03-11", wantKind: IssueAssumed, wantIssue: "not after the arrival",
		},
		{
			name:       "an unreadable DTEND",
			lines:      []string{"DTSTART;VALUE=DATE:20260310", "DTEND;VALUE=DATE:not-a-date"},
			wantDepart: "2026-03-11", wantKind: IssueBroken, wantIssue: "one night was assumed",
		},
		{
			name:       "a DTEND given as a period, which this tool does not read",
			lines:      []string{"DTSTART;VALUE=DATE:20260310", "DTEND;VALUE=PERIOD:20260310/20260312"},
			wantDepart: "2026-03-11", wantKind: IssueBroken, wantIssue: "does not read",
		},
		{
			name:       "an empty DTEND value",
			lines:      []string{"DTSTART;VALUE=DATE:20260310", "DTEND;VALUE=DATE:"},
			wantDepart: "2026-03-11", wantKind: IssueBroken, wantIssue: "has no value",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			lines := append([]string{"BEGIN:VCALENDAR", "BEGIN:VEVENT", "UID:x"}, c.lines...)
			lines = append(lines, "END:VEVENT", "END:VCALENDAR")
			feed := parse(t, crlf(lines...))

			if len(feed.Stays) != 1 {
				t.Fatalf("read %d stays, want 1 — the night must still be blocked: %v", len(feed.Stays), feed.Issues)
			}
			stay := feed.Stays[0]
			if stay.Depart.String() != c.wantDepart {
				t.Errorf("departure = %s, want %s", stay.Depart, c.wantDepart)
			}
			if stay.Nights() != 1 {
				t.Errorf("nights = %d, want 1", stay.Nights())
			}
			if len(stay.Notes) == 0 {
				t.Error("the stay carries no note saying a night was assumed")
			}
			found := false
			for _, issue := range feed.Issues {
				if issue.Kind == c.wantKind && strings.Contains(issue.Text, c.wantIssue) {
					found = true
				}
			}
			if !found {
				t.Errorf("no %s issue mentioning %q; got %v", c.wantKind, c.wantIssue, feed.Issues)
			}
		})
	}
}

func TestParseICSDuration(t *testing.T) {
	cases := []struct {
		name       string
		duration   string
		wantDepart string
		wantNote   string
	}{
		{name: "three days", duration: "P3D", wantDepart: "2026-03-13"},
		{name: "a fortnight", duration: "P2W", wantDepart: "2026-03-24"},
		{name: "one day", duration: "P1D", wantDepart: "2026-03-11"},
		{name: "a day and a half counts the whole night only", duration: "P1DT12H", wantDepart: "2026-03-11", wantNote: "whole nights"},
		{name: "six hours is shorter than a night", duration: "PT6H", wantDepart: "2026-03-11", wantNote: "under a day"},
		{name: "a signed duration", duration: "+P2D", wantDepart: "2026-03-12"},
		{name: "a week and two days", duration: "P1W2D", wantDepart: "2026-03-19"},
		{name: "a negative duration is refused", duration: "-P2D", wantDepart: "2026-03-11", wantNote: "could not be read"},
		{name: "nonsense", duration: "banana", wantDepart: "2026-03-11", wantNote: "could not be read"},
		{name: "a number with no unit", duration: "P3", wantDepart: "2026-03-11", wantNote: "could not be read"},
		{name: "a unit with no number", duration: "PD", wantDepart: "2026-03-11", wantNote: "could not be read"},
		{name: "an empty duration", duration: "", wantDepart: "2026-03-11", wantNote: "could not be read"},
		{name: "a month, which iCalendar durations do not have", duration: "P1M", wantDepart: "2026-03-11", wantNote: "could not be read"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			feed := parse(t, crlf(
				"BEGIN:VCALENDAR", "BEGIN:VEVENT", "UID:x",
				"DTSTART;VALUE=DATE:20260310", "DURATION:"+c.duration,
				"END:VEVENT", "END:VCALENDAR",
			))
			if len(feed.Stays) != 1 {
				t.Fatalf("read %d stays: %v", len(feed.Stays), feed.Issues)
			}
			if got := feed.Stays[0].Depart.String(); got != c.wantDepart {
				t.Errorf("departure = %s, want %s", got, c.wantDepart)
			}
			if c.wantNote == "" {
				if len(feed.Stays[0].Notes) != 0 {
					t.Errorf("a clean duration left notes: %v", feed.Stays[0].Notes)
				}
				return
			}
			if !strings.Contains(joinLines(feed.Stays[0].Notes), c.wantNote) {
				t.Errorf("notes %v do not mention %q", feed.Stays[0].Notes, c.wantNote)
			}
		})
	}
}

func TestParseICSDurationIsIgnoredWhenDTENDIsThere(t *testing.T) {
	// RFC 5545 forbids both in one event. If a file carries both anyway, the
	// explicit end date is the one the channel's own screen shows.
	feed := parse(t, crlf(
		"BEGIN:VCALENDAR", "BEGIN:VEVENT", "UID:x",
		"DTSTART;VALUE=DATE:20260310", "DTEND;VALUE=DATE:20260315", "DURATION:P1D",
		"END:VEVENT", "END:VCALENDAR",
	))
	if len(feed.Stays) != 1 || feed.Stays[0].Depart.String() != "2026-03-15" {
		t.Fatalf("stays = %+v, want a departure on 2026-03-15", feed.Stays)
	}
}

func TestParseICSSkipsEventsThatDoNotHoldTheRoom(t *testing.T) {
	cases := []struct {
		name  string
		lines []string
		want  string
	}{
		{name: "a cancelled booking", lines: []string{"STATUS:CANCELLED"}, want: "cancelled"},
		{name: "a cancelled booking in lower case", lines: []string{"STATUS:cancelled"}, want: "cancelled"},
		{name: "an event marked as not holding the time", lines: []string{"TRANSP:TRANSPARENT"}, want: "TRANSP:TRANSPARENT"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			lines := append([]string{"BEGIN:VCALENDAR", "BEGIN:VEVENT", "UID:x",
				"DTSTART;VALUE=DATE:20260310", "DTEND;VALUE=DATE:20260313"}, c.lines...)
			lines = append(lines, "END:VEVENT", "END:VCALENDAR")
			feed := parse(t, crlf(lines...))

			if len(feed.Stays) != 0 {
				t.Fatalf("the event still blocks the room: %+v", feed.Stays)
			}
			if feed.Events != 1 {
				t.Errorf("counted %d events, want 1 — it was still an event", feed.Events)
			}
			if len(feed.Issues) != 1 || feed.Issues[0].Kind != IssueIgnored {
				t.Fatalf("issues = %v, want one of kind ignored", feed.Issues)
			}
			if feed.Issues[0].Kind.Serious() {
				t.Error("a deliberately ignored event counts as serious; it should not interrupt the owner")
			}
			if !strings.Contains(feed.Issues[0].Text, c.want) {
				t.Errorf("issue %q does not mention %q", feed.Issues[0].Text, c.want)
			}
		})
	}
}

func TestParseICSKeepsATentativeHold(t *testing.T) {
	// A hold still takes the room off the market, so it must still be read.
	feed := parse(t, crlf(
		"BEGIN:VCALENDAR", "BEGIN:VEVENT", "UID:x", "STATUS:TENTATIVE",
		"DTSTART;VALUE=DATE:20260310", "DTEND;VALUE=DATE:20260313",
		"END:VEVENT", "END:VCALENDAR",
	))
	if len(feed.Stays) != 1 {
		t.Fatalf("a tentative hold was dropped: %v", feed.Issues)
	}
}

func TestParseICSIgnoresUnknownAndNestedProperties(t *testing.T) {
	feed := parse(t, crlf(
		"BEGIN:VCALENDAR",
		"VERSION:2.0",
		"METHOD:PUBLISH",
		"X-WR-TIMEZONE:Asia/Kolkata",
		"X-PUBLISHED-TTL:PT1H",
		"BEGIN:VTIMEZONE",
		"TZID:Asia/Kolkata",
		"BEGIN:STANDARD",
		"DTSTART:19700101T000000",
		"TZOFFSETFROM:+0530",
		"TZOFFSETTO:+0530",
		"END:STANDARD",
		"END:VTIMEZONE",
		"BEGIN:VEVENT",
		"UID:real-one",
		"DTSTART;VALUE=DATE:20260310",
		"DTEND;VALUE=DATE:20260313",
		"SEQUENCE:3",
		"CREATED:20260101T000000Z",
		"LAST-MODIFIED:20260102T000000Z",
		"CLASS:PRIVATE",
		"X-AIRBNB-RESERVATION-CODE:HMABCDEF",
		"ORGANIZER;CN=\"Front desk, reception\":mailto:desk@example.test",
		"ATTENDEE;ROLE=REQ-PARTICIPANT;CN=\"Rao, A: guest\":mailto:a@example.test",
		"BEGIN:VALARM",
		"TRIGGER:-PT1H",
		"ACTION:DISPLAY",
		"DTSTART;VALUE=DATE:19990101",
		"DTEND;VALUE=DATE:19990102",
		"SUMMARY:a reminder, not the booking",
		"END:VALARM",
		"END:VEVENT",
		"END:VCALENDAR",
	))

	if len(feed.Stays) != 1 {
		t.Fatalf("read %d stays, want 1: %v", len(feed.Stays), feed.Issues)
	}
	stay := feed.Stays[0]
	// A VTIMEZONE's own DTSTART is not a booking, and a VALARM's dates and
	// summary belong to the alarm, not to the event around it.
	if stay.Arrive.String() != "2026-03-10" || stay.Depart.String() != "2026-03-13" {
		t.Errorf("the nested block leaked into the booking: %s to %s", stay.Arrive, stay.Depart)
	}
	if stay.Label != "" {
		t.Errorf("the alarm's summary became the booking's label: %q", stay.Label)
	}
	if feed.Events != 1 {
		t.Errorf("counted %d events, want 1", feed.Events)
	}
	if n := feed.Serious(); n != 0 {
		t.Errorf("properties this tool does not use raised %d serious issues: %v", n, feed.Issues)
	}
}

func TestParseICSUnescapesText(t *testing.T) {
	feed := parse(t, crlf(
		"BEGIN:VCALENDAR", "BEGIN:VEVENT", "UID:x",
		`SUMMARY:Nair\, A\; party of 3\nlate arrival \\ cot needed`,
		"DTSTART;VALUE=DATE:20260310", "DTEND;VALUE=DATE:20260311",
		"END:VEVENT", "END:VCALENDAR",
	))
	if len(feed.Stays) != 1 {
		t.Fatalf("read %d stays", len(feed.Stays))
	}
	want := "Nair, A; party of 3\nlate arrival \\ cot needed"
	if got := feed.Stays[0].Label; got != want {
		t.Errorf("label = %q, want %q", got, want)
	}
}

func TestParseICSRepeatingEvent(t *testing.T) {
	feed := parse(t, crlf(
		"BEGIN:VCALENDAR", "BEGIN:VEVENT", "UID:x",
		"DTSTART;VALUE=DATE:20260310", "DTEND;VALUE=DATE:20260312",
		"RRULE:FREQ=WEEKLY;COUNT=8",
		"END:VEVENT", "END:VCALENDAR",
	))
	if len(feed.Stays) != 1 {
		t.Fatalf("read %d stays, want the first instance kept", len(feed.Stays))
	}
	if len(feed.Issues) != 1 || feed.Issues[0].Kind != IssueRepeat {
		t.Fatalf("issues = %v, want one of kind repeat", feed.Issues)
	}
	if !strings.Contains(feed.Issues[0].Text, "only the first stay was read") {
		t.Errorf("the issue does not say the repeats were left out: %q", feed.Issues[0].Text)
	}
}

func TestParseICSFlagsAbsurdlyLongStays(t *testing.T) {
	// DTEND:29260312 for 20260312 is one mistyped digit and would block the
	// room for nine hundred years. The stay is kept exactly as given; only a
	// note is added, because the tool does not know which digit was wrong.
	feed := parse(t, crlf(
		"BEGIN:VCALENDAR", "BEGIN:VEVENT", "UID:x",
		"DTSTART;VALUE=DATE:20260310", "DTEND;VALUE=DATE:29260312",
		"END:VEVENT", "END:VCALENDAR",
	))
	if len(feed.Stays) != 1 {
		t.Fatalf("read %d stays", len(feed.Stays))
	}
	if got := feed.Stays[0].Depart.String(); got != "2926-03-12" {
		t.Errorf("the departure was changed to %s; it should be kept as given", got)
	}
	found := false
	for _, issue := range feed.Issues {
		if issue.Kind == IssueOdd {
			found = true
		}
	}
	if !found {
		t.Errorf("no issue raised for a stay of %d nights: %v", feed.Stays[0].Nights(), feed.Issues)
	}
}

func TestParseICSEventsItCannotRead(t *testing.T) {
	data := crlf(
		"BEGIN:VCALENDAR", // 1
		"BEGIN:VEVENT",    // 2 — no DTSTART at all
		"UID:no-start",
		"SUMMARY:a booking with no arrival date",
		"END:VEVENT",
		"BEGIN:VEVENT", // 6 — a good one, to prove the rest is still read
		"UID:good",
		"DTSTART;VALUE=DATE:20260310",
		"DTEND;VALUE=DATE:20260312",
		"END:VEVENT",
		"this line has no colon", // 11
		"END:VCALENDAR",
	)

	feed := parse(t, data)
	if len(feed.Stays) != 1 || feed.Stays[0].UID != "good" {
		t.Fatalf("the readable booking was lost; stays = %+v", feed.Stays)
	}
	if feed.Events != 2 {
		t.Errorf("counted %d events, want 2", feed.Events)
	}
	if feed.Serious() != 2 {
		t.Fatalf("raised %d serious issues, want 2 (the event with no start, and the line with no colon): %v", feed.Serious(), feed.Issues)
	}

	byLine := map[int]Issue{}
	for _, issue := range feed.Issues {
		byLine[issue.Line] = issue
	}
	if issue, ok := byLine[2]; !ok || !strings.Contains(issue.Text, "no DTSTART") {
		t.Errorf("the event with no start is not reported against line 2: %v", feed.Issues)
	}
	if issue, ok := byLine[11]; !ok || !strings.Contains(issue.Text, "no colon") {
		t.Errorf("the line with no colon is not reported against line 11: %v", feed.Issues)
	}
}

func TestParseICSUnterminatedEvent(t *testing.T) {
	// A download cut short halfway. The booking that was being read is kept,
	// because a half-written event is still a night somebody sold.
	feed := parse(t, crlf(
		"BEGIN:VCALENDAR",
		"BEGIN:VEVENT",
		"UID:cut-short",
		"DTSTART;VALUE=DATE:20260310",
		"DTEND;VALUE=DATE:20260312",
	))
	if len(feed.Stays) != 1 {
		t.Fatalf("the cut-short booking was dropped: %v", feed.Issues)
	}
	if feed.Serious() == 0 {
		t.Error("a file that was cut short raised no serious issue")
	}
	if !strings.Contains(joinIssues(feed.Issues), "never closed") {
		t.Errorf("issues do not say the event was never closed: %v", feed.Issues)
	}
}

func TestParseICSMismatchedEnd(t *testing.T) {
	feed := parse(t, crlf(
		"BEGIN:VCALENDAR",
		"BEGIN:VEVENT",
		"UID:x",
		"DTSTART;VALUE=DATE:20260310",
		"DTEND;VALUE=DATE:20260312",
		"END:VTODO",
		"END:VCALENDAR",
	))
	if len(feed.Stays) != 1 {
		t.Fatalf("read %d stays: %v", len(feed.Stays), feed.Issues)
	}
	if !strings.Contains(joinIssues(feed.Issues), "END:VTODO") {
		t.Errorf("the mismatched END is not reported: %v", feed.Issues)
	}
}

func TestParseICSWholeFileFailures(t *testing.T) {
	cases := []struct {
		name string
		data []byte
		want error
		says string
	}{
		{name: "empty", data: nil, want: ErrEmptyFeed},
		{name: "whitespace only", data: []byte("   \r\n\r\n  "), want: ErrEmptyFeed},
		{
			name: "a sign-in page, which is what an expired export link returns",
			data: []byte("<!DOCTYPE html>\r\n<html><head><title>Sign in</title></head></html>"),
			want: ErrNotCalendar, says: "export link has most likely expired",
		},
		{
			name: "a page with leading whitespace",
			data: []byte("\r\n  <html>Not found</html>"),
			want: ErrNotCalendar, says: "export link",
		},
		{
			name: "a JSON error body",
			data: []byte(`{"error":"forbidden"}`),
			want: ErrNotCalendar, says: "no BEGIN:VCALENDAR",
		},
		{
			name: "a spreadsheet saved with the wrong extension",
			data: []byte("Guest,Arrive,Depart\r\nA. Nair,10/03/2026,13/03/2026\r\n"),
			want: ErrNotCalendar, says: "no BEGIN:VCALENDAR",
		},
		{
			name: "events but no calendar wrapper",
			data: crlf("BEGIN:VEVENT", "UID:x", "DTSTART;VALUE=DATE:20260310", "END:VEVENT"),
			want: ErrNotCalendar,
		},
		{
			name: "a file far too large to be a calendar",
			data: make([]byte, MaxFeedBytes+1),
			want: ErrFeedTooBig,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			feed, err := ParseICS(c.data, testSource())
			if !errors.Is(err, c.want) {
				t.Fatalf("error = %v, want %v", err, c.want)
			}
			if !strings.Contains(err.Error(), "booking.ics") {
				t.Errorf("the error does not name the file: %v", err)
			}
			if c.says != "" && !strings.Contains(err.Error(), c.says) {
				t.Errorf("the error does not say %q: %v", c.says, err)
			}
			// Nothing scraped out of an unusable file may survive, or a caller
			// that forgot to check the error would report a booked room free.
			if len(feed.Stays) != 0 {
				t.Errorf("a file that failed still handed back %d stays", len(feed.Stays))
			}
			// Nor any line-by-line complaints. The one error above says what
			// to do; "line 1 has no colon" about a page of HTML does not.
			if len(feed.Issues) != 0 {
				t.Errorf("a file that failed as a whole also raised %d line issues: %v", len(feed.Issues), feed.Issues)
			}
		})
	}
}

// TestParseICSNeverPanics is the promise the whole tool rests on: a file from
// the internet, however mangled, produces a result or an error and never
// brings the binary down.
func TestParseICSNeverPanics(t *testing.T) {
	nasty := []string{
		"",
		"\x00",
		"BEGIN",
		"BEGIN:",
		":",
		";",
		":::::",
		"BEGIN:VCALENDAR",
		"BEGIN:VCALENDAR\r\nEND:VCALENDAR",
		"BEGIN:VCALENDAR\r\nBEGIN:VEVENT",
		"BEGIN:VCALENDAR\r\nEND:VEVENT\r\nEND:VCALENDAR",
		"BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nEND:VEVENT\r\nEND:VEVENT\r\nEND:VCALENDAR",
		"BEGIN:VCALENDAR\r\n DTSTART:20260310\r\nEND:VCALENDAR",
		"BEGIN:VCALENDAR\r\n\tfolded with nothing to fold onto\r\nEND:VCALENDAR",
		"BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nDTSTART\r\nEND:VEVENT\r\nEND:VCALENDAR",
		"BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nDTSTART;:20260310\r\nEND:VEVENT\r\nEND:VCALENDAR",
		"BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nDTSTART;VALUE=:\r\nEND:VEVENT\r\nEND:VCALENDAR",
		"BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nDTSTART;VALUE=DATE:9\r\nEND:VEVENT\r\nEND:VCALENDAR",
		"BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nDTSTART:T\r\nEND:VEVENT\r\nEND:VCALENDAR",
		"BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nDTSTART:20260310\r\nDURATION:P\r\nEND:VEVENT\r\nEND:VCALENDAR",
		"BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nDTSTART:20260310\r\nDURATION:PT\r\nEND:VEVENT\r\nEND:VCALENDAR",
		"BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nDTSTART:00000000\r\nDTEND:00000000\r\nEND:VEVENT\r\nEND:VCALENDAR",
		"BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nDTSTART:99999999\r\nEND:VEVENT\r\nEND:VCALENDAR",
		"BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nSUMMARY:\\\r\nDTSTART:20260310\r\nEND:VEVENT\r\nEND:VCALENDAR",
		"BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nORGANIZER;CN=\"unclosed quote:mailto:a@b\r\nDTSTART:20260310\r\nEND:VEVENT\r\nEND:VCALENDAR",
		"BEGIN:VCALENDAR\r\nX-WR-CALNAME:\xff\xfe invalid utf-8\r\nEND:VCALENDAR",
		"BEGIN:vcalendar\r\nbegin:vevent\r\ndtstart;value=date:20260310\r\nend:vevent\r\nend:vcalendar",
		strings.Repeat("BEGIN:VEVENT\r\n", 200),
		"BEGIN:VCALENDAR\r\n" + strings.Repeat("BEGIN:VALARM\r\n", 500) + "END:VCALENDAR",
		"BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nDTSTART:20260310\r\n" + strings.Repeat("X-PAD:x\r\n", 1000) + "END:VEVENT\r\nEND:VCALENDAR",
	}

	for _, input := range nasty {
		label := input
		if len(label) > 48 {
			label = label[:48] + "…"
		}
		t.Run(label, func(t *testing.T) {
			feed, err := ParseICS([]byte(input), testSource())
			if err != nil {
				if !strings.Contains(err.Error(), "booking.ics") {
					t.Errorf("the error does not name the file: %v", err)
				}
				if len(feed.Stays) != 0 {
					t.Errorf("a failed parse handed back %d stays", len(feed.Stays))
				}
				return
			}
			// Whatever survives has to be coherent, or the rest of the tool is
			// reasoning about nonsense.
			for _, stay := range feed.Stays {
				if stay.Span().IsEmpty() {
					t.Errorf("a stay of no nights got through: %+v", stay)
				}
				if stay.Room != "Garden Room" || stay.Channel != "Booking.com" {
					t.Errorf("a stay lost its room or channel: %+v", stay)
				}
			}
			for _, issue := range feed.Issues {
				if issue.Text == "" {
					t.Error("an issue with no text")
				}
				if issue.File != "booking.ics" {
					t.Errorf("an issue does not name the file: %+v", issue)
				}
			}
		})
	}
}

func TestParseICSLowerCaseStructure(t *testing.T) {
	// Component names are case-insensitive in iCalendar, and at least one
	// small booking engine writes them in lower case.
	feed := parse(t, crlf(
		"begin:VCALENDAR", "begin:vevent", "uid:x",
		"dtstart;value=date:20260310", "dtend;value=date:20260312",
		"end:vevent", "end:vcalendar",
	))
	if len(feed.Stays) != 1 || feed.Stays[0].Nights() != 2 {
		t.Fatalf("stays = %+v, want one of two nights", feed.Stays)
	}
}

func TestParseICSQuotedParameterWithAColon(t *testing.T) {
	// The value begins at the first colon outside a quoted parameter, so a
	// colon inside one must not cut the line in the wrong place.
	line := contentLine{num: 1, text: `ATTENDEE;ROLE=REQ-PARTICIPANT;CN="Rao, A: guest":mailto:a@example.test`}
	p, err := parseProp(line)
	if err != nil {
		t.Fatalf("parseProp: %v", err)
	}
	if p.name != "ATTENDEE" {
		t.Errorf("name = %q", p.name)
	}
	if p.value != "mailto:a@example.test" {
		t.Errorf("value = %q", p.value)
	}
	if got := p.param("CN"); got != "Rao, A: guest" {
		t.Errorf("CN = %q", got)
	}
	if got := p.param("role"); got != "REQ-PARTICIPANT" {
		t.Errorf("parameter names should not be case-sensitive; ROLE = %q", got)
	}
}

func TestParseICSDeduplicationIsLeftToTheReport(t *testing.T) {
	// One file repeating its own booking is a re-export artefact, not a clash.
	// The reader hands both through; Dedupe is where they are collapsed, so
	// that the same rule also covers one channel registered twice.
	feed := parse(t, crlf(
		"BEGIN:VCALENDAR",
		"BEGIN:VEVENT", "UID:same", "DTSTART;VALUE=DATE:20260310", "DTEND;VALUE=DATE:20260312", "END:VEVENT",
		"BEGIN:VEVENT", "UID:same", "DTSTART;VALUE=DATE:20260310", "DTEND;VALUE=DATE:20260312", "END:VEVENT",
		"END:VCALENDAR",
	))
	if len(feed.Stays) != 2 {
		t.Fatalf("the reader collapsed the repeat itself; stays = %d", len(feed.Stays))
	}

	kept, dropped := Dedupe(feed.Stays)
	if len(kept) != 1 {
		t.Fatalf("Dedupe kept %d, want 1", len(kept))
	}
	if len(dropped) != 1 || dropped[0].Kind != IssueDuplicate {
		t.Fatalf("Dedupe reported %v, want one duplicate issue", dropped)
	}
	if dropped[0].Kind.Serious() {
		t.Error("a repeated booking counts as serious; it is noise, not a missing night")
	}
}

func TestDedupeKeepsSeparateChannelsAndBookingsWithNoUID(t *testing.T) {
	stays := []Stay{
		{Room: "A", Channel: "Booking.com", UID: "shared", Arrive: MustDate("2026-03-10"), Depart: MustDate("2026-03-12")},
		{Room: "A", Channel: "Airbnb", UID: "shared", Arrive: MustDate("2026-03-10"), Depart: MustDate("2026-03-12")},
		{Room: "A", Channel: "Booking.com", UID: "", Arrive: MustDate("2026-04-01"), Depart: MustDate("2026-04-02")},
		{Room: "A", Channel: "Booking.com", UID: "", Arrive: MustDate("2026-04-01"), Depart: MustDate("2026-04-02")},
		{Room: "B", Channel: "Booking.com", UID: "shared", Arrive: MustDate("2026-03-10"), Depart: MustDate("2026-03-12")},
	}
	kept, dropped := Dedupe(stays)
	if len(dropped) != 0 {
		t.Fatalf("Dedupe dropped %v; the same identifier on two channels or two rooms is two bookings, and a booking with no identifier cannot be matched at all", dropped)
	}
	if len(kept) != len(stays) {
		t.Fatalf("kept %d of %d", len(kept), len(stays))
	}
}

func TestUnfoldKeepsTheFirstLineNumber(t *testing.T) {
	lines := unfold(crlf(
		"ONE:a",
		"TWO:b",
		" continued",
		" and again",
		"THREE:c",
	))
	want := []contentLine{
		{num: 1, text: "ONE:a"},
		{num: 2, text: "TWO:bcontinuedand again"},
		{num: 5, text: "THREE:c"},
	}
	if len(lines) != len(want) {
		t.Fatalf("got %d logical lines, want %d: %+v", len(lines), len(want), lines)
	}
	for i := range want {
		if lines[i] != want[i] {
			t.Errorf("line %d = %+v, want %+v", i, lines[i], want[i])
		}
	}
}

func TestParseICSDurationUnit(t *testing.T) {
	cases := []struct {
		in    string
		days  int
		whole bool
		fail  bool
	}{
		{in: "P1D", days: 1, whole: true},
		{in: "P0D", days: 0, whole: true},
		{in: "P14D", days: 14, whole: true},
		{in: "P2W", days: 14, whole: true},
		{in: "P1W1D", days: 8, whole: true},
		{in: "P1DT0H", days: 1, whole: true},
		{in: "P1DT1H", days: 1, whole: false},
		{in: "PT30M", days: 0, whole: false},
		{in: "PT0S", days: 0, whole: true},
		{in: " p3d ", days: 3, whole: true},
		{in: "-P1D", fail: true},
		{in: "P1Y", fail: true},
		{in: "", fail: true},
		{in: "P", fail: true},
		{in: "3D", fail: true},
		{in: "PX", fail: true},
		{in: "P3", fail: true},
	}
	for _, c := range cases {
		t.Run(c.in, func(t *testing.T) {
			days, whole, err := parseICSDuration(c.in)
			if c.fail {
				if err == nil {
					t.Fatalf("parseICSDuration(%q) = %d days, wanted an error", c.in, days)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseICSDuration(%q): %v", c.in, err)
			}
			if days != c.days || whole != c.whole {
				t.Errorf("parseICSDuration(%q) = %d days, whole %v; want %d, %v", c.in, days, whole, c.days, c.whole)
			}
		})
	}
}

func joinIssues(issues []Issue) string {
	parts := make([]string, 0, len(issues))
	for _, issue := range issues {
		parts = append(parts, issue.String())
	}
	return strings.Join(parts, "\n")
}
