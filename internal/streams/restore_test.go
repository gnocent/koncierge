package streams

import "testing"

func recv(bytes int64, start, resumeAt int64) Received {
	return Received{Topic: "a-by-repartition", Bytes: bytes, Samples: []Sample{
		{At: start, Commit: 100, End: 1000},
		{At: start + minuteMs, Commit: 100, End: 1500},
		{At: start + 4*minuteMs, Commit: 100, End: 1700},
		{At: resumeAt, Commit: 400, End: 2000},
	}}
}

func baseCase(res ...Received) RestoreCase {
	return RestoreCase{Receiver: "i2", Start: 1000 * minuteMs, ReadTo: 1000*minuteMs + 6*hourMs, Received: res, Instances: 3, HeldBefore: 2, Left: 1}
}

// steady is a partition seen every step minutes from one minute to another, nothing moving but what is given.
func steady(start, from, to, step, commit, end int64) []Sample {
	var out []Sample
	for m := from; m <= to; m += step {
		out = append(out, Sample{At: start + m*minuteMs, Commit: commit, End: end})
	}
	return out
}

// quiet is a partition with no message from the start to the end of the reading (6 hours), seen every 5 minutes.
func quiet(start int64) []Sample { return steady(start, 0, 360, 5, 100, 100) }

// quietWith is quiet, but for one message that lands between two readings at the given minute (end then position).
func quietWith(start, endAt, commitAt int64) []Sample {
	var out []Sample
	for m := int64(0); m <= 360; m += 5 {
		s := Sample{At: start + m*minuteMs, Commit: 100, End: 100}
		if m >= endAt {
			s.End = 101
		}
		if m >= commitAt {
			s.Commit = 101
		}
		out = append(out, s)
	}
	return out
}

// txMute is a transactional topic with no message for 4 hours: End = Commit + 1 (a marker) all along, then a message.
func txMute(start int64) []Sample {
	var out []Sample
	for m := int64(0); m <= 360; m += 5 {
		s := Sample{At: start + m*minuteMs, Commit: 100, End: 101}
		if m >= 240 {
			s.Commit, s.End = 102, 103
		}
		out = append(out, s)
	}
	return out
}

func TestRestoreKeptRateAndParallelReceivers(t *testing.T) {
	start := int64(1000 * minuteMs)
	alone := ReadRestore(baseCase(recv(6_000_000, start, start+10*minuteMs)))
	if alone.Verdict != VerdictKept || alone.To != start+10*minuteMs {
		t.Fatalf("%+v", alone)
	}
	r1, _ := alone.Rate()
	// two receivers at the same time give each the same rate as one alone
	c2 := baseCase(recv(6_000_000, start, start+10*minuteMs))
	c2.Receiver, c2.Left = "i3", 1
	both := ReadRestore(c2)
	r2, _ := both.Rate()
	if r1 != r2 || r1 != 10_000 {
		t.Fatalf("rates %v %v", r1, r2)
	}
}

func TestRestoreEndsWithTheLastPartitionToResume(t *testing.T) {
	start := int64(1000 * minuteMs)
	r := ReadRestore(baseCase(recv(1, start, start+5*minuteMs), recv(1, start, start+9*minuteMs)))
	if r.To != start+9*minuteMs || r.Partitions != 2 {
		t.Fatalf("%+v", r)
	}
}

func TestRestoreNotRetainedSaysWhy(t *testing.T) {
	start := int64(1000 * minuteMs)
	mk := func(f func(*RestoreCase)) string {
		c := baseCase(recv(1, start, start+10*minuteMs))
		f(&c)
		return ReadRestore(c).Verdict
	}
	cases := map[string]string{
		VerdictGap:         mk(func(c *RestoreCase) { c.Gap = true }),
		VerdictNoSureStore: mk(func(c *RestoreCase) { c.Received = nil }),
		VerdictTopology:    mk(func(c *RestoreCase) { c.Changes = []int64{start - 20*minuteMs} }),
		VerdictFullRestart: mk(func(c *RestoreCase) { c.HeldBefore = 0 }),
		VerdictRedeploy:    mk(func(c *RestoreCase) { c.Left, c.Came = 2, 2 }),
		VerdictShort:       mk(func(c *RestoreCase) { c.Received = []Received{recv(1, start, start+minuteMs+1)} }),
		VerdictKept:        mk(func(c *RestoreCase) {}),
	}
	for want, got := range cases {
		if got != want {
			t.Errorf("want %s got %s", want, got)
		}
	}
}

