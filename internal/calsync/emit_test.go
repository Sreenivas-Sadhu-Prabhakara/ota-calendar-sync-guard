package calsync

import (
	"strings"
	"testing"
	"time"
)

var fixedStamp = time.Date(2026, time.March, 1, 9, 30, 0, 0, time.UTC)

func emit(t *testing.T, cal Calendar) string {
	t.Helper()
	var out strings.Builder
	if err := EmitICS(&out, cal, fixedStamp); err != nil {
		t.Fatalf("EmitICS: %v", err)
	}
	return out.String()
}

func TestEmitICSShape(t *testing.T) {
	text := emit(t, Calendar{
		Name: "Garden Room — blocked dates",
		Room: "Garden Room",
		Blocks: []Block{
			{Span: span("2026-03-10", "2026-03-13"), Channels: []string{"Airbnb"}},
			{Span: span("2026-04-01", "2026-04-02"), Channels: []string{"Agoda", "Booking.com"}},
		},
	})

	for _, want := range []string{
		"BEGIN:VCALENDAR\r\n",
		"VERSION:2.0\r\n",
		"PRODID:" + ProdID + "\r\n",
		"CALSCALE:GREGORIAN\r\n",
		"METHOD:PUBLISH\r\n",
		"DTSTAMP:20260301T093000Z\r\n",
		"DTSTART;VALUE=DATE:20260310\r\n",
		"DTEND;VALUE=DATE:20260313\r\n",
		"DTSTART;VALUE=DATE:20260401\r\n",
		"DTEND;VALUE=DATE:20260402\r\n",
		"SUMMARY:" + BlockSummary + "\r\n",
		"TRANSP:OPAQUE\r\n",
		"STATUS:CONFIRMED\r\n",
		"END:VCALENDAR\r\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the calendar does not contain %q", strings.TrimSuffix(want, "\r\n"))
		}
	}

	if n := strings.Count(text, "BEGIN:VEVENT\r\n"); n != 2 {
		t.Errorf("wrote %d events, want 2", n)
	}
	if !strings.HasSuffix(text, "END:VCALENDAR\r\n") {
		t.Error("the calendar does not end with END:VCALENDAR and a line ending")
	}

	// Every line must end CRLF, which is what RFC 5545 requires and what the
	// stricter channel importers insist on.
	for _, line := range strings.Split(strings.TrimSuffix(text, "\r\n"), "\r\n") {
		if strings.ContainsAny(line, "\r\n") {
			t.Errorf("a bare newline survived inside %q", line)
		}
	}

	// A calendar handed to one channel must not tell it what its competitors
	// have sold, so no channel name and no guest name is written into it.
	for _, leak := range []string{"Airbnb", "Agoda", "Booking.com"} {
		if strings.Contains(text, leak) {
			t.Errorf("the calendar names %q; a feed given to one channel must not carry another's bookings", leak)
		}
	}
}

func TestEmitICSSkipsEmptyBlocksAndStaysDeterministic(t *testing.T) {
	cal := Calendar{
		Room: "Garden Room",
		Blocks: []Block{
			{Span: span("2026-03-10", "2026-03-10")}, // no nights
			{Span: span("2026-03-20", "2026-03-15")}, // backwards
			{Span: span("2026-04-01", "2026-04-03")},
		},
	}
	text := emit(t, cal)
	if n := strings.Count(text, "BEGIN:VEVENT"); n != 1 {
		t.Fatalf("wrote %d events, want only the one real block", n)
	}
	if strings.Contains(text, "20260310") {
		t.Error("a block of no nights was written out; it would be an invalid event and would block nothing")
	}

	// The same state must give the same bytes, so a channel re-importing an
	// unchanged calendar sees the file it already has.
	if again := emit(t, cal); again != text {
		t.Error("two runs over the same blocks produced different bytes")
	}
}

func TestEmitICSNoNameNoCalName(t *testing.T) {
	text := emit(t, Calendar{Room: "A", Blocks: []Block{{Span: span("2026-03-10", "2026-03-11")}}})
	if strings.Contains(text, "X-WR-CALNAME") {
		t.Error("an unnamed calendar still wrote an empty X-WR-CALNAME")
	}
	text = emit(t, Calendar{Room: "A", Name: "   ", Blocks: []Block{{Span: span("2026-03-10", "2026-03-11")}}})
	if strings.Contains(text, "X-WR-CALNAME") {
		t.Error("a calendar named with spaces wrote an X-WR-CALNAME")
	}
}

