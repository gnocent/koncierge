package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/series"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

const wholeWeek = int64(7 * 86400 * 1000)

var testRet = config.Retention{Fine: 3 * time.Hour, Coarse: 72 * time.Hour, Aggregates: 8760 * time.Hour, Topology: 8760 * time.Hour}

func at(month time.Month, d, h, m, s int) int64 {
	return time.Date(2026, month, d, h, m, s, 843e6, time.UTC).UnixMilli()
}

// topo is 3 brokers, two topics, one group; extra adds a topic, left takes broker 3 away and shrinks an ISR, drop deletes audit.
func topo(ts int64, extra, left, drop bool) *source.Topology {
	t := &source.Topology{At: ts, ClusterID: "kafka-sim", Quorum: &source.Quorum{LeaderID: 1, LeaderEpoch: 3, Voters: []int32{1, 2, 3}, LastFetch: map[int32]int64{}}}
	for i := int32(1); i <= 3; i++ {
		if left && i == 3 {
			t.Quorum.LastFetch[3] = ts - 1000
			continue
		}
		t.Brokers = append(t.Brokers, source.Broker{ID: i, Host: fmt.Sprint("kafka-", i), Port: 9092, Rack: "dc-a", Config: map[string]string{"log.dirs": "/data"}})
		t.LogDirs = append(t.LogDirs, source.LogDir{Broker: i, Dir: "/data", Total: 1 << 40, Usable: 1 << 39})
	}
	size := int64(1 << 20)
	if drop {
		size *= 2 // the sizes change after the cut: their date is capped
	}
	names := []string{"orders", "audit"}
	if drop {
		names = names[:1]
	}
	if left {
		t.MovesAt = ts - 1000
	}
	if extra {
		names = append(names, "extra")
	}
	for _, name := range names {
		tp := source.Topic{Name: name, ID: "id-" + name, MinISR: 2}
		for p := range int32(2) {
			isr := []int32{1, 2, 3}
			if left && name == "orders" && p == 0 {
				isr = []int32{1, 2}
			}
			tp.Partitions = append(tp.Partitions, source.Partition{ID: p, Leader: 1, LeaderEpoch: 1, Replicas: []int32{1, 2, 3}, ISR: isr})
			for _, b := range []int32{1, 2, 3} {
				t.ReplicaSizes = append(t.ReplicaSizes, source.ReplicaSize{Topic: name, Partition: p, Broker: b, Size: size})
			}
		}
		t.Topics = append(t.Topics, tp)
	}
	t.Groups = []source.Group{{Name: "billing", State: "Stable", Type: "classic", ProtocolType: "consumer", Coordinator: 1,
		Members: []source.Member{{ID: "m1", ClientID: "c", ClientHost: "/10.0.0.1", Assigned: map[string][]int32{"orders": {0, 1}}}}}}
	t.Sort()
	return t
}

// The captures of the history built by the test: four weeks, W44 to W47. The one of W47 is far after the cut.
var captureTimes = []int64{
	at(10, 28, 12, 0, 0), at(10, 28, 12, 5, 0),
	at(11, 3, 12, 0, 0), at(11, 5, 12, 0, 0),
	at(11, 9, 2, 0, 0), at(11, 11, 12, 0, 0), at(11, 13, 18, 0, 0), at(11, 14, 20, 0, 0),
	at(11, 17, 10, 0, 0),
}

