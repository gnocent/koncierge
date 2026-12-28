package clusters

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/sim"
	"koncierge/internal/source"
)

type pageOut struct {
	Items   []messageOut `json:"items"`
	From    int64        `json:"from"`
	Next    int64        `json:"next"`
	Scanned int          `json:"scanned"`
	Stopped string       `json:"stopped"`
}

func TestTopicLog(t *testing.T) {
	r := newRig(t)
	r.run(5)
	var log struct {
		Live       bool           `json:"live"`
		Partitions []logPartition `json:"partitions"`
		Readable   bool           `json:"readable"`
		Enabled    bool           `json:"enabled"`
	}
	if status := r.get("/api/v1/clusters/demo/topics/orders/log", &log); status != 200 {
		t.Fatalf("log: %d", status)
	}
	if !log.Live || !log.Readable || !log.Enabled || len(log.Partitions) != 6 {
		t.Fatalf("log: %+v", log)
	}
	p := log.Partitions[2]
	if p.Start == nil || p.End == nil || *p.End <= *p.Start || len(p.Groups) != 2 {
		t.Fatalf("partition 2: %+v", p)
	}
	byName := map[string]logGroup{}
	for _, g := range p.Groups {
		byName[g.Group] = g
	}
	if a := byName["analytics"]; a.Active || a.Lag <= 0 || a.Offset >= *p.End {
		t.Errorf("analytics: %+v", a)
	}
	if b := byName["billing"]; !b.Active {
		t.Errorf("billing: %+v", b)
	}
	if status := r.get("/api/v1/clusters/demo/topics/nope/log", nil); status != 404 {
		t.Errorf("unknown topic: %d", status)
	}
}

// simRig is the rig on a simulated cluster made for the test.
func simRig(t *testing.T, spec sim.Spec) *rig {
	t.Helper()
	r := newRig(t)
	r.sim = sim.NewSpec(spec, r.clk)
	r.c.src = r.sim
	r.c.coll = collector.New(r.c.Cfg, r.c.src, r.c.hist, collector.Options{Clock: r.clk})
	return r
}

type logOut struct {
	At          int64          `json:"at"`
	Live        bool           `json:"live"`
	Partitions  []logPartition `json:"partitions"`
	GroupsTotal int            `json:"groups_total"`
}

func TestTopicLogKeepsTheMostBehind(t *testing.T) {
	spec := sim.Spec{Seed: 1, Topics: []sim.TopicSpec{{Name: "orders", Partitions: 2, RF: 3, Messages: 5000}}}
	// The later in the alphabet, the more behind: an alphabetical cut would drop the worst.
	for i := range 25 {
		spec.Groups = append(spec.Groups, sim.GroupSpec{Name: fmt.Sprintf("g%02d", i), Topics: []string{"orders"}, Behaviour: sim.Stopped, Lag: int64(10 * (i + 1))})
	}
	r := simRig(t, spec)
	r.run(4)
	var log logOut
	if status := r.get("/api/v1/clusters/demo/topics/orders/log", &log); status != 200 || log.GroupsTotal != 25 {
		t.Fatalf("log: %d %+v", status, log)
	}
	got := log.Partitions[0].Groups
	if len(got) != maxLogGroups || got[0].Group != "g24" || got[len(got)-1].Group != "g05" {
		t.Errorf("groups kept: %+v", got)
	}
}

func TestTopicLogDatesThePositions(t *testing.T) {
	r := newRig(t)
	r.run(40)
	var log logOut
	if status := r.get("/api/v1/clusters/demo/topics/clickstream/log", &log); status != 200 {
		t.Fatalf("log: %d", status)
	}
	g := log.Partitions[0].Groups[0]
	if g.Lag <= 0 || g.Behind == nil || *g.Behind <= 0 || *g.Behind > (20*time.Minute).Milliseconds() {
		t.Errorf("a growing group is dated: %+v", g)
	}
	if status := r.get("/api/v1/clusters/demo/topics/orders/log", &log); status != 200 {
		t.Fatalf("log: %d", status)
	}
	seen := false
	for _, g := range log.Partitions[0].Groups {
		if g.Group != "billing" {
			continue
		}
		seen = true
		if g.Lag == 0 && (g.Behind == nil || *g.Behind != 0) {
			t.Errorf("nothing waits: %+v", g)
		}
	}
	if !seen {
		t.Error("billing is not in the log")
	}
	at := r.clk.Now().Add(-time.Minute).UnixMilli()
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/topics/clickstream/log?at=%d", at), &log); status != 200 || log.Live {
		t.Fatalf("log at a date: %d", status)
	}
	if g := log.Partitions[0].Groups[0]; g.Behind != nil {
		t.Errorf("at a date nothing is dated: %+v", g)
	}
}

