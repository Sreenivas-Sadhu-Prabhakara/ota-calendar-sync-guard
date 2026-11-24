package calsync

import (
	"strings"
	"testing"
)

// booking is shorthand for a stay in the tables below.
func booking(channel, room, arrive, depart string) Stay {
	return Stay{
		Room:    room,
		Channel: channel,
		Arrive:  MustDate(arrive),
		Depart:  MustDate(depart),
		UID:     channel + "-" + room + "-" + arrive,
		Source:  Source{File: strings.ToLower(channel) + ".ics", Line: 3},
	}
}

const runOn = "2026-03-01" // the date every report below is run for

// TestFindConflictsAtTheBoundary is the same boundary as the Span table, now
// through the whole conflict finder: the pair a homestay actually loses its
// rating over, and the pair that only looks like one.
func TestFindConflictsAtTheBoundary(t *testing.T) {
	cases := []struct {
		name       string
		stays      []Stay
		want       int
		wantNights string
		wantCross  bool
	}{
		{
			name: "checkout the 10th, check-in the 10th: a turnaround, not a clash",
			stays: []Stay{
				booking("Booking.com", "Garden Room", "2026-03-07", "2026-03-10"),
				booking("Airbnb", "Garden Room", "2026-03-10", "2026-03-13"),
			},
			want: 0,
		},
		{
			name: "the same two feeds read in the other order: still not a clash",
			stays: []Stay{
				booking("Airbnb", "Garden Room", "2026-03-10", "2026-03-13"),
				booking("Booking.com", "Garden Room", "2026-03-07", "2026-03-10"),
			},
			want: 0,
		},
		{
			name: "checkout the 11th, check-in the 10th: the night of the 10th sold twice",
			stays: []Stay{
				booking("Booking.com", "Garden Room", "2026-03-07", "2026-03-11"),
				booking("Airbnb", "Garden Room", "2026-03-10", "2026-03-13"),
			},
			want: 1, wantNights: "2026-03-10..2026-03-11", wantCross: true,
		},
		{
			name: "the same two feeds read in the other order: the same clash",
			stays: []Stay{
				booking("Airbnb", "Garden Room", "2026-03-10", "2026-03-13"),
				booking("Booking.com", "Garden Room", "2026-03-07", "2026-03-11"),
			},
			want: 1, wantNights: "2026-03-10..2026-03-11", wantCross: true,
		},
		{
			name: "two one-night stays on the same night",
			stays: []Stay{
				booking("Agoda", "Garden Room", "2026-03-10", "2026-03-11"),
				booking("Airbnb", "Garden Room", "2026-03-10", "2026-03-11"),
			},
			want: 1, wantNights: "2026-03-10..2026-03-11", wantCross: true,
		},
		{
			name: "two one-night stays back to back",
			stays: []Stay{
				booking("Agoda", "Garden Room", "2026-03-10", "2026-03-11"),
				booking("Airbnb", "Garden Room", "2026-03-11", "2026-03-12"),
			},
			want: 0,
		},
		{
			name: "a multi-night overlap",
			stays: []Stay{
				booking("Booking.com", "Garden Room", "2026-03-01", "2026-03-10"),
				booking("Airbnb", "Garden Room", "2026-03-07", "2026-03-20"),
			},
			want: 1, wantNights: "2026-03-07..2026-03-10", wantCross: true,
		},
		{
			name: "one stay swallowed by another",
			stays: []Stay{
				booking("Booking.com", "Garden Room", "2026-03-01", "2026-03-20"),
				booking("Airbnb", "Garden Room", "2026-03-07", "2026-03-10"),
			},
			want: 1, wantNights: "2026-03-07..2026-03-10", wantCross: true,
		},
		{
			name: "adjacent long stays",
			stays: []Stay{
				booking("Booking.com", "Garden Room", "2026-03-01", "2026-03-10"),
				booking("Airbnb", "Garden Room", "2026-03-10", "2026-03-20"),
			},
			want: 0,
		},
		{
			name: "the same nights in two different rooms is a property doing business",
			stays: []Stay{
				booking("Booking.com", "Garden Room", "2026-03-10", "2026-03-13"),
				booking("Airbnb", "Hill Cottage", "2026-03-10", "2026-03-13"),
			},
			want: 0,
		},
		{
			name: "a clash inside one channel's own calendar is found too, and marked as not crossing channels",
			stays: []Stay{
				booking("Booking.com", "Garden Room", "2026-03-10", "2026-03-13"),
				booking("Booking.com", "Garden Room", "2026-03-12", "2026-03-15"),
			},
			want: 1, wantNights: "2026-03-12..2026-03-13", wantCross: false,
		},
		{
			name: "a leap day sold twice",
			stays: []Stay{
				booking("Agoda", "Garden Room", "2028-02-25", "2028-03-01"),
				booking("Airbnb", "Garden Room", "2028-02-29", "2028-03-04"),
			},
			want: 1, wantNights: "2028-02-29..2028-03-01", wantCross: true,
		},
		{
			name: "a new year's eve sold twice",
			stays: []Stay{
				booking("Agoda", "Garden Room", "2026-12-28", "2027-01-02"),
				booking("Airbnb", "Garden Room", "2026-12-31", "2027-01-04"),
			},
			want: 1, wantNights: "2026-12-31..2027-01-02", wantCross: true,
		},
		{
			name:  "one booking on its own",
			stays: []Stay{booking("Agoda", "Garden Room", "2026-03-10", "2026-03-13")},
			want:  0,
		},
		{
			name:  "nothing at all",
			stays: nil,
			want:  0,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := FindConflicts(c.stays, MustDate(runOn))
			if len(got) != c.want {
				t.Fatalf("found %d clashes, want %d: %v", len(got), c.want, describeConflicts(got))
			}
			if c.want == 0 {
				return
			}
			if describe(got[0].Nights) != c.wantNights {
				t.Errorf("the clashing nights are %s, want %s", describe(got[0].Nights), c.wantNights)
			}
			if got[0].Cross != c.wantCross {
				t.Errorf("crossing channels = %v, want %v", got[0].Cross, c.wantCross)
			}
			if got[0].Past {
				t.Error("a clash in the future is marked as past")
			}
			if got[0].Count() != got[0].Nights.Nights() {
				t.Error("Count disagrees with the clashing span")
			}
			if got[0].Room != c.stays[0].Room {
				t.Errorf("the clash is attributed to room %q", got[0].Room)
			}
		})
	}
}

