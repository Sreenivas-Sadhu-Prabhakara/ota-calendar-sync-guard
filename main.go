// Command ota-calendar-sync-guard finds the double bookings that happen when
// a small property sells the same room through more than one booking channel.
//
// The owner downloads each channel's calendar export — the .ics file Booking.com,
// Airbnb, Agoda and their own website all publish — and points this tool at
// the files. It reads every one, lines the bookings up per room, finds the
// nights two channels have both sold, and writes back one merged
// blocked-dates calendar to import everywhere.
//
// It does not fetch anything. There is no polling, no subscription to a feed
// address, and no connection to any channel: it reads files that are already
// on the machine and nothing else. That is a deliberate limit, and it is why
// the tool works on a homestay's own laptop with no account anywhere.
//
// It is one binary with no dependencies. It serves a small interface on the
// loopback address and keeps the list of rooms, channels and file paths in a
// plain JSON file on the same machine. It makes no outbound network
// connections of any kind: no telemetry, no update check, no portal.
package main

import (
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

//go:embed web
var webFiles embed.FS

// timeNow is the clock, named in one place so a test can hold it still.
var timeNow = time.Now

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "address to listen on; loopback only unless you deliberately change it")
	data := flag.String("data", "./ota-calendar-sync-guard-data.json", "path to the local data file")
	flag.Parse()

	if err := run(*addr, *data); err != nil {
		log.Fatalf("ota-calendar-sync-guard: %v", err)
	}
}

func run(addr, data string) error {
	store, err := OpenStore(data)
	if err != nil {
		return err
	}

	ui, err := fs.Sub(webFiles, "web")
	if err != nil {
		return fmt.Errorf("could not open the embedded interface: %w", err)
	}

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("could not listen on %s: %w", addr, err)
	}

	server := &http.Server{
		Handler:           NewServer(store, ui),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	out := log.New(os.Stdout, "", 0)
	out.Printf("Calendar sync guard for small properties")
	out.Printf("  open      http://%s", listener.Addr().String())
	out.Printf("  data file %s", store.Path())
	out.Printf("  offline   it reads the .ics files you point it at and nothing else; stop with Ctrl-C")

	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
