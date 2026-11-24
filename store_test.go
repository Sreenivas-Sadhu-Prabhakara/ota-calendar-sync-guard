package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/sreenivas-sadhu-prabhakara/ota-calendar-sync-guard/internal/calsync"
)

func TestOpenStoreWithNoFileYet(t *testing.T) {
	path := filepath.Join(t.TempDir(), "setup.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	if store.Path() != path {
		t.Errorf("Path() = %q, want the absolute path %q", store.Path(), path)
	}
	// Opening must not create the file: an owner who runs the tool to look at
	// it should not find a stray file afterwards.
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("opening created the data file before anything was saved")
	}

	var settings calsync.Settings
	store.Read(func(book *calsync.Book) { settings = book.Settings })
	if settings.WindowDays != calsync.DefaultWindowDays {
		t.Errorf("a fresh setup = %+v, want the defaults", settings)
	}
}

func TestStoreSavesAtomicallyAndReloads(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "setup.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}

	if err := store.Write(func(book *calsync.Book) error {
		book.Settings.Property = "Sea Breeze Homestay"
		if err := book.UpsertRoom(calsync.Room{Name: "Garden Room"}); err != nil {
			return err
		}
		return book.UpsertChannel(calsync.Channel{Name: "Airbnb"})
	}); err != nil {
		t.Fatalf("Write: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("the data file was not written: %v", err)
	}
	if runtime.GOOS != "windows" {
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Errorf("the data file is mode %04o, want 0600: it names the folders a property's calendars sit in", mode)
		}
	}

	// No temporary file may be left behind.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.Contains(entry.Name(), ".tmp-") {
			t.Errorf("a temporary file was left behind: %s", entry.Name())
		}
	}

	// It must be readable JSON that comes back the same.
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("the data file is not valid JSON: %v", err)
	}

	again, err := OpenStore(path)
	if err != nil {
		t.Fatalf("reopening: %v", err)
	}
	var book calsync.Book
	again.Read(func(loaded *calsync.Book) { book = *loaded })
	if book.Settings.Property != "Sea Breeze Homestay" {
		t.Errorf("property came back as %q", book.Settings.Property)
	}
	if len(book.Rooms) != 1 || len(book.Channels) != 1 {
		t.Errorf("rooms and channels came back as %+v / %+v", book.Rooms, book.Channels)
	}
}

func TestStoreWriteKeepsNothingWhenTheChangeFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "setup.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}

	if err := store.Write(func(book *calsync.Book) error {
		return book.UpsertRoom(calsync.Room{Name: ""}) // refused by the domain
	}); err == nil {
		t.Fatal("Write accepted a room with no name")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("a refused change still wrote the data file")
	}
	store.Read(func(book *calsync.Book) {
		if len(book.Rooms) != 0 {
			t.Errorf("a refused change left %d rooms behind", len(book.Rooms))
		}
	})
}

func TestOpenStoreRefusesABrokenFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "setup.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err == nil {
		t.Fatal("OpenStore accepted a file that is not JSON")
	} else if !strings.Contains(err.Error(), "not valid JSON") {
		t.Errorf("the message is %q; it should say which file and why", err)
	}
}

func TestOpenStoreTreatsAnEmptyFileAsFresh(t *testing.T) {
	path := filepath.Join(t.TempDir(), "setup.json")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	store.Read(func(book *calsync.Book) {
		if book.Settings.WindowDays != calsync.DefaultWindowDays {
			t.Errorf("settings = %+v, want the defaults", book.Settings)
		}
	})
}

