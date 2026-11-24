package calsync

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Defaults, in one place, all of them editable in the tool.
//
// None of these is a legal figure. No statute, regulator or tourism authority
// in India or the Philippines sets how far ahead a property should look at its
// own calendar or how old a downloaded file may be before it is worth
// refreshing. They are working figures, chosen to be useful on the first run.
const (
	// DefaultWindowDays is how far ahead the availability view and the
	// blocked-dates calendar reach. A year covers the booking window of
	// every channel a small property sells through.
	DefaultWindowDays = 365
	// DefaultStaleDays is how old a downloaded calendar file may be before the
	// tool says so. Two days is the useful line: a file from this morning is
	// current, a file from last week is a guess.
	DefaultStaleDays = 2
	// DefaultShortGapNights flags a gap this short between two stays, because
	// a one-night hole between bookings is the hardest night to sell and is
	// worth seeing before it is left there.
	DefaultShortGapNights = 1

	// MaxWindowDays stops the window running away. Three years is past the
	// horizon of every channel.
	MaxWindowDays = 1095
	// MaxRooms and MaxFeeds are sanity limits, not licence tiers. A property
	// bigger than this wants a channel manager, and should buy one.
	MaxRooms = 200
	MaxFeeds = 800
)

// ErrNotFound is returned when a named room, channel or feed is not there.
var ErrNotFound = errors.New("not found")

// Settings are the figures the owner can change.
type Settings struct {
	Property       string `json:"property"`
	WindowDays     int    `json:"windowDays"`
	StaleDays      int    `json:"staleDays"`
	ShortGapNights int    `json:"shortGapNights"`
}

// DefaultSettings is a fresh property's starting point.
func DefaultSettings() Settings {
	return Settings{
		WindowDays:     DefaultWindowDays,
		StaleDays:      DefaultStaleDays,
		ShortGapNights: DefaultShortGapNights,
	}
}

// Validate keeps the settings inside the range the rest of the tool can work
// in, and says plainly what went wrong rather than clamping in silence.
func (s Settings) Validate() error {
	switch {
	case s.WindowDays < 1:
		return errors.New("the look-ahead window has to be at least one day")
	case s.WindowDays > MaxWindowDays:
		return fmt.Errorf("the look-ahead window cannot be more than %d days", MaxWindowDays)
	case s.StaleDays < 0:
		return errors.New("the age at which a file counts as out of date cannot be negative")
	case s.StaleDays > 365:
		return errors.New("a file more than a year old is out of date whatever the setting says")
	case s.ShortGapNights < 0:
		return errors.New("the short-gap figure cannot be negative")
	case s.ShortGapNights > 30:
		return errors.New("a gap of more than 30 nights is not a short gap")
	}
	return nil
}

// A Room is one lettable unit: a room, a cottage, an entire flat. Rooms of the
// same type that a channel sells from one pooled calendar belong here once,
// under the name that channel's feed covers.
type Room struct {
	Name string `json:"name"`
	Note string `json:"note,omitempty"`
}

// A Channel is a place the property sells through, including its own website.
type Channel struct {
	Name string `json:"name"`
	Note string `json:"note,omitempty"`
}

// A FeedRef is one downloaded calendar file and what it stands for.
//
// It holds a path, not a web address. The owner downloads or exports the file
// from the channel and saves it; this tool reads what is on the disk and never
// fetches anything itself.
type FeedRef struct {
	ID      string `json:"id"`
	Channel string `json:"channel"`
	Room    string `json:"room"`
	Path    string `json:"path"`
	Note    string `json:"note,omitempty"`
}

// Source is how the parser wants this feed described.
func (f FeedRef) Source() FeedSource {
	return FeedSource{File: f.Path, Channel: f.Channel, Room: f.Room}
}

// A ScanStamp is the last check the owner ran, so the tool can say how long
// ago it was. This is the one piece of state worth keeping: a guard nobody
// has run for nine days is not guarding anything.
type ScanStamp struct {
	At        time.Time `json:"at"`
	Stays     int       `json:"stays"`
	Conflicts int       `json:"conflicts"`
	Nights    int       `json:"nights"`
	Serious   int       `json:"serious"`
}

