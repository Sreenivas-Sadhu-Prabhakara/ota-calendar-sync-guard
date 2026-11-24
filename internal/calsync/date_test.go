package calsync

import (
	"encoding/json"
	"testing"
	"time"
)

func TestParseDate(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
		fail bool
	}{
		{name: "ISO, as a browser date field sends it", in: "2026-03-10", want: "2026-03-10"},
		{name: "iCalendar basic form", in: "20260310", want: "2026-03-10"},
		{name: "surrounding whitespace is trimmed", in: "  2026-03-10 ", want: "2026-03-10"},
		{name: "29 February in a leap year", in: "2024-02-29", want: "2024-02-29"},
		{name: "end of a long month", in: "20261231", want: "2026-12-31"},
		{name: "first of a year", in: "2027-01-01", want: "2027-01-01"},

		{name: "empty", in: "", fail: true},
		{name: "only spaces", in: "   ", fail: true},
		// Two digits are required for the month and the day. A single-digit
		// form is not something a browser field or a calendar file produces,
		// and guessing at a short one is how 2026-1-11 becomes ambiguous.
		{name: "single-digit month and day", in: "2026-3-1", fail: true},
		{name: "30 February does not exist", in: "2026-02-30", fail: true},
		{name: "29 February in a common year does not exist", in: "2026-02-29", fail: true},
		{name: "31 April does not exist", in: "2026-04-31", fail: true},
		{name: "month 13", in: "2026-13-01", fail: true},
		{name: "day zero", in: "2026-03-00", fail: true},
		{name: "a date with a clock on it", in: "2026-03-10T14:00:00", fail: true},
		{name: "words", in: "next Tuesday", fail: true},
		{name: "seven digits", in: "2026031", fail: true},
		{name: "nine digits", in: "202603101", fail: true},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ParseDate(c.in)
			if c.fail {
				if err == nil {
					t.Fatalf("ParseDate(%q) = %s, wanted an error", c.in, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseDate(%q): %v", c.in, err)
			}
			if got.String() != c.want {
				t.Errorf("ParseDate(%q) = %s, want %s", c.in, got, c.want)
			}
		})
	}
}

func TestParseDateEmptyIsItsOwnError(t *testing.T) {
	// A blank field and a nonsense field need different messages on screen,
	// so the blank one gets its own sentinel.
	if _, err := ParseDate(""); err != ErrEmptyDate {
		t.Fatalf("ParseDate(\"\") = %v, want ErrEmptyDate", err)
	}
	if _, err := ParseDate("rubbish"); err == ErrEmptyDate {
		t.Fatal("ParseDate(\"rubbish\") returned ErrEmptyDate; it is not empty, it is wrong")
	}
}

func TestAddDays(t *testing.T) {
	cases := []struct {
		name string
		from string
		days int
		want string
	}{
		{name: "nothing moves", from: "2026-03-10", days: 0, want: "2026-03-10"},
		{name: "one night", from: "2026-03-10", days: 1, want: "2026-03-11"},
		{name: "backwards", from: "2026-03-10", days: -1, want: "2026-03-09"},
		{name: "over a 31-day month end", from: "2026-01-31", days: 1, want: "2026-02-01"},
		{name: "over a 30-day month end", from: "2026-04-30", days: 1, want: "2026-05-01"},
		{name: "into 29 February in a leap year", from: "2024-02-28", days: 1, want: "2024-02-29"},
		{name: "past February in a common year", from: "2026-02-28", days: 1, want: "2026-03-01"},
		{name: "out of 29 February", from: "2024-02-29", days: 1, want: "2024-03-01"},
		{name: "a leap year is 366 days", from: "2024-01-01", days: 366, want: "2025-01-01"},
		{name: "a common year is 365 days", from: "2026-01-01", days: 365, want: "2027-01-01"},
		{name: "a year on from 29 February", from: "2024-02-29", days: 365, want: "2025-02-28"},
		{name: "over a year end", from: "2026-12-31", days: 1, want: "2027-01-01"},
		{name: "a whole default window", from: "2026-03-10", days: DefaultWindowDays, want: "2027-03-10"},
		{name: "a century boundary is not a leap year", from: "2100-02-28", days: 1, want: "2100-03-01"},
		{name: "a 400-year boundary is a leap year", from: "2000-02-28", days: 1, want: "2000-02-29"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := MustDate(c.from).AddDays(c.days)
			if got.String() != c.want {
				t.Errorf("%s + %d days = %s, want %s", c.from, c.days, got, c.want)
			}
		})
	}
}

func TestAddDaysLeavesTheUnsetDateAlone(t *testing.T) {
	if got := (Date{}).AddDays(5); !got.IsZero() {
		t.Fatalf("moving the unset date gave %s; it should stay unset", got)
	}
}

