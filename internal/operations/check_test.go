package operations

import "testing"

func TestSnapshotCounts(t *testing.T) {
	f := newFake(2)
	s := f.snap(map[int32]bool{1: true, 2: false})
	must(t, s.Leaders[1] == 2 && s.Preferred[1] == 2 && s.Replicas[1] == 6 && s.OutOfISR[1] == 0, "%+v", s)
	must(t, s.Agents[1] && !s.Agents[2] && s.Cluster.Brokers == 8 && s.Cluster.Offline == 0, "%+v", s)
	f.stop(1, 2)
	s = f.snap(nil)
	must(t, s.OutOfISR[1] == 6, "the replicas of a stopped broker are out of the ISR: %+v", s.OutOfISR)
	f.start(false, 1, 2)
	s = f.snap(nil)
	must(t, s.OutOfISR[1] == 6 && s.OutOfISR[2] == 6 && s.Cluster.UnderReplicated > 0, "%+v", s)
}

func def(f *fake, kind string, ids ...int32) UnitDef {
	return UnitDef{ID: "x", Kind: kind, Brokers: ids}
}

func TestCheckLeadersWithoutRebalanceWait(t *testing.T) {
	f := newFake(2)
	for id := range f.config {
		f.config[id][KeyAutoRebalance] = "false"
	}
	f.cfgAt = 500
	before := f.snap(nil)
	f.stop(1, 2)
	f.start(true, 1, 2)
	f.cfgAt = 2000
	f.at = 3000
	c := Check(before, f.snap(nil), def(f, "machine", 1, 2), 1500, 0)
	var lp, isr Point
	for _, p := range c.Points {
		switch p.Name {
		case PointLeaders:
			lp = p
		case PointISR:
			isr = p
		}
	}
	must(t, lp.Verdict == VerdictWait && lp.Detail == "not_expected", "%+v", c)
	must(t, isr.Verdict == VerdictSame, "%+v", c)
	must(t, c.Verdict == VerdictNotWorse, "not expected leaders do not hold the unit: %+v", c)
	// With the rebalance on, they are awaited.
	f2 := newFake(2)
	f2.cfgAt = 500
	b2 := f2.snap(nil)
	f2.stop(1, 2)
	f2.start(true, 1, 2)
	f2.cfgAt = 2000
	c = Check(b2, f2.snap(nil), def(f2, "machine", 1, 2), 1500, 0)
	must(t, c.Verdict == VerdictWait, "%+v", c)
	f2.elect()
	c = Check(b2, f2.snap(nil), def(f2, "machine", 1, 2), 1500, 0)
	must(t, c.Verdict == VerdictSame, "%+v", c)
}

func TestCheckConfigNotReread(t *testing.T) {
	f := newFake(2)
	f.cfgAt = 500
	before := f.snap(nil)
	f.stop(1)
	f.start(true, 1)
	f.elect()
	// the configuration is the one read before the return
	c := Check(before, f.snap(nil), def(f, "broker", 1), 1500, 0)
	must(t, c.Verdict == VerdictWait, "%+v", c)
	for _, p := range c.Points {
		if p.Name == PointConfig {
			must(t, p.Detail == "not_reread", "%+v", p)
		}
	}
}

func TestCheckConfigChangedIsWorse(t *testing.T) {
	f := newFake(2)
	f.cfgAt = 500
	before := f.snap(nil)
	f.stop(1)
	f.start(true, 1)
	f.elect()
	f.config[1]["num.io.threads"] = "4"
	f.cfgAt = 2000
	c := Check(before, f.snap(nil), def(f, "broker", 1), 1500, 0)
	must(t, c.Verdict == VerdictWorse, "%+v", c)
	var cfg, peers Point
	for _, p := range c.Points {
		switch p.Name {
		case PointConfig:
			cfg = p
		case PointPeers:
			peers = p
		}
	}
	must(t, cfg.Verdict == VerdictWorse && cfg.Detail == "num.io.threads", "%+v", cfg)
	must(t, peers.Verdict == VerdictSame, "already told by the config point: %+v", peers)
}

func TestCheckPeersAndAppearingKey(t *testing.T) {
	f := newFake(2)
	f.cfgAt = 500
	before := f.snap(nil)
	f.stop(1)
	f.start(true, 1)
	f.elect()
	f.cfgAt = 2000
	f.config[1]["new.key"] = "x" // a kept key that appears is no change
	c := Check(before, f.snap(nil), def(f, "broker", 1), 1500, 0)
	must(t, c.Verdict == VerdictSame, "%+v", c)
}

func TestCheckClusterWorse(t *testing.T) {
	f := newFake(2)
	f.cfgAt = 500
	before := f.snap(nil)
	f.stop(1, 2, 3)
	f.start(true, 1)
	f.cfgAt = 2000
	c := Check(before, f.snap(nil), def(f, "broker", 1), 1500, 0)
	var cl Point
	for _, p := range c.Points {
		if p.Name == PointCluster {
			cl = p
		}
	}
	must(t, cl.Verdict == VerdictWorse, "%+v", cl)
}

func TestCheckAgentSilent(t *testing.T) {
	f := newFake(2)
	f.cfgAt = 500
	before := f.snap(map[int32]bool{1: true})
	f.stop(1)
	f.start(true, 1)
	f.elect()
	f.cfgAt = 2000
	c := Check(before, f.snap(nil), def(f, "broker", 1), 1500, 0)
	must(t, c.Verdict == VerdictWait, "%+v", c)
}
