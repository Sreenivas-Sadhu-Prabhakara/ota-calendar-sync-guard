package calsync

import (
	"strings"
	"testing"
)

// feedFor parses a calendar file's text as if it had just been read off the
// disk, and hands back the FeedInput that Build expects.
func feedFor(t *testing.T, book *Book, channel, room, file string, ageDays int, lines ...string) FeedInput {
	t.Helper()
	ref := FeedRef{Channel: channel, Room: room, Path: file}
	saved, err := book.UpsertFeed(ref)
	if err != nil {
		t.Fatalf("UpsertFeed(%s/%s): %v", channel, room, err)
	}
	body := append([]string{"BEGIN:VCALENDAR", "VERSION:2.0"}, lines...)
	body = append(body, "END:VCALENDAR")
	feed, err := ParseICS(crlf(body...), saved.Source())
	if err != nil {
		t.Fatalf("ParseICS(%s): %v", file, err)
	}
	return FeedInput{Ref: saved, Feed: feed, AgeDays: ageDays, Dated: true}
}

func event(uid, arrive, depart string) []string {
	return []string{
		"BEGIN:VEVENT",
		"UID:" + uid,
		"DTSTART;VALUE=DATE:" + strings.ReplaceAll(arrive, "-", ""),
		"DTEND;VALUE=DATE:" + strings.ReplaceAll(depart, "-", ""),
		"SUMMARY:CLOSED - Not available",
		"END:VEVENT",
	}
}

func TestBuildFindsTheCrossChannelClash(t *testing.T) {
	book := setUp(t)
	book.Settings.Property = "Sea Breeze Homestay"
	asOf := MustDate("2026-03-01")

	// Booking.com has the 7th to the 11th; Airbnb has the 10th to the 13th.
	// The night of the 10th is sold twice, and neither channel can see it.
	inputs := []FeedInput{
		feedFor(t, book, "Booking.com", "Garden Room", "booking-garden.ics", 0,
			append(event("bk-1", "2026-03-07", "2026-03-11"), event("bk-2", "2026-04-01", "2026-04-04")...)...),
		feedFor(t, book, "Airbnb", "Garden Room", "airbnb-garden.ics", 1,
			event("ab-1", "2026-03-10", "2026-03-13")...),
		feedFor(t, book, "Agoda", "Hill Cottage", "agoda-hill.ics", 0,
			event("ag-1", "2026-03-20", "2026-03-23")...),
	}

	report := Build(book, inputs, asOf)

	if report.Property != "Sea Breeze Homestay" {
		t.Errorf("property = %q", report.Property)
	}
	if !report.AsOf.Equal(asOf) {
		t.Errorf("asOf = %s", report.AsOf)
	}
	if describe(report.Window) != "2026-03-01..2027-03-01" {
		t.Errorf("window = %s, want a year from the run date", describe(report.Window))
	}

	if report.Totals.DoubleBookedNights != 1 {
		t.Errorf("double-booked nights = %d, want 1", report.Totals.DoubleBookedNights)
	}
	if report.Totals.Conflicts != 1 || report.Totals.LiveConflicts != 1 || report.Totals.CrossConflicts != 1 {
		t.Errorf("conflict totals = %+v", report.Totals)
	}
	if len(report.Conflicts) != 1 {
		t.Fatalf("conflicts = %v", describeConflicts(report.Conflicts))
	}
	clash := report.Conflicts[0]
	if clash.Room != "Garden Room" || describe(clash.Nights) != "2026-03-10..2026-03-11" {
		t.Errorf("the clash is %s on %s", describe(clash.Nights), clash.Room)
	}
	// Each side of the clash has to be traceable to a file and a line, or the
	// owner cannot check it against the channel's own screen.
	if clash.A.Source.File == "" || clash.A.Source.Line == 0 || clash.B.Source.File == "" {
		t.Errorf("a side of the clash has no source: %+v / %+v", clash.A.Source, clash.B.Source)
	}
	if clash.A.Source.File == clash.B.Source.File {
		t.Error("both sides of a cross-channel clash point at the same file")
	}

	if report.Totals.Feeds != 3 || report.Totals.FeedsRead != 3 || report.Totals.FeedsFailed != 0 {
		t.Errorf("feed totals = %+v", report.Totals)
	}
	if report.Totals.Stays != 4 {
		t.Errorf("stays = %d, want 4", report.Totals.Stays)
	}
	if report.Totals.Serious != 0 {
		t.Errorf("clean files raised %d serious issues: %v", report.Totals.Serious, report.Issues)
	}
	if report.Totals.StaleFeeds != 0 {
		t.Errorf("a file one day old was called stale; the setting is %d days", book.Settings.StaleDays)
	}
	if report.Totals.Unwatched != 3 {
		// Six pairings, three with files.
		t.Errorf("unwatched = %d, want 3", report.Totals.Unwatched)
	}

	if !strings.Contains(report.Verdict, "double-booked across channels") {
		t.Errorf("verdict = %q", report.Verdict)
	}

	// The two rooms set up are both reported, in order.
	if len(report.Rooms) != 2 || report.Rooms[0].Room != "Garden Room" || report.Rooms[1].Room != "Hill Cottage" {
		t.Fatalf("rooms = %+v", report.Rooms)
	}
	garden := report.RoomNamed("garden room")
	if garden == nil {
		t.Fatal("RoomNamed did not find the Garden Room")
	}
	if garden.Conflicts != 1 || garden.Oversold != 1 {
		t.Errorf("Garden Room: %d conflicts, %d oversold nights", garden.Conflicts, garden.Oversold)
	}
	if len(garden.Channels) != 2 {
		t.Errorf("Garden Room channels = %v, want both", garden.Channels)
	}
	// 7 to 13 March is one merged block of six nights, plus three in April.
	if len(garden.Blocks) != 2 {
		t.Fatalf("Garden Room blocks = %v, want 2", blockText(garden.Blocks))
	}
	if describe(garden.Blocks[0].Span) != "2026-03-07..2026-03-13" {
		t.Errorf("the first block is %s, want the two overlapping bookings merged", describe(garden.Blocks[0].Span))
	}
	if garden.Nights != 9 {
		t.Errorf("Garden Room blocked nights = %d, want 9 (six in March, three in April)", garden.Nights)
	}
	if len(report.ConflictsFor("Garden Room")) != 1 || len(report.ConflictsFor("Hill Cottage")) != 0 {
		t.Error("ConflictsFor did not split the clashes by room")
	}
	if len(report.AllStays()) != 4 {
		t.Errorf("AllStays gave %d", len(report.AllStays()))
	}
}

