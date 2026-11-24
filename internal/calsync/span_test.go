package calsync

import (
	"strings"
	"testing"
)

// span is a shorthand for the tables below.
func span(from, to string) Span { return Span{From: MustDate(from), To: MustDate(to)} }

// TestOverlapsAtTheCheckoutBoundary is the test this whole tool stands on.
//
// A stay is half-open: the arrival night is in, the departure morning is out.
// So a departure and an arrival on the same date are not a clash, and moving
// either end by one day in the other direction makes them one. Both are
// checked in both orders, because an overlap test that is not symmetrical
// would find a clash only when the files happened to be read in one order.
func TestOverlapsAtTheCheckoutBoundary(t *testing.T) {
	cases := []struct {
		name string
		a, b Span
		want bool
	}{
		{
			name: "checkout on the 10th against check-in on the 10th is not a clash",
			a:    span("2026-03-07", "2026-03-10"),
			b:    span("2026-03-10", "2026-03-13"),
			want: false,
		},
		{
			name: "the same pair the other way round is still not a clash",
			a:    span("2026-03-10", "2026-03-13"),
			b:    span("2026-03-07", "2026-03-10"),
			want: false,
		},
		{
			name: "checkout on the 11th against check-in on the 10th is a clash",
			a:    span("2026-03-07", "2026-03-11"),
			b:    span("2026-03-10", "2026-03-13"),
			want: true,
		},
		{
			name: "that pair the other way round is a clash too",
			a:    span("2026-03-10", "2026-03-13"),
			b:    span("2026-03-07", "2026-03-11"),
			want: true,
		},
		{
			name: "one night each, same night, is a clash",
			a:    span("2026-03-10", "2026-03-11"),
			b:    span("2026-03-10", "2026-03-11"),
			want: true,
		},
		{
			name: "one night each, consecutive, is not",
			a:    span("2026-03-10", "2026-03-11"),
			b:    span("2026-03-11", "2026-03-12"),
			want: false,
		},
		{
			name: "one night each, a night apart, is not",
			a:    span("2026-03-10", "2026-03-11"),
			b:    span("2026-03-12", "2026-03-13"),
			want: false,
		},
		{
			name: "adjacent long stays are not a clash",
			a:    span("2026-03-01", "2026-03-10"),
			b:    span("2026-03-10", "2026-03-20"),
			want: false,
		},
		{
			name: "a multi-night overlap in the middle",
			a:    span("2026-03-01", "2026-03-10"),
			b:    span("2026-03-07", "2026-03-20"),
			want: true,
		},
		{
			name: "one stay wholly inside another",
			a:    span("2026-03-01", "2026-03-20"),
			b:    span("2026-03-07", "2026-03-10"),
			want: true,
		},
		{
			name: "a one-night stay inside a long one",
			a:    span("2026-03-01", "2026-03-20"),
			b:    span("2026-03-07", "2026-03-08"),
			want: true,
		},
		{
			name: "a one-night stay on the long one's last night",
			a:    span("2026-03-01", "2026-03-20"),
			b:    span("2026-03-19", "2026-03-20"),
			want: true,
		},
		{
			name: "a one-night stay on the long one's departure day",
			a:    span("2026-03-01", "2026-03-20"),
			b:    span("2026-03-20", "2026-03-21"),
			want: false,
		},
		{
			name: "a one-night stay ending as the long one begins",
			a:    span("2026-03-01", "2026-03-20"),
			b:    span("2026-02-28", "2026-03-01"),
			want: false,
		},
		{
			name: "identical long stays",
			a:    span("2026-03-01", "2026-03-20"),
			b:    span("2026-03-01", "2026-03-20"),
			want: true,
		},
		{
			name: "touching over a leap day",
			a:    span("2024-02-20", "2024-02-29"),
			b:    span("2024-02-29", "2024-03-05"),
			want: false,
		},
		{
			name: "overlapping over a leap day",
			a:    span("2024-02-20", "2024-03-01"),
			b:    span("2024-02-29", "2024-03-05"),
			want: true,
		},
		{
			name: "touching over a year end",
			a:    span("2026-12-28", "2027-01-01"),
			b:    span("2027-01-01", "2027-01-04"),
			want: false,
		},
		{
			name: "a zero-night span inside a long stay clashes with nothing",
			a:    span("2026-03-01", "2026-03-20"),
			b:    span("2026-03-07", "2026-03-07"),
			want: false,
		},
		{
			name: "a backwards span clashes with nothing",
			a:    span("2026-03-01", "2026-03-20"),
			b:    span("2026-03-10", "2026-03-05"),
			want: false,
		},
		{
			name: "two zero-night spans on the same date",
			a:    span("2026-03-07", "2026-03-07"),
			b:    span("2026-03-07", "2026-03-07"),
			want: false,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.a.Overlaps(c.b); got != c.want {
				t.Errorf("%v.Overlaps(%v) = %v, want %v", c.a, c.b, got, c.want)
			}
			if got := c.b.Overlaps(c.a); got != c.want {
				t.Errorf("the reverse %v.Overlaps(%v) = %v, want %v — the test must be symmetrical", c.b, c.a, got, c.want)
			}
		})
	}
}

