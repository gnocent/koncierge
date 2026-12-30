package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/masking"
	"koncierge/internal/sim"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// rigLog is where the logger of a rig writes: nowhere, unless a test reads what the server says.
var rigLog io.Writer = io.Discard

var t0 = time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC)

type rig struct {
	t    *testing.T
	ctx  context.Context
	clk  *clock.Manual
	reg  *Registry
	c    *Cluster
	sim  *sim.Cluster
	http *httptest.Server

	server *api.Server
	// tokens are the execution tokens that the previews gave, by fingerprint: a message.produce is executed with
	// the one of its preview (see rig.execute).
	tokens map[string]string
}

func newRig(t *testing.T) *rig {
	t.Helper()
	return rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
}

func rigWith(t *testing.T, yaml string) *rig {
	t.Helper()
	ctx := context.Background()
	clk := clock.NewManual(t0)
	cfg, err := config.Parse([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	reg := New(cfg.Clusters)
	if len(cfg.Masking.Rules) > 0 { // the rules of the masking that the configuration holds
		reg.SetMasking(cfg.Masking.Rules, masking.HashKey([]byte(cfg.Masking.HashKey)))
	}
	log := slog.New(slog.NewTextHandler(rigLog, nil))
	if err := reg.Open(ctx, t.TempDir(), clk, log); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reg.Close)
	st, err := store.Open(ctx, t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	s := api.New(api.Options{Log: log, Clock: clk, Store: st})
	Register(s, reg)
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	c, _ := reg.Get("demo")
	t.Cleanup(func() { // the rates are read in the background: a reading that outlives the test opens the history in a directory being removed
		for _, x := range reg.list {
			x.SettleRates()
		}
	})
	sc, _ := c.src.(*sim.Cluster) // nil on a fake broker
	return &rig{t: t, ctx: ctx, clk: clk, reg: reg, c: c, sim: sc, http: srv, server: s}
}

func (r *rig) run(n int) {
	for i := 0; i < n; i++ {
		if i%2 == 0 {
			r.c.coll.CollectTopology(r.ctx)
		}
		r.c.coll.CollectOffsets(r.ctx)
		r.clk.Advance(15 * time.Second)
	}
	r.c.schemaPass(r.ctx) // the screens of the registry read the collection (schema_state.go): a no-op without a registry
}

// get decodes the JSON answer of path into v and returns the status.
func (r *rig) get(path string, v any) int {
	r.t.Helper()
	resp, err := http.Get(r.http.URL + path)
	if err != nil {
		r.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if v != nil && resp.StatusCode == http.StatusOK {
		if err := json.Unmarshal(b, v); err != nil {
			r.t.Fatalf("GET %s: %v: %s", path, err, b)
		}
	}
	return resp.StatusCode
}

func TestBeforeTheFirstReading(t *testing.T) {
	r := newRig(t)
	var list struct {
		Items []Summary `json:"items"`
	}
	if status := r.get("/api/v1/clusters", &list); status != 200 || len(list.Items) != 1 || list.Items[0].Name != "Demo" || !list.Items[0].Sim {
		t.Errorf("clusters: %d %+v", status, list)
	}
	if status := r.get("/api/v1/clusters/demo/brokers", nil); status != 503 {
		t.Errorf("brokers before a reading: %d", status)
	}
	if status := r.get("/api/v1/clusters/nope/summary", nil); status != 404 {
		t.Errorf("unknown cluster: %d", status)
	}
}

func TestListsWhereTheHistoryStarts(t *testing.T) {
	r := newRig(t)
	var list struct {
		Items []Summary `json:"items"`
	}
	if r.get("/api/v1/clusters", &list); len(list.Items) != 1 || list.Items[0].HistoryFrom != 0 {
		t.Fatalf("before any capture: %+v", list.Items)
	}
	r.run(9)
	first := r.clk.Now().UnixMilli()
	r.run(9)
	if r.get("/api/v1/clusters", &list); list.Items[0].HistoryFrom <= 0 || list.Items[0].HistoryFrom >= first {
		t.Errorf("history_from %d, want the first capture, before %d", list.Items[0].HistoryFrom, first)
	}
}

func TestLiveReads(t *testing.T) {
	r := newRig(t)
	r.run(9)

	var brokers brokersOut
	if status := r.get("/api/v1/clusters/demo/brokers", &brokers); status != 200 {
		t.Fatalf("brokers: %d", status)
	}
	if !brokers.Live || len(brokers.Brokers) != 12 || len(brokers.Racks) != 3 || brokers.Quorum == nil || len(brokers.LogDirs) != 12 {
		t.Errorf("brokers: %+v", brokers)
	}

	var sum summaryOut
	if status := r.get("/api/v1/clusters/demo/summary", &sum); status != 200 || sum.Counts.Brokers != 12 || sum.Counts.Offline != 0 || !sum.Collection.LastOffsetsOK {
		t.Errorf("summary: %d %+v", status, sum)
	}

	var topics struct {
		Total int        `json:"total"`
		Items []topicOut `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/topics", &topics); status != 200 {
		t.Fatalf("topics: %d", status)
	}
	for _, tp := range topics.Items {
		if tp.Internal {
			t.Errorf("internal topic listed: %s", tp.Name)
		}
		if tp.Name == "clickstream" && (tp.Rate == nil || math.Abs(*tp.Rate-60) > 6 || tp.End == nil || tp.Replication != 3) {
			t.Errorf("clickstream: %+v", tp)
		}
	}
	all := topics.Total
	r.get("/api/v1/clusters/demo/topics?internal=true", &topics)
	if topics.Total <= all {
		t.Errorf("internal=true lists %d topics, without %d", topics.Total, all)
	}
	r.get("/api/v1/clusters/demo/topics?q=click", &topics)
	if topics.Total != 1 || topics.Items[0].Name != "clickstream" {
		t.Errorf("q=click: %+v", topics)
	}

	var topic struct {
		Summary    topicOut       `json:"summary"`
		Partitions []partitionOut `json:"partitions"`
		Groups     []string       `json:"groups"`
	}
	if status := r.get("/api/v1/clusters/demo/topics/orders", &topic); status != 200 {
		t.Fatalf("orders: %d", status)
	}
	if len(topic.Partitions) != 6 || topic.Partitions[0].End == nil || topic.Partitions[0].Start == nil || orZero(topic.Partitions[0].Size) == 0 {
		t.Errorf("orders partitions: %+v", topic.Partitions)
	}
	if strings.Join(topic.Groups, ",") != "analytics,billing" {
		t.Errorf("orders groups: %v", topic.Groups)
	}
	if status := r.get("/api/v1/clusters/demo/topics/nope", nil); status != 404 {
		t.Errorf("unknown topic: %d", status)
	}

	var groups struct {
		Total int        `json:"total"`
		Items []groupOut `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/groups", &groups); status != 200 || groups.Total != 4 {
		t.Fatalf("groups: %d %+v", status, groups)
	}
	for _, g := range groups.Items {
		if g.Name == "analytics" && (g.State != "Empty" || g.Members != 0 || g.Lag == nil || *g.Lag <= 0) {
			t.Errorf("analytics: %+v", g)
		}
		// Its family, and a lag that grows when it grows on one of its topics.
		if g.Family == "" || !strings.HasPrefix(g.Name, g.Family) {
			t.Errorf("%s: family %q", g.Name, g.Family)
		}
		var detail struct {
			Readings []diag.GroupTopic `json:"readings"`
		}
		r.get("/api/v1/clusters/demo/groups/"+url.PathEscape(g.Name), &detail)
		growing := false
		for _, rd := range detail.Readings {
			growing = growing || rd.Growing
		}
		if g.Growing != growing {
			t.Errorf("%s: growing %v, its readings say %v", g.Name, g.Growing, growing)
		}
	}

	var group struct {
		Summary   groupOut      `json:"summary"`
		Positions []positionOut `json:"positions"`
	}
	if status := r.get("/api/v1/clusters/demo/groups/billing", &group); status != 200 {
		t.Fatalf("billing: %d", status)
	}
	if group.Summary.Members != 2 || len(group.Positions) != 6 {
		t.Fatalf("billing: %+v", group)
	}
	for _, p := range group.Positions {
		if p.Member == "" || p.Commit == nil || p.End == nil || p.Lag == nil {
			t.Errorf("billing position: %+v", p)
		}
	}
	if status := r.get("/api/v1/clusters/demo/groups/nope", nil); status != 404 {
		t.Errorf("unknown group: %d", status)
	}
}

// crossingIn is the answer of the crossing of a group and a topic.
type crossingIn struct {
	Live      bool             `json:"live"`
	Group     string           `json:"group"`
	State     string           `json:"state"`
	Members   int              `json:"members"`
	Topic     string           `json:"topic"`
	Produced  *float64         `json:"produced"`
	Reading   *diag.GroupTopic `json:"reading"`
	Positions []positionOut    `json:"positions"`
	Holders   []holderOut      `json:"holders"`
}

// The group says how it reads each topic, what is wrong first; the crossing
// of a group and a topic gives each partition against the end of its log,
// the rates produced and read, and the members that hold its partitions.
func TestGroupReadingsAndCrossing(t *testing.T) {
	r := newRig(t)
	r.run(9) // past the first flush
	at := r.clk.Now().Add(-15 * time.Second).UnixMilli()
	r.run(9)
	var group struct {
		Readings []diag.GroupTopic `json:"readings"`
	}
	r.get("/api/v1/clusters/demo/groups/analytics", &group)
	if len(group.Readings) != 1 || group.Readings[0].Topic != "orders" || group.Readings[0].Health != diag.StateWarn || group.Readings[0].Lag != 1998 {
		t.Errorf("analytics: %+v", group.Readings)
	}

	var c crossingIn
	if status := r.get("/api/v1/clusters/demo/groups/billing/topics/orders", &c); status != 200 {
		t.Fatalf("crossing: %d", status)
	}
	if !c.Live || c.Group != "billing" || c.Topic != "orders" || c.Members != 2 || c.State != "Stable" || len(c.Positions) != 6 {
		t.Fatalf("billing × orders: %+v", c)
	}
	if c.Produced == nil || c.Reading == nil || c.Reading.Health != diag.StateOK || c.Reading.Lag != 0 {
		t.Errorf("rates: produced %v, reading %+v", c.Produced, c.Reading)
	}
	held := 0
	for _, h := range c.Holders {
		held += len(h.Partitions)
		if h.ClientID == "" || len(h.Partitions) != 3 {
			t.Errorf("holder: %+v", h)
		}
	}
	for i, p := range c.Positions {
		if p.Partition != int32(i) || p.Commit == nil || p.End == nil || p.Member == "" || *p.Commit > *p.End {
			t.Errorf("position: %+v", p)
		}
	}
	if held != 6 {
		t.Errorf("%d partitions held", held)
	}

	// The rates of a topic produced and read.
	var clicks crossingIn
	r.get("/api/v1/clusters/demo/groups/clickstream-agg/topics/clickstream", &clicks)
	if clicks.Produced == nil || math.Abs(*clicks.Produced-60) > 6 || clicks.Reading == nil || clicks.Reading.Rate <= 0 || len(clicks.Holders) != 1 {
		t.Errorf("clickstream-agg × clickstream: %+v", clicks)
	}

	// A group with no position on a topic: every partition, none committed.
	var none crossingIn
	if status := r.get("/api/v1/clusters/demo/groups/billing/topics/payments", &none); status != 200 || none.Reading != nil || len(none.Positions) != 3 || none.Positions[0].Commit != nil || none.Positions[0].End == nil || len(none.Holders) != 0 {
		t.Errorf("billing × payments: %d %+v", status, none)
	}
	for _, path := range []string{"groups/nope/topics/orders", "groups/billing/topics/nope"} {
		if status := r.get("/api/v1/clusters/demo/"+path, nil); status != 404 {
			t.Errorf("%s: %d", path, status)
		}
	}

	// At a date, from what is stored.
	var past crossingIn
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/groups/analytics/topics/orders?at=%d", at), &past); status != 200 || past.Live || len(past.Positions) != 6 || past.Positions[0].Commit == nil {
		t.Errorf("at a date: %d %+v", status, past)
	}
}

// A block names the topics most behind first, and only the first ones.
func TestMostBehind(t *testing.T) {
	var list []topicLag
	for i := range 8 {
		list = append(list, topicLag{fmt.Sprintf("t%d", i), int64(i % 3)})
	}
	got := mostBehind(list)
	want := []topicLag{{"t2", 2}, {"t5", 2}, {"t1", 1}, {"t4", 1}, {"t7", 1}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestListsByMeasure(t *testing.T) {
	r := newRig(t)
	r.run(9)
	var topics struct {
		Items []topicOut `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/topics?sort=bytes&desc=true", &topics); status != 200 {
		t.Fatalf("topics by size: %d", status)
	}
	if orZero(topics.Items[0].Bytes) == 0 || orZero(topics.Items[0].Bytes) < orZero(topics.Items[len(topics.Items)-1].Bytes) {
		t.Errorf("by size: %+v", topics.Items[0])
	}
	if status := r.get("/api/v1/clusters/demo/topics?sort=lag&desc=true", &topics); status != 200 {
		t.Fatalf("topics by lag: %d", status)
	}
	if topics.Items[0].Lag == 0 {
		t.Errorf("by lag: %+v", topics.Items[0])
	}
	var groups struct {
		Items []groupOut `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/groups?sort=partitions&desc=true", &groups); status != 200 {
		t.Fatalf("groups by partitions: %d", status)
	}
	if groups.Items[0].Partitions == 0 || groups.Items[0].Health == "" {
		t.Errorf("by partitions: %+v", groups.Items[0])
	}
	for _, g := range groups.Items {
		if g.Name == "analytics" && (len(g.TopicsByLag) != 1 || g.TopicsByLag[0].Topic != "orders" || g.TopicsByLag[0].Lag <= 0) {
			t.Errorf("topics by lag: %+v", g)
		}
	}
	if status := r.get("/api/v1/clusters/demo/groups?sort=rate&desc=true", &groups); status != 200 {
		t.Fatalf("groups by rate: %d", status)
	}
	var families struct {
		Total int `json:"total"`
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/families?q=CLICK", &families); status != 200 || families.Total != 1 || families.Items[0].Name != "clickstream" {
		t.Errorf("families by name: %d %+v", status, families)
	}
	if status := r.get("/api/v1/clusters/demo/families?sort=nope", nil); status != 400 {
		t.Errorf("an unknown sort: %d", status)
	}
}

func TestDatedReads(t *testing.T) {
	r := newRig(t)
	r.run(9) // past the first flush
	before := r.clk.Now().Add(-15 * time.Second)
	r.sim.MachineDown("kafka-b")
	r.run(9)
	during := r.clk.Now().Add(-15 * time.Second)
	r.sim.MachineUp("kafka-b")
	r.run(9)
	r.c.coll.CollectOffsets(r.ctx)

	var brokers brokersOut
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/brokers?at=%d", during.UnixMilli()), &brokers); status != 200 {
		t.Fatalf("brokers at the outage: %d", status)
	}
	if brokers.Live || len(brokers.Brokers) != 8 {
		t.Errorf("brokers at the outage: live %v, %d brokers", brokers.Live, len(brokers.Brokers))
	}
	r.get(fmt.Sprintf("/api/v1/clusters/demo/brokers?at=%d", before.UnixMilli()), &brokers)
	if len(brokers.Brokers) != 12 {
		t.Errorf("brokers before the outage: %d", len(brokers.Brokers))
	}
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/brokers?at=%d", t0.Add(-time.Hour).UnixMilli()), nil); status != 404 {
		t.Errorf("before the first reading: %d", status)
	}

	var topic struct {
		Live       bool           `json:"live"`
		Partitions []partitionOut `json:"partitions"`
	}
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/topics/clickstream?at=%d", during.UnixMilli()), &topic); status != 200 {
		t.Fatalf("clickstream at the outage: %d", status)
	}
	if topic.Live || len(topic.Partitions) != 12 || topic.Partitions[0].End == nil {
		t.Fatalf("clickstream at the outage: %+v", topic)
	}
	// A group without member at that date still shows its positions.
	var group struct {
		Live      bool          `json:"live"`
		Positions []positionOut `json:"positions"`
	}
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/groups/analytics?at=%d", during.UnixMilli()), &group); status != 200 {
		t.Fatalf("analytics at the outage: %d", status)
	}
	if group.Live || len(group.Positions) != 6 {
		t.Fatalf("analytics at the outage: %+v", group)
	}
	for _, p := range group.Positions {
		if p.Commit == nil || p.Lag == nil || *p.Lag <= 0 {
			t.Errorf("analytics position: %+v", p)
		}
	}

	var timeline struct {
		Items []struct {
			Status string `json:"status"`
		} `json:"items"`
	}
	from, to := t0.UnixMilli(), r.clk.Now().UnixMilli()
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/timeline?from=%d&to=%d&buckets=5", from, to), &timeline); status != 200 || len(timeline.Items) != 5 {
		t.Fatalf("timeline: %d %+v", status, timeline)
	}
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/timeline?from=%d&to=%d", to, from), nil); status != 400 {
		t.Errorf("from after to: %d", status)
	}

	var page struct {
		Items []struct {
			ID   int64  `json:"id"`
			Type string `json:"type"`
		} `json:"items"`
		Next string `json:"next"`
	}
	path := fmt.Sprintf("/api/v1/clusters/demo/events?from=%d&to=%d&types=broker_left&limit=3", from, to)
	if status := r.get(path, &page); status != 200 || len(page.Items) != 3 || page.Next == "" {
		t.Fatalf("events: %d %+v", status, page)
	}
	first := page.Items[0].ID
	next := page.Next
	page.Items, page.Next = nil, ""
	if status := r.get(path+"&before="+next, &page); status != 200 || len(page.Items) != 1 || page.Next != "" || page.Items[0].ID == first {
		t.Errorf("second page: %d %+v", status, page)
	}
	if status := r.get(path+"&before=nope", nil); status != 400 {
		t.Errorf("bad cursor: %d", status)
	}

	var series struct {
		Step   int32 `json:"step"`
		Points []struct {
			T int64 `json:"t"`
			V int64 `json:"v"`
		} `json:"points"`
	}
	path = fmt.Sprintf("/api/v1/clusters/demo/series?kind=end&key=clickstream/0&step=15&from=%d&to=%d", from, to)
	if status := r.get(path, &series); status != 200 || series.Step != 15 || len(series.Points) < 20 {
		t.Errorf("series: %d step %d, %d points", status, series.Step, len(series.Points))
	}
	if status := r.get("/api/v1/clusters/demo/series?kind=end", nil); status != 400 {
		t.Errorf("series without key: %d", status)
	}
}