// A Book is everything the tool keeps between runs.
type Book struct {
	Settings Settings   `json:"settings"`
	Rooms    []Room     `json:"rooms"`
	Channels []Channel  `json:"channels"`
	Feeds    []FeedRef  `json:"feeds"`
	LastScan *ScanStamp `json:"lastScan,omitempty"`
}

// NewBook is an empty property with the working defaults.
func NewBook() *Book {
	return &Book{Settings: DefaultSettings(), Rooms: []Room{}, Channels: []Channel{}, Feeds: []FeedRef{}}
}

// Normalise tidies a book loaded from disk: it trims names, fills in settings
// a older data file may not carry, drops feeds whose room or channel has gone,
// and sorts everything so the file and the screen read the same way twice.
func (b *Book) Normalise() {
	if b.Settings.WindowDays <= 0 {
		b.Settings.WindowDays = DefaultWindowDays
	}
	if b.Settings.StaleDays <= 0 {
		b.Settings.StaleDays = DefaultStaleDays
	}
	if b.Settings.ShortGapNights < 0 {
		b.Settings.ShortGapNights = DefaultShortGapNights
	}
	b.Settings.Property = strings.TrimSpace(b.Settings.Property)

	rooms := make([]Room, 0, len(b.Rooms))
	for _, room := range b.Rooms {
		room.Name = strings.TrimSpace(room.Name)
		room.Note = strings.TrimSpace(room.Note)
		if room.Name != "" && findName(names(rooms), room.Name) < 0 {
			rooms = append(rooms, room)
		}
	}
	sort.SliceStable(rooms, func(i, j int) bool { return rooms[i].Name < rooms[j].Name })
	b.Rooms = rooms

	channels := make([]Channel, 0, len(b.Channels))
	for _, channel := range b.Channels {
		channel.Name = strings.TrimSpace(channel.Name)
		channel.Note = strings.TrimSpace(channel.Note)
		if channel.Name != "" && findChannelName(channels, channel.Name) < 0 {
			channels = append(channels, channel)
		}
	}
	sort.SliceStable(channels, func(i, j int) bool { return channels[i].Name < channels[j].Name })
	b.Channels = channels

	feeds := make([]FeedRef, 0, len(b.Feeds))
	for _, feed := range b.Feeds {
		feed.Channel, feed.Room = strings.TrimSpace(feed.Channel), strings.TrimSpace(feed.Room)
		feed.Path, feed.Note = strings.TrimSpace(feed.Path), strings.TrimSpace(feed.Note)
		if feed.Path == "" || b.Room(feed.Room) == nil || b.Channel(feed.Channel) == nil {
			continue
		}
		// Keep the stored names exactly as the room and channel spell them, so
		// a stay's channel always matches a channel in the list.
		feed.Room, feed.Channel = b.Room(feed.Room).Name, b.Channel(feed.Channel).Name
		// Identifiers are checked against the feeds already kept, not against
		// the list being replaced, so a feed keeps the identifier the screen
		// and the delete button already know it by.
		if feed.ID == "" || findFeedID(feeds, feed.ID) >= 0 {
			feed.ID = b.nextFeedID(feed.Channel, feed.Room, feeds)
		}
		feeds = append(feeds, feed)
	}
	sort.SliceStable(feeds, func(i, j int) bool {
		if feeds[i].Room != feeds[j].Room {
			return feeds[i].Room < feeds[j].Room
		}
		return feeds[i].Channel < feeds[j].Channel
	})
	b.Feeds = feeds
}

// Room finds a room by name, ignoring case, or returns nil.
func (b *Book) Room(name string) *Room {
	if i := findRoomName(b.Rooms, name); i >= 0 {
		return &b.Rooms[i]
	}
	return nil
}

// Channel finds a channel by name, ignoring case, or returns nil.
func (b *Book) Channel(name string) *Channel {
	if i := findChannelName(b.Channels, name); i >= 0 {
		return &b.Channels[i]
	}
	return nil
}

// Feed finds a registered feed by its identifier, or returns nil.
func (b *Book) Feed(id string) *FeedRef {
	if i := b.feedIndex(id); i >= 0 {
		return &b.Feeds[i]
	}
	return nil
}