func TestEmitICSEmptyCalendarIsStillValid(t *testing.T) {
	// A room with nothing booked still needs a calendar: importing it is how
	// a channel is told that previously blocked dates are free again.
	text := emit(t, Calendar{Room: "Garden Room", Name: "Garden Room"})
	if !strings.HasPrefix(text, "BEGIN:VCALENDAR\r\n") || !strings.HasSuffix(text, "END:VCALENDAR\r\n") {
		t.Fatalf("an empty calendar is malformed:\n%s", text)
	}
	if strings.Contains(text, "BEGIN:VEVENT") {
		t.Error("an empty calendar wrote an event")
	}

	feed, err := ParseICS([]byte(text), testSource())
	if err != nil {
		t.Fatalf("our own empty calendar does not parse: %v", err)
	}
	if len(feed.Stays) != 0 {
		t.Errorf("an empty calendar read back as %d stays", len(feed.Stays))
	}
}

func TestBlockUIDIsStableAndRoomSpecific(t *testing.T) {
	first := BlockUID("Garden Room", span("2026-03-10", "2026-03-13"))
	if first != BlockUID("Garden Room", span("2026-03-10", "2026-03-13")) {
		t.Error("the same room and dates gave two different identifiers")
	}
	if first != "garden-room-20260310-20260313@"+UIDSuffix {
		t.Errorf("identifier = %q", first)
	}
	if first == BlockUID("Hill Cottage", span("2026-03-10", "2026-03-13")) {
		t.Error("two rooms share one identifier, so importing both would lose one")
	}
	if first == BlockUID("Garden Room", span("2026-03-10", "2026-03-14")) {
		t.Error("two different date ranges share one identifier")
	}

	cases := []struct{ room, want string }{
		{room: "Garden Room", want: "garden-room"},
		{room: "  Room  2  ", want: "room-2"},
		{room: "Cottage #1 (sea view)", want: "cottage-1-sea-view"},
		{room: "कमरा", want: ""},
		{room: "", want: ""},
	}
	for _, c := range cases {
		t.Run(c.room, func(t *testing.T) {
			uid := BlockUID(c.room, span("2026-03-10", "2026-03-11"))
			want := c.want + "-20260310-20260311@" + UIDSuffix
			if c.want == "" {
				want = "-20260310-20260311@" + UIDSuffix
			}
			if uid != want {
				t.Errorf("BlockUID(%q) = %q, want %q", c.room, uid, want)
			}
		})
	}
}

func TestFileName(t *testing.T) {
	cases := []struct {
		room, forChannel, want string
	}{
		{room: "Garden Room", forChannel: "", want: "blocked-garden-room.ics"},
		{room: "Garden Room", forChannel: "Booking.com", want: "blocked-garden-room-for-booking-com.ics"},
		{room: "Garden Room", forChannel: "  ", want: "blocked-garden-room.ics"},
		{room: "कमरा", forChannel: "", want: "blocked-room.ics"},
		{room: "", forChannel: "Agoda", want: "blocked-room-for-agoda.ics"},
	}
	for _, c := range cases {
		t.Run(c.want, func(t *testing.T) {
			if got := FileName(c.room, c.forChannel); got != c.want {
				t.Errorf("FileName(%q, %q) = %q, want %q", c.room, c.forChannel, got, c.want)
			}
		})
	}
}

func TestFoldAt75Octets(t *testing.T) {
	cases := []struct {
		name string
		in   string
	}{
		{name: "short", in: "SUMMARY:short"},
		{name: "exactly 75 octets", in: "X:" + strings.Repeat("a", 73)},
		{name: "76 octets", in: "X:" + strings.Repeat("a", 74)},
		{name: "very long", in: "DESCRIPTION:" + strings.Repeat("abcdefghij", 40)},
		{name: "multi-byte runes", in: "SUMMARY:" + strings.Repeat("कमरा ", 40)},
		{name: "a mix of widths", in: "SUMMARY:" + strings.Repeat("a—ब", 40)},
		{name: "empty value", in: "X:"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var out strings.Builder
			fold(&out, c.in)
			text := out.String()

			if !strings.HasSuffix(text, "\r\n") {
				t.Fatalf("the folded line does not end CRLF: %q", text)
			}
			for i, line := range strings.Split(strings.TrimSuffix(text, "\r\n"), "\r\n") {
				if len(line) > 75 {
					t.Errorf("physical line %d is %d octets, which is past the 75 a calendar line may be: %q", i, len(line), line)
				}
				if i > 0 && !strings.HasPrefix(line, " ") {
					t.Errorf("continuation line %d does not begin with a space: %q", i, line)
				}
			}

			// The whole point of folding is that it is undone exactly.
			lines := unfold([]byte(text))
			if len(lines) != 1 {
				t.Fatalf("unfolding gave %d lines, want 1: %+v", len(lines), lines)
			}
			if lines[0].text != c.in {
				t.Errorf("round trip changed the line:\n got %q\nwant %q", lines[0].text, c.in)
			}
		})
	}
}