type failing struct{ source.Source }

func (failing) Topology(context.Context) (*source.Topology, error) {
	return nil, context.DeadlineExceeded
}

func (failing) Offsets(context.Context, []string, []string) (*source.OffsetsSample, error) {
	return nil, context.DeadlineExceeded
}

func TestReplayFallsOnTheSameSlices(t *testing.T) {
	const slice = 5 * time.Minute
	for phase := time.Duration(0); phase < slice; phase += 37 * time.Second {
		now := t0.Truncate(slice).Add(phase)
		back := replayBack(now, 15*time.Minute)
		if back < 15*time.Minute || back >= 15*time.Minute+slice {
			t.Errorf("phase %v: back %v", phase, back)
		}
		start := now.Add(-back)
		if got := start.Sub(start.Truncate(slice)); got != slice-30*time.Second {
			t.Errorf("phase %v: starts %v into its slice", phase, got)
		}
	}
}

// A simulated cluster with sim_replay starts in the past, plays its scenario
// at speed, then runs live.
func TestReplayCatchesUp(t *testing.T) {
	cfg, err := config.Parse([]byte("clusters:\n  - id: demo\n    sim: demo\n    sim_replay: 15m\n    sim_speed: 600\n    collect: {topology_interval: 30s, offsets_interval: 15s}\n"))
	if err != nil {
		t.Fatal(err)
	}
	reg := New(cfg.Clusters)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := reg.Open(ctx, t.TempDir(), nil, log); err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		reg.Run(ctx)
	}()
	// 15 min at speed 600 take 1.5 s, more on a loaded machine or under -race: the end of the replay is waited for, the topology
	// being then at most one interval old.
	c, _ := reg.Get("demo")
	for end := time.Now().Add(time.Minute); ; time.Sleep(20 * time.Millisecond) {
		if topo := c.Collector().Latest().Topology; topo != nil && time.Now().UnixMilli()-topo.At <= 30_000 {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the replay did not catch up in a minute")
		}
	}
	cancel()
	<-done
	now := time.Now()
	items, err := c.History().Timeline(context.Background(), now.Add(-16*time.Minute).UnixMilli(), now.UnixMilli(), 16)
	if err != nil {
		t.Fatal(err)
	}
	degraded := 0
	for _, b := range items {
		if b.Status == "yellow" || b.Status == "red" {
			degraded++
		}
	}
	if degraded == 0 {
		t.Errorf("the scenario left no trace: %+v", items)
	}
}
