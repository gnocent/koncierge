package clusters

import (
	"fmt"
	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/source"
	"testing"
	"time"
)

const writesYAML = "clusters:\n  - id: demo\n    name: Demo\n    sim: writes\n    metrics: {sim: true, source: jolokia}\n    hosts: {sim: true}\n"

// batchingRig reads the preset writes for a while, offsets every 15 s and agents every minute, so that the rates of the topics are known
// and the brokers have counted their lots over several rounds.
func batchingRig(t *testing.T, yaml string) *rig {
	t.Helper()
	r := rigWith(t, yaml)
	for i := 0; i < 24; i++ {
		r.c.coll.CollectTopology(r.ctx)
		for j := 0; j < 4; j++ {
			r.c.coll.CollectOffsets(r.ctx)
			r.clk.Advance(15 * time.Second)
		}
		r.c.coll.CollectBrokerAgents(r.ctx)
	}
	return r
}

func (r *rig) batching(query string) batchingOut {
	r.t.Helper()
	var out batchingOut
	if status := r.get("/api/v1/clusters/demo/batching"+query, &out); status != 200 {
		r.t.Fatalf("batching%s: status %d", query, status)
	}
	return out
}

// The topic of logs of 10 KiB is to regroup with a lot of 128 KiB, the one of events too (with a pipeline batch), the one already grouped is not.
func TestBatchingRouteOnThePresetWrites(t *testing.T) {
	r := batchingRig(t, writesYAML)
	out := r.batching("")
	if !out.Measured || out.WindowS < 300 || out.Lots == nil || out.Judged < 3 {
		t.Fatalf("measured %v window %d lots %v judged %d", out.Measured, out.WindowS, out.Lots, out.Judged)
	}
	logs, events, grouped := out.byName("logs.application.v1"), out.byName("web.events.v1"), out.byName("orders.grouped.v1")
	if logs == nil || events == nil || grouped == nil {
		t.Fatalf("topics: %+v", out.Topics)
	}
	if !logs.Regroup || logs.Logstash == nil || logs.Logstash.BatchSize == nil || *logs.Logstash.BatchSize != 131072 {
		t.Errorf("logs: %+v", logs)
	}
	if !events.Regroup || events.Logstash == nil || events.Logstash.PipelineBatchSize == nil || *events.Logstash.PipelineBatchSize <= 125 {
		t.Errorf("events: %+v", events)
	}
	if grouped.Regroup || grouped.Logstash != nil {
		t.Errorf("grouped: %+v", grouped)
	}
	if out.Regroup < 2 {
		t.Errorf("regroup %d", out.Regroup)
	}
}

func (o batchingOut) byName(name string) *diag.BatchTopicOut {
	for i := range o.Topics {
		if o.Topics[i].Topic == name {
			return &o.Topics[i]
		}
	}
	return nil
}

// At a date of the past nothing was kept: not measured, no row, no error.
func TestBatchingRouteAtAPastDate(t *testing.T) {
	r := batchingRig(t, writesYAML)
	out := r.batching(fmt.Sprintf("?at=%d", r.clk.Now().Add(-10*time.Minute).UnixMilli()))
	if out.Measured || len(out.Topics) != 0 || out.WindowS != 0 || out.Lots != nil {
		t.Errorf("%+v", out)
	}
}

// Without agent, or with agents that give no counters by topic, nothing is measured, and the answer is a list that is empty.
func TestBatchingRouteWithoutAgents(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: writes\n")
	r.run(24)
	out := r.batching("")
	if out.Measured || out.Topics == nil || len(out.Topics) != 0 {
		t.Errorf("%+v", out)
	}
}

// The lots of the cluster are those of the collector over the window of the topics, not a sum of the last values of the brokers.
func TestBatchingTakesTheLotsOfTheClusterFromTheWindow(t *testing.T) {
	r := batchingRig(t, writesYAML)
	topo := r.c.coll.Latest().Topology
	name := topo.Topics[0].Name
	cluster := 400.0
	lots := collector.TopicLotsView{Measured: true, Window: collector.LotsWindow, Cluster: &cluster,
		Topics: []collector.TopicLots{{Topic: name, Messages: 100, Bytes: 10000, Lots: 1.2, Covered: time.Minute}}}
	out := (&handlers{s: r.server, reg: r.reg}).batchingOf(r.c, &view{Live: true, Topology: topo}, lots)
	if out.Lots == nil || *out.Lots != 400 {
		t.Errorf("lots %v", out.Lots)
	}
}

// The collector says that written topics are left unread: the saving is then judged against what the topics read send. A broker that stays
// mute (49 topics measured) changes nothing, and 50 written and read is not partial.
func TestBatchingIsPartialWhenTheCollectorSaysSo(t *testing.T) {
	r := batchingRig(t, writesYAML)
	topo := r.c.coll.Latest().Topology
	cluster := 100000.0
	run := func(n int, partial bool) diag.BatchResult {
		topics := append([]source.Topic(nil), topo.Topics...)
		lots := collector.TopicLotsView{Measured: true, Window: collector.LotsWindow, Cluster: &cluster, Partial: partial}
		for i := 0; i < n; i++ {
			name := fmt.Sprintf("many-%02d", i)
			topics = append(topics, source.Topic{Name: name, Partitions: make([]source.Partition, 2)})
			lots.Topics = append(lots.Topics, collector.TopicLots{Topic: name, Messages: 100, Bytes: 100000, Lots: 20, Covered: time.Minute})
		}
		tp := *topo
		tp.Topics = topics
		return (&handlers{s: r.server, reg: r.reg}).batchingOf(r.c, &view{Live: true, Topology: &tp}, lots).BatchResult
	}
	if got := run(collector.LotsTopics-1, true); got.Regroup != collector.LotsTopics-1 || !got.Partial {
		t.Errorf("49 measured of 50 read: %d to regroup, partial %v", got.Regroup, got.Partial)
	}
	if got := run(collector.LotsTopics, false); got.Regroup != 0 || got.Partial {
		t.Errorf("50 written, all read: %d to regroup, partial %v", got.Regroup, got.Partial)
	}
	if got := run(collector.LotsTopics, true); got.Regroup != collector.LotsTopics || got.Spared == nil || *got.Spared < 0.6 || *got.Spared > 0.8 {
		t.Errorf("50 read, more written: %d to regroup, spared %v", got.Regroup, got.Spared)
	}
}
