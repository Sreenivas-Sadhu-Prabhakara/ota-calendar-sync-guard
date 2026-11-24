package calsync

import "sort"

// A Span is a run of nights, held half-open as [From, To).
//
// This one decision is the whole tool. A guest who arrives on the 10th and
// leaves on the 12th has the nights of the 10th and the 11th, and is gone
// before the night of the 12th. So From is the first night and To is the
// departure morning, which belongs to nobody.
//
// It follows that a departure on the 10th and an arrival on the 10th are not a
// clash: one guest leaves in the morning, the next arrives in the afternoon,
// and the housekeeper has the hours in between. That is a same-day
// turnaround, and it is normal trade. A departure on the 11th against an
// arrival on the 10th *is* a clash, because both parties were sold the night
// of the 10th.
//
// It is also exactly how iCalendar defines an all-day event's DTEND, so a
// channel's feed maps onto a Span with no fudging.
type Span struct {
	From Date `json:"from"`
	To   Date `json:"to"`
}

// Nights is how many nights the span covers, and is zero or negative for a
// span that covers none.
func (s Span) Nights() int { return DaysBetween(s.From, s.To) }

// IsEmpty reports a span that covers no night at all, because its departure is
// on or before its arrival.
//
// An empty span is the dangerous case for this tool: it blocks nothing and it
// clashes with nothing, so it would vanish from every report without a word.
// Every function below treats it as covering no night, and the reader refuses
// to produce one.
func (s Span) IsEmpty() bool { return !s.From.Before(s.To) }

// Overlaps reports whether the two spans share a night.
//
// Half-open means strict inequalities on both sides: touching ends do not
// overlap. Empty spans are excluded first, because the comparison alone would
// otherwise let a zero-night span fall inside a longer one.
func (s Span) Overlaps(o Span) bool {
	if s.IsEmpty() || o.IsEmpty() {
		return false
	}
	return s.From.Before(o.To) && o.From.Before(s.To)
}

// Intersect is the nights the two spans share, which is empty when they share
// none.
func (s Span) Intersect(o Span) Span {
	if !s.Overlaps(o) {
		return Span{}
	}
	return Span{From: Max(s.From, o.From), To: Min(s.To, o.To)}
}

// Touches reports two spans that meet end to end without sharing a night: the
// same-day turnaround. One departure date equals the other's arrival date.
func (s Span) Touches(o Span) bool {
	if s.IsEmpty() || o.IsEmpty() {
		return false
	}
	return s.To.Equal(o.From) || o.To.Equal(s.From)
}

// Contains reports whether a given night falls in the span. The departure
// date does not: nobody sleeps there.
func (s Span) Contains(d Date) bool {
	if s.IsEmpty() {
		return false
	}
	return !d.Before(s.From) && d.Before(s.To)
}

// Clip trims a span to a window, returning an empty span when the two do not
// meet. It is what keeps last year's bookings out of a feed pushed back to a
// channel.
func (s Span) Clip(window Span) Span {
	if window.IsEmpty() {
		return Span{}
	}
	return s.Intersect(window)
}

// Join merges two spans that overlap or meet end to end.
//
// Touching spans are joined on purpose. For the question "is this room free?"
// a departure and an arrival on the same date leave no sellable night between
// them, so one block of eight nights says the same thing as two blocks of four
// and makes a shorter calendar to import.
func (s Span) Join(o Span) (Span, bool) {
	switch {
	case s.IsEmpty():
		return o, !o.IsEmpty()
	case o.IsEmpty():
		return s, true
	case !s.Overlaps(o) && !s.Touches(o):
		return Span{}, false
	}
	return Span{From: Min(s.From, o.From), To: Max(s.To, o.To)}, true
}

// MergeSpans returns the given spans sorted and reduced to the fewest spans
// that cover the same nights. Empty spans are dropped.
func MergeSpans(spans []Span) []Span {
	kept := make([]Span, 0, len(spans))
	for _, span := range spans {
		if !span.IsEmpty() {
			kept = append(kept, span)
		}
	}
	SortSpans(kept)

	out := make([]Span, 0, len(kept))
	for _, span := range kept {
		if len(out) == 0 {
			out = append(out, span)
			continue
		}
		if joined, ok := out[len(out)-1].Join(span); ok {
			out[len(out)-1] = joined
			continue
		}
		out = append(out, span)
	}
	return out
}

// InvertSpans returns the free nights inside a window: the gaps left once the
// given spans are blocked out. The spans need not be sorted or merged.
func InvertSpans(spans []Span, window Span) []Span {
	if window.IsEmpty() {
		return nil
	}
	blocked := make([]Span, 0, len(spans))
	for _, span := range MergeSpans(spans) {
		if clipped := span.Clip(window); !clipped.IsEmpty() {
			blocked = append(blocked, clipped)
		}
	}

	out := []Span{}
	cursor := window.From
	for _, span := range blocked {
		if cursor.Before(span.From) {
			out = append(out, Span{From: cursor, To: span.From})
		}
		cursor = Max(cursor, span.To)
	}
	if cursor.Before(window.To) {
		out = append(out, Span{From: cursor, To: window.To})
	}
	return out
}

// SortSpans orders spans by arrival, then by departure, so a report reads down
// the calendar.
func SortSpans(spans []Span) {
	sort.SliceStable(spans, func(i, j int) bool {
		if c := spans[i].From.Compare(spans[j].From); c != 0 {
			return c < 0
		}
		return spans[i].To.Compare(spans[j].To) < 0
	})
}
