package calsync

import (
	"errors"
	"strings"
	"testing"
)

func setUp(t *testing.T) *Book {
	t.Helper()
	book := NewBook()
	for _, room := range []string{"Garden Room", "Hill Cottage"} {
		if err := book.UpsertRoom(Room{Name: room}); err != nil {
			t.Fatalf("UpsertRoom(%q): %v", room, err)
		}
	}
	for _, channel := range []string{"Booking.com", "Airbnb", "Agoda"} {
		if err := book.UpsertChannel(Channel{Name: channel}); err != nil {
			t.Fatalf("UpsertChannel(%q): %v", channel, err)
		}
	}
	return book
}

func TestNewBookStartsWithTheDefaults(t *testing.T) {
	book := NewBook()
	if book.Settings.WindowDays != DefaultWindowDays {
		t.Errorf("window = %d, want %d", book.Settings.WindowDays, DefaultWindowDays)
	}
	if book.Settings.StaleDays != DefaultStaleDays {
		t.Errorf("stale after %d days, want %d", book.Settings.StaleDays, DefaultStaleDays)
	}
	if book.Settings.ShortGapNights != DefaultShortGapNights {
		t.Errorf("short gap = %d, want %d", book.Settings.ShortGapNights, DefaultShortGapNights)
	}
	if err := book.Settings.Validate(); err != nil {
		t.Errorf("the defaults do not pass their own validation: %v", err)
	}
	if book.Rooms == nil || book.Channels == nil || book.Feeds == nil {
		t.Error("a new book has nil lists, which would encode as null rather than []")
	}
}

