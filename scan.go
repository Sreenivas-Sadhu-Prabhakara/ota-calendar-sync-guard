package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/sreenivas-sadhu-prabhakara/ota-calendar-sync-guard/internal/calsync"
)

// A Pasted calendar is one the owner dropped straight onto the screen instead
// of saving and registering: the quick "is this file any good?" check, for the
// export that arrived as an email attachment.
//
// Nothing about it is kept. It is read, reported on, and forgotten when the
// page is reloaded.
type Pasted struct {
	Channel string `json:"channel"`
	Room    string `json:"room"`
	Name    string `json:"name"`
	Text    string `json:"text"`
}

// Scan reads every registered calendar file off the disk, adds any pasted
// ones, and builds the report.
//
// This is the only function in the program that touches a file for a feed, and
// it still touches nothing on the network: a feed is a path, never an address.
func Scan(book *calsync.Book, asOf calsync.Date, pasted []Pasted) calsync.Report {
	if asOf.IsZero() {
		asOf = calsync.Today()
	}
	inputs := make([]calsync.FeedInput, 0, len(book.Feeds)+len(pasted))
	for _, ref := range book.Feeds {
		inputs = append(inputs, readFeedFile(ref, asOf))
	}
	for i, item := range pasted {
		inputs = append(inputs, readPasted(book, item, i+1))
	}
	return calsync.Build(book, inputs, asOf)
}

// readFeedFile opens one registered calendar file and parses it.
//
// Every way this can go wrong becomes a sentence the owner can act on, not a
// stack of error text, and never an empty result that would read as "nothing
// is booked".
func readFeedFile(ref calsync.FeedRef, now calsync.Date) calsync.FeedInput {
	input := calsync.FeedInput{Ref: ref}
	path := expandPath(ref.Path)

	info, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		input.Err = fmt.Sprintf("there is no file at %s. Download the calendar from %s again and save it there, or correct the path.", path, ref.Channel)
		return input
	case errors.Is(err, fs.ErrPermission):
		input.Err = fmt.Sprintf("%s cannot be read: this account does not have permission to open it.", path)
		return input
	case err != nil:
		input.Err = fmt.Sprintf("%s could not be opened: %v", path, err)
		return input
	case info.IsDir():
		input.Err = fmt.Sprintf("%s is a folder, not a calendar file. Point this at the .ics file inside it.", path)
		return input
	case info.Size() == 0:
		input.Err = fmt.Sprintf("%s is empty. The download probably failed; try it again.", path)
		return input
	case info.Size() > calsync.MaxFeedBytes:
		input.Err = fmt.Sprintf("%s is %d bytes, which is far too big to be a calendar file.", path, info.Size())
		return input
	}

	modified := info.ModTime()
	input.AgeDays = calsync.FeedAge(calsync.NewDate(modified.Year(), modified.Month(), modified.Day()), now)
	input.Dated = true

	data, err := os.ReadFile(path)
	if err != nil {
		input.Err = fmt.Sprintf("%s could not be read: %v", path, err)
		return input
	}

	feed, err := calsync.ParseICS(data, ref.Source())
	input.Feed = feed
	if err != nil {
		input.Err = err.Error()
	}
	return input
}

// readPasted parses a calendar the owner pasted in. It is given an identifier
// of its own so it cannot be mistaken on screen for a registered file.
func readPasted(book *calsync.Book, item Pasted, n int) calsync.FeedInput {
	name := strings.TrimSpace(item.Name)
	if name == "" {
		name = fmt.Sprintf("pasted calendar %d", n)
	}
	channel := strings.TrimSpace(item.Channel)
	if channel == "" {
		channel = "Pasted"
	}
	room := strings.TrimSpace(item.Room)

	// Where the names match ones already set up, the stored spelling wins, so
	// a pasted file lines up with the rest of the report instead of creating a
	// second "airbnb" beside "Airbnb".
	if known := book.Channel(channel); known != nil {
		channel = known.Name
	}
	if known := book.Room(room); known != nil {
		room = known.Name
	}

	ref := calsync.FeedRef{
		ID:      fmt.Sprintf("pasted-%d", n),
		Channel: channel,
		Room:    room,
		Path:    name,
		Note:    "pasted in for this check only; nothing was saved",
	}
	input := calsync.FeedInput{Ref: ref}

	if room == "" {
		input.Err = "which room is this calendar for? Without a room there is nothing to compare it against."
		return input
	}
	if len(item.Text) > calsync.MaxFeedBytes {
		input.Err = fmt.Sprintf("%s is too big to be a calendar file.", name)
		return input
	}

	feed, err := calsync.ParseICS([]byte(item.Text), ref.Source())
	input.Feed = feed
	if err != nil {
		input.Err = err.Error()
	}
	return input
}

// expandPath turns a leading ~ into the owner's home directory.
//
// A path typed into a form is never touched by a shell, so "~/Downloads/x.ics"
// would otherwise be looked for in a folder literally called "~".
func expandPath(path string) string {
	path = strings.TrimSpace(path)
	if path != "~" && !strings.HasPrefix(path, "~"+string(filepath.Separator)) && !strings.HasPrefix(path, "~/") {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return path
	}
	if path == "~" {
		return home
	}
	return filepath.Join(home, filepath.FromSlash(path[2:]))
}