func TestRestoreOpenWhileAPartitionHasNotResumed(t *testing.T) {
	start := int64(1000 * minuteMs)
	p := recv(1, start, start+10*minuteMs)
	p.Samples[3].Commit = 100 // still paused, end moved
	if r := ReadRestore(baseCase(p)); r.Verdict != VerdictOpen || r.To != 0 {
		t.Fatalf("%+v", r)
	}
	// an end that did not move tells nothing: silent, not open
	// CHANGED (D1): a message waiting from the first sample on with a position that never moves is a witness, so open; the silent case has no lag
	q := Received{Samples: steady(start, 0, 360, 5, 9, 9)}
	if r := ReadRestore(baseCase(q)); r.Verdict != VerdictSilent {
		t.Fatalf("%+v", r)
	}
}

func TestRestoreAHoleOfTheCollectionOrAPartitionWithoutSampleIsAGap(t *testing.T) {
	start := int64(1000 * minuteMs)
	holed := Received{Topic: "a", Bytes: 1, Samples: []Sample{
		{At: start, Commit: 100, End: 1000},
		{At: start + 2*minuteMs, Commit: 100, End: 1500},
		{At: start + 4*minuteMs, Commit: 100, End: 1600},
		{At: start + 40*minuteMs, Commit: 400, End: 2000},
	}}
	if r := ReadRestore(baseCase(holed)); r.Verdict != VerdictGap {
		t.Fatalf("a hole of 38 minutes: %+v", r)
	}
	if r := ReadRestore(baseCase(recv(1, start, start+9*minuteMs), Received{Topic: "b", Bytes: 1})); r.Verdict != VerdictGap {
		t.Fatalf("a partition without sample: %+v", r)
	}
}

// A topic with no message from the start to 4 hours after: the first message is no restoration, and only a partition that was seen
// held while its end moved counts its bytes.
func TestRestoreASilentPartitionIsNotJudgedAndBringsNoBytes(t *testing.T) {
	start := int64(1000 * minuteMs)
	silent := Received{Topic: "a-by-repartition", Partition: 1, Bytes: 9_000_000, Samples: quietWith(start, 240, 240)}
	if r := ReadRestore(baseCase(silent)); r.Verdict != VerdictSilent || r.Bytes != 0 || r.To != 0 {
		t.Fatalf("a first message after a silence is no restoration: %+v", r)
	}
	r := ReadRestore(baseCase(recv(6_000_000, start, start+10*minuteMs), silent))
	// CHANGED (D1): a mute task that has bytes makes the restoration silent, no longer kept with the bytes of the witness
	if r.Verdict != VerdictSilent || r.To != 0 {
		t.Fatalf("a mute task with bytes: in doubt, nothing is retained: %+v", r)
	}
	silent.Bytes = 0
	r = ReadRestore(baseCase(recv(6_000_000, start, start+10*minuteMs), silent))
	if r.Verdict != VerdictKept || r.Bytes != 6_000_000 || r.To != start+10*minuteMs {
		t.Fatalf("a mute task with no bytes is no doubt: %+v", r)
	}
}

// One instance changed is never a redeployment, even when only two were there (2 then 1).
func TestRestoreOneChangedInstanceIsNotARedeployment(t *testing.T) {
	start := int64(1000 * minuteMs)
	c := baseCase(recv(6_000_000, start, start+10*minuteMs))
	c.Instances, c.HeldBefore, c.Left = 2, 1, 1
	if r := ReadRestore(c); r.Verdict != VerdictKept {
		t.Fatalf("%+v", r)
	}
}

