package clusters

import (
	"fmt"
	"testing"

	"koncierge/internal/dashboard"
	"koncierge/internal/diag"
	"koncierge/internal/sim"
)

func threadBlock(topic, window string) dashboard.Block {
	return dashboard.Block{ID: "t", Form: "thread", Clusters: []string{"demo"}, Object: dashboard.ObjTopic, Window: window,
		Select: dashboard.Selection{Mode: "names", Names: []string{topic}}}
}

func threadGroupBlock(group, window string) dashboard.Block {
	b := threadBlock(group, window)
	b.Object = dashboard.ObjGroup
	return b
}

func (r *rig) thread(b dashboard.Block) *threadAnswer {
	r.t.Helper()
	out, err := (&handlers{s: r.server, reg: r.reg}).threadData(r.ctx, r.c, b, false, blockData{})
	if err != nil || out.Thread == nil || out.Thread.Readers == nil {
		r.t.Fatalf("thread: %+v %v", out.Thread, err)
	}
	return out.Thread
}

// threadRig has a topic "thr" read by five groups of different lags, and "thr-alone" that nobody reads; 40 minutes of the clock.
func threadRig(t *testing.T) *rig {
	r := newRig(t)
	for _, tp := range []sim.TopicSpec{{Name: "thr", Partitions: 1, RF: 3, RateMsgsPerSec: 20}, {Name: "thr-alone", Partitions: 1, RF: 3, RateMsgsPerSec: 5}} {
		if err := r.sim.CreateTopic(tp); err != nil {
			t.Fatal(err)
		}
	}
	for name, lag := range map[string]int64{"thr-a": 100, "thr-b": 9000, "thr-c": 5000, "thr-d": 300, "thr-e": 700} {
		if err := r.sim.CreateGroup(sim.GroupSpec{Name: name, Topics: []string{"thr"}, Behaviour: sim.Lagging, Lag: lag}); err != nil {
			t.Fatal(err)
		}
	}
	r.run(4 * 40)
	return r
}

func TestThreadOfATopicAndItsReaders(t *testing.T) {
	r := threadRig(t)
	a := r.thread(threadBlock("thr", "1h"))
	if a.Lost || len(a.Produced.Cells) != 12 || a.Step != 300 || a.From != r.clk.Now().Unix()/300*300-3600 {
		t.Fatalf("window: lost=%v cells=%d step=%v from=%d", a.Lost, len(a.Produced.Cells), a.Step, a.From)
	}
	if len(a.Readers) != 3 || a.More != 2 {
		t.Fatalf("readers %d, more %d", len(a.Readers), a.More)
	}
	for i, want := range []string{"thr-b", "thr-c", "thr-e"} {
		rd := a.Readers[i]
		if rd.Name != want || rd.State == "" || len(rd.Read.Cells) != 12 || len(rd.Lag.Cells) != 12 {
			t.Errorf("reader %d: %s state %q read %d lag %d", i, rd.Name, rd.State, len(rd.Read.Cells), len(rd.Lag.Cells))
		}
		if i > 0 && rd.LagNow > a.Readers[i-1].LagNow {
			t.Errorf("reader %d is not in order of lag", i)
		}
	}
	got := false
	for _, c := range a.Produced.Cells {
		got = got || (c != nil && *c > 0)
	}
	if !got {
		t.Errorf("nothing produced: %+v", a.Produced)
	}
}

func TestThreadOfATopicNobodyReads(t *testing.T) {
	r := threadRig(t)
	a := r.thread(threadBlock("thr-alone", "24h"))
	if a.Lost || len(a.Readers) != 0 || a.More != 0 || len(a.Produced.Cells) != 96 {
		t.Errorf("answer: lost=%v readers=%d more=%d cells=%d", a.Lost, len(a.Readers), a.More, len(a.Produced.Cells))
	}
}