func TestDaysBetween(t *testing.T) {
	cases := []struct {
		name string
		a, b string
		want int
	}{
		{name: "same day", a: "2026-03-10", b: "2026-03-10", want: 0},
		{name: "one night", a: "2026-03-10", b: "2026-03-11", want: 1},
		{name: "backwards is negative", a: "2026-03-11", b: "2026-03-10", want: -1},
		{name: "across February in a leap year", a: "2024-02-27", b: "2024-03-01", want: 3},
		{name: "across February in a common year", a: "2026-02-27", b: "2026-03-01", want: 2},
		{name: "a whole leap year", a: "2024-01-01", b: "2025-01-01", want: 366},
		{name: "a whole common year", a: "2025-01-01", b: "2026-01-01", want: 365},
		// Ten years holding two leap days, 2028 and 2032: 2036's falls after
		// the first of January.
		{name: "a decade", a: "2026-01-01", b: "2036-01-01", want: 3652},
		{name: "a corrupt far-future year does not overflow", a: "2026-01-01", b: "9999-12-31", want: 2912442},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := DaysBetween(MustDate(c.a), MustDate(c.b)); got != c.want {
				t.Errorf("DaysBetween(%s, %s) = %d, want %d", c.a, c.b, got, c.want)
			}
		})
	}
}

func TestCompareAndOrder(t *testing.T) {
	cases := []struct {
		name string
		a, b string
		want int
	}{
		{name: "same", a: "2026-03-10", b: "2026-03-10", want: 0},
		{name: "earlier day", a: "2026-03-09", b: "2026-03-10", want: -1},
		{name: "later day", a: "2026-03-11", b: "2026-03-10", want: 1},
		{name: "earlier month, later day", a: "2026-02-28", b: "2026-03-01", want: -1},
		{name: "earlier year, later month", a: "2025-12-31", b: "2026-01-01", want: -1},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a, b := MustDate(c.a), MustDate(c.b)
			if got := a.Compare(b); got != c.want {
				t.Errorf("Compare(%s, %s) = %d, want %d", c.a, c.b, got, c.want)
			}
			if got := a.Before(b); got != (c.want < 0) {
				t.Errorf("%s.Before(%s) = %v", c.a, c.b, got)
			}
			if got := a.After(b); got != (c.want > 0) {
				t.Errorf("%s.After(%s) = %v", c.a, c.b, got)
			}
			if got := a.Equal(b); got != (c.want == 0) {
				t.Errorf("%s.Equal(%s) = %v", c.a, c.b, got)
			}
			if got := Min(a, b).String(); (c.want <= 0 && got != c.a) || (c.want > 0 && got != c.b) {
				t.Errorf("Min(%s, %s) = %s", c.a, c.b, got)
			}
			if got := Max(a, b).String(); (c.want >= 0 && got != c.a) || (c.want < 0 && got != c.b) {
				t.Errorf("Max(%s, %s) = %s", c.a, c.b, got)
			}
		})
	}
}

func TestFormats(t *testing.T) {
	d := MustDate("2026-03-10")
	if got := d.String(); got != "2026-03-10" {
		t.Errorf("String() = %q", got)
	}
	if got := d.Basic(); got != "20260310" {
		t.Errorf("Basic() = %q, want the unpunctuated iCalendar form", got)
	}
	if got := d.Pretty(); got != "10 Mar 2026" {
		t.Errorf("Pretty() = %q", got)
	}
	if got := d.Year(); got != 2026 {
		t.Errorf("Year() = %d", got)
	}
	if got := d.Month(); got != time.March {
		t.Errorf("Month() = %v", got)
	}
	if got := d.Day(); got != 10 {
		t.Errorf("Day() = %d", got)
	}

	var zero Date
	if got := zero.String(); got != "" {
		t.Errorf("the unset date prints as %q; it should print as nothing", got)
	}
	if got := zero.Basic(); got != "" {
		t.Errorf("the unset date's basic form is %q; it should be nothing", got)
	}
	if got := zero.Pretty(); got != "—" {
		t.Errorf("the unset date reads as %q on screen", got)
	}
}

func TestDateSurvivesJSON(t *testing.T) {
	type record struct {
		Arrive Date `json:"arrive"`
		Depart Date `json:"depart"`
	}
	in := record{Arrive: MustDate("2024-02-29")}

	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if string(raw) != `{"arrive":"2024-02-29","depart":""}` {
		t.Fatalf("encoded as %s", raw)
	}

	var out record
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !out.Arrive.Equal(in.Arrive) {
		t.Errorf("arrive came back as %s, want %s", out.Arrive, in.Arrive)
	}
	if !out.Depart.IsZero() {
		t.Errorf("an empty string came back as %s, want the unset date", out.Depart)
	}

	if err := json.Unmarshal([]byte(`{"arrive":"2026-02-30"}`), &out); err == nil {
		t.Error("a date that does not exist was accepted from JSON")
	}
}

func TestNewDateNormalises(t *testing.T) {
	// NewDate is the arithmetic constructor and rolls over on purpose, which
	// is what lets AddDays cross a month end without a special case. ParseDate
	// is the one that must refuse a day that does not exist, and does.
	if got := NewDate(2026, time.February, 30).String(); got != "2026-03-02" {
		t.Errorf("NewDate(2026, Feb, 30) = %s, want it rolled forward to 2026-03-02", got)
	}
	if got := NewDate(2026, time.March, 10).String(); got != "2026-03-10" {
		t.Errorf("NewDate of a real date = %s", got)
	}
}

func TestTodayIsADate(t *testing.T) {
	today := Today()
	if today.IsZero() {
		t.Fatal("Today() returned the unset date")
	}
	now := time.Now()
	if today.Year() != now.Year() || today.Month() != now.Month() || today.Day() != now.Day() {
		t.Fatalf("Today() = %s, but the clock says %s", today, now.Format("2006-01-02"))
	}
}
