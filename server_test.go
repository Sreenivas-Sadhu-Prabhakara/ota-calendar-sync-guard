package main

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sreenivas-sadhu-prabhakara/ota-calendar-sync-guard/internal/calsync"
)

func newTestServer(t *testing.T) (*Server, *Store) {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "setup.json"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	ui, err := fs.Sub(webFiles, "web")
	if err != nil {
		t.Fatalf("the embedded interface could not be opened: %v", err)
	}
	return NewServer(store, ui), store
}

// call sends one request and gives back the recorder. A body means JSON.
func call(t *testing.T, server *Server, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var request *http.Request
	if body == nil {
		request = httptest.NewRequest(method, path, nil)
	} else {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("encoding the request: %v", err)
		}
		request = httptest.NewRequest(method, path, strings.NewReader(string(raw)))
		request.Header.Set("Content-Type", "application/json")
	}
	recorder := httptest.NewRecorder()
	server.ServeHTTP(recorder, request)
	return recorder
}

func decode(t *testing.T, recorder *httptest.ResponseRecorder, into any) {
	t.Helper()
	if err := json.Unmarshal(recorder.Body.Bytes(), into); err != nil {
		t.Fatalf("the reply is not JSON (%d): %s", recorder.Code, recorder.Body.String())
	}
}

func mustCall(t *testing.T, server *Server, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	recorder := call(t, server, method, path, body)
	if recorder.Code != http.StatusOK {
		t.Fatalf("%s %s = %d: %s", method, path, recorder.Code, recorder.Body.String())
	}
	return recorder
}

func TestServerServesTheEmbeddedInterface(t *testing.T) {
	server, _ := newTestServer(t)
	for _, path := range []string{"/", "/assets/app.js", "/assets/app.css", "/assets/style.css", "/assets/accent.css", "/assets/theme-init.js", "/assets/favicon.svg"} {
		t.Run(path, func(t *testing.T) {
			recorder := call(t, server, "GET", path, nil)
			if recorder.Code != http.StatusOK {
				t.Fatalf("GET %s = %d", path, recorder.Code)
			}
			if recorder.Body.Len() == 0 {
				t.Errorf("GET %s came back empty", path)
			}
		})
	}
	if got := call(t, server, "GET", "/assets/nope.js", nil).Code; got != http.StatusNotFound {
		t.Errorf("a file that is not there = %d, want 404", got)
	}
}

