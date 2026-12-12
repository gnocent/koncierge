//go:build bench

package recette

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"time"

	"koncierge/internal/brokermetrics"
	"koncierge/internal/collector"
	"koncierge/internal/config"
	"koncierge/internal/export"
	"koncierge/internal/hostmetrics"
)

// lifecycleNeedsManage shows what the role that the README gave does to the lifecycle. The policies run with the rights of
// the user that put them, and that role has no privilege manage on the indices: the rollover is refused, the step goes to
// ERROR and is tried again at every poll, for ever, so that no stream ever rolls over, downsamples or is deleted. Then the
// privilege is given, as the README now says it must be, and the lifecycle goes on.
func (e *esTrial) lifecycleNeedsManage() {
	t := e.t
	t.Helper()
	failedStep := func() (string, string) {
		_, raw := e.do("GET", "/koncierge-metrics/_ilm/explain", nil)
		var x struct {
			Indices map[string]struct {
				Step       string          `json:"step"`
				FailedStep string          `json:"failed_step"`
				Info       json.RawMessage `json:"step_info"`
			} `json:"indices"`
		}
		json.Unmarshal(raw, &x)
		for _, i := range x.Indices {
			if i.Step == "ERROR" {
				return i.FailedStep, string(i.Info)
			}
		}
		return "", ""
	}
	var failed, reason string
	waitFor(t, "the lifecycle to fail for lack of the privilege manage", 150*time.Second, func() bool {
		failed, reason = failedStep()
		return failed != ""
	})
	t.Logf("fact: with the role that the README gave (no privilege manage on the indices) the lifecycle of koncierge-metrics is in ERROR at the step %s: %.400s", failed, reason)
	if !strings.Contains(reason, "manage") {
		t.Errorf("the reason of the failure does not name the privilege manage: %s", reason)
	}
	if status, raw := e.do("PUT", "/_security/role/koncierge-export", map[string]any{
		"cluster": []string{"monitor", "manage_ilm", "manage_index_templates"},
		"indices": []map[string]any{{"names": []string{"koncierge-*"}, "privileges": []string{"auto_configure", "create_index", "create_doc", "view_index_metadata", "manage"}}},
	}); status != 200 {
		t.Fatalf("role with manage: %d %s", status, raw)
	}
	begin := time.Now()
	waitFor(t, "the lifecycle to go on once the role has manage", 150*time.Second, func() bool {
		step, _ := failedStep()
		return step == ""
	})
	t.Logf("fact: the privilege manage given to the role, the lifecycle was out of ERROR %v later, with no change to the policy", time.Since(begin).Round(time.Second))
}

