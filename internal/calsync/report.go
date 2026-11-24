package calsync

import (
	"fmt"
	"sort"
	"strings"
)

// A FeedInput is one registered calendar file as the program outside managed
// to read it.
//
// Reading files is not this package's business, so the caller does the opening
// and the parsing and hands the result in. That keeps every rule below
// testable without a disk.
type FeedInput struct {
	Ref FeedRef
	// Feed is the parse result. It is still useful when Err is set, because a
	// file can fail as a whole and still have told us its name.
	Feed Feed
	// Err is why the file could not be used at all: it was missing, it was not
	// readable, or it was not a calendar.
	Err string
	// AgeDays is how old the file is, and Dated says whether that is known.
	AgeDays int
	Dated   bool
}

// A FeedStatus is one row of the feed list on screen.
type FeedStatus struct {
	FeedRef
	Name    string  `json:"name"`
	Read    bool    `json:"read"`
	Error   string  `json:"error,omitempty"`
	Events  int     `json:"events"`
	Stays   int     `json:"stays"`
	Nights  int     `json:"nights"`
	Issues  []Issue `json:"issues"`
	Serious int     `json:"serious"`
	AgeDays int     `json:"ageDays"`
	Dated   bool    `json:"dated"`
	Stale   bool    `json:"stale"`
}

// A RoomReport is one room's availability once every channel has been read.
type RoomReport struct {
	Room      string   `json:"room"`
	Channels  []string `json:"channels"`
	Stays     []Stay   `json:"stays"`
	Blocks    []Block  `json:"blocks"`
	Gaps      []Span   `json:"gaps"`
	ShortGaps []Span   `json:"shortGaps"`
	Nights    int      `json:"nights"`
	Conflicts int      `json:"conflicts"`
	Oversold  int      `json:"oversold"`
	Feeds     int      `json:"feeds"`
}

// Totals are the figures across the whole property.
type Totals struct {
	Rooms          int `json:"rooms"`
	Channels       int `json:"channels"`
	Feeds          int `json:"feeds"`
	FeedsRead      int `json:"feedsRead"`
	FeedsFailed    int `json:"feedsFailed"`
	StaleFeeds     int `json:"staleFeeds"`
	Events         int `json:"events"`
	Stays          int `json:"stays"`
	BlockedNights  int `json:"blockedNights"`
	Conflicts      int `json:"conflicts"`
	LiveConflicts  int `json:"liveConflicts"`
	CrossConflicts int `json:"crossConflicts"`
	// DoubleBookedNights is the headline figure and counts only nights from
	// the run date onwards, so it agrees with the verdict beside it.
	DoubleBookedNights int `json:"doubleBookedNights"`
	// PastDoubleBookedNights is what already went wrong and cannot be undone.
	// It is kept separate rather than dropped, so nothing is hidden.
	PastDoubleBookedNights int `json:"pastDoubleBookedNights"`
	Turnarounds            int `json:"turnarounds"`
	Issues                 int `json:"issues"`
	Serious                int `json:"serious"`
	Unwatched              int `json:"unwatched"`
}

// A Report is one run of the guard.
type Report struct {
	AsOf        Date         `json:"asOf"`
	Window      Span         `json:"window"`
	Property    string       `json:"property"`
	Feeds       []FeedStatus `json:"feeds"`
	Rooms       []RoomReport `json:"rooms"`
	Conflicts   []Conflict   `json:"conflicts"`
	Turnarounds []Turnaround `json:"turnarounds"`
	Issues      []Issue      `json:"issues"`
	Unwatched   []Unwatched  `json:"unwatched"`
	Totals      Totals       `json:"totals"`
	Verdict     string       `json:"verdict"`
}

