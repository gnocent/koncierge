package clusters

import (
	"cmp"
	"encoding/json"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/store"
)

// The recurrence of the failures of a connector (E1b): the failures of the journal over the last 13 weeks, by day of the week and
// hour, in the zone of the server. It is read from the journal, never from Connect.

const (
	recurrenceWeeks = 13
	recurrenceDay   = int64(24 * time.Hour / time.Millisecond)
	// recurrenceDates is how many dates of failure a cell carries (the newest); the rest is counted.
	recurrenceDates = 20
	// recurrenceStrong is the number of different weeks from which a cell is said to be a habit.
	recurrenceStrong = 3
)

// recurrenceCell is one cell of the map: the failures of one day of the week at one hour.
type recurrenceCell struct {
	Day   int     `json:"day"` // 1 Monday to 7 Sunday
	Hour  int     `json:"hour"`
	N     int     `json:"n"`
	Weeks int     `json:"weeks"` // how many different weeks
	At    []int64 `json:"at"`    // the 20 newest dates, newest first
	More  int     `json:"more"`
}

type recurrenceDay_ struct {
	Day int `json:"day"`
	N   int `json:"n"`
}

// recurrenceDate is the failures of one date of the calendar, in the zone of the map: every one of them, whatever the cell they fall in
// (the dates of a cell are the 20 newest, this is not capped).
type recurrenceDate struct {
	Date string `json:"date"` // YYYY-MM-DD in the zone
	N    int    `json:"n"`
}

type recurrenceStrongest struct {
	Day  int `json:"day"`
	Hour int `json:"hour"`
}

type recurrenceOut struct {
	Connect   string           `json:"connect"`
	Connector string           `json:"connector"`
	Weeks     int              `json:"weeks"`
	From      int64            `json:"from"`
	To        int64            `json:"to"`
	Cells     []recurrenceCell `json:"cells"`
	Days      []recurrenceDay_ `json:"days"`
	// Dates counts the failures by date (oldest first, the dates with none left out), over the failures that were read: from
	// loaded_from when the answer is truncated.
	Dates []recurrenceDate `json:"dates"`
	// JournalFrom is the oldest event of the journal of the Connect cluster (ms) and JournalFromDate its date in the zone: the days before
	// it were not seen, a day with no failure from there on was. Absent when the journal holds nothing.
	JournalFrom     int64                `json:"journal_from,omitempty"`
	JournalFromDate string               `json:"journal_from_date,omitempty"`
	KeptDays        int                  `json:"kept_days"`
	Gaps            []connectGapOut      `json:"gaps"`
	Strongest       *recurrenceStrongest `json:"strongest"`
	Zone            string               `json:"zone"`
	Truncated       bool                 `json:"truncated"`
	// UnknownHour counts the failures found after a gap of the readings: they are in no cell and no date, their hour is not known.
	UnknownHour int   `json:"unknown_hour"`
	LoadedFrom  int64 `json:"loaded_from,omitempty"`
}

// namedZone gives a zone that has a name a browser knows, and the one the map is computed in: never "Local" (the name of time.Local
// whatever the zone of the machine is). It reads TZ, then the target of /etc/localtime under zoneinfo/, and falls back on UTC.
func namedZone(loc *time.Location) *time.Location {
	return resolveZone(loc, os.Getenv("TZ"), "/etc/localtime")
}

func resolveZone(loc *time.Location, tz, localtime string) *time.Location {
	if loc != time.Local && loc.String() != "Local" {
		return loc
	}
	tz = strings.TrimPrefix(tz, ":")
	if tz != "" && tz != "Local" {
		if l, err := time.LoadLocation(tz); err == nil {
			return l
		}
	}
	if tz == "" {
		if target, err := os.Readlink(localtime); err == nil {
			if _, name, ok := strings.Cut(target, "zoneinfo/"); ok {
				if l, err := time.LoadLocation(name); err == nil {
					return l
				}
			}
		}
	}
	return time.UTC
}