func TestServerSetsItsHeaders(t *testing.T) {
	server, _ := newTestServer(t)
	recorder := mustCall(t, server, "GET", "/api/state", nil)
	for header, want := range map[string]string{
		"X-Content-Type-Options": "nosniff",
		"Referrer-Policy":        "no-referrer",
		"Cache-Control":          "no-store",
	} {
		if got := recorder.Header().Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
}

func TestServerState(t *testing.T) {
	server, store := newTestServer(t)
	var state stateResponse
	decode(t, mustCall(t, server, "GET", "/api/state", nil), &state)

	if state.Today != calsync.Today().String() {
		t.Errorf("today = %q", state.Today)
	}
	if state.DataFile != store.Path() {
		t.Errorf("the data file is reported as %q, want %q", state.DataFile, store.Path())
	}
	if state.Settings.WindowDays != calsync.DefaultWindowDays {
		t.Errorf("settings = %+v", state.Settings)
	}
	if state.Defaults.MaxWindowDays != calsync.MaxWindowDays {
		t.Errorf("defaults = %+v", state.Defaults)
	}
	if len(state.Suggest) == 0 {
		t.Error("no channels were suggested")
	}

	// Lists must be empty lists, not null, or the interface has to guard
	// every loop.
	raw := mustCall(t, server, "GET", "/api/state", nil).Body.String()
	for _, field := range []string{`"rooms":[]`, `"channels":[]`, `"feeds":[]`} {
		if !strings.Contains(raw, field) {
			t.Errorf("the reply does not contain %s: %s", field, raw)
		}
	}
	if !strings.Contains(raw, `"lastScan":null`) {
		t.Errorf("a setup that has never been checked does not say so: %s", raw)
	}
}

func TestServerTheWholeJourney(t *testing.T) {
	server, _ := newTestServer(t)

	// 1. Set the property up.
	mustCall(t, server, "PUT", "/api/room", map[string]any{"name": "Garden Room", "note": "sleeps 3"})
	mustCall(t, server, "PUT", "/api/channel", map[string]any{"name": "Booking.com"})
	mustCall(t, server, "PUT", "/api/channel", map[string]any{"name": "Airbnb"})

	// 2. Register one calendar file per channel, with a clash in them: the
	// night of 10 March is sold by both.
	booking := write(t, "booking.ics", calendar(vevent("bk-1", "2026-03-07", "2026-03-11")), 0)
	airbnb := write(t, "airbnb.ics", calendar(vevent("ab-1", "2026-03-10", "2026-03-13")), 0)

	var added struct {
		Feed  calsync.FeedRef `json:"feed"`
		Read  bool            `json:"read"`
		Stays int             `json:"stays"`
		Error string          `json:"error"`
	}
	decode(t, mustCall(t, server, "PUT", "/api/feed", map[string]any{
		"channel": "Booking.com", "room": "Garden Room", "path": booking,
	}), &added)
	if !added.Read || added.Stays != 1 {
		t.Fatalf("registering a good file reported %+v", added)
	}
	mustCall(t, server, "PUT", "/api/feed", map[string]any{
		"channel": "Airbnb", "room": "Garden Room", "path": airbnb,
	})

	// 3. Run the check.
	var report calsync.Report
	decode(t, mustCall(t, server, "GET", "/api/scan?asOf=2026-03-01", nil), &report)

	if report.Totals.DoubleBookedNights != 1 {
		t.Fatalf("double-booked nights = %d, want 1: %s", report.Totals.DoubleBookedNights, report.Verdict)
	}
	if report.Totals.CrossConflicts != 1 {
		t.Errorf("cross-channel clashes = %d, want 1", report.Totals.CrossConflicts)
	}
	if len(report.Conflicts) != 1 || report.Conflicts[0].Nights.From.String() != "2026-03-10" {
		t.Fatalf("conflicts = %+v", report.Conflicts)
	}
	if !strings.Contains(report.Verdict, "double-booked across channels") {
		t.Errorf("verdict = %q", report.Verdict)
	}

	// 4. The blocked-dates calendar for the owner's own copy covers both
	// bookings merged: 7 to 13 March, six nights.
	recorder := mustCall(t, server, "GET", "/api/blocked.ics?room=Garden%20Room&asOf=2026-03-01", nil)
	if got := recorder.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/calendar") {
		t.Errorf("Content-Type = %q", got)
	}
	if got := recorder.Header().Get("Content-Disposition"); !strings.Contains(got, "blocked-garden-room.ics") {
		t.Errorf("Content-Disposition = %q", got)
	}
	body := recorder.Body.String()
	for _, want := range []string{"BEGIN:VCALENDAR\r\n", "DTSTART;VALUE=DATE:20260307\r\n", "DTEND;VALUE=DATE:20260313\r\n", "END:VCALENDAR\r\n"} {
		if !strings.Contains(body, want) {
			t.Errorf("the calendar does not contain %q:\n%s", want, body)
		}
	}
	if n := strings.Count(body, "BEGIN:VEVENT"); n != 1 {
		t.Errorf("the calendar has %d events, want the two bookings merged into 1", n)
	}

	// 5. The version for Booking.com leaves its own booking out, so what is
	// left is exactly the nights it does not know about: 11 to 13 March.
	forBooking := mustCall(t, server, "GET", "/api/blocked.ics?room=Garden%20Room&for=Booking.com&asOf=2026-03-01", nil)
	if got := forBooking.Header().Get("Content-Disposition"); !strings.Contains(got, "blocked-garden-room-for-booking-com.ics") {
		t.Errorf("Content-Disposition = %q", got)
	}
	body = forBooking.Body.String()
	if !strings.Contains(body, "DTSTART;VALUE=DATE:20260310") || !strings.Contains(body, "DTEND;VALUE=DATE:20260313") {
		t.Errorf("the calendar for Booking.com is not just Airbnb's nights:\n%s", body)
	}
	if strings.Contains(body, "20260307") {
		t.Error("the calendar for Booking.com carries its own booking back to it")
	}
	// It must not tell one channel about another.
	if strings.Contains(body, "Airbnb") || strings.Contains(body, "Booking.com") {
		t.Error("the calendar names a channel")
	}

	// 6. Whatever it writes, it can read back.
	feed, err := calsync.ParseICS([]byte(body), calsync.FeedSource{File: "out.ics", Channel: "x", Room: "Garden Room"})
	if err != nil {
		t.Fatalf("the tool cannot read its own calendar: %v", err)
	}
	if len(feed.Stays) != 1 || feed.Stays[0].Nights() != 3 {
		t.Fatalf("read back %+v, want one block of three nights", feed.Stays)
	}

	// 7. The CSV names both sides of the clash.
	csv := mustCall(t, server, "GET", "/api/stays.csv?asOf=2026-03-01", nil)
	if got := csv.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/csv") {
		t.Errorf("Content-Type = %q", got)
	}
	lines := strings.Split(strings.TrimSpace(csv.Body.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("the CSV has %d lines, want a header and two bookings:\n%s", len(lines), csv.Body.String())
	}
	if !strings.Contains(lines[0], "clashing nights") {
		t.Errorf("the CSV header = %q", lines[0])
	}
	for _, line := range lines[1:] {
		if !strings.Contains(line, "Garden Room") {
			t.Errorf("a CSV row has no room: %q", line)
		}
		fields := strings.Split(line, ",")
		if len(fields) < 6 || fields[5] != "1" {
			t.Errorf("a CSV row does not show its one clashing night: %q", line)
		}
	}

	// 8. The check was recorded.
	var state stateResponse
	decode(t, mustCall(t, server, "GET", "/api/state", nil), &state)
	if state.LastScan == nil || state.LastScan.Nights != 1 {
		t.Errorf("last check = %+v", state.LastScan)
	}
}