func TestTopicLogOfPartitionsSaysTheWait(t *testing.T) {
	spec := sim.Spec{Seed: 1, Topics: []sim.TopicSpec{{Name: "orders", Partitions: 6, RF: 3, RateMsgsPerSec: 60}},
		Groups: []sim.GroupSpec{{Name: "slow", Topics: []string{"orders"}, Members: 2, RackPerHost: true, Behaviour: sim.Growing, RateMsgsPerSec: 30, Lag: 500}}}
	// More groups than the strip keeps: a list of partitions gives them all.
	for i := range 22 {
		spec.Groups = append(spec.Groups, sim.GroupSpec{Name: fmt.Sprintf("g%02d", i), Topics: []string{"orders"}})
	}
	r := simRig(t, spec)
	r.run(40)
	var log logOut
	if status := r.get("/api/v1/clusters/demo/topics/orders/log?partition=4,1", &log); status != 200 {
		t.Fatalf("log: %d", status)
	}
	if len(log.Partitions) != 2 || log.Partitions[0].Partition != 1 || log.Partitions[1].Partition != 4 || len(log.Partitions[0].Groups) != 23 {
		t.Fatalf("log: %+v", log)
	}
	g := log.Partitions[0].Groups[0]
	if g.Group != "slow" || g.Rate == nil || *g.Rate <= 0 || g.Member == "" || g.Host == "" || g.Rack == "" || g.WaitMs == nil {
		t.Fatalf("the group behind: %+v", g)
	}
	if want := float64(g.Lag) / *g.Rate * 1000; float64(*g.WaitMs) < want-1 || float64(*g.WaitMs) > want+1 {
		t.Errorf("wait: %d ms, want %.0f", *g.WaitMs, want)
	}
	for _, path := range []string{"6", "x", "", "1,"} {
		if status := r.get("/api/v1/clusters/demo/topics/orders/log?partition="+path, nil); status != 400 {
			t.Errorf("partition=%s: %d", path, status)
		}
	}
	at := r.clk.Now().Add(-time.Minute).UnixMilli()
	log = logOut{}
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/topics/orders/log?partition=1&at=%d", at), &log); status != 200 || len(log.Partitions) != 1 {
		t.Fatalf("log at a date: %d %+v", status, log)
	}
	if g := log.Partitions[0].Groups[0]; g.Rate != nil || g.Lag > 0 && g.WaitMs != nil {
		t.Errorf("at a date the pace is not measured: %+v", g)
	}
}

func TestTopicLogWaitIsUnknownWithoutAReader(t *testing.T) {
	r := newRig(t)
	r.run(20)
	var log logOut
	if status := r.get("/api/v1/clusters/demo/topics/orders/log?partition=0", &log); status != 200 {
		t.Fatalf("log: %d", status)
	}
	seen := false
	for _, g := range log.Partitions[0].Groups {
		if g.Group != "analytics" {
			continue
		}
		seen = true
		if g.Lag <= 0 || g.WaitMs != nil || g.Member != "" || g.Host != "" {
			t.Errorf("nobody reads: %+v", g)
		}
	}
	if !seen {
		t.Error("analytics is not in the log")
	}
	if status := r.get("/api/v1/clusters/demo/topics/orders/log?partition="+strings.Repeat("0,", 200)+"0", nil); status != 200 {
		t.Errorf("the same partition named many times: %d", status)
	}
}

