package calsync

import (
	"fmt"
	"sort"
	"strings"
)

// A Conflict is two stays in the same room that were both sold the same
// night or nights. It is the thing this tool exists to find.
type Conflict struct {
	Room   string `json:"room"`
	A      Stay   `json:"a"`
	B      Stay   `json:"b"`
	Nights Span   `json:"nights"`
	// Cross is true when the two came from different channels, which is the
	// dangerous case: neither channel can see the other's booking. A clash
	// inside one channel is more often a stale export than a real
	// double booking.
	Cross bool `json:"crossChannel"`
	// Past is true when the clashing nights are already behind the date the
	// report was run for. Nothing can be done about those; they are kept so
	// the figure on screen is not quietly different from the list below it.
	Past bool `json:"past"`
	// Text is the whole clash in one sentence, filled in by the report.
	Text string `json:"text"`
}

// Count is how many nights the two stays both hold.
func (c Conflict) Count() int { return c.Nights.Nights() }

// Describe is the whole clash in one sentence. It is carried in the report so
// the screen and a copied-out line say the same thing, and so a reader who
// cannot scan a table across still gets the lot.
func (c Conflict) Describe() string {
	nights := "night"
	if c.Count() != 1 {
		nights = "nights"
	}
	scope := "two bookings on the same channel"
	if c.Cross {
		scope = "two channels"
	}
	return fmt.Sprintf("%s: %d %s from %s sold by %s — %s; %s",
		c.Room, c.Count(), nights, c.Nights.From.Pretty(), scope, c.A.Describe(), c.B.Describe())
}

// FindConflicts returns every pair of stays in the same room that share a
// night, earliest first.
//
// Stays that merely meet end to end are not conflicts, however tight the
// handover: a departure on the 10th and an arrival on the 10th are two guests
// and one night's work for the housekeeper, not one night sold twice. Those
// come back from FindTurnarounds instead.
//
// Pairs are compared within a room only. Two rooms booked for the same night
// is a property doing business.
func FindConflicts(stays []Stay, asOf Date) []Conflict {
	rooms, byRoom := StaysByRoom(stays)
	out := []Conflict{}

	for _, room := range rooms {
		roomStays := byRoom[room] // already sorted by arrival, then departure
		for i := range roomStays {
			for j := i + 1; j < len(roomStays); j++ {
				// Sorted by arrival, so once one arrives on or after this
				// one's departure, no later stay can overlap it either.
				if !roomStays[j].Arrive.Before(roomStays[i].Depart) {
					break
				}
				shared := roomStays[i].Span().Intersect(roomStays[j].Span())
				if shared.IsEmpty() {
					continue
				}
				clash := Conflict{
					Room:   room,
					A:      roomStays[i],
					B:      roomStays[j],
					Nights: shared,
					Cross:  !strings.EqualFold(strings.TrimSpace(roomStays[i].Channel), strings.TrimSpace(roomStays[j].Channel)),
					Past:   !asOf.IsZero() && !shared.To.After(asOf),
				}
				clash.Text = clash.Describe()
				out = append(out, clash)
			}
		}
	}

	sort.SliceStable(out, func(i, j int) bool {
		if c := out[i].Nights.From.Compare(out[j].Nights.From); c != 0 {
			return c < 0
		}
		return out[i].Room < out[j].Room
	})
	return out
}

// A Turnaround is a departure and an arrival in the same room on the same day.
//
// It is not a fault, which is the point of listing it: the half-open rule says
// these two stays do not clash, and an owner who sees them side by side can
// check that somebody is there to clean the room between the two.
type Turnaround struct {
	Room string `json:"room"`
	On   Date   `json:"on"`
	Out  Stay   `json:"out"`
	In   Stay   `json:"in"`
	// Cross is true when the two guests came through different channels, which
	// is the handover most likely to be missed.
	Cross bool `json:"crossChannel"`
}

// FindTurnarounds lists the same-day handovers from asOf onwards. Past ones
// are left out: a roster is only useful forwards.
func FindTurnarounds(stays []Stay, asOf Date) []Turnaround {
	rooms, byRoom := StaysByRoom(stays)
	out := []Turnaround{}

	for _, room := range rooms {
		roomStays := byRoom[room]
		for i := range roomStays {
			for j := range roomStays {
				if i == j {
					continue
				}
				leaving, arriving := roomStays[i], roomStays[j]
				if leaving.Span().IsEmpty() || arriving.Span().IsEmpty() {
					continue
				}
				if !leaving.Depart.Equal(arriving.Arrive) {
					continue
				}
				if !asOf.IsZero() && leaving.Depart.Before(asOf) {
					continue
				}
				out = append(out, Turnaround{
					Room:  room,
					On:    leaving.Depart,
					Out:   leaving,
					In:    arriving,
					Cross: !strings.EqualFold(strings.TrimSpace(leaving.Channel), strings.TrimSpace(arriving.Channel)),
				})
			}
		}
	}

	sort.SliceStable(out, func(i, j int) bool {
		if c := out[i].On.Compare(out[j].On); c != 0 {
			return c < 0
		}
		return out[i].Room < out[j].Room
	})
	return out
}

// DoubleBookedNights counts the room-nights that were sold more than once,
// from the given date onwards.
//
// It is not the sum of the conflicts' nights. Three stays over one night make
// three clashing pairs but only one night that is actually oversold, and the
// figure an owner acts on is the night.
//
// Nights before `from` are left out, because they cannot be acted on: those
// guests have already arrived or already not. Passing the zero date counts
// every night in the files. The figure on screen and the sentence beside it
// have to be measured the same way, or they read as a contradiction.
//
// It is worked out by sweeping the arrival and departure dates rather than by
// walking every night, so a file carrying a corrupt year cannot turn the sum
// into a long wait. Departures are applied before arrivals on the same date,
// which is the half-open rule again: a guest leaving on the 10th has already
// gone when the next one arrives that afternoon.
func DoubleBookedNights(stays []Stay, from Date) int {
	_, byRoom := StaysByRoom(stays)
	total := 0
	for _, roomStays := range byRoom {
		total += oversoldNights(roomStays, from)
	}
	return total
}

func oversoldNights(stays []Stay, from Date) int {
	type edge struct {
		at    Date
		delta int
	}
	edges := make([]edge, 0, 2*len(stays))
	for _, stay := range stays {
		span := stay.Span()
		if span.IsEmpty() {
			continue
		}
		if !from.IsZero() {
			if !span.To.After(from) {
				continue
			}
			span.From = Max(span.From, from)
		}
		edges = append(edges, edge{span.From, 1}, edge{span.To, -1})
	}
	sort.Slice(edges, func(i, j int) bool {
		if c := edges[i].at.Compare(edges[j].at); c != 0 {
			return c < 0
		}
		return edges[i].delta < edges[j].delta
	})

	nights, cover, i := 0, 0, 0
	for i < len(edges) {
		at := edges[i].at
		for i < len(edges) && edges[i].at.Equal(at) {
			cover += edges[i].delta
			i++
		}
		if cover >= 2 && i < len(edges) {
			nights += DaysBetween(at, edges[i].at)
		}
	}
	return nights
}
