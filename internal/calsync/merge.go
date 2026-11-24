package calsync

import (
	"sort"
	"strings"
)

// BuildBlocks works out the blocked-dates calendar for one room.
//
// The stays handed in are one room's, from every channel. They are clipped to
// the window, merged into the fewest runs of nights that cover the same dates,
// and labelled with the channels that put each run there.
//
// exclude leaves one channel's own bookings out. That is the form to import
// back into that channel: it already knows what it sold, and some channels
// will not accept a feed that hands them their own bookings as third-party
// blocks. What is left is exactly the gap — the nights the other channels
// have taken and this one does not yet know about.
func BuildBlocks(stays []Stay, exclude string, window Span) []Block {
	clipped := make([]Span, 0, len(stays))
	kept := make([]Stay, 0, len(stays))
	for _, stay := range stays {
		if exclude != "" && strings.EqualFold(strings.TrimSpace(stay.Channel), strings.TrimSpace(exclude)) {
			continue
		}
		span := stay.Span().Clip(window)
		if span.IsEmpty() {
			continue
		}
		kept = append(kept, stay)
		clipped = append(clipped, span)
	}

	merged := MergeSpans(clipped)
	out := make([]Block, 0, len(merged))
	for _, span := range merged {
		block := Block{Span: span}
		for _, stay := range kept {
			if stay.Span().Clip(window).Overlaps(span) {
				block.Channels = addOnce(block.Channels, stay.Channel)
			}
		}
		sort.Strings(block.Channels)
		out = append(out, block)
	}
	return out
}

// BlockedNights is how many nights a set of blocks covers, counting a night
// once however many channels sold it.
func BlockedNights(blocks []Block) int {
	total := 0
	for _, block := range blocks {
		if !block.Span.IsEmpty() {
			total += block.Span.Nights()
		}
	}
	return total
}

// FreeGaps is the sellable nights left in the window once the blocks are out.
func FreeGaps(blocks []Block, window Span) []Span {
	spans := make([]Span, 0, len(blocks))
	for _, block := range blocks {
		spans = append(spans, block.Span)
	}
	return InvertSpans(spans, window)
}

// Channels lists the channels that appear in a set of stays, in order.
func Channels(stays []Stay) []string {
	var out []string
	for _, stay := range stays {
		out = addOnce(out, stay.Channel)
	}
	sort.Strings(out)
	return out
}

// FeedAge is how many whole days old a file is, given when it was last
// written and when the question is asked. A file written in the future, as
// happens when a machine's clock is wrong, counts as nought days old rather
// than a negative age.
func FeedAge(modified, now Date) int {
	days := DaysBetween(modified, now)
	if days < 0 {
		return 0
	}
	return days
}

func addOnce(list []string, value string) []string {
	value = strings.TrimSpace(value)
	if value == "" {
		return list
	}
	for _, existing := range list {
		if strings.EqualFold(existing, value) {
			return list
		}
	}
	return append(list, value)
}
