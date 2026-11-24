package calsync

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// MaxFeedBytes caps a calendar file. A year of bookings for a dozen rooms is a
// few tens of kilobytes, so anything past this is not a calendar and should be
// refused before it is read into memory.
const MaxFeedBytes = 16 << 20 // 16 MiB

// Errors a whole file can fail with. Anything short of these is an Issue
// against a line, and the rest of the file is still read.
var (
	// ErrNotCalendar is the important one. A channel's export link expires,
	// the download quietly becomes a sign-in page, and a tool that read that
	// page as "no bookings" would tell the owner a booked room was free.
	ErrNotCalendar = errors.New("this is not a calendar file")
	ErrEmptyFeed   = errors.New("this file is empty")
	ErrFeedTooBig  = errors.New("this file is too big to be a calendar")
)

// An IssueKind says how much weight to give a problem.
type IssueKind string

const (
	// IssueBroken: a line or an event could not be read, so a booking may be
	// missing from the reckoning. These are the ones that matter.
	IssueBroken IssueKind = "broken"
	// IssueAssumed: the file was incomplete and a deliberately cautious
	// reading was used instead.
	IssueAssumed IssueKind = "assumed"
	// IssueIgnored: the file said this event does not hold the room.
	IssueIgnored IssueKind = "ignored"
	// IssueDuplicate: the same booking appeared twice.
	IssueDuplicate IssueKind = "duplicate"
	// IssueRepeat: a repeating event, whose later instances were not expanded.
	IssueRepeat IssueKind = "repeat"
	// IssueOdd: the dates were readable but look wrong, and were kept exactly
	// as given. Nothing was changed; the owner is simply shown them.
	IssueOdd IssueKind = "odd"
	// IssueFeed: the whole file could not be used, or a room or channel is not
	// being watched at all.
	IssueFeed IssueKind = "feed"
)

// MaxStayNights is the length past which a stay is worth a second look. A
// homestay booking of more than about ten years is a typing slip in a year —
// DTEND:29260312 for 20260312 — and it would otherwise block the calendar
// until the next century without a word. The stay is kept exactly as the file
// gave it; only a note is added.
const MaxStayNights = 3660

// Serious marks the kinds that may mean a booking is missing from the report,
// which is the only kind of problem worth interrupting an owner over.
func (k IssueKind) Serious() bool { return k == IssueBroken || k == IssueFeed }

// An Issue is one problem found in one file, always with the line it is on so
// the owner can open the file and look.
type Issue struct {
	File string    `json:"file"`
	Line int       `json:"line"`
	Text string    `json:"text"`
	Kind IssueKind `json:"kind"`
}

func (i Issue) String() string {
	where := Source{File: i.File, Line: i.Line}.Where()
	if where == "" {
		return i.Text
	}
	return where + ": " + i.Text
}

// A FeedSource is where a calendar file came from and what it stands for: the
// channel that published it and the room it belongs to. The tool cannot work
// either out from the file, because channels do not agree on how to say it, so
// the owner tells it once.
type FeedSource struct {
	File    string `json:"file"`
	Channel string `json:"channel"`
	Room    string `json:"room"`
}

// A Feed is one parsed calendar file.
type Feed struct {
	Source FeedSource `json:"source"`
	Name   string     `json:"name"`
	Events int        `json:"events"`
	Stays  []Stay     `json:"stays"`
	Issues []Issue    `json:"issues"`
}