func TestEscapeText(t *testing.T) {
	cases := []struct{ in, want string }{
		{in: "plain", want: "plain"},
		{in: "a,b", want: `a\,b`},
		{in: "a;b", want: `a\;b`},
		{in: `a\b`, want: `a\\b`},
		{in: "a\nb", want: `a\nb`},
		{in: "a\r\nb", want: `a\nb`},
		{in: "time 10:00", want: "time 10:00"}, // a colon is not escaped in a TEXT value
		{in: "कमरा", want: "कमरा"},
	}
	for _, c := range cases {
		t.Run(c.in, func(t *testing.T) {
			if got := escapeText(c.in); got != c.want {
				t.Errorf("escapeText(%q) = %q, want %q", c.in, got, c.want)
			}
			// Escaping then unescaping has to give the original back, bar the
			// carriage return a calendar line cannot carry.
			back := unescapeText(escapeText(c.in))
			if want := strings.ReplaceAll(c.in, "\r\n", "\n"); back != want {
				t.Errorf("escape then unescape gave %q, want %q", back, want)
			}
		})
	}
}

func TestUnescapeTextLeavesOddBackslashesAlone(t *testing.T) {
	cases := []struct{ in, want string }{
		{in: `no escapes`, want: `no escapes`},
		{in: `\N`, want: "\n"},
		{in: `\q`, want: `\q`}, // not an escape this tool knows: kept, not swallowed
		{in: `ends with \`, want: `ends with \`},
		{in: `\\n`, want: `\n`},
	}
	for _, c := range cases {
		t.Run(c.in, func(t *testing.T) {
			if got := unescapeText(c.in); got != c.want {
				t.Errorf("unescapeText(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

// TestRoundTrip is the contract between the two halves of this tool: whatever
// it writes for a channel to import, it can read back itself. If that ever
// stopped being true, the merged calendar the owner pushes out would not be
// the calendar the guard checks.
func TestRoundTrip(t *testing.T) {
	cases := []struct {
		name  string
		spans []string
	}{
		{name: "one block", spans: []string{"2026-03-10..2026-03-13"}},
		{name: "a single night", spans: []string{"2026-03-10..2026-03-11"}},
		{name: "several blocks", spans: []string{"2026-03-10..2026-03-13", "2026-04-01..2026-04-02", "2026-12-28..2027-01-04"}},
		{name: "over a leap day", spans: []string{"2024-02-27..2024-03-02"}},
		{name: "over a year end", spans: []string{"2026-12-30..2027-01-02"}},
		{name: "a block a year long", spans: []string{"2026-01-01..2027-01-01"}},
		{name: "adjacent blocks stay separate once written", spans: []string{"2026-03-01..2026-03-05", "2026-03-05..2026-03-09"}},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cal := Calendar{Name: "Garden Room — blocked", Room: "Garden Room"}
			want := make([]Span, 0, len(c.spans))
			for _, text := range c.spans {
				ends := strings.Split(text, "..")
				s := span(ends[0], ends[1])
				cal.Blocks = append(cal.Blocks, Block{Span: s})
				want = append(want, s)
			}

			text := emit(t, cal)
			feed, err := ParseICS([]byte(text), FeedSource{File: "ours.ics", Channel: "Us", Room: "Garden Room"})
			if err != nil {
				t.Fatalf("our own calendar does not parse: %v\n%s", err, text)
			}
			if feed.Serious() != 0 {
				t.Errorf("reading our own calendar raised %d serious issues: %v", feed.Serious(), feed.Issues)
			}
			if feed.Name != "Garden Room — blocked" {
				t.Errorf("the calendar name did not survive: %q", feed.Name)
			}
			if len(feed.Stays) != len(want) {
				t.Fatalf("wrote %d blocks and read back %d", len(want), len(feed.Stays))
			}
			for i, stay := range feed.Stays {
				if !stay.Arrive.Equal(want[i].From) || !stay.Depart.Equal(want[i].To) {
					t.Errorf("block %d went out as %s and came back as %s..%s", i, describe(want[i]), stay.Arrive, stay.Depart)
				}
				if stay.Nights() != want[i].Nights() {
					t.Errorf("block %d went out as %d nights and came back as %d", i, want[i].Nights(), stay.Nights())
				}
				if stay.Label != BlockSummary {
					t.Errorf("block %d came back labelled %q", i, stay.Label)
				}
				if stay.UID != BlockUID("Garden Room", want[i]) {
					t.Errorf("block %d came back with identifier %q", i, stay.UID)
				}
				if len(stay.Notes) != 0 {
					t.Errorf("block %d came back with notes %v; our own output should need no assumptions", i, stay.Notes)
				}
			}
		})
	}
}

// TestRoundTripSurvivesAwkwardText checks the folding and the escaping
// together, on a room name long enough to need both.
func TestRoundTripSurvivesAwkwardText(t *testing.T) {
	name := "Hill Cottage, upper terrace; the one with the red door — blocked dates for every channel, exported together"
	text := emit(t, Calendar{
		Name:   name,
		Room:   "Hill Cottage",
		Blocks: []Block{{Span: span("2026-03-10", "2026-03-13")}},
	})

	if !strings.Contains(text, `\,`) || !strings.Contains(text, `\;`) {
		t.Error("the comma and semicolon in the calendar name were not escaped")
	}
	if !strings.Contains(text, "\r\n ") {
		t.Error("a name that long should have been folded")
	}

	feed, err := ParseICS([]byte(text), testSource())
	if err != nil {
		t.Fatalf("ParseICS: %v", err)
	}
	if feed.Name != name {
		t.Errorf("the name came back as:\n %q\nwant %q", feed.Name, name)
	}
}

// TestRoundTripFromARealFeed takes a channel's own file, merges it the way the
// tool does, writes the result out and reads it back, so the whole pipeline is
// checked end to end without a disk or a socket.
func TestRoundTripFromARealFeed(t *testing.T) {
	feed := parse(t, crlf(
		"BEGIN:VCALENDAR",
		"VERSION:2.0",
		"BEGIN:VEVENT", "UID:a", "DTSTART;VALUE=DATE:20260310", "DTEND;VALUE=DATE:20260313", "END:VEVENT",
		"BEGIN:VEVENT", "UID:b", "DTSTART;VALUE=DATE:20260313", "DTEND;VALUE=DATE:20260316", "END:VEVENT",
		"BEGIN:VEVENT", "UID:c", "DTSTART;VALUE=DATE:20260401", "DTEND;VALUE=DATE:20260402", "END:VEVENT",
		"END:VCALENDAR",
	))

	window := span("2026-03-01", "2027-03-01")
	blocks := BuildBlocks(feed.Stays, "", window)
	// The first two meet end to end, so they come out as one block of six
	// nights: there is no sellable night between them.
	if len(blocks) != 2 {
		t.Fatalf("merged into %d blocks, want 2: %v", len(blocks), blocks)
	}
	if describe(blocks[0].Span) != "2026-03-10..2026-03-16" {
		t.Errorf("first block = %s, want 2026-03-10..2026-03-16", describe(blocks[0].Span))
	}

	text := emit(t, Calendar{Room: "Garden Room", Name: "Garden Room", Blocks: blocks})
	back, err := ParseICS([]byte(text), testSource())
	if err != nil {
		t.Fatalf("ParseICS of our own output: %v", err)
	}
	if len(back.Stays) != 2 {
		t.Fatalf("read back %d blocks, want 2", len(back.Stays))
	}
	if back.Stays[0].Nights() != 6 || back.Stays[1].Nights() != 1 {
		t.Errorf("read back %d and %d nights, want 6 and 1", back.Stays[0].Nights(), back.Stays[1].Nights())
	}

	// Merging what came back must change nothing: the output is already the
	// fewest blocks that cover those nights.
	again := BuildBlocks(back.Stays, "", window)
	if len(again) != len(blocks) {
		t.Fatalf("a second pass gave %d blocks, want %d — the output is not settled", len(again), len(blocks))
	}
	for i := range blocks {
		if describe(again[i].Span) != describe(blocks[i].Span) {
			t.Errorf("block %d changed on a second pass: %s then %s", i, describe(blocks[i].Span), describe(again[i].Span))
		}
	}
}