func TestSettingsValidate(t *testing.T) {
	cases := []struct {
		name string
		in   Settings
		fail string
	}{
		{name: "the defaults", in: DefaultSettings()},
		{name: "one day ahead", in: Settings{WindowDays: 1, StaleDays: 0, ShortGapNights: 0}},
		{name: "the longest window", in: Settings{WindowDays: MaxWindowDays, StaleDays: 2, ShortGapNights: 1}},
		{name: "no window at all", in: Settings{WindowDays: 0}, fail: "at least one day"},
		{name: "a negative window", in: Settings{WindowDays: -5}, fail: "at least one day"},
		{name: "a window past the limit", in: Settings{WindowDays: MaxWindowDays + 1}, fail: "cannot be more than"},
		{name: "a negative staleness", in: Settings{WindowDays: 365, StaleDays: -1}, fail: "cannot be negative"},
		{name: "staleness over a year", in: Settings{WindowDays: 365, StaleDays: 400}, fail: "more than a year old"},
		{name: "a negative short gap", in: Settings{WindowDays: 365, ShortGapNights: -1}, fail: "cannot be negative"},
		{name: "a short gap of a month", in: Settings{WindowDays: 365, ShortGapNights: 31}, fail: "not a short gap"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.in.Validate()
			if c.fail == "" {
				if err != nil {
					t.Fatalf("Validate: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("Validate accepted %+v", c.in)
			}
			if !strings.Contains(err.Error(), c.fail) {
				t.Errorf("Validate said %q, want it to mention %q", err, c.fail)
			}
		})
	}
}

func TestUpsertRoom(t *testing.T) {
	book := NewBook()
	if err := book.UpsertRoom(Room{Name: "  Garden Room  ", Note: "  sea view  "}); err != nil {
		t.Fatalf("UpsertRoom: %v", err)
	}
	if len(book.Rooms) != 1 || book.Rooms[0].Name != "Garden Room" || book.Rooms[0].Note != "sea view" {
		t.Fatalf("rooms = %+v, want the name and note trimmed", book.Rooms)
	}

	// The same room again is an edit, not a second room, because a channel's
	// feed for "Garden Room" cannot belong to two of them.
	if err := book.UpsertRoom(Room{Name: "garden room", Note: "garden view"}); err != nil {
		t.Fatalf("UpsertRoom again: %v", err)
	}
	if len(book.Rooms) != 1 {
		t.Fatalf("the same room under another case was added twice: %+v", book.Rooms)
	}
	if book.Rooms[0].Note != "garden view" {
		t.Errorf("note = %q, want it updated", book.Rooms[0].Note)
	}

	for _, bad := range []Room{{Name: ""}, {Name: "   "}, {Name: strings.Repeat("x", 121)}} {
		if err := book.UpsertRoom(bad); err == nil {
			t.Errorf("UpsertRoom accepted %q", bad.Name)
		}
	}
}

func TestUpsertChannel(t *testing.T) {
	book := NewBook()
	if err := book.UpsertChannel(Channel{Name: " Booking.com "}); err != nil {
		t.Fatalf("UpsertChannel: %v", err)
	}
	if err := book.UpsertChannel(Channel{Name: "BOOKING.COM", Note: "ref prefix BK"}); err != nil {
		t.Fatalf("UpsertChannel again: %v", err)
	}
	if len(book.Channels) != 1 || book.Channels[0].Note != "ref prefix BK" {
		t.Fatalf("channels = %+v, want one, updated", book.Channels)
	}
	if err := book.UpsertChannel(Channel{Name: " "}); err == nil {
		t.Error("UpsertChannel accepted an empty name")
	}
}

func TestUpsertFeed(t *testing.T) {
	book := setUp(t)

	feed, err := book.UpsertFeed(FeedRef{Channel: "booking.com", Room: "garden room", Path: " /home/me/booking-garden.ics "})
	if err != nil {
		t.Fatalf("UpsertFeed: %v", err)
	}
	if feed.ID != "booking-com-garden-room" {
		t.Errorf("identifier = %q, want one made from the channel and the room", feed.ID)
	}
	// The stored names must match the room and channel exactly, or a stay's
	// channel would not line up with the channel list on screen.
	if feed.Channel != "Booking.com" || feed.Room != "Garden Room" {
		t.Errorf("feed = %+v, want the canonical spellings", feed)
	}
	if feed.Path != "/home/me/booking-garden.ics" {
		t.Errorf("path = %q, want it trimmed", feed.Path)
	}

	// A second file for the same channel and room is allowed — a channel can
	// split one room across two listings — but it needs its own identifier.
	second, err := book.UpsertFeed(FeedRef{Channel: "Booking.com", Room: "Garden Room", Path: "/home/me/booking-garden-2.ics"})
	if err != nil {
		t.Fatalf("a second file for the same pair: %v", err)
	}
	if second.ID == feed.ID {
		t.Fatalf("both files share the identifier %q", feed.ID)
	}
	if second.ID != "booking-com-garden-room-2" {
		t.Errorf("second identifier = %q", second.ID)
	}

	// The same path twice for the same pair would count every booking twice.
	if _, err := book.UpsertFeed(FeedRef{Channel: "Booking.com", Room: "Garden Room", Path: "/home/me/booking-garden.ics"}); err == nil {
		t.Error("the same file was registered twice for one channel and room")
	} else if !strings.Contains(err.Error(), "twice") {
		t.Errorf("the refusal does not explain itself: %v", err)
	}

	// The same file for a different room is fine: some channels publish one
	// calendar per listing and some per property.
	if _, err := book.UpsertFeed(FeedRef{Channel: "Booking.com", Room: "Hill Cottage", Path: "/home/me/booking-garden.ics"}); err != nil {
		t.Errorf("the same file for another room was refused: %v", err)
	}
}

func TestUpsertFeedRefusesWhatItCannotPlace(t *testing.T) {
	book := setUp(t)
	cases := []struct {
		name string
		in   FeedRef
		says string
	}{
		{name: "no path", in: FeedRef{Channel: "Airbnb", Room: "Garden Room"}, says: "Give the path"},
		{name: "a blank path", in: FeedRef{Channel: "Airbnb", Room: "Garden Room", Path: "  "}, says: "Give the path"},
		{name: "a room that is not set up", in: FeedRef{Channel: "Airbnb", Room: "Treehouse", Path: "/x.ics"}, says: "add the room first"},
		{name: "a channel that is not set up", in: FeedRef{Channel: "Expedia", Room: "Garden Room", Path: "/x.ics"}, says: "add the channel first"},
		{name: "an identifier that does not exist", in: FeedRef{ID: "nope", Channel: "Airbnb", Room: "Garden Room", Path: "/x.ics"}, says: "not found"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := book.UpsertFeed(c.in); err == nil {
				t.Fatalf("UpsertFeed accepted %+v", c.in)
			} else if !strings.Contains(err.Error(), c.says) {
				t.Errorf("the refusal says %q, want it to mention %q", err, c.says)
			}
		})
	}
}