// ParseICS reads one iCalendar file.
//
// It is deliberately forgiving about everything except the one thing that
// matters: it never returns an empty, successful result for a file that is not
// a calendar. A single unreadable event is recorded as an Issue and the rest
// of the file is still read, because half a calendar is worth more than none
// so long as the owner is told which half is missing.
//
// It does not panic on any input. Every length and index is checked, and a
// line it cannot make sense of becomes an Issue naming the file and the line.
func ParseICS(data []byte, src FeedSource) (Feed, error) {
	feed := Feed{Source: src, Stays: []Stay{}, Issues: []Issue{}}
	if len(data) > MaxFeedBytes {
		return feed, fmt.Errorf("%s: %w (%d bytes)", src.File, ErrFeedTooBig, len(data))
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return feed, fmt.Errorf("%s: %w", src.File, ErrEmptyFeed)
	}

	var (
		sawCalendar bool
		depth       int
		inEvent     bool
		nested      int
		event       []prop
		eventLine   int
	)

	finish := func() {
		inEvent, nested = false, 0
		feed.Events++
		stay, issues := readEvent(event, src, eventLine)
		feed.Issues = append(feed.Issues, issues...)
		if stay != nil {
			feed.Stays = append(feed.Stays, *stay)
		}
		event = nil
	}

	for _, line := range unfold(data) {
		p, err := parseProp(line)
		if err != nil {
			feed.Issues = append(feed.Issues, Issue{
				File: src.File, Line: line.num, Kind: IssueBroken,
				Text: err.Error(),
			})
			continue
		}
		component := strings.ToUpper(strings.TrimSpace(p.value))

		switch p.name {
		case "BEGIN":
			if inEvent {
				// A VALARM or other block inside the event. Its properties are
				// not the event's, so count the nesting and skip them.
				nested++
				continue
			}
			depth++
			switch component {
			case "VCALENDAR":
				sawCalendar = true
			case "VEVENT":
				inEvent, eventLine, event = true, line.num, nil
			}
		case "END":
			if inEvent {
				if nested > 0 {
					nested--
					continue
				}
				if component != "VEVENT" {
					feed.Issues = append(feed.Issues, Issue{
						File: src.File, Line: line.num, Kind: IssueBroken,
						Text: fmt.Sprintf("END:%s closes an event that began at line %d; the event was read as it stood", component, eventLine),
					})
				}
				finish()
				depth--
				continue
			}
			if depth > 0 {
				depth--
			}
		default:
			if inEvent {
				if nested == 0 {
					event = append(event, p)
				}
				continue
			}
			if p.name == "X-WR-CALNAME" && feed.Name == "" {
				feed.Name = unescapeText(p.value)
			}
		}
	}

	if inEvent {
		feed.Issues = append(feed.Issues, Issue{
			File: src.File, Line: eventLine, Kind: IssueBroken,
			Text: "this event was never closed with END:VEVENT; the file may have been cut short, so it was read as it stood",
		})
		finish()
	}

	if !sawCalendar {
		hint := "no BEGIN:VCALENDAR line was found"
		if looksLikeMarkup(data) {
			hint = "it begins with a web page, not BEGIN:VCALENDAR — the export link has most likely expired, so sign in to the channel and download the file again"
		}
		// Anything scraped out of a file that is not a calendar is dropped, so
		// a caller that forgets to look at the error cannot quietly build a
		// report on it. The line-by-line complaints go too: an owner handed a
		// sign-in page needs to be told the export link expired, not that line
		// 1 of some HTML has no colon in it.
		feed.Stays, feed.Issues = []Stay{}, []Issue{}
		return feed, fmt.Errorf("%s: %w: %s", src.File, ErrNotCalendar, hint)
	}
	SortStays(feed.Stays)
	return feed, nil
}

// Serious counts the issues in this feed that may mean a booking is missing.
func (f Feed) Serious() int {
	n := 0
	for _, issue := range f.Issues {
		if issue.Kind.Serious() {
			n++
		}
	}
	return n
}

// ───────────────────────── one event ─────────────────────────

