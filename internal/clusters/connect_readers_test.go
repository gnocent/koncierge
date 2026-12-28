package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/connect"
	connectfake "koncierge/internal/connect/fake"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// Only a topic known to hold data that no group reads says no_reader: one that is read, one that is empty and one whose readers are
// not all known say nothing.
func TestAFlowSaysWhenNobodyReadsItsTopic(t *testing.T) {
	in := diag.Input{
		Topology: &source.Topology{Topics: []source.Topic{{Name: "read"}, {Name: "unread"}, {Name: "empty"}}},
		Lags:     []diag.GroupLag{{Group: "g", Topic: "read"}},
		Ends:     map[string]int64{"read": 10, "unread": 10, "empty": 0},
	}
	mark := func(in diag.Input) []string {
		flows := []connectFlowOut{{Topic: "read"}, {Topic: "unread"}, {Topic: "empty"}}
		markNoReader(flows, in)
		var out []string
		for _, f := range flows {
			if f.NoReader {
				out = append(out, f.Topic)
			}
		}
		return out
	}
	if got := mark(in); !slices.Equal(got, []string{"unread"}) {
		t.Errorf("no reader: %v", got)
	}
	missing := *in.Topology
	missing.GroupsIncomplete = true
	partial := in
	partial.Topology = &missing
	if got := mark(partial); len(got) != 0 {
		t.Errorf("a group did not answer: %v", got)
	}
	never := in
	never.Lags = nil
	if got := mark(never); len(got) != 0 {
		t.Errorf("positions never read: %v", got)
	}

	unread := in
	unread.GroupsMissing = true
	if got := mark(unread); len(got) != 0 {
		t.Errorf("the positions of a group were not read: %v", got)
	}
	hidden := *in.Topology
	hidden.Topics = append([]source.Topic{{Name: source.OffsetsTopic, Internal: true,
		Partitions: []source.Partition{{Leader: -1}}}}, hidden.Topics...)
	leaderless := in
	leaderless.Topology = &hidden
	if got := mark(leaderless); len(got) != 0 {
		t.Errorf("groups that are not listed: %v", got)
	}

	// The route says it for a source, not on the reading that follows a gesture.
	fake := connectfake.New()
	r := connectOn(t, fake)
	v := r.liveView()
	rin, err := r.c.input(r.ctx, v)
	if err != nil {
		t.Fatal(err)
	}
	none := diag.NoReaderTopics(rin)
	var topics []string
	for name := range none {
		topics = append(topics, name)
	}
	if len(topics) == 0 {
		t.Fatal("the simulated cluster has a reader for every topic")
	}
	slices.Sort(topics)
	fake.Add(connectfake.Spec{Name: "lonely-source", Type: connect.Source, Config: map[string]string{"connector.class": "X"}, Topics: topics[:1]})
	r.c.ReadConnectNow(r.ctx)
	var got connectorOut
	r.get("/api/v1/clusters/demo/connect/main/lonely-source", &got)
	if len(got.Flows) != 1 || !got.Flows[0].NoReader {
		t.Errorf("source: %+v", got.Flows)
	}
	if _, body := r.raw("/api/v1/clusters/demo/connect/main/lonely-source?settle=1"); strings.Contains(body, "no_reader") || !strings.Contains(body, topics[0]) {
		t.Errorf("settle: %s", body)
	}
}