func TestIntersect(t *testing.T) {
	cases := []struct {
		name string
		a, b Span
		want string // "" means they share no night
	}{
		{
			name: "checkout the 11th against check-in the 10th shares exactly the night of the 10th",
			a:    span("2026-03-07", "2026-03-11"),
			b:    span("2026-03-10", "2026-03-13"),
			want: "2026-03-10..2026-03-11",
		},
		{
			name: "checkout the 10th against check-in the 10th shares nothing",
			a:    span("2026-03-07", "2026-03-10"),
			b:    span("2026-03-10", "2026-03-13"),
			want: "",
		},
		{
			name: "three nights in common",
			a:    span("2026-03-01", "2026-03-10"),
			b:    span("2026-03-07", "2026-03-20"),
			want: "2026-03-07..2026-03-10",
		},
		{
			name: "the inner stay is the whole overlap",
			a:    span("2026-03-01", "2026-03-20"),
			b:    span("2026-03-07", "2026-03-10"),
			want: "2026-03-07..2026-03-10",
		},
		{
			name: "no night in common at all",
			a:    span("2026-03-01", "2026-03-05"),
			b:    span("2026-03-20", "2026-03-25"),
			want: "",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := c.a.Intersect(c.b)
			if c.want == "" {
				if !got.IsEmpty() {
					t.Fatalf("Intersect gave %s..%s, want nothing in common", got.From, got.To)
				}
				return
			}
			if describe(got) != c.want {
				t.Errorf("Intersect = %s, want %s", describe(got), c.want)
			}
			// The shared nights cannot depend on which file was read first.
			if reverse := c.b.Intersect(c.a); describe(reverse) != c.want {
				t.Errorf("the reverse Intersect = %s, want %s", describe(reverse), c.want)
			}
		})
	}
}

func TestNightsAndEmptiness(t *testing.T) {
	cases := []struct {
		name   string
		in     Span
		nights int
		empty  bool
	}{
		{name: "a single night", in: span("2026-03-10", "2026-03-11"), nights: 1},
		{name: "a weekend", in: span("2026-03-13", "2026-03-15"), nights: 2},
		{name: "a fortnight", in: span("2026-03-01", "2026-03-15"), nights: 14},
		{name: "February in a leap year", in: span("2024-02-01", "2024-03-01"), nights: 29},
		{name: "February in a common year", in: span("2026-02-01", "2026-03-01"), nights: 28},
		{name: "a whole leap year", in: span("2024-01-01", "2025-01-01"), nights: 366},
		{name: "arrival and departure on the same day holds no night", in: span("2026-03-10", "2026-03-10"), nights: 0, empty: true},
		{name: "a departure before the arrival holds no night", in: span("2026-03-10", "2026-03-05"), nights: -5, empty: true},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.in.Nights(); got != c.nights {
				t.Errorf("Nights() = %d, want %d", got, c.nights)
			}
			if got := c.in.IsEmpty(); got != c.empty {
				t.Errorf("IsEmpty() = %v, want %v", got, c.empty)
			}
		})
	}
}