func TestBuildClipsBlocksToTheWindow(t *testing.T) {
	book := setUp(t)
	book.Settings.WindowDays = 30
	asOf := MustDate("2026-03-01")

	inputs := []FeedInput{
		feedFor(t, book, "Airbnb", "Garden Room", "a.ics", 0,
			append(
				append(event("past", "2026-01-05", "2026-01-09"), event("straddling", "2026-02-25", "2026-03-05")...),
				event("beyond", "2026-05-01", "2026-05-04")...)...),
	}
	report := Build(book, inputs, asOf)

	garden := report.RoomNamed("Garden Room")
	if garden == nil {
		t.Fatal("no Garden Room in the report")
	}
	if len(garden.Blocks) != 1 {
		t.Fatalf("blocks = %v, want only the one reaching into the window", blockText(garden.Blocks))
	}
	// Last year's bookings are no use to a channel, and a booking past the
	// window is outside what the owner asked to see.
	if describe(garden.Blocks[0].Span) != "2026-03-01..2026-03-05" {
		t.Errorf("block = %s, want it clipped to the window's first day", describe(garden.Blocks[0].Span))
	}
	if garden.Nights != 4 {
		t.Errorf("blocked nights = %d, want 4", garden.Nights)
	}
	// Every stay is still counted, because a clash outside the window is
	// still a clash.
	if report.Totals.Stays != 3 {
		t.Errorf("stays = %d, want all 3", report.Totals.Stays)
	}
	if len(garden.Stays) != 3 {
		t.Errorf("the room lists %d stays, want all 3", len(garden.Stays))
	}
}

