package store

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
)

func sampleJob(t *testing.T, st *Store, cluster string) int64 {
	t.Helper()
	id, err := st.CreateMoveJob(context.Background(), MoveJob{Cluster: cluster, Kind: "placement.move", Target: "a", Actor: "alice", Rate: 1000},
		[]MoveItem{{Topic: "a", Partition: 0, Before: []int32{1}, After: []int32{2}, Bytes: 10}})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// A database of before has jobs without the new columns and no table of readings: the step gives them the neutral values.
func TestMoveSampleMigrationOfAnOlderBase(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "meta.db"), true)
	if err != nil {
		t.Fatal(err)
	}
	step := -1
	for i, s := range metaSchema {
		if strings.Contains(s, "CREATE TABLE move_sample") {
			step = i
		}
	}
	if step < 0 {
		t.Fatal("no step of the schema creates the readings of a job")
	}
	if err := Migrate(ctx, db, metaSchema[:step]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO move_job(id, cluster, kind, target, actor, state, rate, brokers, low_isr, created, updated) VALUES (4, 'c', 'placement.move', 't', 'x', 'done', 1, '[]', '[]', 1, 1)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	st, err := Open(ctx, dir, clock.NewManual(t0))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	j, err := st.MoveJobByID(ctx, "c", 4)
	if err != nil {
		t.Fatal(err)
	}
	if j.Request != nil || j.Partial || j.EstimateLow != 0 || j.EstimateHigh != 0 {
		t.Errorf("the job of before: %+v", j)
	}
	if got, err := st.MoveSamples(ctx, 4, 0); err != nil || len(got) != 0 {
		t.Errorf("readings of a job of before: %v %v", got, err)
	}
}

func TestMoveJobKeepsWhatItWasAskedAndEstimated(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	id, err := st.CreateMoveJob(ctx, MoveJob{Cluster: "c", Kind: "placement.rebalance", Target: "family:orders", Actor: "alice", Rate: 5,
		Request: []byte(`{"scope":{"family":"orders"}}`), Partial: true, EstimateLow: 3600, EstimateHigh: 7200}, nil)
	if err != nil {
		t.Fatal(err)
	}
	j, err := st.MoveJobByID(ctx, "c", id)
	if err != nil {
		t.Fatal(err)
	}
	if string(j.Request) != `{"scope":{"family":"orders"}}` || !j.Partial || j.EstimateLow != 3600 || j.EstimateHigh != 7200 {
		t.Errorf("job: %+v", j)
	}
	list, err := st.MoveJobs(ctx, "c", 10)
	if err != nil || len(list) != 1 || !list[0].Partial {
		t.Errorf("list: %+v %v", list, err)
	}
}

