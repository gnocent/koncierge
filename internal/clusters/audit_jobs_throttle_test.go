package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/diag"
	"koncierge/internal/operations"
	"koncierge/internal/store"
)

func settingChange(id, typ, subject string, at time.Time, by string, keys ...string) Change {
	var changes []map[string]string
	for _, k := range keys {
		to := "1"  // the rate of the jobs of these tests
		switch k { // the lists of a move of partition 0 from [1,2] to [1,3]
		case "leader.replication.throttled.replicas":
			to = "0:1,0:2"
		case "follower.replication.throttled.replicas":
			to = "0:3"
		}
		changes = append(changes, map[string]string{"key": k, "to": to})
	}
	return valueChange(id, typ, subject, at, by, changes...)
}

// removal is a change that takes settings off.
func removal(id, typ, subject string, at time.Time, keys ...string) Change {
	var changes []map[string]string
	for _, k := range keys {
		changes = append(changes, map[string]string{"key": k}) // the former value not known
	}
	return valueChange(id, typ, subject, at, "", changes...)
}

func valueChange(id, typ, subject string, at time.Time, by string, changes ...map[string]string) Change {
	d := map[string]any{"changes": changes}
	if by != "" {
		d["by"] = by
	}
	raw, _ := json.Marshal(d)
	return Change{ID: id, Cluster: "atelier", Event: store.Event{TsLo: at.UnixMilli() - 1000, TsHi: at.UnixMilli(), Type: typ, Subject: subject, Details: raw}}
}

// The throttle that a job writes is tied to it, on what it touches only.
func TestMatchMoveJobsTiesTheThrottleOfAJob(t *testing.T) {
	ctx := context.Background()
	base := time.UnixMilli(2_000_000_000)
	clk := clock.NewManual(base)
	st, err := store.Open(ctx, t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	items := []store.MoveItem{
		{Topic: "orders", Partition: 0, Before: []int32{1, 2}, After: []int32{1, 3}},
		{Topic: "waiting", Partition: 0, Before: []int32{1, 2}, After: []int32{1, 3}}, // no throttle written yet
		{Topic: "order-only", Partition: 0, Before: []int32{4, 5}, After: []int32{5, 4}},
	}
	id, err := st.CreateMoveJob(ctx, store.MoveJob{Cluster: "atelier", Kind: "placement.rebalance", Target: "atelier", Actor: "m.leroy", Rate: 1}, items)
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range []int{0, 2} {
		if err := st.MarkMoveItems(ctx, id, items[i:i+1], store.ReachThrottled); err != nil {
			t.Fatal(err)
		}
	}
	clk.Advance(30 * time.Minute)
	if err := st.SetMoveState(ctx, id, store.MoveDone, ""); err != nil {
		t.Fatal(err)
	}
	topic, broker := store.EvTopicConfigChanged, store.EvBrokerConfigChanged
	replicas := []string{"follower.replication.throttled.replicas", "leader.replication.throttled.replicas"}
	rates := []string{"follower.replication.throttled.rate", "leader.replication.throttled.rate"}
	during, end, later := base.Add(time.Minute), clk.Now(), clk.Now().Add(time.Hour)

	got, err := MatchMoveJobs(ctx, st, []Change{
		settingChange("set-topic", topic, "orders", during, "", replicas...),
		settingChange("set-broker", broker, "3", during, "", rates...),
		removal("cleared-topic", topic, "orders", end.Add(10*time.Second), replicas...),
		removal("cleared-broker", broker, "1", end.Add(10*time.Second), rates...),
		// another tool, no job alive
		settingChange("later-topic", topic, "orders", later, "", replicas...),
		settingChange("later-broker", broker, "3", later, "", rates...),
		// what the job does not touch
		settingChange("other-topic", topic, "clicks", during, "", replicas...),
		settingChange("waiting-topic", topic, "waiting", during, "", replicas...),
		settingChange("order-topic", topic, "order-only", during, "", replicas...),
		settingChange("other-broker", broker, "4", during, "", rates...),
		// not the throttle alone, or said outside
		settingChange("mixed", topic, "orders", during, "", append([]string{"retention.ms"}, replicas...)...),
		settingChange("other-key", broker, "3", during, "", "log.cleaner.threads"),
		settingChange("outside", topic, "orders", during, "outside", replicas...),
	}, func(string) time.Duration { return 30 * time.Second })
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"cleared-broker", "cleared-topic", "set-broker", "set-topic"}
	if keys := slices.Sorted(maps.Keys(got)); !slices.Equal(keys, want) {
		t.Errorf("tied: %v, want %v", keys, want)
	}
}