// TestTouches is the same-day turnaround seen from the other side: the pairs
// that are not clashes but still need somebody with a mop.
func TestTouches(t *testing.T) {
	cases := []struct {
		name string
		a, b Span
		want bool
	}{
		{
			name: "a departure meeting an arrival",
			a:    span("2026-03-07", "2026-03-10"),
			b:    span("2026-03-10", "2026-03-13"),
			want: true,
		},
		{
			name: "the same pair the other way round",
			a:    span("2026-03-10", "2026-03-13"),
			b:    span("2026-03-07", "2026-03-10"),
			want: true,
		},
		{
			name: "two one-night stays back to back",
			a:    span("2026-03-10", "2026-03-11"),
			b:    span("2026-03-11", "2026-03-12"),
			want: true,
		},
		{
			name: "a night's gap between them is not a turnaround",
			a:    span("2026-03-10", "2026-03-11"),
			b:    span("2026-03-12", "2026-03-13"),
			want: false,
		},
		{
			name: "an overlap is a clash, not a turnaround",
			a:    span("2026-03-07", "2026-03-11"),
			b:    span("2026-03-10", "2026-03-13"),
			want: false,
		},
		{
			name: "a zero-night span touches nothing",
			a:    span("2026-03-10", "2026-03-10"),
			b:    span("2026-03-10", "2026-03-13"),
			want: false,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.a.Touches(c.b); got != c.want {
				t.Errorf("Touches = %v, want %v", got, c.want)
			}
			if got := c.b.Touches(c.a); got != c.want {
				t.Errorf("the reverse Touches = %v, want %v", got, c.want)
			}
		})
	}
}

func TestContains(t *testing.T) {
	stay := span("2026-03-10", "2026-03-13")
	cases := []struct {
		date string
		want bool
	}{
		{date: "2026-03-09", want: false},
		{date: "2026-03-10", want: true},
		{date: "2026-03-11", want: true},
		{date: "2026-03-12", want: true},
		{date: "2026-03-13", want: false}, // the departure morning belongs to nobody
		{date: "2026-03-14", want: false},
	}
	for _, c := range cases {
		t.Run(c.date, func(t *testing.T) {
			if got := stay.Contains(MustDate(c.date)); got != c.want {
				t.Errorf("10-13 March contains %s = %v, want %v", c.date, got, c.want)
			}
		})
	}
	if (span("2026-03-10", "2026-03-10")).Contains(MustDate("2026-03-10")) {
		t.Error("a zero-night span contains a night")
	}
}

func TestClip(t *testing.T) {
	window := span("2026-03-01", "2026-04-01")
	cases := []struct {
		name string
		in   Span
		want string
	}{
		{name: "wholly inside", in: span("2026-03-10", "2026-03-13"), want: "2026-03-10..2026-03-13"},
		{name: "starting before the window", in: span("2026-02-20", "2026-03-05"), want: "2026-03-01..2026-03-05"},
		{name: "ending after the window", in: span("2026-03-25", "2026-04-10"), want: "2026-03-25..2026-04-01"},
		{name: "spanning the whole window", in: span("2026-01-01", "2027-01-01"), want: "2026-03-01..2026-04-01"},
		{name: "wholly before", in: span("2026-01-01", "2026-02-01"), want: ""},
		{name: "wholly after", in: span("2026-05-01", "2026-06-01"), want: ""},
		{name: "ending exactly as the window opens", in: span("2026-02-01", "2026-03-01"), want: ""},
		{name: "starting exactly as the window closes", in: span("2026-04-01", "2026-05-01"), want: ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := c.in.Clip(window)
			if c.want == "" {
				if !got.IsEmpty() {
					t.Fatalf("Clip gave %s, want nothing", describe(got))
				}
				return
			}
			if describe(got) != c.want {
				t.Errorf("Clip = %s, want %s", describe(got), c.want)
			}
		})
	}
	if !(span("2026-03-10", "2026-03-13")).Clip(Span{}).IsEmpty() {
		t.Error("clipping to an empty window kept something")
	}
}