func TestMoveSampleOnePerDate(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	id := sampleJob(t, st, "c")
	for _, copied := range []int64{5, 9, 7} {
		if err := st.AddMoveSample(ctx, id, MoveSample{At: 1000, Copied: copied, Running: true, Receivers: 1, Rate: 10}); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.AddMoveSample(ctx, id, MoveSample{At: 2000, Copied: 20, Running: false}); err != nil {
		t.Fatal(err)
	}
	got, err := st.MoveSamples(ctx, id, 0)
	if err != nil || len(got) != 2 || got[0].Copied != 5 || got[0].At != 1000 || got[1].Running {
		t.Errorf("readings: %+v %v", got, err)
	}
}

// A long job is reduced to 300 readings at its end, keeping the first, the last and both sides of every switch between running and paused.
func TestMoveSamplesAreReducedKeepingTheSwitches(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	id := sampleJob(t, st, "c")
	pausedFrom, pausedTo := 400, 650
	for i := range 1200 {
		m := MoveSample{At: int64(1000 + i*30_000), Copied: int64(i) * 1000, Running: i < pausedFrom || i >= pausedTo, Receivers: 2, Rate: 100}
		if err := st.AddMoveSample(ctx, id, m); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := st.MoveSamples(ctx, id, 100); err != nil || len(got) > 100 || len(got) < 90 {
		t.Errorf("reduced to 100: %d %v", len(got), err)
	}
	if err := st.CompactMoveSamples(ctx, id, 300); err != nil {
		t.Fatal(err)
	}
	got, err := st.MoveSamples(ctx, id, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 300 {
		t.Fatalf("%d readings kept, want 300", len(got))
	}
	has := func(at int64) bool {
		for _, m := range got {
			if m.At == at {
				return true
			}
		}
		return false
	}
	at := func(i int) int64 { return int64(1000 + i*30_000) }
	for _, i := range []int{0, 1199, pausedFrom - 1, pausedFrom, pausedTo - 1, pausedTo} {
		if !has(at(i)) {
			t.Errorf("the reading %d is lost", i)
		}
	}
	for i := 1; i < len(got); i++ {
		if got[i].At <= got[i-1].At {
			t.Fatalf("not in order at %d", i)
		}
	}
	// Fewer than 300 are left whole.
	if err := st.CompactMoveSamples(ctx, id, 300); err != nil {
		t.Fatal(err)
	}
	if again, _ := st.MoveSamples(ctx, id, 0); len(again) != 300 {
		t.Errorf("a second compaction: %d", len(again))
	}
}

func steady(n int, copiedPerStep, stepMs int64, receivers int, rate int64) []MoveSample {
	out := make([]MoveSample, n)
	for i := range out {
		out[i] = MoveSample{At: 1000 + int64(i)*stepMs, Copied: int64(i) * copiedPerStep, Running: true, Receivers: receivers, Rate: rate}
	}
	return out
}

func TestHeldShare(t *testing.T) {
	// 2 brokers at 100 bytes/s for 30 s: 6,000 could be copied; 3,000 are: one half.
	s := steady(20, 3000, 30_000, 2, 100)
	if share, ok := HeldShare(s); !ok || share < 0.499 || share > 0.501 {
		t.Errorf("a half: %v %v", share, ok)
	}
	// More than the throttle (the simulator does): kept at 1. Much less: kept at 0.2.
	if share, ok := HeldShare(steady(20, 60_000, 30_000, 2, 100)); !ok || share != 1 {
		t.Errorf("above: %v %v", share, ok)
	}
	if share, ok := HeldShare(steady(20, 10, 30_000, 2, 100)); !ok || share != 0.2 {
		t.Errorf("below: %v %v", share, ok)
	}
	// Ten pairs are needed: 10 readings make 9.
	if _, ok := HeldShare(steady(10, 3000, 30_000, 2, 100)); ok {
		t.Errorf("nine pairs say something")
	}
	if _, ok := HeldShare(steady(11, 3000, 30_000, 2, 100)); !ok {
		t.Errorf("ten pairs say nothing")
	}
	// A pause does not count, in or out of the window: the same share with a pause in the middle that copied nothing.
	paused := steady(40, 3000, 30_000, 2, 100)
	for i := 10; i < 20; i++ {
		paused[i].Running = false
		paused[i].Copied = paused[9].Copied
	}
	for i := 20; i < 40; i++ {
		paused[i].Copied = paused[9].Copied + int64(i-19)*3000
	}
	if share, ok := HeldShare(paused); !ok || share < 0.45 || share > 0.55 {
		t.Errorf("with a pause: %v %v", share, ok)
	}
	// Readings without a receiver (or a throttle) are left out: nothing is left to say.
	idle := steady(30, 3000, 30_000, 0, 100)
	if _, ok := HeldShare(idle); ok {
		t.Errorf("no receiver: a share is said")
	}
	free := steady(30, 3000, 30_000, 2, 0)
	if _, ok := HeldShare(free); ok {
		t.Errorf("no throttle: a share is said")
	}
}

func TestLastHeldShareIsThatOfTheLastDoneJobThatSays(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	if _, ok, err := st.LastHeldShare(ctx, "c", "placement.move", 10); err != nil || ok {
		t.Fatalf("no job: %v %v", ok, err)
	}
	older := sampleJob(t, st, "c")
	for _, m := range steady(20, 3000, 30_000, 2, 100) {
		st.AddMoveSample(ctx, older, m)
	}
	st.SetMoveState(ctx, older, MoveDone, "")
	newer := sampleJob(t, st, "c") // done, with too few readings to say
	for _, m := range steady(3, 3000, 30_000, 2, 100) {
		st.AddMoveSample(ctx, newer, m)
	}
	st.SetMoveState(ctx, newer, MoveDone, "")
	running := sampleJob(t, st, "c") // not done: not read
	for _, m := range steady(20, 100, 30_000, 2, 100) {
		st.AddMoveSample(ctx, running, m)
	}
	if share, ok, err := st.LastHeldShare(ctx, "c", "placement.move", 10); err != nil || !ok || share < 0.49 || share > 0.51 {
		t.Errorf("share of the older job: %v %v %v", share, ok, err)
	}
	if _, ok, _ := st.LastHeldShare(ctx, "other", "placement.move", 10); ok {
		t.Errorf("another cluster")
	}
}

// A pair of readings that has a receiver whose sizes were kept (or caught up) says nothing of the speed.
func TestHeldShareLeavesOutTheReadingsOfAMutedReceiver(t *testing.T) {
	s := steady(40, 3000, 30_000, 2, 100)
	for i := 10; i < 20; i++ {
		s[i].Muted = 1
		s[i].Copied = s[9].Copied // its sizes were kept: flat
	}
	for i := 20; i < 40; i++ {
		s[i].Copied = s[9].Copied + int64(i-18)*3000 // back: the catch-up is in the pair (19, 20), and the pair (9, 10) is flat
	}
	if share, ok := HeldShare(s); !ok || share < 0.499 || share > 0.501 {
		t.Errorf("a muted stretch pulls the share: %v %v", share, ok)
	}
	a := steady(40, 3000, 30_000, 2, 100)
	for i := range a {
		a[i].Muted = 1
	}
	if _, ok := HeldShare(a); ok {
		t.Errorf("a share is said with a receiver muted all along")
	}
}

// The readings of a job keep what said the receivers set aside.
func TestMoveSampleKeepsTheMutedReceivers(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	id := sampleJob(t, st, "c")
	if err := st.AddMoveSample(ctx, id, MoveSample{At: 5, Copied: 1, Running: true, Receivers: 3, Muted: 1, Rate: 9}); err != nil {
		t.Fatal(err)
	}
	if got, err := st.MoveSamples(ctx, id, 0); err != nil || len(got) != 1 || got[0].Muted != 1 || got[0].Receivers != 3 {
		t.Errorf("readings: %+v %v", got, err)
	}
	for _, m := range steady(5, 10, 1000, 2, 9) {
		m.Muted = 2
		st.AddMoveSample(ctx, id, m)
	}
	if err := st.CompactMoveSamples(ctx, id, 3); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.MoveSamples(ctx, id, 0); len(got) != 3 || got[1].Muted != 2 {
		t.Errorf("compacted: %+v", got)
	}
}

// A held share comes only from a job of the same kind whose partitions had a size close to those of the plan.
func TestLastHeldShareIsOfAComparableJob(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	job := func(kind string, bytes int64) int64 {
		id, err := st.CreateMoveJob(ctx, MoveJob{Cluster: "c", Kind: kind, Target: "a", Actor: "alice", Rate: 1000},
			[]MoveItem{{Topic: "a", Partition: 0, Before: []int32{1}, After: []int32{2}, Bytes: bytes}, {Topic: "a", Partition: 1, Before: []int32{1}, After: []int32{2}, Bytes: bytes}})
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range steady(20, 3000, 30_000, 2, 100) {
			st.AddMoveSample(ctx, id, m)
		}
		st.SetMoveState(ctx, id, MoveDone, "")
		return id
	}
	job("placement.drain", 1000)
	if _, ok, _ := st.LastHeldShare(ctx, "c", "placement.rebalance", 1000); ok {
		t.Errorf("a job of another kind says its share")
	}
	if _, ok, _ := st.LastHeldShare(ctx, "c", "placement.drain", 5000); ok {
		t.Errorf("a job of partitions 5 times smaller says its share")
	}
	if _, ok, _ := st.LastHeldShare(ctx, "c", "placement.drain", 100); ok {
		t.Errorf("a job of partitions 10 times larger says its share")
	}
	if share, ok, _ := st.LastHeldShare(ctx, "c", "placement.drain", 1800); !ok || share < 0.49 || share > 0.51 {
		t.Errorf("a job of close partitions: %v %v", share, ok)
	}
	if _, ok, _ := st.LastHeldShare(ctx, "c", "placement.drain", 0); ok {
		t.Errorf("a plan with no size")
	}
}

// The brokers of a job are written with its reading, only when they change, and purged with it. A base of before the table
// opens and keeps its readings.
func TestMoveBrokerSamples(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "meta.db"), true)
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db, metaSchema[:len(metaSchema)-1]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO move_sample(job, at_ms, copied, running, receivers, muted, rate) VALUES (99, 5, 7, 1, 1, 0, 9)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	st, err := Open(ctx, dir, clock.NewManual(t0))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if got, err := st.MoveSamples(ctx, 99, 0); err != nil || len(got) != 1 || got[0].Copied != 7 {
		t.Fatalf("the reading of before: %+v %v", got, err)
	}

	id := sampleJob(t, st, "c")
	add := func(at int64, b ...MoveBrokerSample) {
		t.Helper()
		if err := st.AddMoveSample(ctx, id, MoveSample{At: at, Running: true, Rate: 1}, b...); err != nil {
			t.Fatal(err)
		}
	}
	add(10, MoveBrokerSample{Broker: 1, Copied: 100}, MoveBrokerSample{Broker: 2, Copied: 50})
	add(20, MoveBrokerSample{Broker: 1, Copied: 100}, MoveBrokerSample{Broker: 2, Copied: 60}) // 1 did not move
	add(30, MoveBrokerSample{Broker: 1, Copied: 100, Muted: true}, MoveBrokerSample{Broker: 2, Copied: 60})
	add(30, MoveBrokerSample{Broker: 2, Copied: 999}) // the same date: dropped whole
	got, err := st.MoveBrokerSamples(ctx, id)
	want := []MoveBrokerSample{{10, 1, 100, false, false}, {10, 2, 50, false, false}, {20, 2, 60, false, false}, {30, 1, 100, true, false}}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("rows: %+v %v", got, err)
	}
	st.SetMoveState(ctx, id, MoveCancelled, "")
	if _, err := st.PruneFinished(ctx, t0.UnixMilli()+1); err != nil {
		t.Fatal(err)
	}
	if got, err := st.MoveBrokerSamples(ctx, id); err != nil || len(got) != 0 {
		t.Errorf("left after the purge: %+v %v", got, err)
	}
}