// readEvent turns one VEVENT's properties into a stay, or into the reasons
// there is no stay.
//
// Two rules decide everything here, and both of them lean the same way.
//
// First, DTEND is exclusive: a guest with DTSTART 10 March and DTEND 12 March
// has the nights of the 10th and the 11th. That is what iCalendar says and
// what the trade means, so the two ends go straight into a half-open Span.
//
// Second, a stay always holds at least one night. When the end is missing,
// unreadable, or not after the start, one night is assumed and the owner is
// told. A zero-night block is invisible: it clashes with nothing and blocks
// nothing, so it would quietly disappear from a tool whose whole purpose is to
// catch the clash. Over-blocking by a night and saying so is the safe error;
// under-blocking is the one that loses a rating.
func readEvent(props []prop, src FeedSource, at int) (*Stay, []Issue) {
	var issues []Issue
	note := func(kind IssueKind, line int, format string, args ...any) {
		if line == 0 {
			line = at
		}
		issues = append(issues, Issue{File: src.File, Line: line, Kind: kind, Text: fmt.Sprintf(format, args...)})
	}

	var start, end, duration, uid, summary, status, transp, rrule *prop
	for i := range props {
		switch props[i].name {
		case "DTSTART":
			start = &props[i]
		case "DTEND":
			end = &props[i]
		case "DURATION":
			duration = &props[i]
		case "UID":
			uid = &props[i]
		case "SUMMARY":
			summary = &props[i]
		case "STATUS":
			status = &props[i]
		case "TRANSP":
			transp = &props[i]
		case "RRULE":
			rrule = &props[i]
		}
		// Every other property is none of this tool's business. iCalendar is
		// meant to be extended, so an unknown name is not an error.
	}

	if status != nil && strings.EqualFold(strings.TrimSpace(status.value), "CANCELLED") {
		note(IssueIgnored, status.line, "this booking is marked cancelled, so it does not block the room")
		return nil, issues
	}
	if transp != nil && strings.EqualFold(strings.TrimSpace(transp.value), "TRANSPARENT") {
		note(IssueIgnored, transp.line, "this event is marked as not holding the room (TRANSP:TRANSPARENT), so it was left out")
		return nil, issues
	}
	if start == nil {
		note(IssueBroken, at, "this event has no DTSTART, so there is no arrival date to read and it was skipped")
		return nil, issues
	}

	arrive, startHadClock, err := propDate(*start)
	if err != nil {
		note(IssueBroken, start.line, "%s, so this event was skipped", err.Error())
		return nil, issues
	}

	stay := Stay{
		Room:    src.Room,
		Channel: src.Channel,
		Arrive:  arrive,
		Source:  Source{File: src.File, Line: at},
	}
	if uid != nil {
		stay.UID = strings.TrimSpace(uid.value)
	}
	if summary != nil {
		stay.Label = strings.TrimSpace(unescapeText(summary.value))
	}

	endHadClock := false
	switch {
	case end != nil:
		depart, clock, err := propDate(*end)
		if err != nil {
			note(IssueBroken, end.line, "%s; one night was assumed so the room is still held", err.Error())
			stay.Depart = arrive.AddDays(1)
			stay.Notes = append(stay.Notes, "the departure date could not be read, so one night was assumed")
		} else {
			stay.Depart, endHadClock = depart, clock
		}
	case duration != nil:
		days, whole, err := parseICSDuration(duration.value)
		switch {
		case err != nil:
			note(IssueBroken, duration.line, "DURATION on line %d could not be read (%v); one night was assumed", duration.line, err)
			stay.Depart = arrive.AddDays(1)
			stay.Notes = append(stay.Notes, "the length could not be read, so one night was assumed")
		case days <= 0:
			note(IssueAssumed, duration.line, "DURATION %q is shorter than a night; one night was assumed so the room is still held", strings.TrimSpace(duration.value))
			stay.Depart = arrive.AddDays(1)
			stay.Notes = append(stay.Notes, "the length given was under a day, so one night was assumed")
		default:
			stay.Depart = arrive.AddDays(days)
			if !whole {
				stay.Notes = append(stay.Notes, "the length carried hours as well as days; only whole nights were counted")
			}
		}
	default:
		note(IssueAssumed, at, "this event has no DTEND and no DURATION; one night was assumed, which is what iCalendar says an all-day event lasts")
		stay.Depart = arrive.AddDays(1)
		stay.Notes = append(stay.Notes, "no departure date was given, so one night was assumed")
	}

	if !stay.Depart.After(stay.Arrive) {
		given := stay.Depart
		stay.Depart = arrive.AddDays(1)
		note(IssueAssumed, at, "the departure (%s) is not after the arrival (%s), so this event holds no night as written; one night was assumed so the room is still blocked",
			given.Pretty(), arrive.Pretty())
		stay.Notes = append(stay.Notes, "the dates given covered no night, so one night was assumed")
	}

	if stay.Nights() > MaxStayNights {
		note(IssueOdd, at, "this booking runs for %d nights, to %s, which is more likely a typing slip in the year than a stay; it was kept exactly as the file gave it",
			stay.Nights(), stay.Depart.Pretty())
		stay.Notes = append(stay.Notes, "this stay runs for over ten years, which is probably a typing slip in the year")
	}

	if startHadClock || endHadClock {
		// A channel that sends a clock time is describing a local check-in
		// hour. The date is taken exactly as written and never shifted into
		// another zone: shifting it is how a tool invents a clash that is not
		// there, or hides one that is.
		stay.Notes = append(stay.Notes, "the file gave a time of day as well as a date; the date was used as written, with no change of time zone")
	}
	if rrule != nil {
		note(IssueRepeat, rrule.line, "this event repeats (RRULE); only the first stay was read, so later repeats are not blocked")
		stay.Notes = append(stay.Notes, "this event repeats; only the first stay was read")
	}
	return &stay, issues
}