func TestFindConflictsThreeDeep(t *testing.T) {
	// Three channels all sold the night of the 10th. That is three clashing
	// pairs but only one night that is actually oversold, and the owner acts
	// on the night.
	stays := []Stay{
		booking("Booking.com", "Garden Room", "2026-03-08", "2026-03-11"),
		booking("Airbnb", "Garden Room", "2026-03-10", "2026-03-12"),
		booking("Agoda", "Garden Room", "2026-03-10", "2026-03-13"),
	}
	conflicts := FindConflicts(stays, MustDate(runOn))
	if len(conflicts) != 3 {
		t.Fatalf("found %d pairs, want 3: %v", len(conflicts), describeConflicts(conflicts))
	}
	if got := DoubleBookedNights(stays, Date{}); got != 2 {
		// The 10th is sold three times and the 11th twice (Airbnb and Agoda).
		t.Errorf("DoubleBookedNights = %d, want 2", got)
	}
	for _, conflict := range conflicts {
		if !conflict.Cross {
			t.Errorf("%s should be marked as crossing channels", conflict.Describe())
		}
	}
}

func TestFindConflictsOrdersByFirstClashingNight(t *testing.T) {
	stays := []Stay{
		booking("Agoda", "Hill Cottage", "2026-06-01", "2026-06-05"),
		booking("Airbnb", "Hill Cottage", "2026-06-03", "2026-06-07"),
		booking("Agoda", "Garden Room", "2026-04-01", "2026-04-05"),
		booking("Airbnb", "Garden Room", "2026-04-02", "2026-04-04"),
	}
	conflicts := FindConflicts(stays, MustDate(runOn))
	if len(conflicts) != 2 {
		t.Fatalf("found %d clashes, want 2", len(conflicts))
	}
	if conflicts[0].Room != "Garden Room" || conflicts[1].Room != "Hill Cottage" {
		t.Errorf("clashes came back as %v; the earliest clashing night should be first", describeConflicts(conflicts))
	}
}

