package calsync

import (
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"
)

// ProdID identifies this tool in a calendar it writes, as RFC 5545 requires.
const ProdID = "-//Open MSME//OTA Calendar Sync Guard//EN"

// BlockSummary is the text put on every block. It says nothing about who is
// staying: a calendar pushed to one channel should not hand it another
// channel's guest list, and the channel only needs to know the room is gone.
const BlockSummary = "Not available"

// UIDSuffix is the right-hand side of every UID this tool writes. It is not a
// host name and resolves to nothing; the UID only has to be unique and stable.
const UIDSuffix = "ota-calendar-sync-guard"

// A Block is one run of nights to close off in a channel's calendar.
type Block struct {
	Span Span `json:"span"`
	// Channels is which channels' bookings put this block there. It is for the
	// owner's own screen and is never written into a calendar handed to a
	// channel: that would tell one channel what its competitors have sold.
	Channels []string `json:"channels,omitempty"`
}

// A Calendar is what EmitICS writes: a named set of blocks for one room.
type Calendar struct {
	Name   string
	Room   string
	Blocks []Block
}

// BlockUID is the identifier written for a block.
//
// It is derived from the room and the two dates, so the same state produces
// the same calendar byte for byte: re-exporting after no change gives a file a
// channel will recognise as the one it already has, rather than a fresh set of
// events to pile on top of the old ones.
func BlockUID(room string, span Span) string {
	return fmt.Sprintf("%s-%s-%s@%s", slug(room), span.From.Basic(), span.To.Basic(), UIDSuffix)
}

// EmitICS writes a blocked-dates calendar.
//
// The stamp is passed in rather than read from the clock so that the output is
// a function of its input and can be compared in a test.
//
// Every block is written as an all-day event with VALUE=DATE and an exclusive
// DTEND, which is the same shape every channel's own feed uses, so what comes
// out can be read straight back in by the reader above.
func EmitICS(w io.Writer, cal Calendar, stamp time.Time) error {
	var out strings.Builder
	line := func(format string, args ...any) {
		fold(&out, fmt.Sprintf(format, args...))
	}

	line("BEGIN:VCALENDAR")
	line("VERSION:2.0")
	line("PRODID:%s", ProdID)
	line("CALSCALE:GREGORIAN")
	line("METHOD:PUBLISH")
	if name := strings.TrimSpace(cal.Name); name != "" {
		line("X-WR-CALNAME:%s", escapeText(name))
	}

	stampText := stamp.UTC().Format("20060102T150405Z")
	for _, block := range cal.Blocks {
		if block.Span.IsEmpty() {
			// A block of no nights would be an invalid event and would block
			// nothing, so it is never written.
			continue
		}
		line("BEGIN:VEVENT")
		line("UID:%s", BlockUID(cal.Room, block.Span))
		line("DTSTAMP:%s", stampText)
		line("DTSTART;VALUE=DATE:%s", block.Span.From.Basic())
		line("DTEND;VALUE=DATE:%s", block.Span.To.Basic())
		line("SUMMARY:%s", escapeText(BlockSummary))
		line("TRANSP:OPAQUE")
		line("STATUS:CONFIRMED")
		line("END:VEVENT")
	}
	line("END:VCALENDAR")

	_, err := io.WriteString(w, out.String())
	return err
}

// fold writes one content line, broken up as RFC 5545 requires and ended with
// CRLF.
//
// A line should not run past 75 octets, and a continuation begins with a
// single space that counts towards its own 75. The split is made between
// runes, never inside one, so a room name in Devanagari or Baybayin survives
// the trip.
func fold(out *strings.Builder, text string) {
	const limit = 75
	budget := limit
	for len(text) > 0 {
		cut, width := 0, 0
		for cut < len(text) {
			_, size := utf8.DecodeRuneInString(text[cut:])
			if width+size > budget {
				break
			}
			cut += size
			width += size
		}
		if cut == 0 {
			// One rune is wider than the whole budget, which cannot happen for
			// a 75-octet budget and a 4-octet rune, but refusing to make no
			// progress is cheaper than trusting that.
			_, cut = utf8.DecodeRuneInString(text)
		}
		out.WriteString(text[:cut])
		out.WriteString("\r\n")
		text = text[cut:]
		if len(text) > 0 {
			out.WriteByte(' ')
			budget = limit - 1
		}
	}
}

// escapeText escapes a TEXT value: backslash, semicolon, comma and newline.
// A colon is left alone, as RFC 5545 says for TEXT.
func escapeText(s string) string {
	var out strings.Builder
	out.Grow(len(s) + 8)
	for _, r := range s {
		switch r {
		case '\\':
			out.WriteString(`\\`)
		case ';':
			out.WriteString(`\;`)
		case ',':
			out.WriteString(`\,`)
		case '\n':
			out.WriteString(`\n`)
		case '\r':
			// A lone carriage return in a value would break the line ending.
		default:
			out.WriteRune(r)
		}
	}
	return out.String()
}

// slug reduces a room name to the letters and digits a UID can carry.
func slug(s string) string {
	var out strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			out.WriteRune(r)
			dash = false
		default:
			if !dash && out.Len() > 0 {
				out.WriteByte('-')
				dash = true
			}
		}
	}
	return strings.Trim(out.String(), "-")
}

// FileName is a safe download name for a room's blocked calendar.
func FileName(room, forChannel string) string {
	name := slug(room)
	if name == "" {
		name = "room"
	}
	if channel := slug(forChannel); channel != "" {
		name += "-for-" + channel
	}
	return "blocked-" + name + ".ics"
}