// Build assembles the whole report from the files the caller managed to read.
//
// Conflicts are looked for across every stay, not only those in the window: a
// double booking next spring is still a double booking, and the window is only
// about which nights are worth writing into a calendar to import. Blocks, on
// the other hand, are clipped to the window and never start before asOf,
// because pushing last year's bookings back to a channel does nothing but make
// the file bigger.
func Build(book *Book, inputs []FeedInput, asOf Date) Report {
	if asOf.IsZero() {
		asOf = Today()
	}
	settings := book.Settings
	if settings.WindowDays <= 0 {
		settings.WindowDays = DefaultWindowDays
	}
	window := Span{From: asOf, To: asOf.AddDays(settings.WindowDays)}

	report := Report{
		AsOf:        asOf,
		Window:      window,
		Property:    settings.Property,
		Feeds:       []FeedStatus{},
		Rooms:       []RoomReport{},
		Conflicts:   []Conflict{},
		Turnarounds: []Turnaround{},
		Issues:      []Issue{},
		Unwatched:   book.Unwatched(),
	}

	var stays []Stay
	for _, input := range inputs {
		status := FeedStatus{
			FeedRef: input.Ref,
			Name:    input.Feed.Name,
			Read:    input.Err == "",
			Error:   input.Err,
			Events:  input.Feed.Events,
			Issues:  input.Feed.Issues,
			AgeDays: input.AgeDays,
			Dated:   input.Dated,
		}
		if status.Issues == nil {
			status.Issues = []Issue{}
		}
		status.Stale = input.Dated && input.AgeDays > settings.StaleDays
		if status.Error != "" {
			// A file that could not be read at all is the loudest thing here:
			// its channel's bookings are simply absent from every figure
			// below, so it is reported as a problem of its own.
			status.Issues = append(status.Issues, Issue{File: input.Ref.Path, Kind: IssueFeed, Text: input.Err})
		}
		for _, stay := range input.Feed.Stays {
			status.Nights += stay.Nights()
		}
		status.Stays = len(input.Feed.Stays)
		status.Serious = countSerious(status.Issues)
		report.Feeds = append(report.Feeds, status)

		stays = append(stays, input.Feed.Stays...)
		report.Issues = append(report.Issues, status.Issues...)
	}

	// The same booking can arrive twice — one channel's file registered twice,
	// or a feed that repeats its own events. Dropping those before anything
	// else is counted stops the tool reporting a booking as clashing with
	// itself, which would teach the owner to ignore the alarm.
	stays, duplicates := Dedupe(stays)
	report.Issues = append(report.Issues, duplicates...)

	report.Conflicts = FindConflicts(stays, asOf)
	report.Turnarounds = FindTurnarounds(stays, asOf)

	rooms, byRoom := StaysByRoom(stays)
	// Rooms the owner has set up are shown even when no stay landed in them,
	// because an empty room may mean an empty calendar or a file that failed.
	for _, room := range book.Rooms {
		if _, ok := byRoom[room.Name]; !ok {
			rooms = append(rooms, room.Name)
			byRoom[room.Name] = nil
		}
	}
	sort.Strings(rooms)

	for _, room := range rooms {
		roomStays := byRoom[room]
		blocks := BuildBlocks(roomStays, "", window)
		gaps := FreeGaps(blocks, window)
		roomReport := RoomReport{
			Room:      room,
			Channels:  Channels(roomStays),
			Stays:     roomStays,
			Blocks:    blocks,
			Gaps:      gaps,
			ShortGaps: shortGaps(gaps, settings.ShortGapNights),
			Nights:    BlockedNights(blocks),
			Oversold:  DoubleBookedNights(roomStays, asOf),
			Feeds:     countFeeds(book, room),
		}
		if roomReport.Stays == nil {
			roomReport.Stays = []Stay{}
		}
		for _, conflict := range report.Conflicts {
			if conflict.Room == room {
				roomReport.Conflicts++
			}
		}
		report.Rooms = append(report.Rooms, roomReport)
	}

	report.Totals = tally(book, report, stays)
	report.Verdict = verdict(report.Totals)
	sortIssues(report.Issues)
	return report
}

// AllStays is every stay in the report, in reading order. The CSV export and
// the calendar grid both want this.
func (r Report) AllStays() []Stay {
	out := []Stay{}
	for _, room := range r.Rooms {
		out = append(out, room.Stays...)
	}
	return out
}

// RoomNamed finds one room's part of the report.
func (r Report) RoomNamed(name string) *RoomReport {
	for i := range r.Rooms {
		if strings.EqualFold(r.Rooms[i].Room, name) {
			return &r.Rooms[i]
		}
	}
	return nil
}

// ConflictsFor is the clashes in one room, for the panel under that room.
func (r Report) ConflictsFor(room string) []Conflict {
	out := []Conflict{}
	for _, conflict := range r.Conflicts {
		if strings.EqualFold(conflict.Room, room) {
			out = append(out, conflict)
		}
	}
	return out
}