// probe sends to Elasticsearch, by the sink of Koncierge and with the account of the trial, a period whose host has what a
// node_exporter gives (a disk and a network card as well as the CPU, the memory and a file system) and whose broker has the
// 21 metrics: the datasets that the simulated agents do not have. It is sent twice (the same series at the same date), and the
// time series holds each document once.
func (e *esTrial) probe(caFile string) {
	t := e.t
	t.Helper()
	cfg := &config.Export{Elastic: &config.ExportElastic{URLs: []string{e.url}, Username: "koncierge", Password: e.userPW, CAFile: caFile}}
	sinks, err := export.Sinks(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil || len(sinks) != 1 {
		t.Fatalf("sink: %v", err)
	}
	host := map[hostmetrics.Key]float64{
		{Metric: hostmetrics.CPUBusy}: 0.25, {Metric: hostmetrics.CPUCores}: 8,
		{Metric: collector.HostMemoryUsed}: 0.5, {Metric: hostmetrics.MemoryTotal}: 16e9, {Metric: hostmetrics.MemoryAvailable}: 8e9,
		{Metric: collector.HostFSUsed, Item: "/"}: 0.4, {Metric: hostmetrics.FSSize, Item: "/"}: 100e9, {Metric: hostmetrics.FSFree, Item: "/"}: 60e9, {Metric: hostmetrics.FSAvail, Item: "/"}: 55e9,
		{Metric: hostmetrics.DiskRead, Item: "sda"}: 1e6, {Metric: hostmetrics.DiskWritten, Item: "sda"}: 2e6, {Metric: hostmetrics.DiskIOTime, Item: "sda"}: 0.1,
		{Metric: hostmetrics.NetReceived, Item: "eth0"}: 3e5, {Metric: hostmetrics.NetTransmitted, Item: "eth0"}: 4e5,
	}
	broker := map[brokermetrics.Metric]float64{}
	for i, d := range brokermetrics.Catalog() {
		broker[d.Metric] = float64(i + 1)
	}
	frame := export.Frame{Cluster: "probe", Name: "probe", At: time.Now().Truncate(time.Second), Period: 15 * time.Second,
		BrokerMetrics: []export.BrokerMetrics{{Broker: 7, Host: "lab-probe", Port: 9092, Agent: "lab-probe:7071", Values: broker}},
		HostMetrics:   []export.HostMetrics{{Host: "lab-probe", Brokers: []int32{7}, Agent: "lab-probe:9100", Values: host}}}
	for range 2 {
		if err := sinks[0].SendMetrics(context.Background(), []export.Frame{frame}); err != nil {
			t.Fatalf("send the probe: %v", err)
		}
	}
	e.do("POST", "/_refresh", nil)
	var agg struct {
		Aggregations struct {
			D struct {
				Buckets []struct {
					Key   string `json:"key"`
					Count int    `json:"doc_count"`
				} `json:"buckets"`
			} `json:"d"`
		} `json:"aggregations"`
	}
	e.search("koncierge-metrics", map[string]any{"size": 0, "query": map[string]any{"term": map[string]any{"kafka.cluster.name": "probe"}},
		"aggs": map[string]any{"d": map[string]any{"terms": map[string]any{"field": "event.dataset", "size": 60}}}}, &agg)
	got := map[string]int{}
	for _, b := range agg.Aggregations.D.Buckets {
		got[b.Key] = b.Count
	}
	for _, ds := range []string{"kafka.broker", "system.cpu", "system.memory", "system.filesystem", "system.diskio", "system.network"} {
		if got[ds] != 1 {
			t.Errorf("the probe sent twice holds %d documents of the dataset %s, wanted 1: %v", got[ds], ds, got)
		}
	}
	// The values, as the documents of the disk, of the card and of the broker say them.
	var hits struct {
		Hits struct {
			Hits []struct {
				Source map[string]any `json:"_source"`
			} `json:"hits"`
		} `json:"hits"`
	}
	for dataset, want := range map[string]struct {
		path string
		v    float64
	}{
		"system.diskio":  {"system.diskio.write.bytes_per_sec", 2e6},
		"system.network": {"system.network.out.bytes_per_sec", 4e5},
		"kafka.broker":   {"kafka.broker.net.in.bytes_per_sec", 1},
	} {
		e.search("koncierge-metrics", map[string]any{"size": 1, "query": map[string]any{"bool": map[string]any{"filter": []any{
			map[string]any{"term": map[string]any{"kafka.cluster.name": "probe"}}, map[string]any{"term": map[string]any{"event.dataset": dataset}}}}}}, &hits)
		if len(hits.Hits.Hits) != 1 {
			continue
		}
		var v any = hits.Hits.Hits[0].Source
		for _, p := range strings.Split(want.path, ".") {
			m, _ := v.(map[string]any)
			v = m[p]
		}
		if f, ok := v.(float64); !ok || f != want.v {
			t.Errorf("the document %s holds %v for %s, wanted %v", dataset, v, want.path, want.v)
		}
	}
	t.Logf("fact: a period with a host that has a disk and a network card, and a broker that has the 21 metrics, sent twice by the sink of Koncierge: one document by dataset in the time series (%v), the values as sent", got)
}