func TestTopicLogNamesAHundredPartitionsAtMost(t *testing.T) {
	r := simRig(t, sim.Spec{Seed: 1, Topics: []sim.TopicSpec{{Name: "wide", Partitions: 101, RF: 3}}})
	r.run(2)
	ids := make([]string, 101)
	for i := range ids {
		ids[i] = strconv.Itoa(i)
	}
	if status := r.get("/api/v1/clusters/demo/topics/wide/log?partition="+strings.Join(ids[:100], ","), nil); status != 200 {
		t.Errorf("100 partitions: %d", status)
	}
	if status := r.get("/api/v1/clusters/demo/topics/wide/log?partition="+strings.Join(ids, ","), nil); status != 400 {
		t.Errorf("101 partitions: %d", status)
	}
}

func TestLogAtADate(t *testing.T) {
	r := newRig(t)
	r.run(25)
	at := r.clk.Now().Add(-30 * time.Second)
	r.run(10)
	var log struct {
		Live       bool           `json:"live"`
		Partitions []logPartition `json:"partitions"`
	}
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/topics/clickstream/log?at=%d", at.UnixMilli()), &log); status != 200 || log.Live {
		t.Fatalf("log at a date: %d %+v", status, log)
	}
	if p := log.Partitions[0]; p.End == nil || len(p.Groups) != 1 || p.Groups[0].Group != "clickstream-agg" {
		t.Errorf("partition at a date: %+v", p)
	}
}

func TestMessagesPage(t *testing.T) {
	r := newRig(t)
	r.run(2)
	var p pageOut
	if status := r.get("/api/v1/clusters/demo/topics/orders/messages?partition=2&offset=100&limit=5", &p); status != 200 {
		t.Fatalf("messages: %d", status)
	}
	if len(p.Items) != 5 || p.Items[0].Offset != 100 || p.Next != 105 || p.Stopped != "limit" {
		t.Fatalf("page: %+v", p)
	}
	m := p.Items[0]
	if m.Key.Format != "text" || m.Value.Format != "json" || !strings.Contains(m.Value.Text, "\"currency\": \"EUR\"") || m.Timestamp == 0 {
		t.Errorf("message: %+v", m)
	}
	var again pageOut
	r.get(fmt.Sprintf("/api/v1/clusters/demo/topics/orders/messages?partition=2&offset=%d&limit=1", p.Next), &again)
	if again.Items[0].Offset != 105 {
		t.Errorf("next page: %+v", again)
	}

	// By date: the first message at or after it.
	var dated pageOut
	r.get(fmt.Sprintf("/api/v1/clusters/demo/topics/orders/messages?partition=2&from=%d&limit=1", m.Timestamp), &dated)
	if len(dated.Items) != 1 || dated.Items[0].Offset > 100 {
		t.Errorf("by date: %+v", dated)
	}

	// A filter scans past what it does not keep, up to the end of the log.
	var filtered pageOut
	r.get("/api/v1/clusters/demo/topics/orders/messages?partition=2&value=PAID&limit=200", &filtered)
	if len(filtered.Items) == 0 || filtered.Stopped != "end" || filtered.Scanned <= len(filtered.Items) {
		t.Fatalf("filter: %d of %d, %s", len(filtered.Items), filtered.Scanned, filtered.Stopped)
	}
	for _, it := range filtered.Items {
		if !strings.Contains(it.Value.Text, "paid") {
			t.Errorf("kept: %s", it.Value.Text)
		}
	}
	var byKey pageOut
	r.get("/api/v1/clusters/demo/topics/orders/messages?partition=2&key=c0&limit=3", &byKey)
	if len(byKey.Items) != 3 {
		t.Errorf("by key: %+v", byKey)
	}

	var plain pageOut
	r.get("/api/v1/clusters/demo/topics/legacy-events/messages?partition=0", &plain)
	if len(plain.Items) == 0 || plain.Items[0].Value.Format != "text" || plain.Items[0].Key.Size != 0 {
		t.Errorf("text message: %+v", plain.Items)
	}

	for path, want := range map[string]int{
		"/api/v1/clusters/demo/topics/orders/messages":                      400,
		"/api/v1/clusters/demo/topics/orders/messages?partition=x":          400,
		"/api/v1/clusters/demo/topics/orders/messages?partition=1&offset=x": 400,
		"/api/v1/clusters/demo/topics/nope/messages?partition=0":            404,
		"/api/v1/clusters/demo/topics/nope/config":                          404,
	} {
		if status := r.get(path, nil); status != want {
			t.Errorf("%s: %d, want %d", path, status, want)
		}
	}
}