func TestOpenStoreTidiesWhatItLoads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "setup.json")
	// A file edited by hand: untrimmed names, a feed pointing at a room that
	// is not there, and no settings at all.
	body := `{
	  "rooms": [{"name": "  Garden Room  "}],
	  "channels": [{"name": "Airbnb"}],
	  "feeds": [
	    {"channel": "Airbnb", "room": "Garden Room", "path": " /a.ics "},
	    {"channel": "Airbnb", "room": "Treehouse", "path": "/b.ics"}
	  ]
	}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	store.Read(func(book *calsync.Book) {
		if len(book.Rooms) != 1 || book.Rooms[0].Name != "Garden Room" {
			t.Errorf("rooms = %+v", book.Rooms)
		}
		if len(book.Feeds) != 1 {
			t.Fatalf("feeds = %+v, want the one pointing at a room that exists", book.Feeds)
		}
		if book.Feeds[0].Path != "/a.ics" || book.Feeds[0].ID == "" {
			t.Errorf("feed = %+v", book.Feeds[0])
		}
		if book.Settings.WindowDays != calsync.DefaultWindowDays {
			t.Errorf("settings = %+v, want the defaults filled in", book.Settings)
		}
	})
}

func TestStoreScanRecordsWhenItRan(t *testing.T) {
	file := write(t, "airbnb.ics", calendar(vevent("a", "2026-03-10", "2026-03-13"), vevent("b", "2026-03-12", "2026-03-15")), 0)
	path := filepath.Join(t.TempDir(), "setup.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	if err := store.Write(func(book *calsync.Book) error {
		if err := book.UpsertRoom(calsync.Room{Name: "Garden Room"}); err != nil {
			return err
		}
		if err := book.UpsertChannel(calsync.Channel{Name: "Airbnb"}); err != nil {
			return err
		}
		_, err := book.UpsertFeed(calsync.FeedRef{Channel: "Airbnb", Room: "Garden Room", Path: file})
		return err
	}); err != nil {
		t.Fatalf("setting up: %v", err)
	}

	report, err := store.Scan(calsync.MustDate("2026-03-01"), nil)
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	// Two bookings in one file overlapping on the 12th: a clash inside one
	// channel's own calendar, which is usually a stale export.
	if report.Totals.DoubleBookedNights != 1 {
		t.Errorf("double-booked nights = %d, want 1", report.Totals.DoubleBookedNights)
	}
	if report.Totals.CrossConflicts != 0 {
		t.Errorf("a clash inside one channel was marked as crossing channels")
	}

	var stamp *calsync.ScanStamp
	store.Read(func(book *calsync.Book) { stamp = book.LastScan })
	if stamp == nil {
		t.Fatal("the check was not recorded")
	}
	if stamp.At.IsZero() {
		t.Error("the check has no time on it")
	}
	if stamp.Conflicts != report.Totals.LiveConflicts || stamp.Nights != report.Totals.DoubleBookedNights {
		t.Errorf("the record %+v does not match the report %+v", stamp, report.Totals)
	}

	// It survives a reload, which is the point: a guard nobody has run for
	// nine days is not guarding anything.
	again, err := OpenStore(path)
	if err != nil {
		t.Fatalf("reopening: %v", err)
	}
	again.Read(func(book *calsync.Book) {
		if book.LastScan == nil || book.LastScan.Nights != stamp.Nights {
			t.Errorf("the record did not survive a reload: %+v", book.LastScan)
		}
	})
}

func TestStoreReplaceBook(t *testing.T) {
	path := filepath.Join(t.TempDir(), "setup.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}

	replacement := calsync.NewBook()
	replacement.Settings.Property = "Hill View"
	if err := replacement.UpsertRoom(calsync.Room{Name: " Cottage "}); err != nil {
		t.Fatal(err)
	}
	if err := store.ReplaceBook(replacement); err != nil {
		t.Fatalf("ReplaceBook: %v", err)
	}
	store.Read(func(book *calsync.Book) {
		if book.Settings.Property != "Hill View" || len(book.Rooms) != 1 || book.Rooms[0].Name != "Cottage" {
			t.Errorf("book = %+v", book)
		}
	})

	if err := store.ReplaceBook(nil); err == nil {
		t.Error("ReplaceBook accepted nothing at all")
	}
	bad := calsync.NewBook()
	bad.Settings.WindowDays = -1
	if err := store.ReplaceBook(bad); err == nil {
		t.Error("ReplaceBook accepted settings that do not validate")
	}
	store.Read(func(book *calsync.Book) {
		if book.Settings.Property != "Hill View" {
			t.Error("a refused replacement changed the setup anyway")
		}
	})
}

func TestStoreCreatesAMissingDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "deeper", "setup.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	if err := store.Write(func(book *calsync.Book) error {
		return book.UpsertRoom(calsync.Room{Name: "Garden Room"})
	}); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("the data file was not written into a folder that did not exist: %v", err)
	}
}