func TestConnectorReaders(t *testing.T) {
	// A sink that is up to date among 25 late readers of its first topic, then 100 topics more: the last by name is late for it.
	const own = "connect-s"
	rate := func(v float64) *float64 { return &v }
	in := diag.Input{Topology: &source.Topology{Groups: []source.Group{{Name: own, State: "Stable", Members: []source.Member{{ID: "m"}}}}}}
	out := connectorOut{connectorItem: connectorItem{Type: connect.Sink, Group: own}}
	for i := range 101 {
		topic := fmt.Sprintf("t%03d", i)
		out.Flows = append(out.Flows, connectFlowOut{Topic: topic, Rate: rate(float64(200 - i))})
		in.Lags = append(in.Lags, diag.GroupLag{Group: own, Topic: topic})
	}
	in.Lags[100].Lag = 5_000_000
	for i := range 25 {
		name := fmt.Sprintf("other-%02d", i)
		in.Topology.Groups = append(in.Topology.Groups, source.Group{Name: name, State: "Empty"})
		in.Lags = append(in.Lags, diag.GroupLag{Group: name, Topic: "t000", Lag: int64(100 + i)}, diag.GroupLag{Group: name, Topic: "t001"})
	}
	in.Topology.Sort()
	addTopicReaders(&out, in)
	first := out.Flows[0]
	if first.ReadersTotal == nil || *first.ReadersTotal != 26 || len(first.Readers) != 20 || !first.Readers[19].Own || first.Readers[0].Group != "other-24" || first.Readers[0].Own {
		t.Errorf("the worst first, its own kept: %v %+v", first.ReadersTotal, first.Readers)
	}
	if out.Others == nil || out.Others.Total != 25 || out.Others.Late != 25 {
		t.Errorf("others: %+v", out.Others)
	}
	if out.ReadersCut != 1 || out.Flows[99].ReadersTotal != nil || out.Flows[99].Readers != nil || out.Flows[100].ReadersTotal == nil || out.Flows[98].ReadersTotal == nil {
		t.Errorf("cut %d: the late one is detailed, the slowest of the others is not", out.ReadersCut)
	}

	// Without the parameter, and on the reading that follows a gesture, the answer says nothing of this.
	r := connectSimRig(t)
	r.c.ReadConnectNow(r.ctx)
	const path = "/api/v1/clusters/demo/connect/main/warehouse-sink"
	for _, q := range []string{"", "?settle=1&readers=1"} {
		_, body := r.raw(path + q)
		for _, key := range []string{`"readers"`, `"readers_total"`, `"readers_cut"`, `"others"`} {
			if strings.Contains(body, key) {
				t.Errorf("%q says %s", q, key)
			}
		}
	}
	var got connectorOut
	r.get(path+"?readers=1", &got)
	if got.Others == nil || len(got.Flows) == 0 || got.Flows[0].ReadersTotal == nil || !slices.ContainsFunc(got.Flows[0].Readers, func(x connectReaderOut) bool { return x.Own && x.Group == got.Group }) {
		t.Errorf("readers=1: %+v %+v", got.Others, got.Flows)
	}
}

// A sink that stopped keeps its date, however long ago; a date that cannot be given says why.
func TestFirstLossOfASink(t *testing.T) {
	const own, day = "connect-s", int64(86_400_000)
	waiting := func(topic string, age int64) diag.GroupLag {
		return diag.GroupLag{Group: own, Topic: topic, Lag: 10, Retention: 7 * day, Behind: &diag.Behind{Lo: age, Hi: age, Est: age}}
	}
	read := func(lagMissing bool, rows ...diag.GroupLag) (*diag.RetentionLeftOut, *diag.RetentionLeftOut) {
		in := diag.Input{Topology: &source.Topology{Groups: []source.Group{{Name: own, State: "Empty"}}}, Lags: rows}
		lag := int64(10)
		out := connectorOut{connectorItem: connectorItem{Type: connect.Sink, Group: own}, Sink: &connectSinkOut{Lag: &lag}, Flows: []connectFlowOut{{Topic: "a"}, {Topic: "b"}}}
		if lagMissing {
			out.Sink.Lag = nil
		}
		addTopicReaders(&out, in)
		var couple *diag.RetentionLeftOut
		if len(out.Flows[0].Readers) == 1 {
			couple = out.Flows[0].Readers[0].Loss
		}
		return out.FirstLoss, couple
	}
	say := func(l *diag.RetentionLeftOut) string {
		if l == nil {
			return "-"
		}
		b, _ := json.Marshal(l)
		return string(b)
	}

	// Stopped for 4 days: set aside from the judgements, and about to lose.
	gone := waiting("a", 4*day)
	gone.Abandoned = true
	first, couple := read(false, gone, waiting("b", day))
	want := fmt.Sprintf(`{"ms":%d,"retention_ms":%d,"topic":"a","basis":"time"}`, 3*day, 7*day)
	if say(first) != want || say(couple) != want {
		t.Errorf("stopped for 4 days: %s, %s", say(first), say(couple))
	}

	compacted, aged, lost, hidden, forever := waiting("a", day), waiting("a", day), waiting("a", day), waiting("a", day), waiting("a", day)
	compacted.Retention, compacted.Compacted, compacted.BytesToo = 0, true, true
	aged.Behind = nil
	lost.Lost = true
	hidden.Unreadable = "refused"
	forever.Retention, forever.BytesToo = 0, true
	sized := waiting("b", day)
	sized.BytesToo = true
	for _, c := range []struct {
		name    string
		missing bool
		rows    []diag.GroupLag
		want    string
	}{
		{"compacted", false, []diag.GroupLag{compacted}, `{"reason":"compacted"}`},
		{"age unknown", false, []diag.GroupLag{aged}, `{"topic":"a","reason":"age_unknown"}`},
		{"lost", true, []diag.GroupLag{lost}, `{"topic":"a","lost":true}`},
		{"not read", false, []diag.GroupLag{hidden, waiting("b", day)}, `{"topic":"a","reason":"unread"}`},
		{"no lag of the sink", true, []diag.GroupLag{waiting("a", day)}, `{"reason":"unread"}`},
		{"size alone", false, []diag.GroupLag{forever}, `{"reason":"no_retention","bytes_too":true}`},
		{"age and size", false, []diag.GroupLag{waiting("a", 2*day), sized}, fmt.Sprintf(`{"ms":%d,"retention_ms":%d,"topic":"a","bytes_too":true,"basis":"time"}`, 5*day, 7*day)},
		{"nothing waits", false, []diag.GroupLag{{Group: own, Topic: "a", Retention: day}}, "-"},
	} {
		if first, _ := read(c.missing, c.rows...); say(first) != c.want {
			t.Errorf("%s: %s, want %s", c.name, say(first), c.want)
		}
	}
}