func TestBuildFindsAClashOutsideTheWindow(t *testing.T) {
	book := setUp(t)
	book.Settings.WindowDays = 30
	asOf := MustDate("2026-03-01")

	inputs := []FeedInput{
		feedFor(t, book, "Airbnb", "Garden Room", "a.ics", 0, event("a", "2026-12-20", "2026-12-24")...),
		feedFor(t, book, "Agoda", "Garden Room", "b.ics", 0, event("b", "2026-12-23", "2026-12-27")...),
	}
	report := Build(book, inputs, asOf)

	if report.Totals.LiveConflicts != 1 {
		t.Fatalf("a clash in December was missed with a 30-day window: %+v", report.Totals)
	}
	if report.Totals.DoubleBookedNights != 1 {
		t.Errorf("double-booked nights = %d, want 1", report.Totals.DoubleBookedNights)
	}
	// It is outside the window, so nothing was written into a block for it,
	// but the owner is still told.
	garden := report.RoomNamed("Garden Room")
	if len(garden.Blocks) != 0 {
		t.Errorf("blocks = %v, want none inside a 30-day window", blockText(garden.Blocks))
	}
}

func TestBuildTurnaroundsAreNotClashes(t *testing.T) {
	book := setUp(t)
	asOf := MustDate("2026-03-01")

	inputs := []FeedInput{
		feedFor(t, book, "Booking.com", "Garden Room", "a.ics", 0, event("a", "2026-03-07", "2026-03-10")...),
		feedFor(t, book, "Airbnb", "Garden Room", "b.ics", 0, event("b", "2026-03-10", "2026-03-13")...),
	}
	report := Build(book, inputs, asOf)

	if report.Totals.Conflicts != 0 {
		t.Fatalf("a same-day handover was reported as a clash: %v", describeConflicts(report.Conflicts))
	}
	if report.Totals.Turnarounds != 1 {
		t.Fatalf("handovers = %d, want 1", report.Totals.Turnarounds)
	}
	if got := report.Turnarounds[0]; got.On.String() != "2026-03-10" || !got.Cross {
		t.Errorf("handover = %+v", got)
	}
	// The two bookings meet, so the room is blocked solid for six nights.
	garden := report.RoomNamed("Garden Room")
	if len(garden.Blocks) != 1 || garden.Nights != 6 {
		t.Errorf("blocks = %v, want one of six nights", blockText(garden.Blocks))
	}
}

func TestBuildAFileThatCouldNotBeRead(t *testing.T) {
	book := setUp(t)
	asOf := MustDate("2026-03-01")

	good := feedFor(t, book, "Airbnb", "Garden Room", "airbnb.ics", 0, event("a", "2026-03-10", "2026-03-13")...)

	// Booking.com's export link has expired, so the download is a sign-in page.
	ref, err := book.UpsertFeed(FeedRef{Channel: "Booking.com", Room: "Garden Room", Path: "booking.ics"})
	if err != nil {
		t.Fatalf("UpsertFeed: %v", err)
	}
	feed, parseErr := ParseICS([]byte("<html>Sign in</html>"), ref.Source())
	if parseErr == nil {
		t.Fatal("a sign-in page parsed as a calendar")
	}
	bad := FeedInput{Ref: ref, Feed: feed, Err: parseErr.Error(), AgeDays: 9, Dated: true}

	report := Build(book, []FeedInput{good, bad}, asOf)

	if report.Totals.FeedsFailed != 1 || report.Totals.FeedsRead != 1 {
		t.Errorf("feed totals = %+v", report.Totals)
	}
	if report.Totals.Serious == 0 {
		t.Error("a file that could not be read raised no serious issue")
	}
	if report.Totals.StaleFeeds != 1 {
		t.Errorf("a nine-day-old file was not called stale")
	}
	// The verdict must not read as an all-clear when a whole channel is
	// missing from the check.
	if !strings.Contains(report.Verdict, "could not be read") {
		t.Errorf("verdict = %q", report.Verdict)
	}
	if strings.Contains(report.Verdict, "No clash found. Every") {
		t.Errorf("the verdict claims a clean check: %q", report.Verdict)
	}

	var failed *FeedStatus
	for i := range report.Feeds {
		if report.Feeds[i].Path == "booking.ics" {
			failed = &report.Feeds[i]
		}
	}
	if failed == nil {
		t.Fatal("the failed file is not in the feed list")
	}
	if failed.Read || failed.Error == "" || !failed.Stale {
		t.Errorf("failed feed = %+v", failed)
	}
	if failed.Serious == 0 {
		t.Error("the failed feed's own row shows no serious issue")
	}
	if !strings.Contains(failed.Error, "export link") {
		t.Errorf("the error does not tell the owner what to do: %q", failed.Error)
	}
}

