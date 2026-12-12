package sim

import (
	"context"
	"slices"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/source"
)

func runsOfBroker(c *Cluster, id int32, kinds ...string) []source.BrokerRun {
	var out []source.BrokerRun
	for _, r := range c.BrokerRuns(0, 1<<60) {
		if r.Broker == id && (len(kinds) == 0 || slices.Contains(kinds, r.Kind)) {
			out = append(out, r)
		}
	}
	return out
}

func TestRunsOfTheJbodPreset(t *testing.T) {
	spec, err := Preset("jbod")
	if err != nil {
		t.Fatal(err)
	}
	clk := clock.NewManual(t0)
	c := NewSpec(spec, clk)
	clk.Advance(10 * time.Minute)
	topo, err := c.Topology(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(topo.Brokers) != 5 { // the 4 is away
		t.Errorf("%d brokers listed, want 5 (the 4 left)", len(topo.Brokers))
	}
	// the 2: six incarnations (the first and five restarts), all different, an epoch that rises
	regs := runsOfBroker(c, 2, source.BrokerRunRegistered)
	if len(regs) != 6 {
		t.Fatalf("%d registrations of the broker 2, want 6", len(regs))
	}
	seen := map[string]bool{}
	for i, r := range regs {
		if seen[r.Incarnation] || len(r.Dirs) != 2 || (i > 0 && r.Epoch <= regs[i-1].Epoch) {
			t.Errorf("registration %d: %+v", i, r)
		}
		seen[r.Incarnation] = true
	}
	// stopped, then killed, in turn: asked three times, isolated five times (twice in the epoch of a clean stop)
	if n := len(runsOfBroker(c, 2, source.BrokerRunShutdown)); n != 3 {
		t.Errorf("%d shutdowns asked of the broker 2, want 3", n)
	}
	if n := len(runsOfBroker(c, 2, source.BrokerRunFenced)); n != 3*2+2 {
		t.Errorf("%d isolements of the broker 2, want 8", n)
	}
	// the 4 left cleanly and stayed away: asked, isolated, no new registration, a last fetch just after
	if n := len(runsOfBroker(c, 4, source.BrokerRunRegistered)); n != 1 {
		t.Errorf("the broker 4 registered %d times", n)
	}
	fence := runsOfBroker(c, 4, source.BrokerRunFenced)[0].At
	if f := topo.Quorum.LastFetchOf(4); f != fence+stopFetchMs {
		t.Errorf("last fetch of the broker 4: %d, want %d", f, fence+stopFetchMs)
	}
	// the 5 came back with one directory, the one it lost being offline
	last := runsOfBroker(c, 5, source.BrokerRunRegistered)
	// (three registrations: the first, a clean restart that shows its two directories to the captures, then the return that loses one)
	if len(last) != 3 || len(last[2].Dirs) != 1 || len(last[1].Dirs) != 2 || last[2].Dirs[0] != last[1].Dirs[0] {
		t.Errorf("the registrations of the broker 5: %+v", last)
	}
	offline := 0
	for _, d := range topo.LogDirs {
		if d.Broker == 5 && d.Offline {
			offline++
		}
	}
	if offline != 1 {
		t.Errorf("%d directories offline on the broker 5, want 1", offline)
	}
	// the same disk: the two directories of the 3 and of the 6 have one total and one free space
	for _, id := range []int32{3, 6} {
		var ds []source.LogDir
		for _, d := range topo.LogDirs {
			if d.Broker == id {
				ds = append(ds, d)
			}
		}
		if len(ds) != 2 || ds[0].Total != ds[1].Total || ds[0].Usable != ds[1].Usable {
			t.Errorf("the directories of the broker %d: %+v", id, ds)
		}
	}
}

func TestAKilledBrokerIsIsolatedAfterItsSessionAndItsLastFetchIsOlder(t *testing.T) {
	c := NewSpec(Spec{Seed: 1, Runs: true, SecondLogDir: true, Topics: []TopicSpec{{Name: "t", Partitions: 3, RF: 3, Messages: 10}}}, clock.NewManual(t0))
	if err := c.KillBroker(3); err != nil {
		t.Fatal(err)
	}
	f := runsOfBroker(c, 3, source.BrokerRunFenced)
	reg := runsOfBroker(c, 3, source.BrokerRunRegistered)
	if len(f) != 1 || len(runsOfBroker(c, 3, source.BrokerRunShutdown)) != 0 || len(reg) != 1 {
		t.Fatalf("%+v", c.BrokerRuns(0, 1<<60))
	}
	if gap := f[0].At - c.runs.state[3].lastFetch; gap != killSessionMs {
		t.Errorf("gap between the last fetch and the isolement: %d ms", gap)
	}
	if got := c.BrokerRuns(0, f[0].At-1); slices.ContainsFunc(got, func(r source.BrokerRun) bool { return r.Kind == source.BrokerRunFenced }) {
		t.Error("the isolement comes before the end of the session")
	}
}

func TestWithoutRunsTheClusterTellsNothingAndRefusesTheGestures(t *testing.T) {
	c := NewSpec(smallSpec(), clock.NewManual(t0))
	if len(c.BrokerRuns(0, 1<<60)) != 0 || c.StopBroker(1) == nil || c.StartBroker(1, DirsSame) == nil {
		t.Error("a cluster without Spec.Runs tells runs or accepts the gestures")
	}
}

// Only a cluster that tells its runs is a runner for the collector: the others would say "no restart" for want of a log.
func TestOnlyAClusterWithRunsIsARunnerForTheCollector(t *testing.T) {
	if _, ok := source.RunnerOf(NewSpec(smallSpec(), clock.NewManual(t0))); ok {
		t.Error("a cluster without Spec.Runs is taken for a runner")
	}
	if _, ok := source.RunnerOf(NewSpec(Spec{Seed: 1, Runs: true}, clock.NewManual(t0))); !ok {
		t.Error("a cluster with Spec.Runs is not a runner")
	}
}

// The second directory at 90 % is the jbod preset's: a plain two-directory cluster keeps two halves.
func TestTheSmallSecondDirIsAnOptionOfTheSpec(t *testing.T) {
	spec, err := Preset("jbod")
	if err != nil || !spec.SmallSecondDir {
		t.Fatalf("jbod: %v, %+v", err, spec.SmallSecondDir)
	}
	c, _ := twoDirCluster(t)
	for _, d := range read(t, c).LogDirs {
		if d.Total != defaultDisk/2 {
			t.Fatalf("log dir %+v", d)
		}
	}
}
