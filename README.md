# OTA Calendar Sync Guard

**An offline double-booking checker for homestays and small hotels that sell the same rooms through more than one booking site.**

Two channels sold the same room for the same night and you find out when the second guest is at the gate. This reads the calendar files you download from each channel, finds the nights that clash, and writes back one merged blocked-dates calendar for you to import everywhere.

It is a single Go binary with no dependencies. It serves a small interface on `127.0.0.1`, stores its setup in one JSON file on the same machine, and makes **no outbound network connections of any kind**.

## What it does not do

**It does not sync anything, and it cannot.** It never connects to Booking.com, Airbnb, Agoda, MakeMyTrip or any other channel. It does not subscribe to a feed address and it does not poll.

What it reads is **files you give it**: the `.ics` export you downloaded, sitting on your own disk. What it writes is a file **you** import. Between your download and your import, nothing is watching — a booking taken five minutes after you exported will not be in the check.

That limit is deliberate. A tool that polls needs your channel credentials, a server that is always on, and your guest list leaving the building. This one needs a laptop and two minutes. For a property on three channels, a check each morning catches the clash while there is still time to move somebody.

## What it does

- **Finds the nights sold twice.** Every booking from every channel, lined up per room, with the exact clashing nights and the file and line number each side came from.
- **Writes one merged blocked-dates calendar** per room, ready to import into each channel. Ask for the version *for* a channel and its own bookings are left out, so what you hand it is exactly the gap it does not know about.
- **Shows the availability left** per room: the blocked runs, the free gaps, and the one-night holes that are hardest to sell.
- **Lists the same-day turnarounds** — not faults, but the days somebody has to clean the room between two guests.
- **Says what it could not see**: which files failed, how old each one is, and every room-and-channel pairing with no file registered at all. That last list is where double bookings actually come from.

## Who it's for

The four-room homestay in Coorg on Booking.com and Airbnb. The guest house in Palawan on Agoda and its own website. The two-cottage place that also takes walk-ins. Anyone whose calendars do not talk to each other.

## The rule it implements

**No statute or regulator is involved.** No tourism law in India or the Philippines says how a property must keep its calendars, and this is not a compliance tool. What it implements is a technical standard and one piece of arithmetic.

### Half-open nights

A booking is a run of nights, not days. Arrive on the 10th, leave on the 12th: the nights of the 10th and the 11th, written `[10, 12)`. The arrival is in, the departure morning is out. So:

| One booking | Another | Verdict |
| --- | --- | --- |
| leaves on the 10th | arrives on the 10th | **Not a clash** — a same-day turnaround |
| leaves on the 11th | arrives on the 10th | **A clash** — the night of the 10th is sold twice |
| 10th to the 11th | 11th to the 12th | Not a clash — two one-night stays, back to back |
| 10th to the 11th | 10th to the 11th | A clash of one night |
| 1st to the 10th | 7th to the 20th | A clash of three nights |

Get the first row wrong and the tool cries wolf on every normal back-to-back booking until you stop reading it. Get the second row wrong and it says nothing while two parties arrive the same evening. Both are one `<` against a `<=`, so that boundary is tested in both directions, in both orders, over month ends, over a leap day and over a year end.

### iCalendar (RFC 5545), as the channels really write it

An all-day `DTEND` is exclusive, which maps onto half-open nights exactly. Beyond that, real exports are untidy, so the reader handles folded lines, `VALUE=DATE` and date-time values, `TZID` parameters, CRLF and bare line endings, byte-order marks, `DURATION` instead of `DTEND`, missing ends, cancelled and `TRANSP:TRANSPARENT` events, nested `VALARM` blocks, repeating events, and unknown properties.

Two decisions are worth stating:

- **A date is taken exactly as written and never shifted between time zones.** A hotel night is a local calendar date; turning 23:00 UTC into somebody's tomorrow would move a booking by a day and invent a clash.
- **A booking always holds at least one night.** Where the end is missing, unreadable, or not after the start, one night is assumed and you are told, against the line. A booking of no nights clashes with nothing and blocks nothing, so it would vanish out of the one report meant to catch it. Over-blocking a night and saying so is the safe mistake.

A single unreadable event never stops the file: it is reported with its line number and the rest is still read. Nothing panics on any input.

**A file that is not a calendar is refused outright.** An export link expires, the download quietly becomes a sign-in page, and a tool that read that page as "no bookings" would tell you a booked room was free. Any file without `BEGIN:VCALENDAR` is an error, loudly, with the suggestion that the link has expired.