func TestBuildDropsTheSameBookingSeenTwice(t *testing.T) {
	book := setUp(t)
	asOf := MustDate("2026-03-01")

	// One channel's file registered against two paths, as happens when an
	// owner downloads it twice. The booking must not clash with itself.
	first := feedFor(t, book, "Airbnb", "Garden Room", "airbnb.ics", 0, event("same-uid", "2026-03-10", "2026-03-13")...)
	second := feedFor(t, book, "Airbnb", "Garden Room", "airbnb-copy.ics", 0, event("same-uid", "2026-03-10", "2026-03-13")...)

	report := Build(book, []FeedInput{first, second}, asOf)

	if report.Totals.Conflicts != 0 {
		t.Fatalf("a repeated booking was reported as a clash: %v", describeConflicts(report.Conflicts))
	}
	if report.Totals.Stays != 1 {
		t.Errorf("stays = %d, want 1 after the repeat was dropped", report.Totals.Stays)
	}
	found := false
	for _, issue := range report.Issues {
		if issue.Kind == IssueDuplicate {
			found = true
		}
	}
	if !found {
		t.Errorf("the dropped repeat was not reported: %v", report.Issues)
	}
	if report.Totals.Serious != 0 {
		t.Errorf("a repeated booking counted as serious: %v", report.Issues)
	}
}

func TestBuildKeepsTheSameBookingOnTwoChannelsApart(t *testing.T) {
	book := setUp(t)
	asOf := MustDate("2026-03-01")

	// Two channels using the same identifier is coincidence, not a repeat.
	// Collapsing them would hide a real double booking.
	first := feedFor(t, book, "Airbnb", "Garden Room", "airbnb.ics", 0, event("12345", "2026-03-10", "2026-03-13")...)
	second := feedFor(t, book, "Agoda", "Garden Room", "agoda.ics", 0, event("12345", "2026-03-10", "2026-03-13")...)

	report := Build(book, []FeedInput{first, second}, asOf)
	if report.Totals.Stays != 2 {
		t.Fatalf("stays = %d, want 2", report.Totals.Stays)
	}
	if report.Totals.CrossConflicts != 1 || report.Totals.DoubleBookedNights != 3 {
		t.Errorf("totals = %+v, want the clash found", report.Totals)
	}
}

func TestBuildGapsAndShortGaps(t *testing.T) {
	book := setUp(t)
	book.Settings.WindowDays = 31
	book.Settings.ShortGapNights = 1
	asOf := MustDate("2026-03-01")

	inputs := []FeedInput{
		feedFor(t, book, "Airbnb", "Garden Room", "a.ics", 0,
			append(event("a", "2026-03-05", "2026-03-10"), event("b", "2026-03-11", "2026-03-15")...)...),
	}
	report := Build(book, inputs, asOf)

	garden := report.RoomNamed("Garden Room")
	if len(garden.Gaps) != 3 {
		t.Fatalf("gaps = %v, want 3", describeAll(garden.Gaps))
	}
	if describe(garden.Gaps[1]) != "2026-03-10..2026-03-11" {
		t.Errorf("the middle gap = %s", describe(garden.Gaps[1]))
	}
	if len(garden.ShortGaps) != 1 || describe(garden.ShortGaps[0]) != "2026-03-10..2026-03-11" {
		t.Errorf("short gaps = %v, want the one-night hole", describeAll(garden.ShortGaps))
	}

	// With the flag turned off nothing is called a short gap.
	book.Settings.ShortGapNights = 0
	report = Build(book, inputs, asOf)
	if got := report.RoomNamed("Garden Room").ShortGaps; len(got) != 0 {
		t.Errorf("short gaps = %v with the setting at zero", describeAll(got))
	}
}