func TestServerScanWithAPastedCalendar(t *testing.T) {
	server, _ := newTestServer(t)
	mustCall(t, server, "PUT", "/api/room", map[string]any{"name": "Garden Room"})
	mustCall(t, server, "PUT", "/api/channel", map[string]any{"name": "Booking.com"})
	booking := write(t, "booking.ics", calendar(vevent("bk-1", "2026-03-07", "2026-03-11")), 0)
	mustCall(t, server, "PUT", "/api/feed", map[string]any{"channel": "Booking.com", "room": "Garden Room", "path": booking})

	var report calsync.Report
	decode(t, mustCall(t, server, "POST", "/api/scan", map[string]any{
		"asOf": "2026-03-01",
		"pasted": []map[string]string{{
			"channel": "Airbnb",
			"room":    "Garden Room",
			"name":    "attachment.ics",
			"text":    calendar(vevent("ab-1", "2026-03-10", "2026-03-13")),
		}},
	}), &report)

	if report.Totals.DoubleBookedNights != 1 {
		t.Fatalf("a pasted calendar did not take part: %+v", report.Totals)
	}
	if report.Totals.Feeds != 2 {
		t.Errorf("feeds = %d, want the registered one and the pasted one", report.Totals.Feeds)
	}

	// Nothing about the pasted one was saved.
	var state stateResponse
	decode(t, mustCall(t, server, "GET", "/api/state", nil), &state)
	if len(state.Feeds) != 1 {
		t.Errorf("the setup now holds %d feeds; a pasted calendar must not be saved", len(state.Feeds))
	}
}

