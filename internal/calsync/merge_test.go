package calsync

import (
	"strings"
	"testing"
)

var wholeOf2026 = Span{From: MustDate("2026-01-01"), To: MustDate("2027-01-01")}

func TestBuildBlocks(t *testing.T) {
	cases := []struct {
		name     string
		stays    []Stay
		exclude  string
		window   Span
		want     []string
		channels [][]string
	}{
		{
			name:     "one channel, one booking",
			stays:    []Stay{booking("Airbnb", "A", "2026-03-10", "2026-03-13")},
			window:   wholeOf2026,
			want:     []string{"2026-03-10..2026-03-13"},
			channels: [][]string{{"Airbnb"}},
		},
		{
			name: "two channels whose bookings meet end to end become one block",
			stays: []Stay{
				booking("Airbnb", "A", "2026-03-10", "2026-03-13"),
				booking("Agoda", "A", "2026-03-13", "2026-03-16"),
			},
			window:   wholeOf2026,
			want:     []string{"2026-03-10..2026-03-16"},
			channels: [][]string{{"Agoda", "Airbnb"}},
		},
		{
			name: "two channels that overlap become one block naming both",
			stays: []Stay{
				booking("Airbnb", "A", "2026-03-10", "2026-03-14"),
				booking("Agoda", "A", "2026-03-13", "2026-03-16"),
			},
			window:   wholeOf2026,
			want:     []string{"2026-03-10..2026-03-16"},
			channels: [][]string{{"Agoda", "Airbnb"}},
		},
		{
			name: "a night's gap keeps them apart",
			stays: []Stay{
				booking("Airbnb", "A", "2026-03-10", "2026-03-13"),
				booking("Agoda", "A", "2026-03-14", "2026-03-16"),
			},
			window:   wholeOf2026,
			want:     []string{"2026-03-10..2026-03-13", "2026-03-14..2026-03-16"},
			channels: [][]string{{"Airbnb"}, {"Agoda"}},
		},
		{
			name: "leaving a channel's own bookings out gives it exactly the gap it does not know about",
			stays: []Stay{
				booking("Airbnb", "A", "2026-03-10", "2026-03-13"),
				booking("Agoda", "A", "2026-04-01", "2026-04-03"),
			},
			exclude:  "Airbnb",
			window:   wholeOf2026,
			want:     []string{"2026-04-01..2026-04-03"},
			channels: [][]string{{"Agoda"}},
		},
		{
			name: "the channel to leave out is matched whatever its case",
			stays: []Stay{
				booking("Airbnb", "A", "2026-03-10", "2026-03-13"),
				booking("Agoda", "A", "2026-04-01", "2026-04-03"),
			},
			exclude:  "  airbnb  ",
			window:   wholeOf2026,
			want:     []string{"2026-04-01..2026-04-03"},
			channels: [][]string{{"Agoda"}},
		},
		{
			name: "leaving out the only channel leaves nothing to block",
			stays: []Stay{
				booking("Airbnb", "A", "2026-03-10", "2026-03-13"),
			},
			exclude: "Airbnb",
			window:  wholeOf2026,
			want:    nil,
		},
		{
			name: "a block is clipped to the window at both ends",
			stays: []Stay{
				booking("Airbnb", "A", "2025-12-28", "2026-01-04"),
				booking("Agoda", "A", "2026-12-28", "2027-01-04"),
			},
			window:   wholeOf2026,
			want:     []string{"2026-01-01..2026-01-04", "2026-12-28..2027-01-01"},
			channels: [][]string{{"Airbnb"}, {"Agoda"}},
		},
		{
			name: "a booking wholly outside the window is left out",
			stays: []Stay{
				booking("Airbnb", "A", "2025-03-10", "2025-03-13"),
				booking("Agoda", "A", "2026-03-10", "2026-03-13"),
			},
			window:   wholeOf2026,
			want:     []string{"2026-03-10..2026-03-13"},
			channels: [][]string{{"Agoda"}},
		},
		{
			name:   "nothing booked",
			stays:  nil,
			window: wholeOf2026,
			want:   nil,
		},
		{
			name:   "an empty window blocks nothing",
			stays:  []Stay{booking("Airbnb", "A", "2026-03-10", "2026-03-13")},
			window: Span{},
			want:   nil,
		},
		{
			name: "a stay of no nights blocks nothing",
			stays: []Stay{
				{Room: "A", Channel: "Airbnb", Arrive: MustDate("2026-03-10"), Depart: MustDate("2026-03-10")},
			},
			window: wholeOf2026,
			want:   nil,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			blocks := BuildBlocks(c.stays, c.exclude, c.window)
			if len(blocks) != len(c.want) {
				t.Fatalf("got %d blocks, want %d: %v", len(blocks), len(c.want), blockText(blocks))
			}
			for i := range c.want {
				if describe(blocks[i].Span) != c.want[i] {
					t.Errorf("block %d = %s, want %s", i, describe(blocks[i].Span), c.want[i])
				}
				if c.channels == nil {
					continue
				}
				if strings.Join(blocks[i].Channels, ",") != strings.Join(c.channels[i], ",") {
					t.Errorf("block %d was put there by %v, want %v", i, blocks[i].Channels, c.channels[i])
				}
			}
		})
	}
}

