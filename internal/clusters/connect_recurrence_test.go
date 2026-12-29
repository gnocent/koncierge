package clusters

import (
	connectfake "koncierge/internal/connect/fake"
	"koncierge/internal/store"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestRecurrenceNineMondaysOfThirteen(t *testing.T) {
	loc := time.UTC
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, loc).UnixMilli() // a Sunday
	var fails []int64
	// 9 Mondays at 03:10, and 25 failures on one Thursday at 14:00 (more than 20 dates).
	for w := 0; w < 9; w++ {
		fails = append(fails, time.Date(2026, 11, 23, 3, 10, 0, 0, loc).AddDate(0, 0, -7*w).UnixMilli())
	}
	for i := 0; i < 25; i++ {
		fails = append(fails, time.Date(2026, 11, 26, 14, i, 0, 0, loc).UnixMilli())
	}
	out := recurrenceOf(fails, loc, now, now-40*recurrenceDay)
	if out.KeptDays != 40 || out.Zone != "UTC" {
		t.Fatalf("kept %d zone %s", out.KeptDays, out.Zone)
	}
	var mon, thu *recurrenceCell
	for i := range out.Cells {
		switch out.Cells[i].Day {
		case 1:
			mon = &out.Cells[i]
		case 4:
			thu = &out.Cells[i]
		}
	}
	if mon == nil || mon.N != 9 || mon.Weeks != 9 || mon.Hour != 3 {
		t.Fatalf("monday %+v", mon)
	}
	if thu == nil || thu.N != 25 || len(thu.At) != 20 || thu.More != 5 || thu.Weeks != 1 {
		t.Fatalf("thursday %+v", thu)
	}
	if thu.At[0] < thu.At[19] {
		t.Fatal("dates not newest first")
	}
	// The Thursday cell has 25 failures but in one week: not a habit. The Mondays are.
	if out.Strongest == nil || out.Strongest.Day != 1 || out.Strongest.Hour != 3 {
		t.Fatalf("strongest %+v", out.Strongest)
	}
}

func TestRecurrenceNothingStrongBelowThreeWeeksAndOutsideTheWindow(t *testing.T) {
	loc := time.UTC
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, loc).UnixMilli()
	fails := []int64{
		time.Date(2026, 11, 23, 3, 0, 0, 0, loc).UnixMilli(),
		time.Date(2026, 11, 16, 3, 0, 0, 0, loc).UnixMilli(),
		time.Date(2026, 5, 1, 3, 0, 0, 0, loc).UnixMilli(), // older than 13 weeks: not counted
	}
	out := recurrenceOf(fails, loc, now, 0)
	if out.Strongest != nil || len(out.Cells) != 1 || out.Cells[0].N != 2 || out.KeptDays != 0 {
		t.Fatalf("%+v", out)
	}
	if got := recurrenceOf(nil, loc, now, now-200*recurrenceDay).KeptDays; got != 91 {
		t.Fatalf("kept_days %d, want 91", got)
	}
}

func TestRecurrenceDaylightSavingKeepsTheLocalHour(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Skip("no zone database")
	}
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, loc).UnixMilli()
	var fails []int64
	// Mondays at 03:10 local on both sides of the change of 25 October 2026: the hour stays 3, though the UTC offset moved.
	for _, d := range []time.Time{time.Date(2026, 10, 19, 3, 10, 0, 0, loc), time.Date(2026, 10, 26, 3, 10, 0, 0, loc), time.Date(2026, 11, 2, 3, 10, 0, 0, loc)} {
		fails = append(fails, d.UnixMilli())
	}
	out := recurrenceOf(fails, loc, now, 0)
	if len(out.Cells) != 1 || out.Cells[0].Hour != 3 || out.Cells[0].Weeks != 3 || out.Strongest == nil {
		t.Fatalf("%+v", out)
	}
}

// The route reads the journal alone (zero request to Connect), says a period with no reading, and past 5,000 failures keeps the
// newest and says so.
func TestRecurrenceRouteReadsTheJournalOnly(t *testing.T) {
	f := connectfake.Demo()
	h := newPathCounter(f)
	r := connectOn(t, h)
	r.c.ReadConnectNow(r.ctx)
	before := len(h.n)
	total := func() (n int) {
		h.mu.Lock()
		defer h.mu.Unlock()
		for _, v := range h.n {
			n += v
		}
		return
	}
	asked := total()
	evs := make([]store.NewEvent, 0, historyEventsMax+1)
	for i := 0; i < historyEventsMax+1; i++ {
		evs = append(evs, store.NewEvent{Type: store.EvConnectorFailed, Severity: store.SevInfo, Subject: "main/orders-source", Details: map[string]any{}})
	}
	if _, err := r.c.History().RecordEvents(r.ctx, 0, evs); err != nil {
		t.Fatal(err)
	}
	if _, err := r.c.History().RecordEvent(r.ctx, store.EvConnectGap, store.SevInfo, "main", 0, map[string]any{"duration_ms": 600000, "reason": "rebalancing", "read_lo": 1000, "read_hi": 2000}); err != nil {
		t.Fatal(err)
	}
	var out recurrenceOut
	if st := r.get("/api/v1/clusters/demo/connect/main/orders-source/recurrence", &out); st != 200 {
		t.Fatalf("status %d", st)
	}
	if !out.Truncated || out.LoadedFrom == 0 {
		t.Errorf("truncated %v from %d", out.Truncated, out.LoadedFrom)
	}
	sum := 0
	for _, c := range out.Cells {
		sum += c.N
	}
	if sum != historyEventsMax {
		t.Errorf("counted %d, want %d", sum, historyEventsMax)
	}
	if len(out.Gaps) != 1 || out.Gaps[0].Reason != "rebalancing" || out.Gaps[0].DurationMs != 600000 {
		t.Errorf("gaps %+v", out.Gaps)
	}
	if got := total(); got != asked || len(h.n) != before {
		t.Errorf("the route asked Connect: %d requests, was %d", got, asked)
	}
}