func TestServerRefusesBadInput(t *testing.T) {
	server, _ := newTestServer(t)
	mustCall(t, server, "PUT", "/api/room", map[string]any{"name": "Garden Room"})
	mustCall(t, server, "PUT", "/api/channel", map[string]any{"name": "Airbnb"})

	cases := []struct {
		name   string
		method string
		path   string
		body   any
		status int
	}{
		{name: "a room with no name", method: "PUT", path: "/api/room", body: map[string]any{"name": " "}, status: 400},
		{name: "a channel with no name", method: "PUT", path: "/api/channel", body: map[string]any{"name": ""}, status: 400},
		{name: "a feed with no path", method: "PUT", path: "/api/feed", body: map[string]any{"channel": "Airbnb", "room": "Garden Room"}, status: 400},
		{name: "a feed for a room that is not set up", method: "PUT", path: "/api/feed", body: map[string]any{"channel": "Airbnb", "room": "Treehouse", "path": "/a.ics"}, status: 404},
		{name: "a feed for a channel that is not set up", method: "PUT", path: "/api/feed", body: map[string]any{"channel": "Expedia", "room": "Garden Room", "path": "/a.ics"}, status: 404},
		{name: "a window of no days", method: "PUT", path: "/api/settings", body: map[string]any{"windowDays": 0, "staleDays": 2, "shortGapNights": 1}, status: 400},
		{name: "a window past the limit", method: "PUT", path: "/api/settings", body: map[string]any{"windowDays": 99999, "staleDays": 2, "shortGapNights": 1}, status: 400},
		{name: "a field the API does not have", method: "PUT", path: "/api/room", body: map[string]any{"name": "A", "colour": "blue"}, status: 400},
		{name: "a date that does not exist", method: "GET", path: "/api/scan?asOf=2026-02-30", status: 400},
		{name: "a date that is not a date", method: "GET", path: "/api/scan?asOf=soon", status: 400},
		{name: "a blocked calendar with no room", method: "GET", path: "/api/blocked.ics", status: 400},
		{name: "a blocked calendar for a room that is not there", method: "GET", path: "/api/blocked.ics?room=Treehouse", status: 404},
		{name: "deleting a room that is not there", method: "DELETE", path: "/api/room?name=Treehouse", status: 404},
		{name: "deleting a channel that is not there", method: "DELETE", path: "/api/channel?name=Expedia", status: 404},
		{name: "deleting a feed that is not there", method: "DELETE", path: "/api/feed?id=nope", status: 404},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			recorder := call(t, server, c.method, c.path, c.body)
			if recorder.Code != c.status {
				t.Fatalf("%s %s = %d, want %d: %s", c.method, c.path, recorder.Code, c.status, recorder.Body.String())
			}
			var reply struct {
				Error string `json:"error"`
			}
			decode(t, recorder, &reply)
			if strings.TrimSpace(reply.Error) == "" {
				t.Error("the refusal carries no message for the owner")
			}
		})
	}
}

// TestServerRefusesRequestsFromElsewhere covers the one thing a local tool
// still has to guard: a page open in another tab trying to change the setup.
func TestServerRefusesRequestsFromElsewhere(t *testing.T) {
	server, _ := newTestServer(t)

	t.Run("a form post from another origin", func(t *testing.T) {
		request := httptest.NewRequest("PUT", "/api/room", strings.NewReader(`{"name":"Sneaky"}`))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		recorder := httptest.NewRecorder()
		server.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusForbidden {
			t.Fatalf("= %d, want 403", recorder.Code)
		}
	})

	t.Run("an origin that is not this tool", func(t *testing.T) {
		request := httptest.NewRequest("PUT", "/api/room", strings.NewReader(`{"name":"Sneaky"}`))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Origin", "https://somewhere.example")
		recorder := httptest.NewRecorder()
		server.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusForbidden {
			t.Fatalf("= %d, want 403", recorder.Code)
		}
	})

	t.Run("a delete from another origin", func(t *testing.T) {
		request := httptest.NewRequest("DELETE", "/api/room?name=Garden%20Room", nil)
		request.Header.Set("Origin", "https://somewhere.example")
		recorder := httptest.NewRecorder()
		server.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusForbidden {
			t.Fatalf("= %d, want 403", recorder.Code)
		}
	})

	t.Run("this tool's own page", func(t *testing.T) {
		request := httptest.NewRequest("PUT", "/api/room", strings.NewReader(`{"name":"Garden Room"}`))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Origin", "http://"+request.Host)
		recorder := httptest.NewRecorder()
		server.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusOK {
			t.Fatalf("= %d, want 200: %s", recorder.Code, recorder.Body.String())
		}
	})

	// A read is never refused on these grounds: a browser will not hand the
	// reply to another origin anyway, and the interface's own fetch calls
	// carry no Origin header.
	t.Run("reads are untouched", func(t *testing.T) {
		request := httptest.NewRequest("GET", "/api/state", nil)
		request.Header.Set("Origin", "https://somewhere.example")
		recorder := httptest.NewRecorder()
		server.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusOK {
			t.Fatalf("= %d, want 200", recorder.Code)
		}
	})
}