// TestBuildHeadlineAgreesWithTheVerdict is the bug that a screen shows and a
// unit test does not: the big number counted clashes that had already
// happened while the sentence under it said there were none, so the two read
// as a contradiction. Both are measured from the run date now.
func TestBuildHeadlineAgreesWithTheVerdict(t *testing.T) {
	book := setUp(t)
	// Two channels that clashed last March, read in November.
	inputs := []FeedInput{
		feedFor(t, book, "Booking.com", "Garden Room", "a.ics", 0, event("a", "2026-03-07", "2026-03-11")...),
		feedFor(t, book, "Airbnb", "Garden Room", "b.ics", 0, event("b", "2026-03-10", "2026-03-13")...),
	}

	ahead := Build(book, inputs, MustDate("2026-03-01"))
	if ahead.Totals.DoubleBookedNights != 1 || ahead.Totals.PastDoubleBookedNights != 0 {
		t.Fatalf("run before the clash: ahead=%d past=%d, want 1 and 0",
			ahead.Totals.DoubleBookedNights, ahead.Totals.PastDoubleBookedNights)
	}
	if !strings.Contains(ahead.Verdict, "double-booked across channels") {
		t.Errorf("verdict = %q", ahead.Verdict)
	}

	behind := Build(book, inputs, MustDate("2026-11-24"))
	if behind.Totals.DoubleBookedNights != 0 {
		t.Errorf("run after the clash: the headline still counts %d nights that cannot be acted on", behind.Totals.DoubleBookedNights)
	}
	if behind.Totals.PastDoubleBookedNights != 1 {
		t.Errorf("the past clash was dropped rather than moved aside: past=%d", behind.Totals.PastDoubleBookedNights)
	}
	if behind.Totals.LiveConflicts != 0 || behind.Totals.Conflicts != 1 {
		t.Errorf("conflicts = %d, live = %d, want the clash kept and marked past", behind.Totals.Conflicts, behind.Totals.LiveConflicts)
	}
	if !behind.Conflicts[0].Past {
		t.Error("the clash is not marked past")
	}
	// The sentence must not claim an all-clear while the figure says otherwise,
	// nor claim a clash while the figure says nought.
	if strings.Contains(behind.Verdict, "double-booked across channels") {
		t.Errorf("verdict claims a live clash: %q", behind.Verdict)
	}
	if !strings.Contains(behind.Verdict, "cannot be undone") {
		t.Errorf("verdict does not mention the past clash: %q", behind.Verdict)
	}
	if room := behind.RoomNamed("Garden Room"); room.Oversold != 0 {
		t.Errorf("the room still reports %d oversold nights ahead", room.Oversold)
	}
}

func TestBuildWithNothingSetUp(t *testing.T) {
	report := Build(NewBook(), nil, MustDate("2026-03-01"))

	if report.Totals.Feeds != 0 || report.Totals.Conflicts != 0 {
		t.Errorf("totals = %+v", report.Totals)
	}
	if !strings.Contains(report.Verdict, "No calendar files are registered") {
		t.Errorf("verdict = %q", report.Verdict)
	}
	// Every list has to be an empty list, not nil, or the interface has to
	// guard every loop against null.
	if report.Feeds == nil || report.Rooms == nil || report.Conflicts == nil ||
		report.Turnarounds == nil || report.Issues == nil || report.Unwatched == nil {
		t.Error("a part of an empty report is nil rather than empty")
	}
	if report.AllStays() == nil {
		t.Error("AllStays returned nil")
	}
}

func TestBuildARoomWithNoFileIsStillShown(t *testing.T) {
	book := setUp(t)
	inputs := []FeedInput{
		feedFor(t, book, "Airbnb", "Garden Room", "a.ics", 0, event("a", "2026-03-10", "2026-03-13")...),
	}
	report := Build(book, inputs, MustDate("2026-03-01"))

	hill := report.RoomNamed("Hill Cottage")
	if hill == nil {
		t.Fatal("a room with no calendar file vanished from the report; an empty room may mean an empty calendar or a missing file")
	}
	if len(hill.Stays) != 0 || hill.Nights != 0 || hill.Feeds != 0 {
		t.Errorf("Hill Cottage = %+v", hill)
	}
	if hill.Stays == nil {
		t.Error("the empty room's stay list is nil rather than empty")
	}
	if garden := report.RoomNamed("Garden Room"); garden.Feeds != 1 {
		t.Errorf("Garden Room shows %d files, want 1", garden.Feeds)
	}
}