// recurrenceOf makes the map from the dates of the failures (any order) in the zone loc. journalFrom is the oldest event of the
// journal (0: none): kept_days counts the days it covers, 91 at most.
func recurrenceOf(fails []int64, loc *time.Location, now, journalFrom int64) recurrenceOut {
	loc = namedZone(loc)
	out := recurrenceOut{Weeks: recurrenceWeeks, To: now, From: now - recurrenceWeeks*7*recurrenceDay, Cells: []recurrenceCell{}, Days: []recurrenceDay_{}, Dates: []recurrenceDate{}, Gaps: []connectGapOut{}, Zone: loc.String()}
	if journalFrom > 0 {
		out.KeptDays = int(min(max(now-journalFrom, 0)/recurrenceDay, recurrenceWeeks*7))
		out.JournalFrom, out.JournalFromDate = journalFrom, time.UnixMilli(journalFrom).In(loc).Format(time.DateOnly)
	}
	type key struct{ day, hour int }
	type acc struct {
		at    []int64
		weeks map[[2]int]bool
	}
	cells := map[key]*acc{}
	perDay := map[int]int{}
	perDate := map[string]int{}
	strongN := 0
	for _, ms := range fails {
		if ms < out.From || ms > now {
			continue
		}
		t := time.UnixMilli(ms).In(loc)
		d := int(t.Weekday())
		if d == 0 {
			d = 7
		}
		k := key{d, t.Hour()}
		a := cells[k]
		if a == nil {
			a = &acc{weeks: map[[2]int]bool{}}
			cells[k] = a
		}
		y, w := t.ISOWeek()
		a.weeks[[2]int{y, w}] = true
		a.at = append(a.at, ms)
		perDay[d]++
		perDate[t.Format(time.DateOnly)]++
	}
	for k, a := range cells {
		slices.SortFunc(a.at, func(x, y int64) int { return cmp.Compare(y, x) })
		c := recurrenceCell{Day: k.day, Hour: k.hour, N: len(a.at), Weeks: len(a.weeks), At: a.at, More: max(0, len(a.at)-recurrenceDates)}
		if len(c.At) > recurrenceDates {
			c.At = c.At[:recurrenceDates]
		}
		out.Cells = append(out.Cells, c)
	}
	slices.SortFunc(out.Cells, func(a, b recurrenceCell) int { return cmp.Or(cmp.Compare(a.Day, b.Day), cmp.Compare(a.Hour, b.Hour)) })
	// The strongest cell: the most failures among those seen in 3 different weeks at least (the earliest in the week on a tie).
	for _, c := range out.Cells {
		if c.Weeks >= recurrenceStrong && (out.Strongest == nil || c.N > strongN) {
			out.Strongest, strongN = &recurrenceStrongest{Day: c.Day, Hour: c.Hour}, c.N
		}
	}
	for d := 1; d <= 7; d++ {
		if perDay[d] > 0 {
			out.Days = append(out.Days, recurrenceDay_{Day: d, N: perDay[d]})
		}
	}
	for d, n := range perDate {
		out.Dates = append(out.Dates, recurrenceDate{Date: d, N: n})
	}
	slices.SortFunc(out.Dates, func(a, b recurrenceDate) int { return cmp.Compare(a.Date, b.Date) })
	return out
}

// failedAfterGap says that a failure was found after a gap of the readings.
func failedAfterGap(e store.Event) bool {
	var d struct {
		AfterGap bool `json:"after_gap"`
	}
	json.Unmarshal(e.Details, &d)
	return d.AfterGap
}

func (h *handlers) connectRecurrence(w http.ResponseWriter, r *http.Request) {
	c, ok := h.connectOf(w, r)
	if !ok {
		return
	}
	cc := c.connectNamed(r.PathValue("connect"))
	if cc == nil {
		h.s.Fail(w, r, api.NotFound("unknown Kafka Connect cluster"))
		return
	}
	name := r.PathValue("connector")
	now := c.clk.Now().UnixMilli()
	from := now - recurrenceWeeks*7*recurrenceDay
	evs, _, err := c.hist.SearchEvents(r.Context(), from, now, store.EventFilter{Types: []string{store.EvConnectorFailed}, Subject: cc.cfg.Name + "/" + name}, historyEventsMax+1, nil)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	truncated := len(evs) > historyEventsMax
	if truncated {
		evs = evs[:historyEventsMax] // the newest are kept
	}
	fails := make([]int64, 0, len(evs))
	unknown := 0
	for _, e := range evs {
		if failedAfterGap(e) {
			unknown++ // the hour of the reading is not the hour of the failure: it goes in no cell
			continue
		}
		fails = append(fails, e.TsHi)
	}
	journalFrom, _, err := c.hist.OldestEvent(r.Context(), store.EventFilter{Types: connectorEventTypes, Subject: cc.cfg.Name})
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	// The days read without a failure are followed days: the journal starts at the first reading, not at the first event.
	read, _, err := c.hist.ConnectReadOf(r.Context(), cc.cfg.Name)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	// The events older than what is kept are gone: the days before were followed, and are no longer known.
	if since := max(read.SinceMs, now-c.Cfg.Retention.EventsKept().Milliseconds()); read.SinceMs > 0 && (journalFrom == 0 || since < journalFrom) {
		journalFrom = since
	}
	gapEvs, _, err := c.hist.SearchEvents(r.Context(), from, now, store.EventFilter{Types: []string{store.EvConnectGap}, Subject: cc.cfg.Name}, 500, nil)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	out := recurrenceOf(fails, c.usualLocation(), now, journalFrom)
	out.Connect, out.Connector, out.Truncated, out.UnknownHour = cc.cfg.Name, name, truncated, unknown
	if truncated && len(evs) > 0 {
		out.LoadedFrom = evs[len(evs)-1].TsHi
	}
	for _, e := range gapEvs {
		out.Gaps = append(out.Gaps, connectGapOf(e))
	}
	slices.SortFunc(out.Gaps, func(a, b connectGapOut) int { return cmp.Compare(b.From, a.From) })
	api.WriteJSON(w, http.StatusOK, out)
}