// ───────────────────────── content lines ─────────────────────────

// A contentLine is one logical property line with the physical line number it
// started on, which is what every Issue reports.
type contentLine struct {
	num  int
	text string
}

// unfold undoes RFC 5545 line folding and gives back logical lines.
//
// A physical line that begins with a space or a tab continues the one before
// it, with that one character dropped. The line number kept is the first
// physical line of the group, because that is the line the owner will find
// when they open the file.
//
// CRLF, bare LF and bare CR all end a line: exports come off Windows, macOS
// and whatever the channel's own exporter does, and a bare CR should not turn
// the file into one long line.
func unfold(data []byte) []contentLine {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}) // a Windows export leads with a byte-order mark
	out := make([]contentLine, 0, 64)
	for _, raw := range physicalLines(data) {
		if len(raw.text) > 0 && (raw.text[0] == ' ' || raw.text[0] == '\t') {
			if len(out) > 0 {
				out[len(out)-1].text += raw.text[1:]
				continue
			}
			// A continuation with nothing to continue. Keep it so the line
			// becomes a reported Issue rather than silently vanishing.
		}
		if strings.TrimSpace(raw.text) == "" {
			continue
		}
		out = append(out, raw)
	}
	return out
}

func physicalLines(data []byte) []contentLine {
	out := make([]contentLine, 0, 64)
	num, start := 1, 0
	for i := 0; i < len(data); i++ {
		if data[i] != '\n' && data[i] != '\r' {
			continue
		}
		out = append(out, contentLine{num: num, text: string(data[start:i])})
		num++
		if data[i] == '\r' && i+1 < len(data) && data[i+1] == '\n' {
			i++
		}
		start = i + 1
	}
	if start < len(data) {
		out = append(out, contentLine{num: num, text: string(data[start:])})
	}
	return out
}

// A prop is one parsed property: NAME;PARAM=VALUE:value.
type prop struct {
	name   string
	params map[string][]string
	value  string
	line   int
}

