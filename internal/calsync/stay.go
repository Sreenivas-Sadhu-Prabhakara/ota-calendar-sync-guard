package calsync

import (
	"fmt"
	"sort"
	"strings"
)

// A Source says which file and which line of it a stay came from, so every
// figure on screen can be traced back to a line the owner can open in a text
// editor.
type Source struct {
	File string `json:"file"`
	Line int    `json:"line"`
}

// Where reads as "booking.ics line 42", and as nothing at all when neither
// part is known, so a message built from it does not end up saying "line 0".
func (s Source) Where() string {
	switch {
	case s.File == "" && s.Line == 0:
		return ""
	case s.File == "":
		return fmt.Sprintf("line %d", s.Line)
	case s.Line == 0:
		return s.File
	default:
		return fmt.Sprintf("%s line %d", s.File, s.Line)
	}
}

// A Stay is one booking as a channel reported it: a room taken for a run of
// nights.
type Stay struct {
	Room    string   `json:"room"`
	Channel string   `json:"channel"`
	Arrive  Date     `json:"arrive"`
	Depart  Date     `json:"depart"`
	UID     string   `json:"uid"`
	Label   string   `json:"label"`
	Source  Source   `json:"source"`
	Notes   []string `json:"notes,omitempty"`
}

// Span is the stay as an interval of nights.
func (s Stay) Span() Span { return Span{From: s.Arrive, To: s.Depart} }

// Nights is how many nights the stay holds the room.
func (s Stay) Nights() int { return s.Span().Nights() }

// Key identifies the same booking seen twice. A channel re-exporting its feed
// repeats its own UIDs, so this is what lets a repeated line be dropped
// instead of counted as a clash with itself.
func (s Stay) Key() string {
	return strings.ToLower(s.Channel) + "\x00" + strings.ToLower(s.Room) + "\x00" + s.UID
}

// Describe is the one-line form used in a report and a CSV.
func (s Stay) Describe() string {
	nights := "night"
	if s.Nights() != 1 {
		nights = "nights"
	}
	out := fmt.Sprintf("%s: %s to %s (%d %s)", s.Channel, s.Arrive.Pretty(), s.Depart.Pretty(), s.Nights(), nights)
	if s.Label != "" {
		out += " — " + s.Label
	}
	return out
}

// SortStays orders stays by room, then arrival, then departure, then channel,
// which is the order a report and a CSV read in and is stable between runs.
func SortStays(stays []Stay) {
	sort.SliceStable(stays, func(i, j int) bool {
		a, b := stays[i], stays[j]
		if a.Room != b.Room {
			return a.Room < b.Room
		}
		if c := a.Arrive.Compare(b.Arrive); c != 0 {
			return c < 0
		}
		if c := a.Depart.Compare(b.Depart); c != 0 {
			return c < 0
		}
		return a.Channel < b.Channel
	})
}

// StaysByRoom groups stays by room name and returns the room names in order,
// so a caller walks rooms the same way every time.
func StaysByRoom(stays []Stay) ([]string, map[string][]Stay) {
	byRoom := map[string][]Stay{}
	for _, stay := range stays {
		byRoom[stay.Room] = append(byRoom[stay.Room], stay)
	}
	rooms := make([]string, 0, len(byRoom))
	for room := range byRoom {
		rooms = append(rooms, room)
		SortStays(byRoom[room])
	}
	sort.Strings(rooms)
	return rooms, byRoom
}

// Dedupe drops a stay whose channel, room and UID have already been seen, and
// says which ones it dropped.
//
// The same booking appearing twice in one channel's file is a re-export
// artefact, not a double booking, and reporting it as a clash would teach the
// owner to ignore the alarm.
func Dedupe(stays []Stay) ([]Stay, []Issue) {
	seen := map[string]Source{}
	out := make([]Stay, 0, len(stays))
	var dropped []Issue
	for _, stay := range stays {
		if stay.UID == "" {
			out = append(out, stay)
			continue
		}
		if first, ok := seen[stay.Key()]; ok {
			dropped = append(dropped, Issue{
				File: stay.Source.File,
				Line: stay.Source.Line,
				Text: fmt.Sprintf("the same booking (%s) is already in this file at %s, so this copy was ignored", stay.UID, first.Where()),
				Kind: IssueDuplicate,
			})
			continue
		}
		seen[stay.Key()] = stay.Source
		out = append(out, stay)
	}
	return out, dropped
}
