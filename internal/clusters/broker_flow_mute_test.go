package clusters

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// unread leaves out the ends of the partitions that the mute broker leads, as the real source does.
type unread struct {
	*quiet
	leader *int32 // 0: every end is read
}

func (u unread) Offsets(ctx context.Context, topics, groups []string) (*source.OffsetsSample, error) {
	s, err := u.quiet.Offsets(ctx, topics, groups)
	if err != nil || *u.leader == 0 {
		return s, err
	}
	topo, err := u.quiet.Source.Topology(ctx)
	if err != nil {
		return nil, err
	}
	for _, tp := range topo.Topics {
		for _, p := range tp.Partitions {
			if p.Leader == *u.leader {
				delete(s.End[tp.Name], p.ID)
			}
		}
	}
	return s, nil
}

// silence sets broker 1 aside for a number of cycles and gives the date of the first one.
func silence(r *muteRig, cycles int) int64 {
	leader := int32(1)
	r.c.coll.SetSource(unread{r.q, &leader})
	var since int64
	for i := range cycles {
		at := r.topology([]int32{1})
		if i == 0 {
			since = at
		}
		r.offsets([]int32{1})
	}
	return since
}

func flowMessages(f flowTest) (led, copiedIn, copiedOut float64) {
	for _, row := range f.Rows {
		if row.Leads > 0 {
			led += orZero(row.Messages)
		}
		copiedIn, copiedOut = copiedIn+orZero(row.CopiedIn), copiedOut+orZero(row.CopiedOut)
	}
	return
}

// What depends on the partitions that a mute broker leads is that of the 5 minutes before its silence, never 0.
func TestBrokerFlowMute(t *testing.T) {
	r := newMuteRig(t)
	r.run(4 * 80)
	since := silence(r, 4*12)
	var got flowTest
	if status := r.get("/api/v1/clusters/demo/brokers/1/flow", &got); status != 200 {
		t.Fatalf("status %d", status)
	}
	led, in, out := flowMessages(got)
	if !got.Live || got.RatesAt != since-since%300_000 {
		t.Fatalf("rates of %d, silent since %d", got.RatesAt, since)
	}
	if got.Messages == nil || *got.Messages <= 0 || led <= 0 || out <= 0 || in <= 0 {
		t.Errorf("messages %v, rows %v, copied in %v, out %v", got.Messages, led, in, out)
	}
	if got.Produced == nil || got.Produced.Bytes <= 0 || !got.Produced.Estimated {
		t.Errorf("produced %+v", got.Produced)
	}
}

// Nothing kept at that date: the fields are absent.
func TestBrokerFlowMuteWithNothingKept(t *testing.T) {
	r := newMuteRig(t)
	r.run(4)
	silence(r, 4)
	var got flowTest
	if status := r.get("/api/v1/clusters/demo/brokers/1/flow", &got); status != 200 {
		t.Fatalf("status %d", status)
	}
	if got.RatesAt == 0 || got.Messages != nil || got.Produced != nil || got.Read != nil {
		t.Errorf("answer: %d %v %+v %+v", got.RatesAt, got.Messages, got.Produced, got.Read)
	}
	for _, row := range got.Rows {
		if row.Leads > 0 && (row.Messages != nil || orZero(row.CopiedOut) != 0) {
			t.Errorf("row %s: %v, %v", row.Name, row.Messages, row.CopiedOut)
		}
	}
}

// An agent that answers says what the mute broker writes now.
func TestBrokerFlowMuteAgent(t *testing.T) {
	agent, est, then := &byteRate{Value: 3}, &byteRate{Value: 0, Estimated: true}, &byteRate{Value: 5, Estimated: true}
	if rateOfMute(agent, then) != agent || rateOfMute(est, then) != then || rateOfMute(nil, then) != then || rateOfMute(est, nil) != nil {
		t.Error("the agent, else the rate before the silence")
	}
}

// A lost broker leads nothing: its copies stay, nothing flows.
func TestBrokerFlowLost(t *testing.T) {
	r := newRig(t)
	r.run(8)
	if err := r.sim.BrokerDown(2); err != nil {
		t.Fatal(err)
	}
	r.run(8)
	var got flowTest
	if status := r.get("/api/v1/clusters/demo/brokers/2/flow", &got); status != 200 {
		t.Fatalf("status %d", status)
	}
	leads, copies := 0, 0
	for _, row := range got.Rows {
		leads, copies = leads+row.Leads, copies+row.Copies
	}
	if leads != 0 || copies == 0 || len(got.CopiedIn)+len(got.CopiedOut)+len(got.Groups) != 0 || got.Produced != nil || got.Read != nil || got.RatesAt != 0 {
		t.Errorf("lost: %d led, %d copied, %+v", leads, copies, got)
	}
}

