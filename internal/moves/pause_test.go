package moves

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"koncierge/internal/sim"
	"koncierge/internal/store"
)

var wide = sim.TopicSpec{Name: "t", Partitions: 300, RF: 3, RateMsgsPerSec: 100, MsgBytes: 1000, Age: time.Hour}

// low puts the first n partitions of the capture under their minimum: one replica in the ISR.
func (k *rig) low(n int) {
	k.t.Helper()
	tp := k.topo.Topic("t")
	tp.MinISR = 2
	for i := range tp.Partitions {
		p := &tp.Partitions[i]
		if i < n {
			p.ISR = p.ISR[:1]
		}
	}
}

func (k *rig) detail(id int64) PauseDetail {
	k.t.Helper()
	var d PauseDetail
	j := k.job(id)
	if len(j.PauseDetail) == 0 {
		k.t.Fatalf("no detail: %+v", j)
	}
	if err := json.Unmarshal(j.PauseDetail, &d); err != nil {
		k.t.Fatal(err)
	}
	return d
}

// The partitions that caused the pause are kept, 50 at most, with the total; the reason keeps its words.
func TestAPauseKeepsThePartitionsThatCausedIt(t *testing.T) {
	k := newRig(t, wide)
	id := k.start(k.items("t"))
	k.read()
	k.low(262)
	k.step()
	j := k.job(id)
	if j.State != store.MovePaused || j.Reason != ReasonUnderMinISR+":262" {
		t.Fatalf("%+v", j)
	}
	d := k.detail(id)
	if d.Total != 262 || len(d.Partitions) != PausePartitionsKept || d.Partitions[0].Topic != "t" || d.Named != nil {
		t.Errorf("%d kept, total %d: %+v", len(d.Partitions), d.Total, d.Partitions[:2])
	}
	// The next reason without detail erases it.
	if err := k.r.Resume(k.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	if j := k.job(id); len(j.PauseDetail) != 0 {
		t.Errorf("kept after the resume: %s", j.PauseDetail)
	}
}

// A lost broker: the partitions of the job that name it, by state.
func TestAPauseForALostBrokerCountsThePartitionsThatNameItByState(t *testing.T) {
	k := newRig(t, busy)
	items := k.items("t")
	id := k.start(items)
	k.step()
	lost := items[0].After[0]
	if err := k.st.SetMoveHealth(k.ctx, id, append([]int32{lost}, k.job(id).Brokers...), nil); err != nil {
		t.Fatal(err)
	}
	all := k.read().Brokers
	k.topo.Brokers = nil
	for _, b := range all {
		if b.ID != lost {
			k.topo.Brokers = append(k.topo.Brokers, b)
		}
	}
	k.step()
	j := k.job(id)
	if j.State != store.MovePaused || !strings.HasPrefix(j.Reason, ReasonBrokerLost+":") {
		t.Fatalf("%+v", j)
	}
	d := k.detail(id)
	n := 0
	for _, c := range d.Named {
		n += c
	}
	if d.Named[store.ItemPending]+d.Named[store.ItemMoving] == 0 || n != d.Total {
		t.Errorf("%+v", d)
	}
}

// A lost broker: the partitions that go to it and have not arrived are named first, so that the page can list them.
func TestPauseNamesThePartitionsOfTheLostBroker(t *testing.T) {
	k := newRig(t, busy)
	items := k.items("t")
	id := k.start(items)
	k.step()
	lost := items[0].After[0]
	if err := k.st.SetMoveHealth(k.ctx, id, append([]int32{lost}, k.job(id).Brokers...), nil); err != nil {
		t.Fatal(err)
	}
	all := k.read().Brokers
	k.topo.Brokers = nil
	for _, b := range all {
		if b.ID != lost {
			k.topo.Brokers = append(k.topo.Brokers, b)
		}
	}
	k.step()
	d := k.detail(id)
	if len(d.Partitions) != min(d.Total, PausePartitionsKept) || len(d.Partitions) == 0 {
		t.Fatalf("%+v", d)
	}
	if first := d.Partitions[0]; first.Topic != items[0].Topic || first.Partition != items[0].Partition {
		t.Errorf("first: %+v", first)
	}
}

// The health back for 9 minutes says nothing; a relapse starts the count again; 10 minutes say it, and the job stays in pause.
func TestHealthyBackForTenMinutesIsSaidAndNothingResumes(t *testing.T) {
	k := newRig(t, wide)
	id := k.start(k.items("t"))
	k.read()
	k.low(3)
	k.step()
	if j := k.job(id); j.State != store.MovePaused {
		t.Fatalf("%+v", j)
	}
	// pass lets d go by, a capture and a step every 5 s, with n partitions under their minimum in each capture.
	pass := func(d time.Duration, n int) {
		for end := k.clk.Now().Add(d); k.clk.Now().Before(end); {
			k.clk.Advance(Every)
			k.read()
			k.low(n)
			k.step()
		}
	}
	since := func() bool { _, ok := k.r.HealthySince(k.job(id)); return ok }
	pass(12*time.Minute, 3)
	if since() {
		t.Error("said back while three are still under")
	}
	pass(9*time.Minute, 0)
	if since() {
		t.Error("said back after 9 minutes")
	}
	pass(Every, 1) // a relapse
	pass(9*time.Minute, 0)
	if since() {
		t.Error("a relapse did not start the count again")
	}
	pass(2*time.Minute, 0)
	got, ok := k.r.HealthySince(k.job(id))
	if !ok || got == 0 {
		t.Fatal("not said after 10 minutes")
	}
	if j := k.job(id); j.State != store.MovePaused {
		t.Errorf("resumed by itself: %+v", j)
	}
	// A pause of the operator, or after a restart, is never said back.
	if _, ok := k.r.HealthySince(store.MoveJob{ID: id, State: store.MovePaused, Reason: ReasonOperator}); ok {
		t.Error("an operator's pause")
	}
	if _, ok := k.r.HealthySince(store.MoveJob{ID: id, State: store.MovePaused, Reason: ReasonRestart}); ok {
		t.Error("a pause after a restart")
	}
}

// A cluster that stops answering (the steps leave early, before the watch) is not said healthy on an old observation: the date is
// refused past two steps, HealthNow says it cannot tell, and the 10 minutes start again when the steps come back.
func TestHealthyIsNotSaidOnAnOldObservation(t *testing.T) {
	k := newRig(t, wide)
	id := k.start(k.items("t"))
	k.read()
	k.low(3)
	k.step()
	pass := func(d time.Duration, n int) {
		for end := k.clk.Now().Add(d); k.clk.Now().Before(end); {
			k.clk.Advance(Every)
			k.read()
			k.low(n)
			k.step()
		}
	}
	if got := k.r.HealthNow(k.job(id)); got != ReasonUnderMinISR {
		t.Errorf("before any observation: %q", got)
	}
	pass(Every, 3)
	if got := k.r.HealthNow(k.job(id)); got != ReasonUnderMinISR {
		t.Errorf("three under: %q", got)
	}
	pass(11*time.Minute, 0)
	if got := k.r.HealthNow(k.job(id)); got != "" {
		t.Errorf("nothing holds: %q", got)
	}
	if _, ok := k.r.HealthySince(k.job(id)); !ok {
		t.Fatal("not said after 11 minutes")
	}
	k.clk.Advance(3 * Every) // no step: the cluster does not answer
	if _, ok := k.r.HealthySince(k.job(id)); ok {
		t.Error("said back on an old observation")
	}
	if got := k.r.HealthNow(k.job(id)); got != ReasonHealthUnknown {
		t.Errorf("no reading: %q", got)
	}
	pass(Every, 0)
	if _, ok := k.r.HealthySince(k.job(id)); ok {
		t.Error("the gap did not start the count again")
	}
	pass(11*time.Minute, 0)
	if _, ok := k.r.HealthySince(k.job(id)); !ok {
		t.Error("not said again after 10 more minutes")
	}
}
