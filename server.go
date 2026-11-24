package main

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/sreenivas-sadhu-prabhakara/ota-calendar-sync-guard/internal/calsync"
)

// maxBodyBytes caps every request body. A pasted calendar is the largest
// thing the interface ever sends, and the domain refuses one past its own
// limit anyway.
const maxBodyBytes = 24 << 20 // 24 MiB

// Server wires the local interface and the JSON API over one Store.
//
// Everything is same-origin: the interface is served out of the binary and
// talks to /api on the same loopback address. There is no other origin, no
// cookie, no account, and no outbound request of any kind.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")

	// A page open in another tab must not be able to reach in and change the
	// setup. A browser will not let it read a reply from another origin, but
	// it will let it send one kind of request, so anything that changes
	// something has to arrive as JSON from this same origin.
	if r.Method == http.MethodPut || r.Method == http.MethodPost || r.Method == http.MethodDelete {
		if err := checkLocalRequest(r); err != nil {
			writeError(w, http.StatusForbidden, err)
			return
		}
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/scan", s.handleScan)
	s.mux.HandleFunc("POST /api/scan", s.handleScan)
	s.mux.HandleFunc("GET /api/blocked.ics", s.handleBlocked)
	s.mux.HandleFunc("GET /api/stays.csv", s.handleStaysCSV)

	s.mux.HandleFunc("PUT /api/room", s.handlePutRoom)
	s.mux.HandleFunc("DELETE /api/room", s.handleDeleteRoom)
	s.mux.HandleFunc("PUT /api/channel", s.handlePutChannel)
	s.mux.HandleFunc("DELETE /api/channel", s.handleDeleteChannel)
	s.mux.HandleFunc("PUT /api/feed", s.handlePutFeed)
	s.mux.HandleFunc("DELETE /api/feed", s.handleDeleteFeed)
	s.mux.HandleFunc("PUT /api/settings", s.handlePutSettings)
}

// ───────────────────────── reads ─────────────────────────

type defaultsView struct {
	WindowDays     int `json:"windowDays"`
	StaleDays      int `json:"staleDays"`
	ShortGapNights int `json:"shortGapNights"`
	MaxWindowDays  int `json:"maxWindowDays"`
}

type stateResponse struct {
	Today    string             `json:"today"`
	DataFile string             `json:"dataFile"`
	Settings calsync.Settings   `json:"settings"`
	Rooms    []calsync.Room     `json:"rooms"`
	Channels []calsync.Channel  `json:"channels"`
	Feeds    []calsync.FeedRef  `json:"feeds"`
	LastScan *calsync.ScanStamp `json:"lastScan"`
	Defaults defaultsView       `json:"defaults"`
	Suggest  []calsync.Channel  `json:"suggestedChannels"`
}

// suggestedChannels are the names an owner is most likely to want, offered as
// one-tap buttons. Nothing is pre-created: a property that is not on Agoda
// should not have an Agoda row sitting there looking unwatched.
func suggestedChannels() []calsync.Channel {
	return []calsync.Channel{
		{Name: "Booking.com"},
		{Name: "Airbnb"},
		{Name: "Agoda"},
		{Name: "MakeMyTrip"},
		{Name: "Goibibo"},
		{Name: "Expedia"},
		{Name: "Our own website"},
		{Name: "Walk-ins and phone"},
	}
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := stateResponse{
		Today:    calsync.Today().String(),
		DataFile: s.store.Path(),
		Defaults: defaultsView{
			WindowDays:     calsync.DefaultWindowDays,
			StaleDays:      calsync.DefaultStaleDays,
			ShortGapNights: calsync.DefaultShortGapNights,
			MaxWindowDays:  calsync.MaxWindowDays,
		},
		Suggest: suggestedChannels(),
	}
	s.store.Read(func(book *calsync.Book) {
		out.Settings = book.Settings
		out.Rooms = append(out.Rooms, book.Rooms...)
		out.Channels = append(out.Channels, book.Channels...)
		out.Feeds = append(out.Feeds, book.Feeds...)
		out.LastScan = book.LastScan
	})
	if out.Rooms == nil {
		out.Rooms = []calsync.Room{}
	}
	if out.Channels == nil {
		out.Channels = []calsync.Channel{}
	}
	if out.Feeds == nil {
		out.Feeds = []calsync.FeedRef{}
	}
	writeJSON(w, http.StatusOK, out)
}