func samplesAt(start int64, ss ...Sample) []Sample {
	for i := range ss {
		ss[i].At = start + ss[i].At*minuteMs
	}
	return ss
}

// The table of the rule: free, witness, pending, mute.
func TestRestoreRuleTable(t *testing.T) {
	start := int64(1000 * minuteMs)
	blocked := func(b int64) Received {
		return Received{Topic: "t", Bytes: b, Samples: samplesAt(start, Sample{0, 100, 1000}, Sample{1, 100, 1500}, Sample{4, 100, 1700}, Sample{6, 400, 2000})}
	}
	local := Received{Topic: "t", Bytes: 7, Samples: samplesAt(start, Sample{0, 100, 1000}, Sample{1, 400, 1500})}
	late := Received{Topic: "t", Partition: 1, Bytes: 9_000_000, Samples: quietWith(start, 240, 240)}
	between := Received{Topic: "t", Bytes: 9_000_000, Samples: quietWith(start, 12, 15)}
	for _, c := range []struct {
		name       string
		recv       []Received
		verdict    string
		bytes, to  int64
		left, came int
		instances  int
	}{
		{"continuous topic: kept, exact duration", []Received{blocked(6_000_000)}, VerdictKept, 6_000_000, start + 6*minuteMs, 1, 0, 3},
		{"silent then a first message at 4 h", []Received{late}, VerdictSilent, 0, 0, 1, 0, 3},
		{"silent then a message between two readings", []Received{between}, VerdictSilent, 0, 0, 1, 0, 3},
		// D5: the markers of a transaction keep End above Commit on a mute transactional topic: no witness, silent
		{"transactional topic mute, first message at 4 h", []Received{{Topic: "t", Bytes: 9_000_000, Samples: txMute(start)}}, VerdictSilent, 0, 0, 1, 0, 3},
		{"local disk: short, never open", []Received{local}, VerdictShort, 0, start + minuteMs, 1, 0, 3},
		// CHANGED (D1): a mute task with bytes next to a witness is silent (it was kept with the bytes of the witness)
		{"one blocked and a silent one with bytes: silent", []Received{blocked(5), late}, VerdictSilent, 0, 0, 1, 0, 3},
		{"one blocked and a silent one with no bytes: the bytes of the blocked", []Received{blocked(5), func() Received { l := late; l.Bytes = 0; return l }()}, VerdictKept, 5, start + 6*minuteMs, 1, 0, 3},
		{"one pod replaced out of four", []Received{blocked(5)}, VerdictKept, 5, start + 6*minuteMs, 1, 1, 4},
		{"two out of four", []Received{blocked(5)}, VerdictRedeploy, 5, start + 6*minuteMs, 2, 2, 4},
	} {
		r := ReadRestore(RestoreCase{Receiver: "i", Start: start, ReadTo: start + 6*hourMs, Received: c.recv, Instances: c.instances, HeldBefore: 2, Left: c.left, Came: c.came})
		if r.Verdict != c.verdict || r.Bytes != c.bytes || r.To != c.to {
			t.Errorf("%s: %+v", c.name, r)
		}
	}
}

// A restoration open from a pass, concluded by the next: the bytes and the rate are those of the conclusion.
func TestRestoreOpenThenConcludedBytesAndRate(t *testing.T) {
	start := int64(1000 * minuteMs)
	p := Received{Topic: "t", Bytes: 6_000_000, Samples: samplesAt(start, Sample{0, 100, 1000}, Sample{1, 100, 1500}, Sample{4, 100, 1700})}
	c := baseCase(p)
	if r := ReadRestore(c); r.Verdict != VerdictOpen || r.Bytes != 6_000_000 || r.To != 0 {
		t.Fatalf("open: %+v", r)
	}
	p.Samples = append(p.Samples, Sample{At: start + 10*minuteMs, Commit: 400, End: 2000})
	c.Received = []Received{p}
	r := ReadRestore(c)
	if rate, ok := r.Rate(); r.Verdict != VerdictKept || !ok || rate != 10_000 {
		t.Fatalf("concluded: %+v %v", r, rate)
	}
}