### The figures you can change

None of these is a legal figure, a fee or a threshold; **no authority in either market sets any of them.** Each is a named constant in `internal/calsync/book.go` and each is editable in the tool.

| Figure | Default | What it is |
| --- | --- | --- |
| Look-ahead window | 365 days | How far ahead the availability view and the blocked calendar reach |
| A file is out of date after | 2 days | When the screen starts telling you to download it again |
| A gap is short at | 1 night | The hole between two bookings that is hardest to sell |
| Longest window allowed | 1,095 days | Past the booking horizon of every channel |

Clashes are looked for across every booking in every file, not only inside the window: a double booking next spring is still a double booking. The window only decides which nights are written into a calendar for a channel to import.

## Install and run

```sh
git clone https://github.com/sreenivas-sadhu-prabhakara/ota-calendar-sync-guard.git
cd ota-calendar-sync-guard

# run it straight away
go run .

# or build the single binary and keep it
go build -o ota-calendar-sync-guard .
./ota-calendar-sync-guard

# then open
http://127.0.0.1:8080
```

Two flags, both optional:

```sh
./ota-calendar-sync-guard -addr 127.0.0.1:9000 \
    -data /Users/me/Documents/homestay/calendars.json
```

It binds to the loopback address, so it is reachable only from the machine it runs on. It needs Go 1.25 to build and nothing at all to run.

## The morning routine

1. Download each channel's calendar export, saving each one over the same filename you registered.
2. Run the check. It reports the clashes with the file and line each side came from, and names any file older than you wanted.
3. Settle each clash with one of the two channels before somebody travels.
4. Download the merged blocked-dates calendar for each room, choosing the version for the channel you are about to feed, and import it there.
5. Look at the pairings with no calendar file. Every one is a channel this check cannot see.

## Where data is stored

One plain JSON file on your own machine, at `./ota-calendar-sync-guard-data.json` unless `-data` points somewhere else. It holds your room names, your channel names and the **paths** to the calendar files — nothing else. It is written atomically (a temporary file, then a rename) so a power cut leaves the previous good file rather than half a file, and it is created readable by its owner only.

**Your guests' bookings are never copied into it.** They stay in the channels' own files, are read fresh at every check, and are gone from memory when the check ends. A calendar pasted in for a one-off check is not saved at all.

Nothing leaves the machine: no telemetry, no analytics, no update check, no fonts or scripts from anywhere. The blocked-dates calendar this tool writes carries no guest names and no channel names — only dates — so a file handed to one channel tells it nothing about what its competitors have sold.

## Scope and accuracy

It is not a channel manager, not a booking engine, not a property management system, and not advice of any kind. It does no pricing, takes no payments and sends no messages to guests.

**It is only ever as current as your files.** Every date on screen was read from a channel's own export. If a file is out of date, missing or was downloaded for the wrong room, the check is wrong in the same way — which is why the age of each file, and every pairing with no file, is shown beside the result.

Cancelling a confirmed booking has consequences on every channel: penalties, a drop in ranking, a mark on your account. This tool finds the clash and shows the evidence; which guest to move, and how to tell them, is yours. The channel's own confirmation screen is the authority, not this.

## Layout

```
main.go                      flags, embedded interface, loopback listener
server.go                    the JSON API under /api
store.go                     the data file, written atomically
scan.go                      reading the registered .ics files off the disk
internal/calsync/date.go     calendar dates with no clock and no zone
internal/calsync/span.go     half-open runs of nights — the rule everything turns on
internal/calsync/stay.go     a booking, and grouping bookings by room
internal/calsync/ics.go      the RFC 5545 reader
internal/calsync/emit.go     the RFC 5545 writer, folding and escaping
internal/calsync/merge.go    merging a room's bookings into blocked dates
internal/calsync/conflict.go clashes, turnarounds and oversold nights
internal/calsync/book.go     rooms, channels, registered files, settings
internal/calsync/report.go   assembling one run of the check
web/                         the embedded interface
docs/                        the explainer site
```

The rules live in `internal/calsync` as pure functions over values — nothing there opens a file or a socket — and every one of them is covered by table-driven tests.

```sh
gofmt -l .
go vet ./...
go test ./... -count=1
go build -o /tmp/ota-calendar-sync-guard-bin .
```

MIT licensed.