// A job explains the throttle it wrote: not one taken off before its end, nor values that are not its own.
func TestMatchMoveJobsLeavesTheThrottleOfAnotherTool(t *testing.T) {
	ctx := context.Background()
	base := time.UnixMilli(2_000_000_000)
	clk := clock.NewManual(base)
	st, err := store.Open(ctx, t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	items := []store.MoveItem{{Topic: "orders", Partition: 0, Before: []int32{1, 2}, After: []int32{1, 3}}}
	id, err := st.CreateMoveJob(ctx, store.MoveJob{Cluster: "atelier", Kind: "placement.rebalance", Target: "atelier", Actor: "m.leroy", Rate: 30}, items)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.MarkMoveItems(ctx, id, items, store.ReachSent); err != nil {
		t.Fatal(err)
	}
	clk.Advance(10 * time.Minute)
	if err := st.Audit(ctx, "m.leroy", "move.rate", fmt.Sprintf("atelier/%d", id), map[string]any{"from": 20, "to": 30}); err != nil {
		t.Fatal(err)
	}
	clk.Advance(20 * time.Minute)
	if err := st.SetMoveState(ctx, id, store.MoveDone, ""); err != nil {
		t.Fatal(err)
	}
	topic, broker := store.EvTopicConfigChanged, store.EvBrokerConfigChanged
	rate, list := "leader.replication.throttled.rate", "leader.replication.throttled.replicas"
	during, end := base.Add(time.Minute), clk.Now()
	set := func(name, typ, subject string, at time.Time, key, to string) Change {
		return valueChange(name, typ, subject, at, "", map[string]string{"key": key, "to": to})
	}

	got, err := MatchMoveJobs(ctx, st, []Change{
		removal("off-before-broker", broker, "1", base.Add(-20*time.Second), rate),
		removal("off-before-topic", topic, "orders", base.Add(-20*time.Second), list),
		removal("off-during", broker, "1", during, rate),
		removal("off-at-end", broker, "1", end.Add(10*time.Second), rate),
		removal("off-at-end-topic", topic, "orders", end.Add(10*time.Second), list),
		set("other-rate", broker, "1", during, rate, "50"),
		set("other-list", topic, "orders", during, list, "0:1,1:2"),
		set("every-replica", topic, "orders", during, list, "*"),
		set("after-end", broker, "1", end.Add(30*time.Second), rate, "30"),
		set("own-rate", broker, "1", during, rate, "30"),
		set("former-rate", broker, "3", during, rate, "20"),
		set("own-list", topic, "orders", during, list, "0:2,0:1"),
		set("part-of-list", topic, "orders", during, list, "0:1"),
		set("own-follower", topic, "orders", during, "follower.replication.throttled.replicas", "0:3"),
		set("leader-as-follower", topic, "orders", during, "follower.replication.throttled.replicas", "0:1"),
		// taken off too long after the end to be the job's: another tool set it in between
		removal("off-after-end", broker, "1", end.Add(time.Minute), rate),
		valueChange("off-own", broker, "1", end, "", map[string]string{"key": rate, "from": "30"}),
		valueChange("off-foreign", broker, "1", end, "", map[string]string{"key": rate, "from": "50"}),
		valueChange("half-off", broker, "1", end, "", map[string]string{"key": rate, "from": "30"},
			map[string]string{"key": "follower.replication.throttled.rate", "to": "30"}),
	}, func(string) time.Duration { return 30 * time.Second })
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"former-rate", "off-at-end", "off-at-end-topic", "off-own", "own-follower", "own-list", "own-rate"}
	if keys := slices.Sorted(maps.Keys(got)); !slices.Equal(keys, want) {
		t.Errorf("tied: %v, want %v", keys, want)
	}
}