func TestThreadOfATopicThatHasGone(t *testing.T) {
	r := threadRig(t)
	if err := r.sim.DeleteTopic("thr"); err != nil {
		t.Fatal(err)
	}
	r.run(4)
	a := r.thread(threadBlock("thr", "1h"))
	if !a.Lost || len(a.Readers) != 0 || len(a.Produced.Cells) != 0 {
		t.Errorf("answer: %+v", a)
	}
}

func TestThreadWithoutCollectionIsEmpty(t *testing.T) {
	r := newRig(t)
	out, err := (&handlers{s: r.server, reg: r.reg}).threadData(r.ctx, &Cluster{}, threadBlock("thr", "1h"), false, blockData{})
	if err != nil || out.Thread == nil || len(out.Thread.Readers) != 0 || out.Thread.Lost || out.Thread.Readers == nil {
		t.Errorf("answer: %+v %v", out.Thread, err)
	}
}

func TestThreadOverSevenDays(t *testing.T) {
	r := threadRig(t)
	a := r.thread(threadBlock("thr", "7d"))
	if len(a.Produced.Cells) != 168 || a.Step != 3600 || len(a.Readers) != 3 || len(a.Readers[0].Lag.Cells) != 168 {
		t.Errorf("7d: produced %d, step %v, readers %d", len(a.Produced.Cells), a.Step, len(a.Readers))
	}
}

func TestThreadOfAGroupReadingTwoTopics(t *testing.T) {
	r := newRig(t)
	for _, n := range []string{"thg-1", "thg-2"} {
		if err := r.sim.CreateTopic(sim.TopicSpec{Name: n, Partitions: 1, RF: 3, RateMsgsPerSec: 10}); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "thg", Topics: []string{"thg-1", "thg-2"}, Behaviour: sim.Lagging, Lag: 400}); err != nil {
		t.Fatal(err)
	}
	r.run(4 * 40)
	a := r.thread(threadGroupBlock("thg", "1h"))
	if a.Lost || a.Topics != 2 || a.More != 0 || len(a.Readers) != 1 || a.Readers[0].Name != "thg" {
		t.Fatalf("answer: lost=%v topics=%d more=%d readers=%+v", a.Lost, a.Topics, a.More, a.Readers)
	}
	rd := a.Readers[0]
	if rd.State == "" || rd.LagNow <= 0 || len(rd.Read.Cells) != 12 || len(rd.Lag.Cells) != 12 || len(a.Produced.Cells) != 12 {
		t.Errorf("reader: state %q lag now %d read %d lag %d produced %d", rd.State, rd.LagNow, len(rd.Read.Cells), len(rd.Lag.Cells), len(a.Produced.Cells))
	}
	got := false
	for _, c := range a.Produced.Cells {
		got = got || (c != nil && *c > 0)
	}
	if !got {
		t.Errorf("nothing produced: %+v", a.Produced)
	}
}

func TestThreadOfAGroupThatHasGone(t *testing.T) {
	r := threadRig(t)
	a := r.thread(threadGroupBlock("no-such-group", "1h"))
	if !a.Lost || len(a.Readers) != 0 || len(a.Produced.Cells) != 0 {
		t.Errorf("answer: %+v", a)
	}
}

// A group without member (Empty) keeps its lag: the page says it no longer reads.
func TestThreadOfAnEmptyGroupKeepsItsLag(t *testing.T) {
	r := newRig(t)
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "the", Partitions: 1, RF: 3, RateMsgsPerSec: 10}); err != nil {
		t.Fatal(err)
	}
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "the-stopped", Topics: []string{"the"}, Behaviour: sim.Stopped, Lag: 500}); err != nil {
		t.Fatal(err)
	}
	r.run(4 * 40)
	a := r.thread(threadGroupBlock("the-stopped", "1h"))
	if len(a.Readers) != 1 || a.Readers[0].State != "Empty" || a.Readers[0].LagNow <= 0 {
		t.Fatalf("readers: %+v", a.Readers)
	}
}