type scanRequest struct {
	AsOf   string   `json:"asOf"`
	Pasted []Pasted `json:"pasted"`
}

// handleScan is the check itself. A GET reads the registered files; a POST
// does the same and adds any calendars pasted in for this check only.
func (s *Server) handleScan(w http.ResponseWriter, r *http.Request) {
	var in scanRequest
	if r.Method == http.MethodPost {
		if err := readJSON(w, r, &in); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
	} else {
		in.AsOf = r.URL.Query().Get("asOf")
	}

	asOf, err := optionalDate(in.AsOf)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if len(in.Pasted) > calsync.MaxFeeds {
		writeError(w, http.StatusBadRequest, fmt.Errorf("that is more than %d calendars at once", calsync.MaxFeeds))
		return
	}

	report, err := s.store.Scan(asOf, in.Pasted)
	if err != nil {
		// The report is sound; only the note of when the check ran could not
		// be saved. Say so and show the report anyway.
		writeJSON(w, http.StatusOK, struct {
			calsync.Report
			Warning string `json:"warning"`
		}{report, fmt.Sprintf("the check ran, but the time of it could not be saved: %v", err)})
		return
	}
	writeJSON(w, http.StatusOK, report)
}

// handleBlocked writes the merged blocked-dates calendar for one room.
//
// With ?for=<channel> that channel's own bookings are left out, which is the
// form to import back into it: what remains is exactly the nights the other
// channels have taken and this one does not know about.
func (s *Server) handleBlocked(w http.ResponseWriter, r *http.Request) {
	room := strings.TrimSpace(r.URL.Query().Get("room"))
	if room == "" {
		writeError(w, http.StatusBadRequest, errors.New("which room?"))
		return
	}
	forChannel := strings.TrimSpace(r.URL.Query().Get("for"))
	asOf, err := optionalDate(r.URL.Query().Get("asOf"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	var report calsync.Report
	s.store.Read(func(book *calsync.Book) { report = Scan(book, asOf, nil) })

	roomReport := report.RoomNamed(room)
	if roomReport == nil {
		writeError(w, http.StatusNotFound, fmt.Errorf("there is no room called %q", room))
		return
	}

	blocks := calsync.BuildBlocks(roomReport.Stays, forChannel, report.Window)
	calendar := calsync.Calendar{
		Name:   roomReport.Room + " — blocked dates",
		Room:   roomReport.Room,
		Blocks: blocks,
	}

	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", calsync.FileName(roomReport.Room, forChannel)))
	if err := calsync.EmitICS(w, calendar, timeNow()); err != nil {
		// The headers have gone, so there is nothing useful left to say except
		// to leave a visible marker in the file.
		fmt.Fprintf(w, "\r\nX-ERROR:the calendar stopped early: %v\r\n", err)
	}
}

// handleStaysCSV writes every booking the check read, with the clashing ones
// marked, so the owner has a working list to take to each channel.
func (s *Server) handleStaysCSV(w http.ResponseWriter, r *http.Request) {
	asOf, err := optionalDate(r.URL.Query().Get("asOf"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var report calsync.Report
	s.store.Read(func(book *calsync.Book) { report = Scan(book, asOf, nil) })

	clashing := map[string]int{}
	for _, conflict := range report.Conflicts {
		clashing[stayKey(conflict.A)] += conflict.Count()
		clashing[stayKey(conflict.B)] += conflict.Count()
	}

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="bookings.csv"`)

	out := csv.NewWriter(w)
	defer out.Flush()
	_ = out.Write([]string{"room", "channel", "arrive", "depart", "nights", "clashing nights", "reference", "label", "file", "line", "notes"})
	for _, stay := range report.AllStays() {
		_ = out.Write([]string{
			stay.Room,
			stay.Channel,
			stay.Arrive.String(),
			stay.Depart.String(),
			strconv.Itoa(stay.Nights()),
			strconv.Itoa(clashing[stayKey(stay)]),
			stay.UID,
			stay.Label,
			stay.Source.File,
			strconv.Itoa(stay.Source.Line),
			strings.Join(stay.Notes, "; "),
		})
	}
}

func stayKey(stay calsync.Stay) string {
	return stay.Room + "\x00" + stay.Channel + "\x00" + stay.Arrive.String() + "\x00" + stay.Depart.String() + "\x00" + stay.Source.Where()
}

// ───────────────────────── writes ─────────────────────────

func (s *Server) handlePutRoom(w http.ResponseWriter, r *http.Request) {
	var in calsync.Room
	if err := readJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(book *calsync.Book) error { return book.UpsertRoom(in) }); err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"room": strings.TrimSpace(in.Name)})
}

func (s *Server) handleDeleteRoom(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if err := s.store.Write(func(book *calsync.Book) error { return book.DeleteRoom(name) }); err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": name})
}

func (s *Server) handlePutChannel(w http.ResponseWriter, r *http.Request) {
	var in calsync.Channel
	if err := readJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(book *calsync.Book) error { return book.UpsertChannel(in) }); err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"channel": strings.TrimSpace(in.Name)})
}

func (s *Server) handleDeleteChannel(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if err := s.store.Write(func(book *calsync.Book) error { return book.DeleteChannel(name) }); err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": name})
}

func (s *Server) handlePutFeed(w http.ResponseWriter, r *http.Request) {
	var in calsync.FeedRef
	if err := readJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved calsync.FeedRef
	if err := s.store.Write(func(book *calsync.Book) error {
		out, err := book.UpsertFeed(in)
		saved = out
		return err
	}); err != nil {
		writeError(w, statusFor(err), err)
		return
	}

	// Say straight away whether the file is actually there, rather than
	// letting the owner find out at the next check that they mistyped a path.
	status := readFeedFile(saved, calsync.Today())
	writeJSON(w, http.StatusOK, map[string]any{
		"feed":    saved,
		"read":    status.Err == "",
		"error":   status.Err,
		"stays":   len(status.Feed.Stays),
		"ageDays": status.AgeDays,
	})
}

func (s *Server) handleDeleteFeed(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if err := s.store.Write(func(book *calsync.Book) error { return book.DeleteFeed(id) }); err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": id})
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var in calsync.Settings
	if err := readJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := in.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(book *calsync.Book) error {
		book.Settings = in
		book.Normalise()
		return nil
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"settings": in})
}

// ───────────────────────── plumbing ─────────────────────────

// checkLocalRequest refuses a state-changing request that did not come from
// this tool's own page.
func checkLocalRequest(r *http.Request) error {
	if origin := r.Header.Get("Origin"); origin != "" {
		want := []string{"http://" + r.Host, "https://" + r.Host}
		if origin != want[0] && origin != want[1] {
			return fmt.Errorf("this request came from %s, which is not this tool", origin)
		}
	}
	if r.Method == http.MethodDelete {
		return nil
	}
	kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || kind != "application/json" {
		return errors.New("this request has to be sent as application/json")
	}
	return nil
}

func optionalDate(raw string) (calsync.Date, error) {
	if strings.TrimSpace(raw) == "" {
		return calsync.Date{}, nil
	}
	return calsync.ParseDate(raw)
}

// statusFor maps a domain error onto an HTTP status. Everything the domain
// refuses is the caller's fault except a missing record, which is a 404.
func statusFor(err error) int {
	if errors.Is(err, calsync.ErrNotFound) {
		return http.StatusNotFound
	}
	return http.StatusBadRequest
}

func readJSON(w http.ResponseWriter, r *http.Request, into any) error {
	body := http.MaxBytesReader(w, r.Body, maxBodyBytes)
	defer body.Close()
	dec := json.NewDecoder(body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return fmt.Errorf("the request could not be read: %w", err)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("the request carried more than one object")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		// The status line has gone, so there is nothing useful left to say to
		// the caller; the browser will show a broken reply and the owner will
		// reload.
		return
	}
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