func TestFindConflictsMarksPastOnes(t *testing.T) {
	asOf := MustDate("2026-06-01")
	stays := []Stay{
		booking("Agoda", "Garden Room", "2026-01-01", "2026-01-05"),
		booking("Airbnb", "Garden Room", "2026-01-03", "2026-01-07"),
		booking("Agoda", "Hill Cottage", "2026-07-01", "2026-07-05"),
		booking("Airbnb", "Hill Cottage", "2026-07-03", "2026-07-07"),
	}
	conflicts := FindConflicts(stays, asOf)
	if len(conflicts) != 2 {
		t.Fatalf("found %d clashes, want 2", len(conflicts))
	}
	if !conflicts[0].Past {
		t.Error("January's clash is not marked as past, when the report is run in June")
	}
	if conflicts[1].Past {
		t.Error("July's clash is marked as past")
	}
}

func TestFindConflictsOngoingClashIsNotPast(t *testing.T) {
	// A clash whose last night is tonight still needs acting on today.
	asOf := MustDate("2026-06-10")
	stays := []Stay{
		booking("Agoda", "Garden Room", "2026-06-08", "2026-06-12"),
		booking("Airbnb", "Garden Room", "2026-06-09", "2026-06-11"),
	}
	conflicts := FindConflicts(stays, asOf)
	if len(conflicts) != 1 {
		t.Fatalf("found %d clashes", len(conflicts))
	}
	if conflicts[0].Past {
		t.Errorf("a clash running to %s is marked as past on %s", conflicts[0].Nights.To, asOf)
	}
}

func TestFindConflictsIgnoresStaysOfNoNights(t *testing.T) {
	stays := []Stay{
		booking("Agoda", "Garden Room", "2026-03-10", "2026-03-13"),
		{Room: "Garden Room", Channel: "Airbnb", Arrive: MustDate("2026-03-11"), Depart: MustDate("2026-03-11")},
	}
	if got := FindConflicts(stays, MustDate(runOn)); len(got) != 0 {
		t.Fatalf("a stay of no nights clashed with something: %v", describeConflicts(got))
	}
}

func TestFindConflictsScalesWithoutMissingAny(t *testing.T) {
	// The search breaks out of the inner loop as soon as the arrivals have
	// run past this stay's departure, which only works because the stays are
	// sorted. A long run of back-to-back bookings with one deliberate clash
	// at the end proves the shortcut does not skip it.
	var stays []Stay
	day := MustDate("2026-01-01")
	for i := 0; i < 200; i++ {
		stays = append(stays, Stay{
			Room: "Garden Room", Channel: "Booking.com", UID: day.String(),
			Arrive: day, Depart: day.AddDays(2),
		})
		day = day.AddDays(2)
	}
	clash := stays[150]
	stays = append(stays, Stay{
		Room: "Garden Room", Channel: "Airbnb", UID: "late",
		Arrive: clash.Arrive, Depart: clash.Depart,
	})

	conflicts := FindConflicts(stays, MustDate("2026-01-01"))
	if len(conflicts) != 1 {
		t.Fatalf("found %d clashes in 201 back-to-back bookings, want exactly the one planted: %v", len(conflicts), describeConflicts(conflicts))
	}
	if !conflicts[0].Cross {
		t.Error("the planted clash is not marked as crossing channels")
	}
	if got := DoubleBookedNights(stays, Date{}); got != 2 {
		t.Errorf("DoubleBookedNights = %d, want 2", got)
	}
}