func TestServerRegisteringAFileThatIsNotThereSaysSo(t *testing.T) {
	server, _ := newTestServer(t)
	mustCall(t, server, "PUT", "/api/room", map[string]any{"name": "Garden Room"})
	mustCall(t, server, "PUT", "/api/channel", map[string]any{"name": "Airbnb"})

	var reply struct {
		Feed  calsync.FeedRef `json:"feed"`
		Read  bool            `json:"read"`
		Error string          `json:"error"`
	}
	// The path is saved, because the file may simply not have been downloaded
	// yet, but the owner is told at once rather than finding out next week.
	decode(t, mustCall(t, server, "PUT", "/api/feed", map[string]any{
		"channel": "Airbnb", "room": "Garden Room", "path": "/no/such/file.ics",
	}), &reply)
	if reply.Read {
		t.Fatal("a file that is not there was reported as read")
	}
	if !strings.Contains(reply.Error, "there is no file at") {
		t.Errorf("the message is %q", reply.Error)
	}
	if reply.Feed.ID == "" {
		t.Error("the feed was not saved")
	}
}

func TestServerDeleteRoomWhileAFileUsesIt(t *testing.T) {
	server, _ := newTestServer(t)
	mustCall(t, server, "PUT", "/api/room", map[string]any{"name": "Garden Room"})
	mustCall(t, server, "PUT", "/api/channel", map[string]any{"name": "Airbnb"})
	mustCall(t, server, "PUT", "/api/feed", map[string]any{"channel": "Airbnb", "room": "Garden Room", "path": "/a.ics"})

	recorder := call(t, server, "DELETE", "/api/room?name=Garden%20Room", nil)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("= %d, want 400", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), "remove those first") {
		t.Errorf("the refusal does not say what to do: %s", recorder.Body.String())
	}

	var state stateResponse
	decode(t, mustCall(t, server, "GET", "/api/state", nil), &state)
	if len(state.Rooms) != 1 {
		t.Error("the room was removed anyway")
	}
}

func TestServerSettingsRoundTrip(t *testing.T) {
	server, _ := newTestServer(t)
	mustCall(t, server, "PUT", "/api/settings", map[string]any{
		"property": "  Sea Breeze Homestay  ", "windowDays": 90, "staleDays": 1, "shortGapNights": 2,
	})
	var state stateResponse
	decode(t, mustCall(t, server, "GET", "/api/state", nil), &state)
	if state.Settings.Property != "Sea Breeze Homestay" {
		t.Errorf("property = %q, want it trimmed", state.Settings.Property)
	}
	if state.Settings.WindowDays != 90 || state.Settings.StaleDays != 1 || state.Settings.ShortGapNights != 2 {
		t.Errorf("settings = %+v", state.Settings)
	}

	// The window really does move the blocked-dates calendar's horizon.
	var report calsync.Report
	decode(t, mustCall(t, server, "GET", "/api/scan?asOf=2026-03-01", nil), &report)
	if report.Window.To.String() != "2026-05-30" {
		t.Errorf("the window ends %s, want 90 days on from 1 March", report.Window.To)
	}
}

func TestServerMethodsThatDoNotExist(t *testing.T) {
	server, _ := newTestServer(t)
	cases := []struct{ method, path string }{
		{method: "POST", path: "/api/room"},
		{method: "GET", path: "/api/settings"},
		{method: "DELETE", path: "/api/settings"},
		{method: "POST", path: "/api/blocked.ics"},
	}
	for _, c := range cases {
		t.Run(c.method+" "+c.path, func(t *testing.T) {
			recorder := call(t, server, c.method, c.path, map[string]any{"name": "x"})
			if recorder.Code == http.StatusOK {
				t.Errorf("%s %s was accepted", c.method, c.path)
			}
		})
	}
}