// UpsertRoom adds a room or renames the note on one already there.
func (b *Book) UpsertRoom(room Room) error {
	room.Name, room.Note = strings.TrimSpace(room.Name), strings.TrimSpace(room.Note)
	if room.Name == "" {
		return errors.New("a room needs a name — whatever the channels call it")
	}
	if len(room.Name) > 120 {
		return errors.New("that room name is too long to fit on a screen")
	}
	if existing := b.Room(room.Name); existing != nil {
		existing.Name, existing.Note = room.Name, room.Note
		b.Normalise()
		return nil
	}
	if len(b.Rooms) >= MaxRooms {
		return fmt.Errorf("this tool holds %d rooms; a property larger than that is past what it was built for", MaxRooms)
	}
	b.Rooms = append(b.Rooms, room)
	b.Normalise()
	return nil
}

// DeleteRoom removes a room, and refuses while a feed still points at it
// rather than quietly throwing the feed away with it.
func (b *Book) DeleteRoom(name string) error {
	index := findRoomName(b.Rooms, name)
	if index < 0 {
		return fmt.Errorf("room %q: %w", name, ErrNotFound)
	}
	if used := b.feedsForRoom(b.Rooms[index].Name); len(used) > 0 {
		return fmt.Errorf("%q still has %d calendar file(s) registered against it; remove those first", b.Rooms[index].Name, len(used))
	}
	b.Rooms = append(b.Rooms[:index], b.Rooms[index+1:]...)
	return nil
}

// UpsertChannel adds a channel or updates its note.
func (b *Book) UpsertChannel(channel Channel) error {
	channel.Name, channel.Note = strings.TrimSpace(channel.Name), strings.TrimSpace(channel.Note)
	if channel.Name == "" {
		return errors.New("a channel needs a name")
	}
	if len(channel.Name) > 120 {
		return errors.New("that channel name is too long to fit on a screen")
	}
	if existing := b.Channel(channel.Name); existing != nil {
		existing.Name, existing.Note = channel.Name, channel.Note
		b.Normalise()
		return nil
	}
	b.Channels = append(b.Channels, channel)
	b.Normalise()
	return nil
}

// DeleteChannel removes a channel, and refuses while a feed still points at it.
func (b *Book) DeleteChannel(name string) error {
	index := findChannelName(b.Channels, name)
	if index < 0 {
		return fmt.Errorf("channel %q: %w", name, ErrNotFound)
	}
	if used := b.feedsForChannel(b.Channels[index].Name); len(used) > 0 {
		return fmt.Errorf("%q still has %d calendar file(s) registered against it; remove those first", b.Channels[index].Name, len(used))
	}
	b.Channels = append(b.Channels[:index], b.Channels[index+1:]...)
	return nil
}

// UpsertFeed registers a calendar file against a channel and a room, or edits
// one already registered.
//
// The same file registered twice for the same channel and room is refused: it
// would count every booking in it twice and report each one as clashing with
// itself.
func (b *Book) UpsertFeed(feed FeedRef) (FeedRef, error) {
	feed.ID = strings.TrimSpace(feed.ID)
	feed.Channel, feed.Room = strings.TrimSpace(feed.Channel), strings.TrimSpace(feed.Room)
	feed.Path, feed.Note = strings.TrimSpace(feed.Path), strings.TrimSpace(feed.Note)

	if feed.Path == "" {
		return FeedRef{}, errors.New("where is the file? Give the path to the .ics you downloaded from the channel")
	}
	room := b.Room(feed.Room)
	if room == nil {
		return FeedRef{}, fmt.Errorf("room %q: %w — add the room first", feed.Room, ErrNotFound)
	}
	channel := b.Channel(feed.Channel)
	if channel == nil {
		return FeedRef{}, fmt.Errorf("channel %q: %w — add the channel first", feed.Channel, ErrNotFound)
	}
	feed.Room, feed.Channel = room.Name, channel.Name

	for _, existing := range b.Feeds {
		if existing.ID == feed.ID {
			continue
		}
		if strings.EqualFold(existing.Room, feed.Room) && strings.EqualFold(existing.Channel, feed.Channel) && existing.Path == feed.Path {
			return FeedRef{}, fmt.Errorf("that file is already registered for %s on %s; registering it twice would count every booking in it twice", feed.Room, feed.Channel)
		}
	}

	if feed.ID != "" {
		if index := b.feedIndex(feed.ID); index >= 0 {
			b.Feeds[index] = feed
			b.Normalise()
			return feed, nil
		}
		return FeedRef{}, fmt.Errorf("feed %q: %w", feed.ID, ErrNotFound)
	}

	if len(b.Feeds) >= MaxFeeds {
		return FeedRef{}, fmt.Errorf("this tool holds %d calendar files; past that it is the wrong tool", MaxFeeds)
	}
	feed.ID = b.nextFeedID(feed.Channel, feed.Room, b.Feeds)
	b.Feeds = append(b.Feeds, feed)
	b.Normalise()
	return feed, nil
}