func TestMergeSpans(t *testing.T) {
	cases := []struct {
		name string
		in   []Span
		want []string
	}{
		{name: "nothing", in: nil, want: nil},
		{
			name: "one span",
			in:   []Span{span("2026-03-10", "2026-03-13")},
			want: []string{"2026-03-10..2026-03-13"},
		},
		{
			name: "two that meet end to end become one, because no night is left to sell",
			in:   []Span{span("2026-03-01", "2026-03-05"), span("2026-03-05", "2026-03-09")},
			want: []string{"2026-03-01..2026-03-09"},
		},
		{
			name: "two that overlap become one",
			in:   []Span{span("2026-03-01", "2026-03-07"), span("2026-03-05", "2026-03-09")},
			want: []string{"2026-03-01..2026-03-09"},
		},
		{
			name: "one night's gap keeps them apart",
			in:   []Span{span("2026-03-01", "2026-03-05"), span("2026-03-06", "2026-03-09")},
			want: []string{"2026-03-01..2026-03-05", "2026-03-06..2026-03-09"},
		},
		{
			name: "out of order",
			in:   []Span{span("2026-03-20", "2026-03-22"), span("2026-03-01", "2026-03-05")},
			want: []string{"2026-03-01..2026-03-05", "2026-03-20..2026-03-22"},
		},
		{
			name: "one swallowed by another",
			in:   []Span{span("2026-03-01", "2026-03-20"), span("2026-03-05", "2026-03-09")},
			want: []string{"2026-03-01..2026-03-20"},
		},
		{
			name: "a chain of three",
			in: []Span{
				span("2026-03-01", "2026-03-05"),
				span("2026-03-04", "2026-03-09"),
				span("2026-03-09", "2026-03-12"),
			},
			want: []string{"2026-03-01..2026-03-12"},
		},
		{
			name: "zero-night spans are dropped",
			in:   []Span{span("2026-03-10", "2026-03-10"), span("2026-03-12", "2026-03-14")},
			want: []string{"2026-03-12..2026-03-14"},
		},
		{
			name: "duplicates collapse",
			in:   []Span{span("2026-03-10", "2026-03-13"), span("2026-03-10", "2026-03-13")},
			want: []string{"2026-03-10..2026-03-13"},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := MergeSpans(c.in)
			if len(got) != len(c.want) {
				t.Fatalf("got %d spans %v, want %d %v", len(got), describeAll(got), len(c.want), c.want)
			}
			for i := range c.want {
				if describe(got[i]) != c.want[i] {
					t.Errorf("span %d = %s, want %s", i, describe(got[i]), c.want[i])
				}
			}
		})
	}
}