// What a flow says of its topic: what is kept, its partitions, the mean size, the retention by age (-1: none). What is not known is left out.
func TestConnectorTopicFacts(t *testing.T) {
	two := []source.Partition{{ID: 0}, {ID: 1}}
	in := diag.Input{
		Topology: &source.Topology{Topics: []source.Topic{
			{Name: "aged", Partitions: two, RetentionMs: 7200000, RetentionRead: true},
			{Name: "compacted", Partitions: two[:1], RetentionMs: 7200000, Config: map[string]string{"cleanup.policy": "compact"}},
			{Name: "dark", Partitions: two, ConfigUnread: true},
			{Name: "forever", Partitions: two[:1], RetentionMs: -1, RetentionRead: true},
			{Name: "simulated", Partitions: two[:1]},
		}},
		Lags:  []diag.GroupLag{{Group: "g", Topic: "aged", Retention: 3600000}},
		Means: map[string]int64{"aged": 100},
	}
	off := &source.OffsetsSample{Start: map[string]map[int32]int64{"aged": {0: 10, 1: 0}, "dark": {0: 0}}, End: map[string]map[int32]int64{"aged": {0: 30, 1: 10}, "dark": {0: 5}}}
	topics := []string{"aged", "compacted", "dark", "forever", "simulated", "gone"}
	flows := make([]connectFlowOut, len(topics))
	for i, name := range topics {
		flows[i].Topic = name
	}
	addTopicFacts(flows, in, off)
	want := []string{
		`"kept":30,"partitions":2,"mean_size":100,"retention_ms":3600000}`,
		`"partitions":1,"retention_ms":-1,"compacted":true}`,
		`"partitions":2}`,
		`"partitions":1,"retention_ms":-1}`,
		`"partitions":1,"retention_ms":604800000}`,
		`"read":false}`,
	}
	for i, f := range flows {
		b, _ := json.Marshal(f)
		if !strings.HasSuffix(string(b), want[i]) || i < 5 && !strings.Contains(string(b), `"read":false,`+want[i]) {
			t.Errorf("%s: %s", f.Topic, b)
		}
	}
	addTopicFacts(flows[:1], in, nil) // positions never read

	r := connectSimRig(t)
	r.c.ReadConnectNow(r.ctx)
	const path = "/api/v1/clusters/demo/connect/main/warehouse-sink"
	if _, body := r.raw(path); strings.Contains(body, `"partitions":`) && strings.Contains(body, `"retention_ms":`) && strings.Contains(body, `"kept":`) {
		t.Errorf("without the parameter: %s", body)
	}
	var got connectorOut
	r.get(path+"?readers=1", &got)
	if f := got.Flows[0]; f.Partitions == 0 || f.Kept == nil || f.RetentionMs == 0 {
		t.Errorf("route: %+v", f)
	}
}