func TestReadingIsAudited(t *testing.T) {
	r := newRig(t)
	r.run(2)
	if status := r.get("/api/v1/clusters/demo/topics/orders/messages?partition=1&limit=1&key=C0", nil); status != 200 {
		t.Fatalf("messages: %d", status)
	}
	entries, err := r.server.Store().Audits(r.ctx, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range entries {
		found = found || (e.Action == "messages.read" && e.Target == "demo/orders/1" && strings.Contains(fmt.Sprint(e.Details), "C0"))
	}
	if !found {
		t.Errorf("audit: %+v", entries)
	}
}

func TestShow(t *testing.T) {
	if v := show(nil); v.Format != "" || v.Size != 0 {
		t.Errorf("nil: %+v", v)
	}
	if v := show([]byte(`{"a":1}`)); v.Format != "json" || !strings.Contains(v.Text, "\n") {
		t.Errorf("json: %+v", v)
	}
	if v := show([]byte(`42`)); v.Format != "text" {
		t.Errorf("a bare number stays text: %+v", v)
	}
	if v := show([]byte{0x00, 0xff, 0xfe, 0x01}); v.Format != "binary" || !strings.Contains(v.Text, "ff fe") {
		t.Errorf("binary: %+v", v)
	}
	long := strings.Repeat("é", maxShown)
	if v := show([]byte(long)); !v.Truncated || v.Size != len(long) || len(v.Text) > maxShown+8 {
		t.Errorf("long: truncated %v, size %d, shown %d", v.Truncated, v.Size, len(v.Text))
	}
	if v := show([]byte(long)); v.Format != "text" {
		t.Errorf("long text stays text: %s", v.Format)
	}
	// Cut in the middle of a character, a long text stays text.
	odd := "a" + strings.Repeat("é", maxShown)
	if v := show([]byte(odd)); v.Format != "text" || !v.Truncated {
		t.Errorf("text cut in a character: %s, truncated %v", v.Format, v.Truncated)
	}
	// A long binary value (Avro, Protobuf) is shown in hexadecimal, not as replacement characters.
	bin := make([]byte, maxShown+100)
	for i := range bin {
		bin[i] = byte(i * 7)
	}
	if v := show(bin); v.Format != "binary" || !v.Truncated {
		t.Errorf("long binary: %s, truncated %v", v.Format, v.Truncated)
	}
}

func TestConfigRoutes(t *testing.T) {
	r := newRig(t)
	r.run(1)
	var cfg struct {
		Items []source.ConfigEntry `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/topics/audit-log/config", &cfg); status != 200 || cfg.Items[0].Key != "cleanup.policy" {
		t.Errorf("topic config: %d %+v", status, cfg)
	}
}

// Behind is counted from the reading of the offsets, not from that of the topology: the log says when it was.
func TestTopicLogSaysWhenTheOffsetsWereRead(t *testing.T) {
	r := newRig(t)
	r.run(20)
	var log struct {
		At               int64 `json:"at"`
		OffsetsAt        int64 `json:"offsets_at"`
		GroupsIncomplete bool  `json:"groups_incomplete"`
	}
	s := r.c.coll.Latest().Offsets
	s.At += 5000
	r.get("/api/v1/clusters/demo/topics/orders/log", &log)
	if log.OffsetsAt != s.At || log.GroupsIncomplete {
		t.Errorf("%+v, offsets read at %d", log, s.At)
	}
	s.GroupErrors = map[string]string{"billing": "coordinator not available"}
	r.get("/api/v1/clusters/demo/topics/orders/log", &log)
	if !log.GroupsIncomplete {
		t.Error("a group that did not answer is not said")
	}
}