func TestDoubleBookedNights(t *testing.T) {
	cases := []struct {
		name  string
		stays []Stay
		want  int
	}{
		{name: "nothing", stays: nil, want: 0},
		{
			name:  "one booking",
			stays: []Stay{booking("Agoda", "A", "2026-03-10", "2026-03-13")},
			want:  0,
		},
		{
			name: "a departure meeting an arrival sells no night twice",
			stays: []Stay{
				booking("Agoda", "A", "2026-03-07", "2026-03-10"),
				booking("Airbnb", "A", "2026-03-10", "2026-03-13"),
			},
			want: 0,
		},
		{
			name: "one night over",
			stays: []Stay{
				booking("Agoda", "A", "2026-03-07", "2026-03-11"),
				booking("Airbnb", "A", "2026-03-10", "2026-03-13"),
			},
			want: 1,
		},
		{
			name: "three nights over",
			stays: []Stay{
				booking("Agoda", "A", "2026-03-01", "2026-03-10"),
				booking("Airbnb", "A", "2026-03-07", "2026-03-20"),
			},
			want: 3,
		},
		{
			name: "three bookings over one night count that night once",
			stays: []Stay{
				booking("Agoda", "A", "2026-03-10", "2026-03-11"),
				booking("Airbnb", "A", "2026-03-10", "2026-03-11"),
				booking("Booking.com", "A", "2026-03-10", "2026-03-11"),
			},
			want: 1,
		},
		{
			name: "two separate clashes in one room add up",
			stays: []Stay{
				booking("Agoda", "A", "2026-03-01", "2026-03-05"),
				booking("Airbnb", "A", "2026-03-04", "2026-03-06"),
				booking("Agoda", "A", "2026-04-01", "2026-04-05"),
				booking("Airbnb", "A", "2026-04-02", "2026-04-04"),
			},
			want: 3,
		},
		{
			name: "two rooms are counted separately and added",
			stays: []Stay{
				booking("Agoda", "A", "2026-03-01", "2026-03-05"),
				booking("Airbnb", "A", "2026-03-04", "2026-03-06"),
				booking("Agoda", "B", "2026-03-01", "2026-03-05"),
				booking("Airbnb", "B", "2026-03-04", "2026-03-06"),
			},
			want: 2,
		},
		{
			name: "the same nights in different rooms are not oversold",
			stays: []Stay{
				booking("Agoda", "A", "2026-03-10", "2026-03-13"),
				booking("Airbnb", "B", "2026-03-10", "2026-03-13"),
			},
			want: 0,
		},
		{
			name: "identical bookings",
			stays: []Stay{
				booking("Agoda", "A", "2026-03-10", "2026-03-13"),
				booking("Airbnb", "A", "2026-03-10", "2026-03-13"),
			},
			want: 3,
		},
		{
			name: "a stay of no nights adds nothing",
			stays: []Stay{
				booking("Agoda", "A", "2026-03-10", "2026-03-13"),
				{Room: "A", Channel: "Airbnb", Arrive: MustDate("2026-03-11"), Depart: MustDate("2026-03-11")},
			},
			want: 0,
		},
		{
			name: "a corrupt far-future departure does not take all day to count",
			stays: []Stay{
				booking("Agoda", "A", "2026-03-10", "9999-12-31"),
				booking("Airbnb", "A", "2026-03-10", "2026-03-13"),
			},
			want: 3,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := DoubleBookedNights(c.stays, Date{}); got != c.want {
				t.Errorf("DoubleBookedNights = %d, want %d", got, c.want)
			}
		})
	}
}

// TestDoubleBookedNightsFromADate covers the cut-off that keeps the headline
// figure and the sentence beside it talking about the same thing.
func TestDoubleBookedNightsFromADate(t *testing.T) {
	stays := []Stay{
		// Three nights oversold in January, before the run date.
		booking("Agoda", "A", "2026-01-01", "2026-01-10"),
		booking("Airbnb", "A", "2026-01-07", "2026-01-20"),
		// Two nights oversold in July, after it.
		booking("Agoda", "A", "2026-07-01", "2026-07-05"),
		booking("Airbnb", "A", "2026-07-03", "2026-07-09"),
	}
	cases := []struct {
		name string
		from string
		want int
	}{
		{name: "no cut-off counts the lot", from: "", want: 5},
		{name: "from before everything", from: "2025-01-01", want: 5},
		{name: "from the run date, only what is ahead", from: "2026-06-01", want: 2},
		{name: "from inside the past clash, only its remainder", from: "2026-01-08", want: 4},
		{name: "from the last night of the past clash", from: "2026-01-09", want: 3},
		{name: "from the morning the past clash ends", from: "2026-01-10", want: 2},
		{name: "from inside the future clash", from: "2026-07-04", want: 1},
		{name: "from after everything", from: "2027-01-01", want: 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var from Date
			if c.from != "" {
				from = MustDate(c.from)
			}
			if got := DoubleBookedNights(stays, from); got != c.want {
				t.Errorf("DoubleBookedNights from %q = %d, want %d", c.from, got, c.want)
			}
		})
	}
}

