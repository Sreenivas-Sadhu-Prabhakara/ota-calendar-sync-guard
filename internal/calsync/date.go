// Package calsync reconciles the calendar files a small property downloads
// from each of its booking channels. It reads each iCalendar file, lines the
// stays up per room, finds the nights two channels have both sold, and writes
// back one merged blocked-dates calendar the owner can re-import.
//
// Everything here is a pure function over values. Nothing in this package
// opens a socket or reads a file: the caller hands it bytes and a date and
// gets a result back. Today is the single exception and exists only so the
// program outside can ask what day it is once, at the edge.
package calsync

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"time"
)

// A Date is a calendar date with no clock and no zone: the thing printed on a
// booking confirmation. Nights are counted in calendar days, so carrying a
// wall clock around would only invite a daylight-saving bug into arithmetic
// that has none.
type Date struct {
	y int
	m time.Month
	d int
}

// ErrEmptyDate is returned when there was nothing to read at all, so a caller
// can tell "the field was left blank" from "the field held nonsense".
var ErrEmptyDate = errors.New("no date given")

// NewDate normalises its arguments the way the standard library does, so date
// arithmetic can roll over a month or a year end without special cases.
func NewDate(y int, m time.Month, d int) Date {
	t := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	return Date{t.Year(), t.Month(), t.Day()}
}

// Today is the current calendar date in the machine's own zone, which is the
// zone the owner thinks in.
func Today() Date {
	now := time.Now()
	return Date{now.Year(), now.Month(), now.Day()}
}

// ParseDate reads 2026-03-10, the form a browser's date field sends, and
// 20260310, the basic form iCalendar uses.
//
// A day that does not exist is rejected rather than rolled forward: 2026-02-30
// is corrupt data, not the 2nd of March, and quietly moving it would put a
// booking on a night nobody sold.
func ParseDate(s string) (Date, error) {
	raw := strings.TrimSpace(s)
	if raw == "" {
		return Date{}, ErrEmptyDate
	}
	layout := "2006-01-02"
	if len(raw) == 8 && !strings.Contains(raw, "-") {
		layout = "20060102"
	}
	t, err := time.Parse(layout, raw)
	if err != nil {
		return Date{}, fmt.Errorf("%q is not a date written as 2026-03-10 or 20260310", raw)
	}
	return Date{t.Year(), t.Month(), t.Day()}, nil
}

// MustDate is for tests and for literals the compiler can see are sound.
func MustDate(s string) Date {
	d, err := ParseDate(s)
	if err != nil {
		panic(err)
	}
	return d
}

func (d Date) time() time.Time { return time.Date(d.y, d.m, d.d, 0, 0, 0, 0, time.UTC) }

// IsZero reports the unset date.
func (d Date) IsZero() bool { return d.y == 0 && d.m == 0 && d.d == 0 }

// Year, Month and Day expose the parts for a calendar grid.
func (d Date) Year() int         { return d.y }
func (d Date) Month() time.Month { return d.m }
func (d Date) Day() int          { return d.d }

// String is the ISO form, which is what the API and the data file carry.
func (d Date) String() string {
	if d.IsZero() {
		return ""
	}
	return fmt.Sprintf("%04d-%02d-%02d", d.y, int(d.m), d.d)
}

// Basic is iCalendar's unpunctuated form, used when writing a calendar out.
func (d Date) Basic() string {
	if d.IsZero() {
		return ""
	}
	return fmt.Sprintf("%04d%02d%02d", d.y, int(d.m), d.d)
}

// Pretty is the form a person reads on screen.
func (d Date) Pretty() string {
	if d.IsZero() {
		return "—"
	}
	return fmt.Sprintf("%d %s %d", d.d, d.m.String()[:3], d.y)
}

// AddDays moves by whole days, over month and year ends and through February
// in a leap year.
func (d Date) AddDays(n int) Date {
	if d.IsZero() {
		return d
	}
	t := d.time().AddDate(0, 0, n)
	return Date{t.Year(), t.Month(), t.Day()}
}

// Compare orders two dates: negative when d is earlier, zero when they are the
// same day, positive when d is later.
func (d Date) Compare(o Date) int {
	switch {
	case d.y != o.y:
		return sign(d.y - o.y)
	case d.m != o.m:
		return sign(int(d.m) - int(o.m))
	default:
		return sign(d.d - o.d)
	}
}

func (d Date) Before(o Date) bool { return d.Compare(o) < 0 }
func (d Date) After(o Date) bool  { return d.Compare(o) > 0 }
func (d Date) Equal(o Date) bool  { return d.Compare(o) == 0 }

// Min and Max pick the earlier and the later of two dates.
func Min(a, b Date) Date {
	if a.Before(b) {
		return a
	}
	return b
}

func Max(a, b Date) Date {
	if a.After(b) {
		return a
	}
	return b
}

// DaysBetween counts the whole days from a to b, so it is negative when b is
// the earlier date.
//
// It works in seconds since the epoch rather than a duration because a corrupt
// calendar file can carry the year 9999, and a nanosecond duration cannot hold
// the gap to it.
func DaysBetween(a, b Date) int {
	const secondsPerDay = 24 * 60 * 60
	return int((b.time().Unix() - a.time().Unix()) / secondsPerDay)
}

// MarshalText and UnmarshalText give the data file and the JSON API the ISO
// form, with the unset date written as an empty string.
func (d Date) MarshalText() ([]byte, error) { return []byte(d.String()), nil }

func (d *Date) UnmarshalText(raw []byte) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		*d = Date{}
		return nil
	}
	parsed, err := ParseDate(string(raw))
	if err != nil {
		return err
	}
	*d = parsed
	return nil
}

func sign(n int) int {
	switch {
	case n < 0:
		return -1
	case n > 0:
		return 1
	default:
		return 0
	}
}