// Beyond the bound of the groups of the flow, the others are folded in a node that is not a reader: it is counted in more.
func TestThreadOfATopicWithManyGroupsHasNoFoldedReader(t *testing.T) {
	r := newRig(t)
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "thm", Partitions: 1, RF: 3, RateMsgsPerSec: 20}); err != nil {
		t.Fatal(err)
	}
	const n = 40
	for i := range n {
		if err := r.sim.CreateGroup(sim.GroupSpec{Name: fmt.Sprintf("thm-%02d", i), Topics: []string{"thm"}, Behaviour: sim.Lagging, Lag: int64(100 + i)}); err != nil {
			t.Fatal(err)
		}
	}
	r.run(4 * 40)
	a := r.thread(threadBlock("thm", "1h"))
	if len(a.Readers) != threadReaders || a.More != n-threadReaders {
		t.Errorf("readers %d, more %d", len(a.Readers), a.More)
	}
	for _, rd := range a.Readers {
		if rd.Name == "others:groups" {
			t.Errorf("a folded node is a reader: %+v", rd)
		}
	}
}

func TestThreadReaderWithALagNotReadHasNoLagNow(t *testing.T) {
	cur := &flowCurves{Read: map[string]FlowCurve{}, Lag: map[string]FlowCurve{}}
	if rd := readerOf(diag.FlowNode{ID: "g:x", Name: "x", Lag: 7, LagUnknown: true}, cur); rd.LagNow != 0 || !rd.LagUnknown {
		t.Errorf("not read: %+v", rd)
	}
	if rd := readerOf(diag.FlowNode{ID: "g:y", Name: "y", Lag: 7}, cur); rd.LagNow != 7 || rd.LagUnknown {
		t.Errorf("read: %+v", rd)
	}
}

// Every window a thread admits has columns, and a step that is a multiple of the 300 s of the series.
func TestThreadColsCoverTheWindows(t *testing.T) {
	for _, w := range dashboard.Windows {
		if dashboard.Allowed("thread", dashboard.ObjTopic, "", w) != nil {
			continue
		}
		cols := threadCols[w]
		if cols <= 0 {
			t.Fatalf("window %s: no columns", w)
		}
		if step := int64(dashboard.WindowLen(w).Seconds()) / int64(cols); step%300 != 0 {
			t.Errorf("window %s: step %d s is not a multiple of 300", w, step)
		}
	}
}

func TestThreadMeanSizeForTheBytesBesideTheRate(t *testing.T) {
	r := threadRig(t)
	h := &handlers{s: r.server, reg: r.reg}
	b := threadBlock("thr", "1h")
	out, err := h.threadData(r.ctx, r.c, b, false, blockData{})
	if err != nil {
		t.Fatal(err)
	}
	h.withMeans(b, &out)
	if out.Thread.MeanSize == nil || *out.Thread.MeanSize <= 0 {
		t.Errorf("a topic with a rate and a size has a mean size: %v", out.Thread.MeanSize)
	}
	cal := threadBlock("thr", "7d")
	cal.Form, cal.Measure = "calendar", "topic_size"
	out.Thread.MeanSize = nil
	h.withMeans(cal, &out)
	if out.Thread.MeanSize != nil {
		t.Errorf("a block that is not a thread, nor a rate of messages, has none: %v", *out.Thread.MeanSize)
	}
}

func TestGroupMeanNeedsEveryTopicSized(t *testing.T) {
	means, rows := map[string]int64{"a": 1000}, []diag.GroupLag{{Group: "g", Topic: "a", Rate: 10}}
	if m := groupMean(rows, means); m == nil || *m != 1000 {
		t.Errorf("one sized topic: %v", m)
	}
	if m := groupMean(append(rows, diag.GroupLag{Group: "g", Topic: "b", Rate: 5}), means); m != nil {
		t.Errorf("a topic without size makes the mean unknown, not a guess: %v", *m)
	}
}