// DeleteFeed removes a registered calendar file.
func (b *Book) DeleteFeed(id string) error {
	index := b.feedIndex(strings.TrimSpace(id))
	if index < 0 {
		return fmt.Errorf("feed %q: %w", id, ErrNotFound)
	}
	b.Feeds = append(b.Feeds[:index], b.Feeds[index+1:]...)
	return nil
}

// Unwatched lists every room and channel pair with no calendar file against
// it.
//
// This is the most useful list the tool can show. A double booking does not
// come from a clash the owner can see; it comes from the channel nobody
// exported, whose bookings are invisible to every other channel and to this
// tool as well.
type Unwatched struct {
	Room    string `json:"room"`
	Channel string `json:"channel"`
}

// Unwatched returns the room and channel pairs with no file registered.
func (b *Book) Unwatched() []Unwatched {
	out := []Unwatched{}
	for _, room := range b.Rooms {
		for _, channel := range b.Channels {
			watched := false
			for _, feed := range b.Feeds {
				if strings.EqualFold(feed.Room, room.Name) && strings.EqualFold(feed.Channel, channel.Name) {
					watched = true
					break
				}
			}
			if !watched {
				out = append(out, Unwatched{Room: room.Name, Channel: channel.Name})
			}
		}
	}
	return out
}

// ───────────────────────── small helpers ─────────────────────────

func (b *Book) feedIndex(id string) int { return findFeedID(b.Feeds, id) }

func findFeedID(feeds []FeedRef, id string) int {
	if id == "" {
		return -1
	}
	for i := range feeds {
		if feeds[i].ID == id {
			return i
		}
	}
	return -1
}

func (b *Book) feedsForRoom(name string) []FeedRef {
	var out []FeedRef
	for _, feed := range b.Feeds {
		if strings.EqualFold(feed.Room, name) {
			out = append(out, feed)
		}
	}
	return out
}

func (b *Book) feedsForChannel(name string) []FeedRef {
	var out []FeedRef
	for _, feed := range b.Feeds {
		if strings.EqualFold(feed.Channel, name) {
			out = append(out, feed)
		}
	}
	return out
}

// nextFeedID makes a readable, stable identifier from the channel and the
// room, with a number added only when that is already taken.
func (b *Book) nextFeedID(channel, room string, among []FeedRef) string {
	base := slug(channel) + "-" + slug(room)
	if base == "-" {
		base = "feed"
	}
	taken := func(id string) bool {
		for _, feed := range among {
			if feed.ID == id {
				return true
			}
		}
		return false
	}
	candidate := base
	for n := 2; taken(candidate); n++ {
		candidate = fmt.Sprintf("%s-%d", base, n)
	}
	return candidate
}

func names(rooms []Room) []string {
	out := make([]string, 0, len(rooms))
	for _, room := range rooms {
		out = append(out, room.Name)
	}
	return out
}

func findName(list []string, want string) int {
	for i, item := range list {
		if strings.EqualFold(strings.TrimSpace(item), strings.TrimSpace(want)) {
			return i
		}
	}
	return -1
}

func findRoomName(rooms []Room, want string) int {
	for i := range rooms {
		if strings.EqualFold(strings.TrimSpace(rooms[i].Name), strings.TrimSpace(want)) {
			return i
		}
	}
	return -1
}

func findChannelName(channels []Channel, want string) int {
	for i := range channels {
		if strings.EqualFold(strings.TrimSpace(channels[i].Name), strings.TrimSpace(want)) {
			return i
		}
	}
	return -1
}
