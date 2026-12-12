package operations

import (
	"time"

	"koncierge/internal/source"
	"slices"
	"testing"

	"koncierge/internal/store"
)

func adviseIn(f *fake, defs []UnitDef, us []store.OperationUnit, samples []Sample, now int64) AdviseInput {
	return AdviseInput{In: f.input(), Defs: defs, Units: us, Parallel: 1, Samples: samples, Now: now, EveryMs: 30_000}
}

func machines(f *fake) []UnitDef { return Units(f.input(), "machine", []int32{1, 2, 3, 4, 5, 6, 7, 8}) }

func TestAdviseWaitISRAndItsETA(t *testing.T) {
	f := newFake(2)
	defs := machines(f)
	us := pending(defs)
	us[0] = store.OperationUnit{Unit: "h1", State: store.UnitCatchingUp, Back: 1000}
	f.stop(1, 2)
	f.start(false, 1, 2) // 12 replicas out of the ISR
	f.at = 100_000
	samples := []Sample{{At: 40_000, OutOfISR: 12}, {At: 70_000, OutOfISR: 9}, {At: 100_000, OutOfISR: 6}}
	a := Advise(adviseIn(f, defs, us, samples, 100_000))
	must(t, a.Kind == AdviceWaitISR && a.OutOfISR == 12 && slices.Equal(a.Touch, []string{"h1"}), "%+v", a)
	must(t, a.ETA == 100_000+60_000, "6 replicas left at 3 per 30 s: %+v", a)
	if a := Advise(adviseIn(f, defs, us, nil, 100_000)); a.ETA != 0 {
		t.Fatalf("no rate, no estimate: %+v", a)
	}
}

func TestAdviseGoNamesTheMachineOfTheSameRack(t *testing.T) {
	f := newFake(1) // minimum of one: any machine is safe
	f.rf = 3
	defs := machines(f)
	us := pending(defs)
	us[0].State = store.UnitChecked
	f.at = 1000
	a := Advise(adviseIn(f, defs, us, nil, 1000))
	must(t, a.Kind == AdviceGo && a.Go[0] == "h2" && len(a.Go) == 3, "the rack of the last one first: %+v", a)
}

func TestAdviseBlockedWhenALossMakesPartitionsOffline(t *testing.T) {
	f := newFake(2)
	// the partitions are all in the ISR of two replicas only, on h1 and h2: stopping h2 leaves one in the ISR
	for i := range f.topics[0].Partitions {
		p := &f.topics[0].Partitions[i]
		p.ISR = p.ISR[:1+i%2]
	}
	defs := Units(f.input(), "machine", []int32{1, 2, 3, 4, 5, 6, 7, 8})
	a := Advise(adviseIn(f, defs, pending(defs), nil, 1000))
	must(t, a.Kind == AdviceBlocked && len(a.Go) == 0 && len(a.Candidates) == 4, "%+v", a)
	for _, c := range a.Candidates {
		must(t, !c.Safe && c.UnderMinISR+c.Offline > 0, "%+v", c)
	}
}

// A topic whose minimum equals its factor goes under it with any loss: counted apart, it does not block.
func TestAdviseStructuralTopicsDoNotBlock(t *testing.T) {
	f := newFake(3) // minimum 3, factor 3
	defs := machines(f)
	a := Advise(adviseIn(f, defs, pending(defs), nil, 1000))
	must(t, a.Kind == AdviceGo && len(a.Go) == 4, "%+v", a)
	c := a.Candidates[0]
	must(t, c.Safe && c.Structural > 0 && c.Structural == c.UnderMinISR && c.Offline == 0, "%+v", c)
}

func TestAdviseWaitLeadersAndDone(t *testing.T) {
	f := newFake(2)
	defs := machines(f)
	us := pending(defs)
	us[0] = store.OperationUnit{Unit: "h1", State: store.UnitCatchingUp, Back: 500, Synced: 800}
	a := Advise(adviseIn(f, defs, us, nil, 1000))
	must(t, a.Kind == AdviceWaitLeaders, "%+v", a)
	for i := range us {
		us[i].State = store.UnitChecked
	}
	must(t, Advise(adviseIn(f, defs, us, nil, 1000)).Kind == AdviceDone, "done")
}

func TestAdviseOverAndStale(t *testing.T) {
	f := newFake(2)
	defs := machines(f)
	us := pending(defs)
	us[0] = store.OperationUnit{Unit: "h1", State: store.UnitDown, Down: 100}
	us[2] = store.OperationUnit{Unit: "h3", State: store.UnitDown, Down: 200}
	a := Advise(adviseIn(f, defs, us, nil, 1000))
	must(t, a.Kind == AdviceOver && slices.Equal(a.Beyond, []string{"h3"}), "%+v", a)
	must(t, Advise(adviseIn(f, defs, us, nil, 1000+3*30_000+1)).Kind == AdviceStale, "stale")
}

// The advice at 75,000 partitions: under a second (the plan's figure; a slow machine may exceed it without a regression).
func TestAdviseAt75000Partitions(t *testing.T) {
	f := newFake(1)
	base := f.topics[0].Partitions
	big := make([]source.Partition, 0, 75_000)
	for i := range 75_000 {
		p := base[i%len(base)]
		p.ID = int32(i)
		big = append(big, p)
	}
	f.topics[0].Partitions = big
	defs := machines(f)
	start := time.Now()
	a := Advise(adviseIn(f, defs, pending(defs), nil, 1000))
	d := time.Since(start)
	t.Logf("advice at 75000 partitions: %v", d)
	must(t, a.Kind == AdviceGo, "%+v", a)
	must(t, d < time.Second, "%v", d)
}