// The zone of the map is a name a browser knows, and the one the cells are computed in: time.Local is not rendered as "Local".
func TestRecurrenceZoneIsNeverLocal(t *testing.T) {
	if _, err := time.LoadLocation("Europe/Paris"); err != nil {
		t.Skip("no zone database")
	}
	dir := t.TempDir()
	link := dir + "/localtime"
	if err := os.Symlink("../usr/share/zoneinfo/Europe/Paris", link); err != nil {
		t.Fatal(err)
	}
	if got := resolveZone(time.Local, "", link).String(); got != "Europe/Paris" {
		t.Errorf("link: %s", got)
	}
	if got := resolveZone(time.Local, "Asia/Tokyo", link).String(); got != "Asia/Tokyo" {
		t.Errorf("TZ: %s", got)
	}
	if got := resolveZone(time.Local, "", dir+"/none").String(); got != "UTC" {
		t.Errorf("nothing known: %s", got)
	}
	// What the map says is what it computed: 08:10 UTC on a Monday of November is 09:10 in Paris. time.Local is of the whole process, and the
	// goroutines that other tests leave behind read it: what replaces it runs in a process of its own.
	if os.Getenv("KC_ZONE_ALONE") == "" {
		alone := exec.Command(os.Args[0], "-test.run=^TestRecurrenceZoneIsNeverLocal$", "-test.count=1", "-test.v")
		alone.Env = append(os.Environ(), "KC_ZONE_ALONE=1")
		if out, err := alone.CombinedOutput(); err != nil || !strings.Contains(string(out), "--- PASS: TestRecurrenceZoneIsNeverLocal") {
			t.Fatalf("in a process of its own: %v\n%s", err, out)
		}
		return
	}
	old := time.Local
	defer func() { time.Local = old }()
	time.Local = time.FixedZone("whatever", 5*3600)
	t.Setenv("TZ", "Europe/Paris")
	at := time.Date(2026, 11, 23, 8, 10, 0, 0, time.UTC).UnixMilli()
	out := recurrenceOf([]int64{at}, time.Local, at+recurrenceDay, 0)
	if out.Zone != "Europe/Paris" || len(out.Cells) != 1 || out.Cells[0].Hour != 9 {
		t.Fatalf("zone %q cells %+v", out.Zone, out.Cells)
	}
}

// The calendar is counted by date, not capped at 20 by cell, and says where the journal begins.
func TestRecurrenceCountsByDateAndSaysWhereTheJournalBegins(t *testing.T) {
	loc := time.UTC
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, loc).UnixMilli()
	var fails []int64
	for i := 0; i < 25; i++ {
		fails = append(fails, time.Date(2026, 11, 26, 14, i, 0, 0, loc).UnixMilli())
	}
	fails = append(fails, time.Date(2026, 11, 23, 3, 10, 0, 0, loc).UnixMilli())
	jf := time.Date(2026, 11, 10, 22, 0, 0, 0, loc).UnixMilli()
	out := recurrenceOf(fails, loc, now, jf)
	if len(out.Dates) != 2 || out.Dates[0] != (recurrenceDate{"2026-11-23", 1}) || out.Dates[1] != (recurrenceDate{"2026-11-26", 25}) {
		t.Errorf("dates %+v", out.Dates)
	}
	if out.JournalFrom != jf || out.JournalFromDate != "2026-11-10" {
		t.Errorf("journal from %d %q", out.JournalFrom, out.JournalFromDate)
	}
	if none := recurrenceOf(nil, loc, now, 0); none.JournalFrom != 0 || none.JournalFromDate != "" || none.Dates == nil {
		t.Errorf("no journal: %+v", none)
	}
}

func TestFailedAfterAGapIsRead(t *testing.T) {
	if !failedAfterGap(store.Event{Details: []byte(`{"after_gap":true}`)}) || failedAfterGap(store.Event{Details: []byte(`{"state":"FAILED"}`)}) {
		t.Fatal("after_gap is not read")
	}
}