func TestBuildDefaultsTheWindowWhenItIsUnset(t *testing.T) {
	book := NewBook()
	book.Settings.WindowDays = 0
	report := Build(book, nil, MustDate("2026-03-01"))
	if describe(report.Window) != "2026-03-01..2027-03-01" {
		t.Errorf("window = %s, want the default filled in", describe(report.Window))
	}
}

func TestBuildWithoutADateUsesToday(t *testing.T) {
	report := Build(NewBook(), nil, Date{})
	if !report.AsOf.Equal(Today()) {
		t.Errorf("asOf = %s, want today", report.AsOf)
	}
}

func TestBuildVerdicts(t *testing.T) {
	cases := []struct {
		name string
		in   Totals
		want string
	}{
		{name: "nothing registered", in: Totals{}, want: "No calendar files are registered"},
		{name: "every file failed", in: Totals{Feeds: 2, FeedsFailed: 2}, want: "Not one of the registered files"},
		{
			name: "a cross-channel clash",
			in:   Totals{Feeds: 2, FeedsRead: 2, LiveConflicts: 1, CrossConflicts: 1, DoubleBookedNights: 2},
			want: "2 nights double-booked across channels",
		},
		{
			name: "a clash inside one channel",
			in:   Totals{Feeds: 2, FeedsRead: 2, LiveConflicts: 1, DoubleBookedNights: 1},
			want: "1 night is sold twice inside a single channel",
		},
		{
			name: "a file that failed",
			in:   Totals{Feeds: 2, FeedsRead: 1, FeedsFailed: 1},
			want: "1 file could not be read",
		},
		{
			name: "a pairing with no file",
			in:   Totals{Feeds: 1, FeedsRead: 1, Unwatched: 2},
			want: "2 pairings of room and channel still has no calendar file",
		},
		{
			name: "a stale file",
			in:   Totals{Feeds: 1, FeedsRead: 1, StaleFeeds: 1},
			want: "1 file is older than the age you set",
		},
		{
			name: "all clear",
			in:   Totals{Feeds: 2, FeedsRead: 2},
			want: "No clash found. Every registered calendar was read",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := verdict(c.in); !strings.Contains(got, c.want) {
				t.Errorf("verdict = %q, want it to mention %q", got, c.want)
			}
		})
	}
}

func TestBuildSortsSeriousIssuesFirst(t *testing.T) {
	issues := []Issue{
		{Kind: IssueIgnored, File: "a.ics", Line: 5},
		{Kind: IssueBroken, File: "b.ics", Line: 9},
		{Kind: IssueAssumed, File: "a.ics", Line: 2},
		{Kind: IssueFeed, File: "c.ics"},
		{Kind: IssueBroken, File: "a.ics", Line: 1},
	}
	sortIssues(issues)
	wantKinds := []IssueKind{IssueFeed, IssueBroken, IssueBroken, IssueAssumed, IssueIgnored}
	for i, want := range wantKinds {
		if issues[i].Kind != want {
			t.Fatalf("issue %d is %q, want %q (order: %+v)", i, issues[i].Kind, want, issues)
		}
	}
	// Within a kind, by file then line, so the list reads down each file.
	if issues[1].File != "a.ics" || issues[2].File != "b.ics" {
		t.Errorf("issues of the same kind are not in file order: %+v", issues)
	}
}

func TestPlural(t *testing.T) {
	cases := []struct {
		n    int
		want string
	}{
		{n: 0, want: "0 nights"},
		{n: 1, want: "1 night"},
		{n: 2, want: "2 nights"},
	}
	for _, c := range cases {
		t.Run(c.want, func(t *testing.T) {
			if got := plural(c.n, "night", "nights"); got != c.want {
				t.Errorf("plural(%d) = %q, want %q", c.n, got, c.want)
			}
		})
	}
}