// The sheet of a broker signs the limit of a job, and it alone.
func TestSignChangesSaysTheJobOfALimit(t *testing.T) {
	r := serveRoles(t, localClusters)
	ctx := context.Background()
	id, err := r.st.CreateMoveJob(ctx, store.MoveJob{Cluster: "a", Kind: "placement.rebalance", Target: "a", Actor: "m.leroy", Rate: 1},
		[]store.MoveItem{{Topic: "orders", Partition: 0, Before: []int32{1}, After: []int32{2}}})
	if err != nil {
		t.Fatal(err)
	}
	c, _ := r.reg.Get("a")
	at := r.clk.Now().UnixMilli()
	rate := "1"
	limit := diag.ConfigLine{Key: "leader.replication.throttled.rate", New: &rate}
	h := &handlers{s: r.server, reg: r.reg}
	got, err := h.signChanges(ctx, c, "2", at-1000, at, []diag.BrokerChange{
		{ID: "limit", Kind: diag.ChangeConfig, From: at, Lines: []diag.ConfigLine{limit}},
		{ID: "mixed", Kind: diag.ChangeConfig, From: at, Lines: []diag.ConfigLine{limit, {Key: "log.cleaner.threads"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Job != id || got[0].By != "m.leroy" || got[1].Job != 0 || got[1].By != "" {
		t.Errorf("signed: %+v", got)
	}
}

// countedRates counts the readings of the rates of the jobs.
type countedRates struct {
	*store.Store
	reads *int
}

func (c countedRates) MoveRates(ctx context.Context, job store.MoveJob) ([]int64, error) {
	*c.reads++
	return c.Store.MoveRates(ctx, job)
}

// Two jobs one after the other at the same rate: each signs what it wrote. Their rates are read once each, and the page of
// around counts what a job explains neither outside nor unknown.
func TestMatchMoveJobsTellsTwoJobsInARow(t *testing.T) {
	ctx := context.Background()
	base := time.UnixMilli(2_000_000_000)
	clk := clock.NewManual(base)
	st, err := store.Open(ctx, t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	items := []store.MoveItem{{Topic: "orders", Partition: 0, Before: []int32{1, 2}, After: []int32{1, 3}}}
	run := func() int64 {
		id, err := st.CreateMoveJob(ctx, store.MoveJob{Cluster: "atelier", Kind: "placement.rebalance", Target: "atelier", Actor: "m.leroy", Rate: 30}, items)
		if err != nil {
			t.Fatal(err)
		}
		if err := st.MarkMoveItems(ctx, id, items, store.ReachSent); err != nil {
			t.Fatal(err)
		}
		if err := st.Audit(ctx, "m.leroy", "move.rate", fmt.Sprintf("atelier/%d", id), map[string]any{"from": 20, "to": 30}); err != nil {
			t.Fatal(err)
		}
		clk.Advance(time.Minute)
		if err := st.SetMoveState(ctx, id, store.MoveDone, ""); err != nil {
			t.Fatal(err)
		}
		return id
	}
	first := run()
	clk.Advance(30 * time.Second)
	run()
	rate := map[string]string{"key": "leader.replication.throttled.rate", "to": "20"}
	at := base.Add(20 * time.Second)
	changes := []Change{
		valueChange("1", store.EvBrokerConfigChanged, "1", at, "", rate),
		valueChange("2", store.EvBrokerConfigChanged, "2", at, "", rate),
		valueChange("3", store.EvBrokerConfigChanged, "3", at, "", rate),
	}
	paced := func(string) time.Duration { return 30 * time.Second }
	reads := 0
	got, err := MatchMoveJobs(ctx, countedRates{st, &reads}, changes, paced)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got["1"].ID != first || got["2"].ID != first || got["3"].ID != first {
		t.Errorf("tied: %+v, want job %d", got, first)
	}
	if reads != 1 {
		t.Errorf("rates read %d times", reads)
	}

	var evs []store.Event
	for _, c := range changes {
		evs = append(evs, c.Event)
	}
	var in operations.AroundInput
	from, to := base.UnixMilli(), clk.Now().UnixMilli()
	authors, err := authorsOf(ctx, aroundSources{Cluster: "atelier", History: fakeAroundHistory{evs: evs}, Jobs: st}, &in, from, to, to, 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if a := authors[store.EvBrokerConfigChanged]; a.Outside != 0 || a.Unknown != 0 {
		t.Errorf("authors: %+v", a)
	}
}