// latest answers from memory at once, asks in the background one request at a time, and gives nothing older than 5 minutes.
func TestLatestProducersNeverWait(t *testing.T) {
	clk := clock.NewManual(t0)
	pc := &producerCache{clk: clk.Now}
	src := &stubProducers{release: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	ask := func(topics ...string) map[string]map[int32]source.PartitionProducers {
		t.Helper()
		done := make(chan map[string]map[int32]source.PartitionProducers)
		go func() { done <- pc.latest(ctx, src, topics) }()
		select {
		case got := <-done:
			return got
		case <-time.After(2 * time.Second):
			t.Fatal("latest waits for a broker")
			return nil
		}
	}
	idle := func() {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
			pc.mu.Lock()
			busy := pc.refreshing
			pc.mu.Unlock()
			if !busy {
				return
			}
			if time.Now().After(deadline) {
				t.Fatal("the request in the background never ends")
			}
		}
	}

	if got := ask("slow"); len(got) != 0 {
		t.Errorf("cold: %v", got)
	}
	cancel() // the request that started it is over: its answer is still wanted
	ask("slow")
	ask("other")
	close(src.release)
	idle()
	if n := src.requests(); n != 1 {
		t.Errorf("one request at a time: %d", n)
	}
	if got := ask("slow"); len(got["slow"]) != 1 {
		t.Errorf("once answered: %v", got)
	}

	clk.Advance(2 * time.Minute)
	src.fail = true
	if got := ask("slow"); len(got["slow"]) != 1 {
		t.Errorf("two minutes old: %v", got)
	}
	idle()
	if got := ask("slow"); len(got) != 0 || src.requests() != 2 {
		t.Errorf("a request without an answer erases the old one: %v, %d requests", got, src.requests())
	}

	src.fail = false
	pc.get(context.Background(), src, []string{"orders"})
	clk.Advance(5 * time.Minute)
	if got := ask("orders"); len(got) != 0 {
		t.Errorf("five minutes old: %v", got)
	}
	idle()

	// The route: a sink, readers=1, once every topic has answered.
	r := connectSimRig(t)
	r.c.ReadConnectNow(r.ctx)
	const path = "/api/v1/clusters/demo/connect/main/warehouse-sink"
	var got connectorOut
	for deadline := time.Now().Add(5 * time.Second); got.Producers == nil && time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		r.get(path+"?readers=1", &got)
	}
	if got.Producers == nil {
		t.Fatal("producers never come")
	}
	if _, body := r.raw(path); strings.Contains(body, `"producers"`) {
		t.Errorf("without the parameter: %s", body)
	}
}

// A list that may miss consumer groups says so topic by topic, and a speed that was not measured is not sent as 0.
func TestConnectorReadersSayWhatIsNotKnown(t *testing.T) {
	read := func(incomplete bool) connectFlowOut {
		in := diag.Input{
			Topology: &source.Topology{GroupsIncomplete: incomplete, Groups: []source.Group{{Name: "idle", State: "Empty"}, {Name: "blind", State: "Stable"}}},
			Lags:     []diag.GroupLag{{Group: "idle", Topic: "a"}, {Group: "blind", Topic: "a", RateUnknown: true}},
		}
		out := connectorOut{connectorItem: connectorItem{Type: connect.Source}, Flows: []connectFlowOut{{Topic: "a"}}}
		addTopicReaders(&out, in)
		return out.Flows[0]
	}
	f := read(false)
	body, _ := json.Marshal(f.Readers)
	var got []map[string]any
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	said := map[string]bool{}
	for _, r := range got {
		_, ok := r["rate"]
		said[r["group"].(string)] = ok
	}
	if !said["idle"] || said["blind"] {
		t.Errorf("speeds said: %s", body)
	}
	if f.ReadersPartial || !read(true).ReadersPartial {
		t.Errorf("partial: %v, %v", f.ReadersPartial, read(true).ReadersPartial)
	}
}

// Another reader stopped for days, set aside from the judgements, still waits and loses: it counts late and comes first,
// before the cut.
func TestConnectStoppedReaderIsNotCutAway(t *testing.T) {
	const day = int64(86_400_000)
	in := diag.Input{Topology: &source.Topology{}}
	for i := range connectReadersShown + 1 {
		name := fmt.Sprintf("busy-%02d", i)
		in.Topology.Groups = append(in.Topology.Groups, source.Group{Name: name, State: "Stable", Members: []source.Member{{ID: "m"}}})
		in.Lags = append(in.Lags, diag.GroupLag{Group: name, Topic: "a", Lag: int64(1_000 + i), Behind: &diag.Behind{Est: 600_000}})
	}
	in.Topology.Groups = append(in.Topology.Groups, source.Group{Name: "gone", State: "Empty"})
	in.Lags = append(in.Lags, diag.GroupLag{Group: "gone", Topic: "a", Lag: 10, Abandoned: true, Lost: true, Retention: 7 * day, Behind: &diag.Behind{Est: 9 * day}})
	in.Topology.Sort()
	out := connectorOut{connectorItem: connectorItem{Type: connect.Source}, Flows: []connectFlowOut{{Topic: "a"}}}
	addTopicReaders(&out, in)
	if out.Others == nil || out.Others.Late != connectReadersShown+2 {
		t.Errorf("others: %+v", out.Others)
	}
	if r := out.Flows[0].Readers; len(r) != connectReadersShown || r[0].Group != "gone" || r[0].Loss == nil || !r[0].Loss.Lost {
		t.Errorf("readers: %+v", r)
	}
	if !in.Lags[len(in.Lags)-1].Abandoned {
		t.Error("the reading of the cluster is not changed")
	}
}