func TestBlockedNights(t *testing.T) {
	cases := []struct {
		name   string
		blocks []Block
		want   int
	}{
		{name: "nothing", want: 0},
		{name: "one block of three", blocks: []Block{{Span: span("2026-03-10", "2026-03-13")}}, want: 3},
		{
			name: "two blocks add up",
			blocks: []Block{
				{Span: span("2026-03-10", "2026-03-13")},
				{Span: span("2026-04-01", "2026-04-02")},
			},
			want: 4,
		},
		{
			name:   "a block of no nights counts nothing",
			blocks: []Block{{Span: span("2026-03-10", "2026-03-10")}},
			want:   0,
		},
		{
			name:   "a backwards block counts nothing rather than a negative",
			blocks: []Block{{Span: span("2026-03-20", "2026-03-10")}},
			want:   0,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := BlockedNights(c.blocks); got != c.want {
				t.Errorf("BlockedNights = %d, want %d", got, c.want)
			}
		})
	}
}

func TestFreeGaps(t *testing.T) {
	window := span("2026-03-01", "2026-04-01")
	blocks := []Block{
		{Span: span("2026-03-05", "2026-03-10")},
		{Span: span("2026-03-11", "2026-03-15")},
	}
	gaps := FreeGaps(blocks, window)
	want := []string{"2026-03-01..2026-03-05", "2026-03-10..2026-03-11", "2026-03-15..2026-04-01"}
	if len(gaps) != len(want) {
		t.Fatalf("got %v, want %v", describeAll(gaps), want)
	}
	for i := range want {
		if describe(gaps[i]) != want[i] {
			t.Errorf("gap %d = %s, want %s", i, describe(gaps[i]), want[i])
		}
	}
	// The hole between the two blocks is one night, which is the hardest night
	// to sell and the whole reason for showing gaps at all.
	if gaps[1].Nights() != 1 {
		t.Errorf("the middle gap is %d nights, want 1", gaps[1].Nights())
	}
}

func TestChannels(t *testing.T) {
	cases := []struct {
		name  string
		stays []Stay
		want  []string
	}{
		{name: "nothing", stays: nil, want: nil},
		{
			name: "in name order, each once",
			stays: []Stay{
				booking("Airbnb", "A", "2026-03-10", "2026-03-13"),
				booking("Agoda", "A", "2026-04-10", "2026-04-13"),
				booking("Airbnb", "A", "2026-05-10", "2026-05-13"),
			},
			want: []string{"Agoda", "Airbnb"},
		},
		{
			name: "the same channel spelled two ways counts once",
			stays: []Stay{
				booking("Airbnb", "A", "2026-03-10", "2026-03-13"),
				booking("airbnb", "A", "2026-04-10", "2026-04-13"),
			},
			want: []string{"Airbnb"},
		},
		{
			name: "a stay with no channel is skipped",
			stays: []Stay{
				{Room: "A", Channel: "   ", Arrive: MustDate("2026-03-10"), Depart: MustDate("2026-03-11")},
			},
			want: nil,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Channels(c.stays)
			if strings.Join(got, ",") != strings.Join(c.want, ",") {
				t.Errorf("Channels = %v, want %v", got, c.want)
			}
		})
	}
}

func TestFeedAge(t *testing.T) {
	cases := []struct {
		name          string
		modified, now string
		want          int
	}{
		{name: "downloaded today", modified: "2026-03-10", now: "2026-03-10", want: 0},
		{name: "yesterday", modified: "2026-03-09", now: "2026-03-10", want: 1},
		{name: "a week ago", modified: "2026-03-03", now: "2026-03-10", want: 7},
		{name: "across a month end", modified: "2026-02-26", now: "2026-03-02", want: 4},
		{name: "a file stamped in the future, because a clock is wrong, is not negative", modified: "2026-03-20", now: "2026-03-10", want: 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := FeedAge(MustDate(c.modified), MustDate(c.now)); got != c.want {
				t.Errorf("FeedAge = %d, want %d", got, c.want)
			}
		})
	}
}

func blockText(blocks []Block) []string {
	out := make([]string, 0, len(blocks))
	for _, block := range blocks {
		out = append(out, describe(block.Span)+" ("+strings.Join(block.Channels, ",")+")")
	}
	return out
}
