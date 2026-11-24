package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/sreenivas-sadhu-prabhakara/ota-calendar-sync-guard/internal/calsync"
)

// Store keeps the setup in memory and on disk in one plain JSON file.
//
// There is no database and no server. The file sits wherever the owner points
// -data at, so it can live in a folder that is already backed up. Writes go to
// a temporary file in the same directory and are then renamed over the old
// one, so a power cut or a full disk leaves the previous good file rather than
// half a file.
//
// What it holds is a list of rooms, channels and file paths. The bookings
// themselves are never copied into it: they live in the channels' own files,
// are read fresh on every check, and are gone from memory when the check ends.
type Store struct {
	mu   sync.RWMutex
	path string
	book *calsync.Book
}

// OpenStore loads the data file, or starts an empty setup if there is not one
// yet. The file is not created until something is saved.
func OpenStore(path string) (*Store, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("data file %s: %w", path, err)
	}
	store := &Store{path: absolute, book: calsync.NewBook()}

	raw, err := os.ReadFile(absolute)
	if errors.Is(err, fs.ErrNotExist) {
		return store, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read the data file %s: %w", absolute, err)
	}
	if len(raw) == 0 {
		return store, nil
	}

	loaded := calsync.NewBook()
	if err := json.Unmarshal(raw, loaded); err != nil {
		return nil, fmt.Errorf("the data file %s is not valid JSON: %w", absolute, err)
	}
	loaded.Normalise()
	store.book = loaded
	return store, nil
}

// Path is where the data file lives. The interface shows it, so the owner
// always knows which file they are looking at.
func (s *Store) Path() string { return s.path }

// Read runs fn against the setup under a read lock. fn must not keep the
// pointer or change anything behind it.
func (s *Store) Read(fn func(book *calsync.Book)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fn(s.book)
}

// Write runs fn against the setup under a write lock and saves the file if fn
// succeeds. Nothing is saved when fn fails.
func (s *Store) Write(fn func(book *calsync.Book) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := fn(s.book); err != nil {
		return err
	}
	return s.save()
}

// Scan reads every registered calendar file and records that the check
// happened, so the screen can say how long it has been.
//
// The files are read under the read lock and the stamp is written under the
// write lock afterwards. A failure to save the stamp is not allowed to lose
// the report: knowing about a double booking matters more than remembering
// when it was found.
func (s *Store) Scan(asOf calsync.Date, pasted []Pasted) (calsync.Report, error) {
	var report calsync.Report
	s.Read(func(book *calsync.Book) { report = Scan(book, asOf, pasted) })

	stamp := calsync.ScanStamp{
		At:        timeNow(),
		Stays:     report.Totals.Stays,
		Conflicts: report.Totals.LiveConflicts,
		Nights:    report.Totals.DoubleBookedNights,
		Serious:   report.Totals.Serious,
	}
	err := s.Write(func(book *calsync.Book) error {
		book.LastScan = &stamp
		return nil
	})
	return report, err
}

// ReplaceBook swaps the whole setup, which is what restoring a saved copy
// does. It is validated and tidied before it is kept.
func (s *Store) ReplaceBook(book *calsync.Book) error {
	if book == nil {
		return errors.New("there is nothing to restore")
	}
	if err := book.Settings.Validate(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	book.Normalise()
	s.book = book
	return s.save()
}

// save writes the data file atomically: a temporary file in the same
// directory, flushed to disk, then renamed over the target.
func (s *Store) save() error {
	raw, err := json.MarshalIndent(s.book, "", "  ")
	if err != nil {
		return fmt.Errorf("could not encode the setup: %w", err)
	}
	raw = append(raw, '\n')

	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("could not create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(s.path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("could not write beside %s: %w", s.path, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // harmless once the rename has happened

	// The file names the folders a property's calendars sit in, so it is
	// readable by its owner and nobody else.
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("could not set permissions on %s: %w", tmpName, err)
	}
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return fmt.Errorf("could not write %s: %w", tmpName, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("could not flush %s: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("could not close %s: %w", tmpName, err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("could not replace %s: %w", s.path, err)
	}
	return nil
}