func TestFindTurnarounds(t *testing.T) {
	cases := []struct {
		name      string
		stays     []Stay
		want      int
		wantOn    string
		wantCross bool
	}{
		{
			name: "a departure and an arrival on the same day",
			stays: []Stay{
				booking("Booking.com", "Garden Room", "2026-03-07", "2026-03-10"),
				booking("Airbnb", "Garden Room", "2026-03-10", "2026-03-13"),
			},
			want: 1, wantOn: "2026-03-10", wantCross: true,
		},
		{
			name: "the same channel either side",
			stays: []Stay{
				booking("Airbnb", "Garden Room", "2026-03-07", "2026-03-10"),
				booking("Airbnb", "Garden Room", "2026-03-10", "2026-03-13"),
			},
			want: 1, wantOn: "2026-03-10", wantCross: false,
		},
		{
			name: "a night between them is not a turnaround",
			stays: []Stay{
				booking("Booking.com", "Garden Room", "2026-03-07", "2026-03-10"),
				booking("Airbnb", "Garden Room", "2026-03-11", "2026-03-13"),
			},
			want: 0,
		},
		{
			name: "an overlap is a clash, not a turnaround",
			stays: []Stay{
				booking("Booking.com", "Garden Room", "2026-03-07", "2026-03-11"),
				booking("Airbnb", "Garden Room", "2026-03-10", "2026-03-13"),
			},
			want: 0,
		},
		{
			name: "a handover in a different room is its own turnaround",
			stays: []Stay{
				booking("Booking.com", "Garden Room", "2026-03-07", "2026-03-10"),
				booking("Airbnb", "Hill Cottage", "2026-03-10", "2026-03-13"),
			},
			want: 0,
		},
		{
			name: "two one-night stays back to back",
			stays: []Stay{
				booking("Agoda", "Garden Room", "2026-03-10", "2026-03-11"),
				booking("Airbnb", "Garden Room", "2026-03-11", "2026-03-12"),
			},
			want: 1, wantOn: "2026-03-11", wantCross: true,
		},
		{
			name: "a handover that already happened is not on the roster",
			stays: []Stay{
				booking("Booking.com", "Garden Room", "2026-01-07", "2026-01-10"),
				booking("Airbnb", "Garden Room", "2026-01-10", "2026-01-13"),
			},
			want: 0,
		},
		{
			name: "a stay of no nights is not a handover",
			stays: []Stay{
				booking("Booking.com", "Garden Room", "2026-03-07", "2026-03-10"),
				{Room: "Garden Room", Channel: "Airbnb", Arrive: MustDate("2026-03-10"), Depart: MustDate("2026-03-10")},
			},
			want: 0,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := FindTurnarounds(c.stays, MustDate(runOn))
			if len(got) != c.want {
				t.Fatalf("found %d handovers, want %d: %+v", len(got), c.want, got)
			}
			if c.want == 0 {
				return
			}
			if got[0].On.String() != c.wantOn {
				t.Errorf("handover on %s, want %s", got[0].On, c.wantOn)
			}
			if got[0].Cross != c.wantCross {
				t.Errorf("crossing channels = %v, want %v", got[0].Cross, c.wantCross)
			}
			if !got[0].Out.Depart.Equal(got[0].In.Arrive) {
				t.Error("the two stays do not actually meet")
			}
		})
	}
}

func TestFindTurnaroundsAChainOfThree(t *testing.T) {
	stays := []Stay{
		booking("Booking.com", "Garden Room", "2026-03-07", "2026-03-10"),
		booking("Airbnb", "Garden Room", "2026-03-10", "2026-03-13"),
		booking("Agoda", "Garden Room", "2026-03-13", "2026-03-16"),
	}
	got := FindTurnarounds(stays, MustDate(runOn))
	if len(got) != 2 {
		t.Fatalf("found %d handovers, want 2: %+v", len(got), got)
	}
	if got[0].On.String() != "2026-03-10" || got[1].On.String() != "2026-03-13" {
		t.Errorf("handovers on %s and %s, want 10 then 13 March", got[0].On, got[1].On)
	}
	if FindConflicts(stays, MustDate(runOn)) != nil && len(FindConflicts(stays, MustDate(runOn))) != 0 {
		t.Error("a chain of back-to-back stays was reported as a clash")
	}
}