func tally(book *Book, report Report, stays []Stay) Totals {
	totals := Totals{
		Rooms:     len(book.Rooms),
		Channels:  len(book.Channels),
		Feeds:     len(report.Feeds),
		Unwatched: len(report.Unwatched),
		Stays:     len(stays),
	}
	for _, feed := range report.Feeds {
		if feed.Read {
			totals.FeedsRead++
		} else {
			totals.FeedsFailed++
		}
		if feed.Stale {
			totals.StaleFeeds++
		}
		totals.Events += feed.Events
	}
	for _, room := range report.Rooms {
		totals.BlockedNights += room.Nights
	}
	for _, conflict := range report.Conflicts {
		totals.Conflicts++
		if !conflict.Past {
			totals.LiveConflicts++
		}
		if conflict.Cross {
			totals.CrossConflicts++
		}
	}
	totals.DoubleBookedNights = DoubleBookedNights(stays, report.AsOf)
	totals.PastDoubleBookedNights = DoubleBookedNights(stays, Date{}) - totals.DoubleBookedNights
	totals.Turnarounds = len(report.Turnarounds)
	totals.Issues = len(report.Issues)
	totals.Serious = countSerious(report.Issues)
	return totals
}

// verdict is the sentence under the headline figure. It says what is true,
// including when what is true is "this check cannot see enough to say".
func verdict(t Totals) string {
	switch {
	case t.Feeds == 0:
		return "No calendar files are registered yet, so nothing has been checked. Download the .ics export from each channel and point this tool at the files."
	case t.FeedsRead == 0:
		return "Not one of the registered files could be read, so nothing has been checked."
	case t.LiveConflicts > 0 && t.CrossConflicts > 0:
		return fmt.Sprintf("%s double-booked across channels. Cancel or move one booking in each clash below, then re-import the blocked dates everywhere.", plural(t.DoubleBookedNights, "night", "nights"))
	case t.LiveConflicts > 0:
		return fmt.Sprintf("%s sold twice inside a single channel's own calendar, which is usually a stale export rather than two real guests. Check the clashes below before cancelling anything.", plural(t.DoubleBookedNights, "night is", "nights are"))
	case t.FeedsFailed > 0:
		return fmt.Sprintf("No clash ahead in what could be read, but %s could not be read at all, so those channels' bookings are missing from this check.", plural(t.FeedsFailed, "file", "files"))
	case t.PastDoubleBookedNights > 0:
		return fmt.Sprintf("Nothing ahead is double-booked. %s already went double-booked in the past and cannot be undone; the clashes are listed below, marked past.",
			plural(t.PastDoubleBookedNights, "night", "nights"))
	case t.Unwatched > 0:
		return fmt.Sprintf("No clash found. %s of room and channel still has no calendar file, so bookings there are invisible to this check.", plural(t.Unwatched, "pairing", "pairings"))
	case t.StaleFeeds > 0:
		return fmt.Sprintf("No clash found in the files as they stand, but %s older than the age you set. Download them again before relying on this.", plural(t.StaleFeeds, "file is", "files are"))
	default:
		return "No clash found. Every registered calendar was read and no night ahead is sold twice."
	}
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

func shortGaps(gaps []Span, threshold int) []Span {
	out := []Span{}
	if threshold <= 0 {
		return out
	}
	for _, gap := range gaps {
		if nights := gap.Nights(); nights > 0 && nights <= threshold {
			out = append(out, gap)
		}
	}
	return out
}

func countFeeds(book *Book, room string) int {
	n := 0
	for _, feed := range book.Feeds {
		if strings.EqualFold(feed.Room, room) {
			n++
		}
	}
	return n
}

func countSerious(issues []Issue) int {
	n := 0
	for _, issue := range issues {
		if issue.Kind.Serious() {
			n++
		}
	}
	return n
}

// sortIssues puts the problems that may hide a booking first, then reads down
// the files by line.
func sortIssues(issues []Issue) {
	rank := map[IssueKind]int{IssueFeed: 0, IssueBroken: 1, IssueOdd: 2, IssueAssumed: 3, IssueRepeat: 4, IssueDuplicate: 5, IssueIgnored: 6}
	sort.SliceStable(issues, func(i, j int) bool {
		if rank[issues[i].Kind] != rank[issues[j].Kind] {
			return rank[issues[i].Kind] < rank[issues[j].Kind]
		}
		if issues[i].File != issues[j].File {
			return issues[i].File < issues[j].File
		}
		return issues[i].Line < issues[j].Line
	})
}