// build writes the history of the cluster `sim` with the store, in two runs, and gives the data folder.
func build(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	open := func(clk *clock.Manual) *store.History {
		h, err := store.OpenHistory(ctx, dir, "sim", clk, testRet)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	clk := clock.NewManual(time.UnixMilli(captureTimes[0]))
	h := open(clk)
	for i, ts := range captureTimes {
		if i == 4 { // a second run: a new segment for its blocks
			if err := h.Close(); err != nil {
				t.Fatal(err)
			}
			clk.Set(time.UnixMilli(ts))
			h = open(clk)
		}
		clk.Set(time.UnixMilli(ts))
		if _, _, err := h.Ingest(ctx, topo(ts, i == 2, i >= 5, i >= 7), store.CaptureOK, 200*time.Millisecond); err != nil {
			t.Fatal(err)
		}
	}
	put := func(kind, key string, start int64, step int32, n int, f func(i int) int64) {
		vals := make([]int64, n)
		for i := range vals {
			vals[i] = f(i)
		}
		err := h.PutSeries(ctx, kind, []store.SeriesBlock{{Key: key, Start: start, Step: step, Data: series.Encode(start, step, vals)}})
		if err != nil {
			t.Fatal(err)
		}
	}
	sec := func(month time.Month, d, h int) int64 { return time.Date(2026, month, d, h, 0, 0, 0, time.UTC).Unix() }
	days := [][2]int{{10, 28}, {11, 3}, {11, 5}, {11, 9}, {11, 11}, {11, 13}, {11, 14}, {11, 17}}
	for n, md := range days {
		start := sec(time.Month(md[0]), md[1], 0)
		put("topic_end", "orders", start, 300, 288, func(i int) int64 { return int64(10*i + n) })
		put("capture_at", "end", start, 300, 288, func(i int) int64 {
			if md == [2]int{11, 14} && i == 144 {
				return start + int64(i)*300 + 240 // a capture of the slice that falls after the cut
			}
			return start + int64(i)*300 + 2
		})
	}
	for _, hr := range [][3]int{{10, 28, 12}, {11, 9, 0}, {11, 14, 12}, {11, 14, 13}, {11, 17, 10}} {
		put("end", "orders/0", sec(time.Month(hr[0]), hr[1], hr[2]), 15, 240, func(i int) int64 { return int64(1000 + i) })
	}
	// The marks of the ends (an opaque blob), and the activity of the groups.
	if err := h.PutMarks(ctx, []byte("marks")); err != nil {
		t.Fatal(err)
	}
	if err := h.PutGroupActive(ctx, map[string]int64{"billing": at(11, 12, 8, 0, 0), "analytics": at(11, 16, 8, 0, 0)}); err != nil {
		t.Fatal(err)
	}
	// The newest message of three partitions: one before the cut, one after it, one that has none (-1).
	if err := h.PutNewestStamps(ctx, []store.NewestStamp{
		{Topic: "orders", Partition: 0, At: at(11, 12, 8, 0, 0), Offset: 5, End: 6, ReadAt: at(11, 12, 9, 0, 0)},
		{Topic: "orders", Partition: 1, At: at(11, 16, 8, 0, 0), Offset: 7, End: 8, ReadAt: at(11, 16, 9, 0, 0)},
		{Topic: "orders", Partition: 2, At: -1, Offset: -1, End: 0, ReadAt: at(11, 12, 9, 0, 0)},
	}, nil); err != nil {
		t.Fatal(err)
	}
	// The clients seen: one before the cut, one after it, one never said new (0 stays 0).
	if err := h.PutClientSeen(ctx, []store.ClientSeen{
		{Kind: store.ClientKindClient, Grp: "billing", Name: "a-1", FirstMs: at(11, 12, 8, 0, 0), LastMs: at(11, 12, 9, 0, 0), JudgedMs: at(11, 12, 9, 0, 0), Days: 3, NewMs: at(11, 12, 8, 0, 0)},
		{Kind: store.ClientKindHost, Name: "10.0.0.1", FirstMs: at(11, 12, 8, 0, 0), LastMs: at(11, 16, 9, 0, 0), JudgedMs: at(11, 16, 9, 0, 0), Days: 1, Grps: `["billing"]`},
	}, nil); err != nil {
		t.Fatal(err)
	}
	if err := h.Close(); err != nil {
		t.Fatal(err)
	}
	return dir
}

// fingerprint is the name, size and date of every file under dir.
func fingerprint(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.Walk(dir, func(p string, st os.FileInfo, err error) error {
		if err == nil && !st.IsDir() {
			fmt.Fprintln(&b, p, st.Size(), st.ModTime().UnixNano())
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func openHist(t *testing.T, dir string, now int64) *store.History {
	t.Helper()
	h, err := store.OpenHistory(context.Background(), dir, "sim", clock.NewManual(time.UnixMilli(now)), testRet)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close() })
	return h
}

func canon(t *testing.T, tp *source.Topology) string {
	t.Helper()
	c := *tp
	c.At, c.ReplicaSizes, c.GroupsAt = 0, nil, 0
	b, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// seriesRow is one block of a week file, with the name of its series.
type seriesRow struct {
	Kind, Key       string
	Step, Start, Sg int64
	Data            []byte
}

func readBlocks(t *testing.T, dir string) []seriesRow {
	t.Helper()
	var out []seriesRow
	files, _ := filepath.Glob(filepath.Join(dir, "clusters", "sim", "*-W*.db"))
	for _, f := range files {
		db, err := store.OpenDB(f, false)
		if err != nil {
			t.Fatal(err)
		}
		rows, err := db.Query(`SELECT k.kind, k.key, b.step, b.start, b.seg, b.data FROM series_block b JOIN series_key k ON k.id = b.kid`)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var r seriesRow
			if err := rows.Scan(&r.Kind, &r.Key, &r.Step, &r.Start, &r.Sg, &r.Data); err != nil {
				t.Fatal(err)
			}
			out = append(out, r)
		}
		rows.Close()
		db.Close()
	}
	slices.SortFunc(out, func(a, b seriesRow) int {
		return strings.Compare(fmt.Sprint(a.Kind, a.Key, a.Step, a.Start, a.Sg), fmt.Sprint(b.Kind, b.Key, b.Step, b.Start, b.Sg))
	})
	return out
}

// TestShiftAndCut shifts a history of four weeks by one week and cuts it at an instant inside its last kept week.
func TestShiftAndCut(t *testing.T) {
	ctx := context.Background()
	orig := build(t)
	before := fingerprint(t, orig)
	out := filepath.Join(t.TempDir(), "out")

	// The end of the history is 17/11 10:00: the shift is one week from the 21st, which puts its end on 24/11.
	t0 := at(11, 21, 12, 0, 0) - 843
	cut := t0 + 5_500 // the instant of the cut, read last
	var calls int
	now := func() time.Time {
		calls++
		if calls <= 2 { // at the start, then once the conversion is done
			return time.UnixMilli(t0)
		}
		return time.UnixMilli(cut)
	}
	var report bytes.Buffer
	if err := run(ctx, options{From: orig, To: out, Weeks: -1, Now: now, Out: &report}); err != nil {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Errorf("the clock was read %d times, want 3 (start, after the conversion, the cut)", calls)
	}
	for _, want := range []string{"shifted by 1 weeks", "cut at 2026-11-21 12:00:05", "duration ", fmt.Sprintf("shift_ms sim %d", wholeWeek), "lost_ms sim "} {
		if !strings.Contains(report.String(), want) {
			t.Errorf("the report lacks %q:\n%s", want, report.String())
		}
	}
	if after := fingerprint(t, orig); after != before {
		t.Errorf("the original changed:\n%s\n%s", before, after)
	}

	// The files: W44 to W46 moved to W45 to W47, W47 (set aside) is not there, and no -wal or -shm is left (the list is exact).
	var names []string
	entries, _ := os.ReadDir(filepath.Join(out, "clusters", "sim"))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if want := []string{"2026-W45.db", "2026-W46.db", "2026-W47.db", "marks.db"}; !slices.Equal(names, want) {
		t.Fatalf("files %v, want %v", names, want)
	}

	// Every capture kept is one of the original, a whole number of weeks later, in the week of its file's name;
	// the others are after the cut; each state is the same as it was.
	ho, hr := openHist(t, orig, cut), openHist(t, out, cut)
	co, err := ho.Captures(ctx, 0, 1<<50, 0)
	if err != nil {
		t.Fatal(err)
	}
	cr, err := hr.Captures(ctx, 0, 1<<50, 0)
	if err != nil {
		t.Fatal(err)
	}
	var want []int64
	for _, c := range co {
		if c.TS+wholeWeek <= cut {
			want = append(want, c.TS+wholeWeek)
		}
	}
	var got []int64
	for _, c := range cr {
		got = append(got, c.TS)
		if c.TS > cut {
			t.Errorf("a capture after the cut: %d", c.TS)
		}
	}
	if !slices.Equal(got, want) || len(want) != 7 {
		t.Fatalf("captures %v, want %v (7 of them)", got, want)
	}
	for _, c := range co[:len(want)] {
		so, _, err := ho.StateAt(ctx, c.TS)
		if err != nil {
			t.Fatal(err)
		}
		sr, cap, err := hr.StateAt(ctx, c.TS+wholeWeek)
		if err != nil || cap == nil || cap.TS != c.TS+wholeWeek {
			t.Fatalf("state at %d: %v %v", c.TS+wholeWeek, cap, err)
		}
		if a, b := canon(t, so), canon(t, sr); a != b {
			t.Errorf("the state at %d is not the one at %d:\n%s\n%s", c.TS+wholeWeek, c.TS, b, a)
		}
	}
	// Past the last capture the state is the last known: the intervals that the cut left open.
	last, _, _ := hr.StateAt(ctx, cut)
	lastWas, _, _ := ho.StateAt(ctx, co[6].TS)
	if canon(t, last) != canon(t, lastWas) {
		t.Errorf("the state at the cut is not the last one that was kept")
	}

	// The events: the same, a week later, up to the cut; the date inside the details is shifted too.
	evo, _, err := ho.Events(ctx, 0, 1<<50, nil, 1000, nil)
	if err != nil {
		t.Fatal(err)
	}
	evr, _, err := hr.Events(ctx, 0, 1<<50, nil, 1000, nil)
	if err != nil {
		t.Fatal(err)
	}
	var wantEv []string
	fetched := 0
	for _, e := range evo {
		if e.TsHi+wholeWeek > cut {
			continue
		}
		d := string(e.Details)
		if e.Type == store.EvBrokerLeft {
			var m map[string]any
			if err := json.Unmarshal(e.Details, &m); err != nil {
				t.Fatal(err)
			}
			if f, ok := m["last_fetch"].(float64); ok {
				m["last_fetch"] = f + float64(wholeWeek)
				fetched++
			}
			b, _ := json.Marshal(m)
			d = string(b)
		}
		wantEv = append(wantEv, fmt.Sprint(e.Type, e.Subject, e.TsLo+wholeWeek, e.TsHi+wholeWeek, e.Severity, canonJSON(t, d)))
	}
	var gotEv []string
	for _, e := range evr {
		gotEv = append(gotEv, fmt.Sprint(e.Type, e.Subject, e.TsLo, e.TsHi, e.Severity, canonJSON(t, string(e.Details))))
	}
	slices.Sort(wantEv)
	slices.Sort(gotEv)
	if !slices.Equal(gotEv, wantEv) || fetched != 1 || len(wantEv) != 4 {
		t.Errorf("events (%d of the broker leaving):\n got %v\nwant %v", fetched, gotEv, wantEv)
	}

	// The series: the same blocks a week later (start and segment), the values that follow the cut missing, the
	// seconds of capture_at shifted and stopped at the cut. A curve read gives the same shape.
	ds, cutS := wholeWeek/1000, cut/1000
	var wantBlocks []seriesRow
	for _, r := range readBlocks(t, orig) {
		if r.Start+ds > cutS {
			continue
		}
		b, err := series.Decode(r.Data)
		if err != nil {
			t.Fatal(err)
		}
		for i, v := range b.Vals {
			switch {
			case v == series.Missing:
			case b.Start+ds+int64(i)*int64(b.Step) > cutS:
				b.Vals[i] = series.Missing
			case r.Kind == "capture_at":
				b.Vals[i] = min(v+ds, cutS)
			}
		}
		wantBlocks = append(wantBlocks, seriesRow{r.Kind, r.Key, r.Step, r.Start + ds, r.Sg + wholeWeek, series.Encode(b.Start+ds, b.Step, b.Vals)})
	}
	gotBlocks := readBlocks(t, out)
	if len(gotBlocks) != len(wantBlocks) || len(wantBlocks) != 17 {
		t.Fatalf("%d blocks, want %d (17)", len(gotBlocks), len(wantBlocks))
	}
	cutBlocks := 0
	for i := range wantBlocks {
		g, w := gotBlocks[i], wantBlocks[i]
		if g.Kind != w.Kind || g.Key != w.Key || g.Step != w.Step || g.Start != w.Start || g.Sg != w.Sg || !bytes.Equal(g.Data, w.Data) {
			t.Errorf("block %d: %s %s step %d start %d seg %d, want %s %s step %d start %d seg %d (or other data)", i, g.Kind, g.Key, g.Step, g.Start, g.Sg, w.Kind, w.Key, w.Step, w.Start, w.Sg)
		}
		b, _ := series.Decode(g.Data)
		if g.Start%3600 != 0 || (g.Step == 300 && g.Start%86400 != 0) {
			t.Errorf("block %d: start %d is not on the hour (or the day for 300 s)", i, g.Start)
		}
		if b.Present() < b.Len() {
			cutBlocks++
		}
	}
	if cutBlocks != 3 { // the day of topic_end and of capture_at, the hour of end
		t.Errorf("%d blocks cut, want 3", cutBlocks)
	}
	curveOrig, err := ho.GetSeries(ctx, "topic_end", "orders", at(11, 9, 0, 0, 0)/1000, at(11, 12, 0, 0, 0)/1000)
	if err != nil {
		t.Fatal(err)
	}
	curveShift, err := hr.GetSeries(ctx, "topic_end", "orders", at(11, 9, 0, 0, 0)/1000+ds, at(11, 12, 0, 0, 0)/1000+ds)
	if err != nil {
		t.Fatal(err)
	}
	if len(curveOrig) == 0 || len(curveOrig) != len(curveShift) {
		t.Fatalf("the curve has %d blocks, %d shifted", len(curveOrig), len(curveShift))
	}
	for i := range curveOrig {
		a, _ := series.Decode(curveOrig[i].Data)
		b, _ := series.Decode(curveShift[i].Data)
		if b.Start != a.Start+ds || b.Step != a.Step || !slices.Equal(a.Vals, b.Vals) {
			t.Errorf("block %d of the curve: start %d step %d, want start %d step %d, same values", i, b.Start, b.Step, a.Start+ds, a.Step)
		}
	}

	// The marks: the marks of the ends are gone, the activity of the groups is shifted and stops at the cut.
	if m, err := hr.Marks(ctx); err != nil || m != nil {
		t.Errorf("marks %q, %v: want none", m, err)
	}
	ga, err := hr.GroupActive(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if wantGA := map[string]int64{"billing": at(11, 12, 8, 0, 0) + wholeWeek, "analytics": cut}; fmt.Sprint(ga) != fmt.Sprint(wantGA) {
		t.Errorf("group_active %v, want %v", ga, wantGA)
	}
	stamps, err := hr.NewestStamps(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if want := []store.NewestStamp{
		{Topic: "orders", Partition: 0, At: at(11, 12, 8, 0, 0) + wholeWeek, Offset: 5, End: 6, ReadAt: at(11, 12, 9, 0, 0) + wholeWeek},
		{Topic: "orders", Partition: 1, At: cut, Offset: 7, End: 8, ReadAt: cut},
		{Topic: "orders", Partition: 2, At: -1, Offset: -1, End: 0, ReadAt: at(11, 12, 9, 0, 0) + wholeWeek},
	}; !slices.Equal(stamps, want) {
		t.Errorf("newest_stamp %v, want %v", stamps, want)
	}

	// The clients seen: dates shifted and capped at the cut, 0 stays 0, the instant of the write is the cut.
	mdb, err := store.OpenDB(filepath.Join(out, "clusters", "sim", "marks.db"), false)
	if err != nil {
		t.Fatal(err)
	}
	defer mdb.Close()
	var cs []string
	crows, err := mdb.Query(`SELECT kind, name, first_ms, last_ms, judged_ms, new_ms, gone_ms FROM client_seen ORDER BY kind, name`)
	if err != nil {
		t.Fatal(err)
	}
	for crows.Next() {
		var k, n string
		var a, b, c, d, e int64
		if err := crows.Scan(&k, &n, &a, &b, &c, &d, &e); err != nil {
			t.Fatal(err)
		}
		cs = append(cs, fmt.Sprint(k, n, a, b, c, d, e))
	}
	crows.Close()
	wantCS := []string{
		fmt.Sprint("client", "a-1", at(11, 12, 8, 0, 0)+wholeWeek, at(11, 12, 9, 0, 0)+wholeWeek, at(11, 12, 9, 0, 0)+wholeWeek, at(11, 12, 8, 0, 0)+wholeWeek, 0),
		fmt.Sprint("host", "10.0.0.1", at(11, 12, 8, 0, 0)+wholeWeek, cut, cut, 0, 0),
		fmt.Sprint("saved", "", 0, cut, 0, 0, 0),
	}
	if !slices.Equal(cs, wantCS) {
		t.Errorf("client_seen %v, want %v", cs, wantCS)
	}

	// Each file: whole, aligned on its week, nothing after the cut, in every column that is a date.
	files, _ := filepath.Glob(filepath.Join(out, "clusters", "sim", "*-W*.db"))
	for _, f := range files {
		db, err := store.OpenDB(f, false)
		if err != nil {
			t.Fatal(err)
		}
		var ok string
		if err := db.QueryRow(`PRAGMA integrity_check`).Scan(&ok); err != nil || ok != "ok" {
			t.Errorf("%s: integrity_check %q %v", f, ok, err)
		}
		wk := store.WeekOf(captureWeekOf(t, db))
		if filepath.Base(f) != wk.Key+".db" {
			t.Errorf("%s holds captures of %s", f, wk.Key)
		}
		for name, spec := range weekTables {
			for _, c := range spec.dates {
				if name == "series_block" && c == "seg" {
					continue // a segment is a date of the run, which may be after the cut
				}
				scale := int64(1)
				if name == "series_block" {
					scale = 1000
				}
				var max sql.NullInt64
				if err := db.QueryRow(fmt.Sprintf(`SELECT MAX(%s) FROM %s`, c, name)).Scan(&max); err != nil {
					t.Fatal(err)
				}
				if max.Valid && max.Int64*scale > cut {
					t.Errorf("%s: %s.%s holds %d, after the cut %d", filepath.Base(f), name, c, max.Int64*scale, cut)
				}
			}
		}
		var markers string
		if err := db.QueryRow(`SELECT group_concat(key || '=' || value) FROM (SELECT key, value FROM meta WHERE key IN ('last_ts', 'last_seen_ts', 'moves_at') ORDER BY key)`).Scan(&markers); err != nil {
			t.Fatal(err)
		}
		db.Close()
		if filepath.Base(f) == "2026-W47.db" {
			if want := fmt.Sprintf("last_seen_ts=%[1]d,last_ts=%[1]d,moves_at=%[1]d", at(11, 13, 18, 0, 0)+wholeWeek); markers != want {
				t.Errorf("markers of the last file %s, want %s", markers, want)
			}
		}
	}
}

// With a Back the whole tool lives that long in the past: the shift is sized on it and the cut is made at it.
func TestBackEndsTheHistoryEarlier(t *testing.T) {
	orig := build(t)
	out := filepath.Join(t.TempDir(), "out")
	now := at(11, 21, 12, 0, 0)
	var report bytes.Buffer
	err := run(context.Background(), options{From: orig, To: out, Weeks: -1, Back: 2 * time.Hour, Now: func() time.Time { return time.UnixMilli(now) }, Out: &report})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(report.String(), "cut at 2026-11-21 10:00:00") {
		t.Errorf("the cut is not two hours before now:\n%s", report.String())
	}
	h := openHist(t, out, now)
	cs, err := h.Captures(context.Background(), 0, 1<<50, 0)
	if err != nil || len(cs) == 0 {
		t.Fatalf("captures %v %v", cs, err)
	}
	if last := cs[len(cs)-1].TS; last > now-2*3600_000 {
		t.Errorf("the last capture, %d, is after the cut", last)
	}
}

func captureWeekOf(t *testing.T, db *sql.DB) int64 {
	t.Helper()
	var ts int64
	if err := db.QueryRow(`SELECT MIN(ts) FROM capture`).Scan(&ts); err != nil {
		t.Fatal(err)
	}
	return ts
}

func canonJSON(t *testing.T, s string) string {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		return s
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// TestRefuses: a folder of a server, a destination that is not empty.
func TestRefuses(t *testing.T) {
	orig := build(t)
	if err := os.WriteFile(filepath.Join(orig, "meta.db"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	opt := options{From: orig, To: filepath.Join(t.TempDir(), "out"), Weeks: -1, Now: time.Now}
	if err := run(context.Background(), opt); err == nil || !strings.Contains(err.Error(), "meta.db") {
		t.Errorf("a folder with a meta.db: %v", err)
	}
	os.Remove(filepath.Join(orig, "meta.db"))
	busy := t.TempDir()
	os.WriteFile(filepath.Join(busy, "x"), nil, 0o600)
	opt.To = busy
	if err := run(context.Background(), opt); err == nil || !strings.Contains(err.Error(), "not empty") {
		t.Errorf("a destination that is not empty: %v", err)
	}
}

func TestShiftOf(t *testing.T) {
	w := wholeWeek
	for _, c := range []struct {
		weeks     int
		now, last int64
		want      int64
		comment   string
	}{
		{-1, 100, 200, 0, "the end is after now"},
		{-1, 200, 200, 0, "the end is now"},
		{-1, 201, 200, w, "a little late"},
		{-1, 200 + w, 200, w, "exactly a week"},
		{-1, 201 + w, 200, 2 * w, "a week and a little"},
		{3, 0, 200, 3 * w, "given"},
	} {
		if got := shiftOf(c.weeks, c.now, c.last); got != c.want {
			t.Errorf("%s: %d, want %d", c.comment, got, c.want)
		}
	}
}

// TestEveryColumnIsClassified reads the schema that the store really creates: a column that the tables of the tool
// do not know is a date that would not be shifted, or the tool would be told of a column that no longer exists.
func TestEveryColumnIsClassified(t *testing.T) {
	orig := build(t)
	check := func(path string, specs map[string]tableSpec) {
		db, err := store.OpenDB(path, false)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		rows, err := db.Query(`SELECT m.name, p.name FROM sqlite_master m, pragma_table_info(m.name) p WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite_%'`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		found := map[string][]string{}
		for rows.Next() {
			var table, col string
			if err := rows.Scan(&table, &col); err != nil {
				t.Fatal(err)
			}
			found[table] = append(found[table], col)
		}
		for table, cols := range found {
			spec, ok := specs[table]
			if !ok {
				t.Errorf("%s: the table %s is not in the tool", filepath.Base(path), table)
				continue
			}
			known := append(slices.Clone(spec.dates), spec.others...)
			slices.Sort(known)
			slices.Sort(cols)
			if !slices.Equal(known, cols) {
				t.Errorf("%s: %s has the columns %v, the tool knows %v", filepath.Base(path), table, cols, known)
			}
		}
		for table := range specs {
			if _, ok := found[table]; !ok {
				t.Errorf("%s: the tool knows the table %s, which the file has not", filepath.Base(path), table)
			}
		}
	}
	dir := filepath.Join(orig, "clusters", "sim")
	check(filepath.Join(dir, "2026-W44.db"), weekTables)
	check(filepath.Join(dir, "marks.db"), marksTables)
	for _, name := range intervalTables {
		if _, ok := weekTables[name]; !ok {
			t.Errorf("%s is not a table of the tool", name)
		}
	}
}

// TestShiftMovesTheProblemsAndTheirMarkers: the intervals of the problems (v35) and the markers of their tracking move with the
// rest of the week, an open interval stays open, and a gap keeps its start (in the key) and its end (in the value).
func TestShiftMovesTheProblemsAndTheirMarkers(t *testing.T) {
	ctx := context.Background()
	src := filepath.Join(build(t), "clusters", "sim", "2026-W44.db")
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(t.TempDir(), "w.db")
	if err := os.WriteFile(f, data, 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenDB(f, false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{
		`DELETE FROM issue_iv`,
		`DELETE FROM meta WHERE key = 'issues_since' OR key LIKE 'issues_gap:%'`,
		`INSERT INTO issue_iv (key, kind, level, opened_ms, closed_ms) VALUES ('a', 'k', 'high', 1000, 2000), ('b', 'k', 'low', 1500, NULL)`,
		`INSERT INTO meta (key, value) VALUES ('issues_since', '900'), ('issues_gap:1100', '1200'), ('issues_gap:1300', '1400')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := shiftTables(ctx, db, 100); err != nil {
		t.Fatal(err)
	}
	var iv, marks string
	if err := db.QueryRow(`SELECT group_concat(key || ':' || opened_ms || '-' || IFNULL(closed_ms, 'open'), ' ') FROM (SELECT * FROM issue_iv ORDER BY key)`).Scan(&iv); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT group_concat(key || '=' || value, ' ') FROM (SELECT key, value FROM meta WHERE key = 'issues_since' OR key LIKE 'issues_%' ORDER BY key)`).Scan(&marks); err != nil {
		t.Fatal(err)
	}
	if want := "a:1100-2100 b:1600-open"; iv != want {
		t.Errorf("intervals %q, want %q", iv, want)
	}
	if want := "issues_gap:1200=1300 issues_gap:1400=1500 issues_since=1000"; marks != want {
		t.Errorf("markers %q, want %q", marks, want)
	}
}