func TestConflictDescribe(t *testing.T) {
	cross := Conflict{
		Room:   "Garden Room",
		A:      booking("Booking.com", "Garden Room", "2026-03-07", "2026-03-11"),
		B:      booking("Airbnb", "Garden Room", "2026-03-10", "2026-03-13"),
		Nights: span("2026-03-10", "2026-03-11"),
		Cross:  true,
	}
	got := cross.Describe()
	// One sentence has to carry the lot: the room, how many nights, from when,
	// and both sides with their dates.
	for _, want := range []string{"Garden Room", "1 night", "10 Mar 2026", "two channels", "Booking.com", "Airbnb", "7 Mar 2026 to 11 Mar 2026", "4 nights"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q does not mention %q", got, want)
		}
	}

	same := cross
	same.Cross = false
	same.Nights = span("2026-03-10", "2026-03-13")
	got = same.Describe()
	if !strings.Contains(got, "3 nights") || !strings.Contains(got, "the same channel") {
		t.Errorf("a clash inside one channel reads as %q", got)
	}
}

func TestFindConflictsFillsInTheSentence(t *testing.T) {
	conflicts := FindConflicts([]Stay{
		booking("Booking.com", "Garden Room", "2026-03-07", "2026-03-11"),
		booking("Airbnb", "Garden Room", "2026-03-10", "2026-03-13"),
	}, MustDate(runOn))
	if len(conflicts) != 1 {
		t.Fatalf("conflicts = %d", len(conflicts))
	}
	if conflicts[0].Text == "" {
		t.Fatal("the clash carries no sentence, so the screen would have to assemble its own")
	}
	if conflicts[0].Text != conflicts[0].Describe() {
		t.Errorf("the stored sentence and Describe() disagree:\n %q\n %q", conflicts[0].Text, conflicts[0].Describe())
	}
}

func TestStayDescribeAndNights(t *testing.T) {
	one := booking("Airbnb", "Garden Room", "2026-03-10", "2026-03-11")
	one.Label = "A. Nair"
	if got := one.Describe(); !strings.Contains(got, "1 night)") || !strings.Contains(got, "A. Nair") {
		t.Errorf("Describe = %q", got)
	}
	three := booking("Airbnb", "Garden Room", "2026-03-10", "2026-03-13")
	if got := three.Describe(); !strings.Contains(got, "3 nights)") {
		t.Errorf("Describe = %q", got)
	}
	if strings.Contains(three.Describe(), "—") {
		t.Error("a stay with no label still printed the separator")
	}
}

func TestSourceWhere(t *testing.T) {
	cases := []struct {
		in   Source
		want string
	}{
		{in: Source{File: "booking.ics", Line: 42}, want: "booking.ics line 42"},
		{in: Source{File: "booking.ics"}, want: "booking.ics"},
		{in: Source{Line: 42}, want: "line 42"},
		{in: Source{}, want: ""},
	}
	for _, c := range cases {
		t.Run(c.want, func(t *testing.T) {
			if got := c.in.Where(); got != c.want {
				t.Errorf("Where() = %q, want %q", got, c.want)
			}
		})
	}
}

func TestStaysByRoomIsStable(t *testing.T) {
	stays := []Stay{
		booking("Airbnb", "Hill Cottage", "2026-03-10", "2026-03-13"),
		booking("Agoda", "Garden Room", "2026-04-10", "2026-04-13"),
		booking("Airbnb", "Garden Room", "2026-03-10", "2026-03-13"),
	}
	rooms, byRoom := StaysByRoom(stays)
	if len(rooms) != 2 || rooms[0] != "Garden Room" || rooms[1] != "Hill Cottage" {
		t.Fatalf("rooms = %v, want them in name order", rooms)
	}
	garden := byRoom["Garden Room"]
	if len(garden) != 2 || garden[0].Arrive.String() != "2026-03-10" {
		t.Errorf("a room's stays are not in arrival order: %v", garden)
	}
}

func describeConflicts(conflicts []Conflict) []string {
	out := make([]string, 0, len(conflicts))
	for _, conflict := range conflicts {
		out = append(out, conflict.Describe())
	}
	return out
}