func (p prop) param(key string) string {
	values := p.params[strings.ToUpper(key)]
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

// parseProp splits a logical line into a name, its parameters and its value.
//
// The value begins at the first colon that is not inside a quoted parameter,
// because a parameter value may legally hold one: ATTENDEE;CN="Rao, A":mailto:…
func parseProp(line contentLine) (prop, error) {
	text := line.text
	colon, quoted := -1, false
	for i := 0; i < len(text) && colon < 0; i++ {
		switch text[i] {
		case '"':
			quoted = !quoted
		case ':':
			if !quoted {
				colon = i
			}
		}
	}
	if colon < 0 {
		return prop{}, errors.New("this line has no colon, so it is not a calendar property, and it was skipped")
	}

	parts := splitUnquoted(text[:colon], ';')
	name := ""
	if len(parts) > 0 {
		name = strings.ToUpper(strings.TrimSpace(parts[0]))
	}
	if name == "" {
		return prop{}, errors.New("this line has no property name before its colon, and it was skipped")
	}

	p := prop{name: name, value: text[colon+1:], line: line.num, params: map[string][]string{}}
	for _, part := range parts[1:] {
		eq := strings.IndexByte(part, '=')
		if eq < 0 {
			p.params[strings.ToUpper(strings.TrimSpace(part))] = nil
			continue
		}
		key := strings.ToUpper(strings.TrimSpace(part[:eq]))
		for _, value := range splitUnquoted(part[eq+1:], ',') {
			p.params[key] = append(p.params[key], strings.Trim(strings.TrimSpace(value), `"`))
		}
	}
	return p, nil
}

func splitUnquoted(s string, sep byte) []string {
	out := []string{}
	quoted, start := false, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"':
			quoted = !quoted
		case sep:
			if !quoted {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	return append(out, s[start:])
}

// ───────────────────────── values ─────────────────────────

// propDate reads a DTSTART or DTEND value as a calendar date and says whether
// a clock time came with it.
//
// Both forms a channel sends are accepted: 20260310 with VALUE=DATE, and
// 20260310T140000 with or without a trailing Z or a TZID parameter. In every
// case the date is taken exactly as written and is never moved into another
// time zone. A hotel night is a local calendar date; converting 23:00 UTC into
// somebody's tomorrow would shift a booking by a day and invent a clash.
func propDate(p prop) (Date, bool, error) {
	raw := strings.TrimSpace(p.value)
	if raw == "" {
		return Date{}, false, fmt.Errorf("%s on line %d has no value", p.name, p.line)
	}
	if kind := strings.ToUpper(p.param("VALUE")); kind != "" && kind != "DATE" && kind != "DATE-TIME" {
		return Date{}, false, fmt.Errorf("%s on line %d is given as a %s, which this tool does not read", p.name, p.line, kind)
	}

	datePart, clock := raw, false
	if i := strings.IndexAny(raw, "Tt"); i >= 0 {
		datePart, clock = raw[:i], true
	}
	parsed, err := ParseDate(datePart)
	if err != nil {
		return Date{}, clock, fmt.Errorf("%s on line %d could not be read: %v", p.name, p.line, err)
	}
	return parsed, clock, nil
}

// parseICSDuration reads an RFC 5545 duration as whole days, and reports
// whether the whole of it was days.
//
// P2W is a fortnight, P3D is three days, P1DT12H is a day and a half and
// returns one day with whole false, PT6H is less than a night and returns
// zero. A negative duration is rejected: a booking cannot run backwards.
func parseICSDuration(raw string) (int, bool, error) {
	text := strings.ToUpper(strings.TrimSpace(raw))
	if text == "" {
		return 0, false, errors.New("it is empty")
	}
	switch text[0] {
	case '-':
		return 0, false, errors.New("it runs backwards")
	case '+':
		text = text[1:]
	}
	if text == "" || text[0] != 'P' {
		return 0, false, fmt.Errorf("%q does not begin with P", raw)
	}
	text = text[1:]

	days, whole, inTime, seen := 0, true, false, false
	for len(text) > 0 {
		if text[0] == 'T' {
			inTime, text = true, text[1:]
			continue
		}
		cut := 0
		for cut < len(text) && text[cut] >= '0' && text[cut] <= '9' {
			cut++
		}
		if cut == 0 {
			return 0, false, fmt.Errorf("%q has a unit with no number before it", raw)
		}
		n, err := strconv.Atoi(text[:cut])
		if err != nil {
			return 0, false, fmt.Errorf("%q has a number this tool cannot read", raw)
		}
		if cut >= len(text) {
			return 0, false, fmt.Errorf("%q ends with a number and no unit", raw)
		}
		unit := text[cut]
		text = text[cut+1:]
		seen = true

		switch {
		case !inTime && unit == 'W':
			days += 7 * n
		case !inTime && unit == 'D':
			days += n
		case inTime && (unit == 'H' || unit == 'M' || unit == 'S'):
			if n > 0 {
				whole = false
			}
		default:
			return 0, false, fmt.Errorf("%q uses a unit (%c) this tool does not read", raw, unit)
		}
	}
	if !seen {
		return 0, false, fmt.Errorf("%q carries no length", raw)
	}
	return days, whole, nil
}

// unescapeText undoes iCalendar's escaping of a TEXT value: \n and \N are
// newlines, and a backslash, a semicolon and a comma are escaped with a
// backslash. A backslash before anything else is left alone rather than
// swallowed, because losing a character out of a guest's name is worse than
// showing an odd one.
func unescapeText(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var out strings.Builder
	out.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 >= len(s) {
			out.WriteByte(s[i])
			continue
		}
		i++
		switch s[i] {
		case 'n', 'N':
			out.WriteByte('\n')
		case '\\', ';', ',':
			out.WriteByte(s[i])
		default:
			out.WriteByte('\\')
			out.WriteByte(s[i])
		}
	}
	return out.String()
}

func looksLikeMarkup(data []byte) bool {
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}))
	return len(trimmed) > 0 && trimmed[0] == '<'
}