// At a past date the consumer groups are those whose members were assigned a partition that the broker leads.
func TestBrokerFlowPastGroups(t *testing.T) {
	r := boardRig(t, "verdicts")
	r.run(4 * 80)
	at := r.clk.Now().UnixMilli() - 60_000
	path := fmt.Sprintf("/api/v1/clusters/demo/brokers/1/flow?at=%d", at)
	var got flowTest
	if status := r.get(path, &got); status != 200 {
		t.Fatalf("status %d", status)
	}
	assigned := map[string]bool{}
	for _, g := range r.c.coll.Latest().Topology.Groups {
		for _, m := range g.Members {
			for topic, parts := range m.Assigned {
				tp := r.c.coll.Latest().Topology.Topic(topic)
				for _, p := range tp.Partitions {
					if p.Leader == 1 && slices.Contains(parts, p.ID) {
						assigned[g.Name] = true
					}
				}
			}
		}
	}
	read := 0
	for _, g := range got.Groups {
		if !assigned[g.Name] {
			t.Errorf("%s has no member on the broker", g.Name)
		}
		if g.Messages != nil && *g.Messages > 0 {
			read++
		}
	}
	if got.Live || got.Rates != "" || got.GroupsTotal != len(assigned) || read == 0 || got.Messages == nil || *got.Messages <= 0 {
		t.Errorf("past: %d groups of %d, %d read, %v, %q", got.GroupsTotal, len(assigned), read, got.Messages, got.Rates)
	}
}

// Beyond what the series of the ends keep, no rate is told and nothing flows; the totals of the broker stay.
func TestBrokerFlowPastNotKept(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    retention: {fine: 24h, coarse: 24h}\n")
	r.run(4 * 80)
	at := r.clk.Now().UnixMilli() - 60_000
	r.clk.Advance(30 * time.Hour)
	r.run(8)
	var got flowTest
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/brokers/1/flow?at=%d", at), &got); status != 200 {
		t.Fatalf("status %d", status)
	}
	if got.Rates != "not_kept" || got.RatesKeptMs != (24*time.Hour).Milliseconds() || got.Messages != nil || got.Produced == nil || got.Produced.Bytes <= 0 {
		t.Fatalf("not kept: %q %d %v %+v", got.Rates, got.RatesKeptMs, got.Messages, got.Produced)
	}
	for _, row := range got.Rows {
		if row.Leads > 0 && (row.Messages != nil || row.Bytes != nil || orZero(row.CopiedOut) != 0) || orZero(row.CopiedIn) != 0 {
			t.Errorf("row %+v", row)
		}
	}
	for _, x := range append(got.CopiedIn, got.CopiedOut...) {
		if x.Bytes != nil {
			t.Errorf("rack %+v", x)
		}
	}
}

// The day the fullest directory is full is that of Santé, live only.
func TestBrokerFlowFullOn(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.fills(collector.KindBrokerDiskRatio, "1", 3*24*time.Hour, 0.75, 0.10)
	r.fills(collector.KindBrokerDiskRatio, "4", 3*24*time.Hour, 0.40, 0)
	var want int64
	var fullest string
	items, _ := r.c.saturation(r.ctx)
	for _, it := range items {
		if it.Scope == scopeBroker && it.Name == "1" {
			want, fullest = it.FullOn, it.Item
		}
	}
	if want == 0 {
		t.Fatalf("broker 1 fills nothing: %+v", items)
	}
	dated := func(path string) map[string]int64 {
		var got flowTest
		if status := r.get("/api/v1/clusters/demo/brokers/"+path, &got); status != 200 {
			t.Fatalf("%s: %d", path, status)
		}
		out := map[string]int64{}
		for _, d := range got.Disks {
			if d.FullAt != 0 {
				out[d.Dir] = d.FullAt
			}
		}
		return out
	}
	if got := dated("1/flow"); len(got) != 1 || got[fullest] != want {
		t.Errorf("full at %v, want %d on %q", got, want, fullest)
	}
	if got := dated("4/flow"); len(got) != 0 {
		t.Errorf("a disk that does not fill: %v", got)
	}
	if got := dated(fmt.Sprintf("1/flow?at=%d", r.clk.Now().UnixMilli()-10_000)); len(got) != 0 {
		t.Errorf("at a past date: %v", got)
	}
}

// A disk flat over the week that climbs since yesterday has no date from the trend, yet the last day dates it: the page of the
// broker and its advice say that day.
func TestBrokerFlowFullOnOfAStableTrend(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.clk.Advance(time.Hour) // the readings of the simulator stay behind the series seeded here
	now := r.clk.Now()
	r.seedSeries(collector.KindBrokerDiskRatio, "1", now.Add(-7*24*time.Hour), now, func(at time.Time) float64 {
		return 0.70 + 0.015*max(0, 1-now.Sub(at).Hours()/24)
	})
	all, _ := r.c.disks(r.ctx)
	var it satItem
	for _, x := range all {
		if x.Scope == scopeBroker && x.Name == "1" {
			it = x
		}
	}
	want := it.FullOn
	if it.FullAt != 0 || it.FullBasis != diag.FullBasisDay || want == 0 {
		t.Fatalf("not the case tried: %+v", it)
	}
	var got flowTest
	if status := r.get("/api/v1/clusters/demo/brokers/1/flow", &got); status != 200 {
		t.Fatalf("status %d", status)
	}
	if !slices.ContainsFunc(got.Disks, func(d diag.BrokerFlowDisk) bool { return d.Dir == it.Item && d.FullAt == want }) {
		t.Errorf("flow: %+v, want %d", got.Disks, want)
	}
	h := &handlers{s: r.server, reg: r.reg}
	snap := r.c.coll.Latest()
	x, err := h.adviceIndex(r.ctx, r.c, &view{Live: true, At: snap.Topology.At, Topology: snap.Topology, Snapshot: snap})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(x.disks, func(s satItem) bool {
		return s.Name == "1" && s.Scope == scopeBroker && s.FullOn == want
	}) {
		t.Errorf("advice: %+v", x.disks)
	}
}