func TestUpsertFeedEditsByIdentifier(t *testing.T) {
	book := setUp(t)
	feed, err := book.UpsertFeed(FeedRef{Channel: "Airbnb", Room: "Garden Room", Path: "/old.ics"})
	if err != nil {
		t.Fatalf("UpsertFeed: %v", err)
	}

	feed.Path = "/new.ics"
	feed.Note = "exported every Monday"
	if _, err := book.UpsertFeed(feed); err != nil {
		t.Fatalf("editing the feed: %v", err)
	}
	if len(book.Feeds) != 1 {
		t.Fatalf("editing added a feed: %+v", book.Feeds)
	}
	again := book.Feed(feed.ID)
	if again == nil {
		t.Fatal("the feed lost its identifier when it was edited")
	}
	if again.Path != "/new.ics" || again.Note != "exported every Monday" {
		t.Errorf("feed = %+v", again)
	}
}

func TestDeleteFeedRoomAndChannel(t *testing.T) {
	book := setUp(t)
	feed, err := book.UpsertFeed(FeedRef{Channel: "Airbnb", Room: "Garden Room", Path: "/a.ics"})
	if err != nil {
		t.Fatalf("UpsertFeed: %v", err)
	}

	// A room or channel a feed still points at cannot be removed, rather than
	// the feed being thrown away with it behind the owner's back.
	if err := book.DeleteRoom("Garden Room"); err == nil {
		t.Error("a room with a registered file was deleted")
	} else if !strings.Contains(err.Error(), "remove those first") {
		t.Errorf("the refusal does not say what to do: %v", err)
	}
	if err := book.DeleteChannel("Airbnb"); err == nil {
		t.Error("a channel with a registered file was deleted")
	}

	if err := book.DeleteFeed(feed.ID); err != nil {
		t.Fatalf("DeleteFeed: %v", err)
	}
	if len(book.Feeds) != 0 {
		t.Fatalf("feeds = %+v", book.Feeds)
	}
	if err := book.DeleteRoom("garden room"); err != nil {
		t.Errorf("DeleteRoom after the file was removed: %v", err)
	}
	if err := book.DeleteChannel("AIRBNB"); err != nil {
		t.Errorf("DeleteChannel after the file was removed: %v", err)
	}

	for _, err := range []error{book.DeleteRoom("Treehouse"), book.DeleteChannel("Expedia"), book.DeleteFeed("nope"), book.DeleteFeed("")} {
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("deleting something that is not there gave %v, want ErrNotFound", err)
		}
	}
}

func TestNormaliseTidiesALoadedFile(t *testing.T) {
	// A data file edited by hand, or written by an older version.
	book := &Book{
		Settings: Settings{WindowDays: 0, StaleDays: 0, ShortGapNights: -3, Property: "  Sea Breeze Homestay "},
		Rooms:    []Room{{Name: " Hill Cottage "}, {Name: "Garden Room"}, {Name: "garden room"}, {Name: "  "}},
		Channels: []Channel{{Name: "Airbnb"}, {Name: "airbnb"}, {Name: ""}},
		Feeds: []FeedRef{
			{ID: "keep-me", Channel: "airbnb", Room: "garden room", Path: " /a.ics "},
			{Channel: "Airbnb", Room: "Hill Cottage", Path: "/b.ics"},
			{Channel: "Expedia", Room: "Garden Room", Path: "/c.ics"}, // channel gone
			{Channel: "Airbnb", Room: "Treehouse", Path: "/d.ics"},    // room gone
			{Channel: "Airbnb", Room: "Garden Room", Path: ""},        // no path
		},
	}
	book.Normalise()

	if book.Settings.WindowDays != DefaultWindowDays || book.Settings.StaleDays != DefaultStaleDays {
		t.Errorf("settings = %+v, want the defaults filled in", book.Settings)
	}
	if book.Settings.ShortGapNights != DefaultShortGapNights {
		t.Errorf("a negative short gap stayed at %d", book.Settings.ShortGapNights)
	}
	if book.Settings.Property != "Sea Breeze Homestay" {
		t.Errorf("property = %q, want it trimmed", book.Settings.Property)
	}

	if len(book.Rooms) != 2 || book.Rooms[0].Name != "Garden Room" || book.Rooms[1].Name != "Hill Cottage" {
		t.Fatalf("rooms = %+v, want two, trimmed and in order", book.Rooms)
	}
	if len(book.Channels) != 1 {
		t.Fatalf("channels = %+v, want one", book.Channels)
	}
	if len(book.Feeds) != 2 {
		t.Fatalf("feeds = %+v, want the two that still point at something", book.Feeds)
	}

	// An identifier already in the file is kept, because the screen and the
	// delete button know the feed by it.
	if book.Feed("keep-me") == nil {
		t.Error("a feed lost the identifier it was loaded with")
	}
	for _, feed := range book.Feeds {
		if feed.ID == "" {
			t.Errorf("a feed came out with no identifier: %+v", feed)
		}
		if feed.Room != "Garden Room" && feed.Room != "Hill Cottage" {
			t.Errorf("feed room %q is not one of the rooms", feed.Room)
		}
		if feed.Channel != "Airbnb" {
			t.Errorf("feed channel %q was not canonicalised", feed.Channel)
		}
		if strings.TrimSpace(feed.Path) != feed.Path {
			t.Errorf("feed path %q was not trimmed", feed.Path)
		}
	}
}