// Compacted at its end or on the way, a job keeps at each date kept the value each broker had then.
func TestCompactKeepsTheLastValueOfABroker(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	write := func(cluster string, n int) (int64, int64) {
		id := sampleJob(t, st, cluster)
		for i := range n {
			// Broker 1 copies until the reading 10, broker 2 all along.
			err := st.AddMoveSample(ctx, id, MoveSample{At: int64(1+i) * 30_000, Running: true, Rate: 1},
				MoveBrokerSample{Broker: 1, Copied: int64(min(i, 10))}, MoveBrokerSample{Broker: 2, Copied: int64(i)})
			if err != nil {
				t.Fatal(err)
			}
		}
		return id, int64(n - 1)
	}
	check := func(id, last int64) {
		t.Helper()
		samples, err := st.MoveSamples(ctx, id, 0)
		if err != nil {
			t.Fatal(err)
		}
		rows, err := st.MoveBrokerSamples(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		now := map[int32]int64{}
		for _, m := range samples {
			for ; len(rows) > 0 && rows[0].At <= m.At; rows = rows[1:] {
				if rows[0].At != m.At {
					t.Fatalf("a row at %d, a date that is gone", rows[0].At)
				}
				now[rows[0].Broker] = rows[0].Copied
			}
			i := m.At/30_000 - 1
			if now[1] != min(i, 10) || now[2] != i {
				t.Fatalf("at the reading %d: %v", i, now)
			}
		}
		if now[2] != last || len(rows) != 0 {
			t.Errorf("the last values: %v, %d rows left", now, len(rows))
		}
	}
	id, last := write("a", 100)
	if err := st.CompactMoveSamples(ctx, id, 7); err != nil {
		t.Fatal(err)
	}
	check(id, last)
	// On the way: over 600 readings, those older than an hour are reduced to 300, the last hour is left whole.
	id, last = write("b", 601)
	check(id, last)
	got, _ := st.MoveSamples(ctx, id, 0)
	if len(got) != 300+121 || got[len(got)-121].At != (601-120)*30_000 {
		t.Errorf("thinned to %d readings", len(got))
	}
}

func TestMoveSamplesSince(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	id := sampleJob(t, st, "c")
	const hour = 3_600_000
	for i, m := range []MoveSample{{At: 1000, Running: true}, {At: 2000, Running: true}, {At: 2000 + hour, Running: true},
		{At: 3000 + hour, Running: true}, {At: 3 * hour}} {
		brokers := []MoveBrokerSample{{Broker: 1, Copied: 5}, {Broker: 2, Copied: int64(i)}}
		if err := st.AddMoveSample(ctx, id, m, brokers...); err != nil {
			t.Fatal(err)
		}
	}
	// The hour before the last running reading, the pause after it included.
	samples, rows, err := st.MoveSamplesSince(ctx, id, time.Hour)
	if err != nil || len(samples) != 3 || samples[0].At != 2000+hour {
		t.Fatalf("readings: %+v %v", samples, err)
	}
	want := []MoveBrokerSample{{2000 + hour, 1, 5, false, false}, {2000 + hour, 2, 2, false, false}, {3000 + hour, 2, 3, false, false}, {3 * hour, 2, 4, false, false}}
	if !slices.Equal(rows, want) {
		t.Errorf("rows: %+v", rows)
	}
	if samples, rows, err := st.MoveSamplesSince(ctx, 12345, time.Hour); err != nil || len(samples)+len(rows) != 0 {
		t.Errorf("a job without readings: %v %v %v", samples, rows, err)
	}
}

// A silence that falls between two dates kept is not lost: its dates stay, with what its broker had then.
func TestCompactKeepsASilence(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	id := sampleJob(t, st, "c")
	for i := range 100 {
		muted := 0
		if i == 41 || i == 42 {
			muted = 1
		}
		err := st.AddMoveSample(ctx, id, MoveSample{At: int64(1+i) * 30_000, Running: true, Muted: muted, Rate: 1},
			MoveBrokerSample{Broker: 1, Copied: int64(i), Muted: muted > 0})
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := st.CompactMoveSamples(ctx, id, 10); err != nil {
		t.Fatal(err)
	}
	rows, err := st.MoveBrokerSamples(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []MoveBrokerSample{{41 * 30_000, 1, 40, false, false}, {42 * 30_000, 1, 41, true, false}, {43 * 30_000, 1, 42, true, false}, {44 * 30_000, 1, 43, false, false}} {
		if !slices.Contains(rows, want) {
			t.Errorf("%+v is gone: %+v", want, rows)
		}
	}
}