func TestInvertSpans(t *testing.T) {
	window := span("2026-03-01", "2026-03-31")
	cases := []struct {
		name string
		in   []Span
		want []string
	}{
		{name: "nothing booked leaves the whole window", in: nil, want: []string{"2026-03-01..2026-03-31"}},
		{
			name: "one stay in the middle leaves two gaps",
			in:   []Span{span("2026-03-10", "2026-03-13")},
			want: []string{"2026-03-01..2026-03-10", "2026-03-13..2026-03-31"},
		},
		{
			name: "a stay from the first night leaves one gap",
			in:   []Span{span("2026-03-01", "2026-03-10")},
			want: []string{"2026-03-10..2026-03-31"},
		},
		{
			name: "a stay to the last night leaves one gap",
			in:   []Span{span("2026-03-20", "2026-03-31")},
			want: []string{"2026-03-01..2026-03-20"},
		},
		{
			name: "the window booked solid leaves nothing",
			in:   []Span{span("2026-02-01", "2026-05-01")},
			want: nil,
		},
		{
			name: "two stays leave a one-night hole between them",
			in:   []Span{span("2026-03-05", "2026-03-10"), span("2026-03-11", "2026-03-15")},
			want: []string{"2026-03-01..2026-03-05", "2026-03-10..2026-03-11", "2026-03-15..2026-03-31"},
		},
		{
			name: "stays that meet end to end leave no hole",
			in:   []Span{span("2026-03-05", "2026-03-10"), span("2026-03-10", "2026-03-15")},
			want: []string{"2026-03-01..2026-03-05", "2026-03-15..2026-03-31"},
		},
		{
			name: "a stay outside the window does not count",
			in:   []Span{span("2026-01-01", "2026-02-01")},
			want: []string{"2026-03-01..2026-03-31"},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := InvertSpans(c.in, window)
			if len(got) != len(c.want) {
				t.Fatalf("got %v, want %v", describeAll(got), c.want)
			}
			for i := range c.want {
				if describe(got[i]) != c.want[i] {
					t.Errorf("gap %d = %s, want %s", i, describe(got[i]), c.want[i])
				}
			}
		})
	}

	if got := InvertSpans(nil, Span{}); got != nil {
		t.Errorf("inverting into an empty window gave %v", describeAll(got))
	}
}

func TestJoin(t *testing.T) {
	cases := []struct {
		name string
		a, b Span
		want string // "" means they cannot be joined
	}{
		{name: "overlapping", a: span("2026-03-01", "2026-03-07"), b: span("2026-03-05", "2026-03-09"), want: "2026-03-01..2026-03-09"},
		{name: "touching", a: span("2026-03-01", "2026-03-05"), b: span("2026-03-05", "2026-03-09"), want: "2026-03-01..2026-03-09"},
		{name: "a night apart", a: span("2026-03-01", "2026-03-05"), b: span("2026-03-06", "2026-03-09"), want: ""},
		{name: "one inside the other", a: span("2026-03-01", "2026-03-20"), b: span("2026-03-05", "2026-03-09"), want: "2026-03-01..2026-03-20"},
		{name: "an empty span joined to a real one gives the real one", a: span("2026-03-10", "2026-03-10"), b: span("2026-03-05", "2026-03-09"), want: "2026-03-05..2026-03-09"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := c.a.Join(c.b)
			if c.want == "" {
				if ok {
					t.Fatalf("Join gave %s, want a refusal", describe(got))
				}
				return
			}
			if !ok {
				t.Fatal("Join refused")
			}
			if describe(got) != c.want {
				t.Errorf("Join = %s, want %s", describe(got), c.want)
			}
		})
	}
	if _, ok := (Span{}).Join(Span{}); ok {
		t.Error("two empty spans joined into something")
	}
}

func TestSortSpans(t *testing.T) {
	spans := []Span{
		span("2026-03-10", "2026-03-20"),
		span("2026-03-01", "2026-03-05"),
		span("2026-03-10", "2026-03-12"),
	}
	SortSpans(spans)
	want := []string{"2026-03-01..2026-03-05", "2026-03-10..2026-03-12", "2026-03-10..2026-03-20"}
	for i := range want {
		if describe(spans[i]) != want[i] {
			t.Errorf("span %d = %s, want %s", i, describe(spans[i]), want[i])
		}
	}
}

func describe(s Span) string { return s.From.String() + ".." + s.To.String() }

func describeAll(spans []Span) []string {
	out := make([]string, 0, len(spans))
	for _, s := range spans {
		out = append(out, describe(s))
	}
	return out
}

func joinLines(lines []string) string { return strings.Join(lines, "\n") }