func TestNormaliseIsIdempotent(t *testing.T) {
	book := setUp(t)
	if _, err := book.UpsertFeed(FeedRef{Channel: "Airbnb", Room: "Garden Room", Path: "/a.ics"}); err != nil {
		t.Fatalf("UpsertFeed: %v", err)
	}
	before := book.Feeds[0].ID
	for i := 0; i < 3; i++ {
		book.Normalise()
	}
	if book.Feeds[0].ID != before {
		t.Errorf("the identifier changed from %q to %q over three passes; the delete button would stop working", before, book.Feeds[0].ID)
	}
}

func TestUnwatched(t *testing.T) {
	book := setUp(t) // 2 rooms, 3 channels, no files
	if got := len(book.Unwatched()); got != 6 {
		t.Fatalf("%d pairings unwatched, want all 6", got)
	}

	if _, err := book.UpsertFeed(FeedRef{Channel: "Airbnb", Room: "Garden Room", Path: "/a.ics"}); err != nil {
		t.Fatalf("UpsertFeed: %v", err)
	}
	unwatched := book.Unwatched()
	if len(unwatched) != 5 {
		t.Fatalf("%d pairings unwatched, want 5: %+v", len(unwatched), unwatched)
	}
	for _, pair := range unwatched {
		if pair.Room == "Garden Room" && pair.Channel == "Airbnb" {
			t.Error("the pairing that now has a file is still listed as unwatched")
		}
	}

	// With no rooms or no channels there is nothing to pair up.
	empty := NewBook()
	if got := empty.Unwatched(); len(got) != 0 {
		t.Errorf("an empty book reported %d unwatched pairings", len(got))
	}
}

func TestRoomLookupsAreCaseInsensitive(t *testing.T) {
	book := setUp(t)
	if book.Room("GARDEN ROOM") == nil {
		t.Error("Room() did not find a room under another case")
	}
	if book.Room("  garden room  ") == nil {
		t.Error("Room() did not find a room with padding")
	}
	if book.Room("Treehouse") != nil {
		t.Error("Room() found a room that is not there")
	}
	if book.Channel("agoda") == nil {
		t.Error("Channel() did not find a channel under another case")
	}
	if book.Channel("Expedia") != nil {
		t.Error("Channel() found a channel that is not there")
	}
	if book.Feed("") != nil {
		t.Error("Feed(\"\") found something")
	}
}

func TestFeedRefSource(t *testing.T) {
	source := FeedRef{Channel: "Agoda", Room: "Hill Cottage", Path: "/x/agoda.ics"}.Source()
	if source.File != "/x/agoda.ics" || source.Channel != "Agoda" || source.Room != "Hill Cottage" {
		t.Errorf("Source() = %+v", source)
	}
}

func TestRoomLimit(t *testing.T) {
	book := NewBook()
	for i := 0; i < MaxRooms; i++ {
		if err := book.UpsertRoom(Room{Name: string(rune('A'+i%26)) + strings.Repeat("x", i/26+1)}); err != nil {
			t.Fatalf("room %d: %v", i, err)
		}
	}
	if err := book.UpsertRoom(Room{Name: "one too many"}); err == nil {
		t.Error("the room limit was not enforced")
	}
}
