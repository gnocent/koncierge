package clusters

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"runtime"
	"slices"
	"strings"

	"koncierge/internal/buildinfo"
	"koncierge/internal/export"
	"koncierge/internal/kafkaclient"
)

// metrics answers in the text format of Prometheus, about Koncierge itself: how
// its collection goes and what it weighs. It names the clusters and nothing of
// their contents; the state of Kafka stays on the screens.
func (h *handlers) metrics(w http.ResponseWriter, r *http.Request) {
	var b strings.Builder
	metric := func(name, kind, help string, values func(put func(labels string, v float64))) {
		fmt.Fprintf(&b, "# HELP %s %s\n# TYPE %s %s\n", name, help, name, kind)
		values(func(labels string, v float64) { fmt.Fprintf(&b, "%s%s %g\n", name, labels, v) })
	}
	perCluster := func(name, kind, help string, value func(c *Cluster) float64) {
		metric(name, kind, help, func(put func(string, float64)) {
			for _, c := range h.reg.List() {
				if c.coll != nil {
					put(fmt.Sprintf("{cluster=%q}", c.Cfg.ID), value(c))
				}
			}
		})
	}
	metric("koncierge_build_info", "gauge", "Version of the binary.", func(put func(string, float64)) {
		put(fmt.Sprintf("{version=%q}", buildinfo.Version), 1)
	})
	metric("koncierge_cluster_up", "gauge", "1 when the last reading of the cluster worked, 0 when it failed or the cluster did not start.", func(put func(string, float64)) {
		for _, c := range h.reg.List() {
			up := 0.0
			if c.coll != nil && c.coll.Health().LastTopologyOK {
				up = 1
			}
			put(fmt.Sprintf("{cluster=%q}", c.Cfg.ID), up)
		}
	})
	perCluster("koncierge_topology_duration_seconds", "gauge", "Duration of the last topology capture.", func(c *Cluster) float64 {
		return float64(c.coll.Health().TopologyDuration) / 1000
	})
	perCluster("koncierge_offsets_duration_seconds", "gauge", "Duration of the last offsets cycle.", func(c *Cluster) float64 {
		return float64(c.coll.Health().OffsetsDuration) / 1000
	})
	perCluster("koncierge_persist_duration_seconds", "gauge", "Duration of the last flush of the series.", func(c *Cluster) float64 {
		return float64(c.coll.Health().PersistDuration) / 1000
	})
	perCluster("koncierge_partial_errors", "gauge", "Errors of the last topology capture.", func(c *Cluster) float64 {
		return float64(c.coll.Health().PartialErrors)
	})
	perCluster("koncierge_topology_failures_total", "counter", "Topology captures that failed since the start.", func(c *Cluster) float64 {
		return float64(c.coll.Health().TopologyFailures)
	})
	perCluster("koncierge_offsets_failures_total", "counter", "Offsets cycles that failed since the start.", func(c *Cluster) float64 {
		return float64(c.coll.Health().OffsetsFailures)
	})
	perCluster("koncierge_disk_bytes", "gauge", "Bytes of the history files of the cluster.", func(c *Cluster) float64 {
		var size int64
		for _, wk := range c.hist.Weeks() {
			size += wk.SizeBytes
		}
		return float64(size)
	})
	perCluster("koncierge_paced_seconds", "gauge", "Wait of a collection that slowed down, 0 at its normal pace.", func(c *Cluster) float64 {
		return float64(c.coll.Health().PacedMs) / 1000
	})
	perCluster("koncierge_panics_total", "counter", "Collection cycles that broke since the start.", func(c *Cluster) float64 {
		return float64(c.coll.Health().Panics)
	})
	h.loadMetrics(metric)
	h.alertMetrics(r.Context(), metric)
	h.exportMetrics(metric)
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	metric("koncierge_heap_bytes", "gauge", "Bytes of the Go heap in use.", func(put func(string, float64)) { put("", float64(ms.HeapAlloc)) })
	metric("koncierge_memory_bytes", "gauge", "Bytes obtained from the system.", func(put func(string, float64)) { put("", float64(ms.Sys)) })
	metric("koncierge_goroutines", "gauge", "Goroutines running.", func(put func(string, float64)) { put("", float64(runtime.NumGoroutine())) })

	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	fmt.Fprint(w, b.String())
}

// Loaded is a source that counts what it asks of each broker.
type Loaded interface {
	Load() []kafkaclient.BrokerLoad
}

// loadMetrics says what the collection weighs on each broker.
func (h *handlers) loadMetrics(metric func(string, string, string, func(func(string, float64)))) {
	each := func(put func(string, float64), value func(kafkaclient.BrokerLoad) float64) {
		for _, c := range h.reg.List() {
			if l, ok := c.src.(Loaded); ok {
				for _, b := range l.Load() {
					put(fmt.Sprintf("{cluster=%q,broker=\"%d\"}", c.Cfg.ID, b.Broker), value(b))
				}
			}
		}
	}
	metric("koncierge_kafka_requests_total", "counter", "Requests sent to a broker by the collection.", func(put func(string, float64)) {
		each(put, func(b kafkaclient.BrokerLoad) float64 { return float64(b.Requests) })
	})
	metric("koncierge_kafka_written_bytes_total", "counter", "Bytes sent to a broker by the collection.", func(put func(string, float64)) {
		each(put, func(b kafkaclient.BrokerLoad) float64 { return float64(b.Written) })
	})
	metric("koncierge_kafka_read_bytes_total", "counter", "Bytes read from a broker by the collection.", func(put func(string, float64)) {
		each(put, func(b kafkaclient.BrokerLoad) float64 { return float64(b.Read) })
	})
	metric("koncierge_kafka_throttle_seconds_total", "counter", "Time a broker asked the collection to wait.", func(put func(string, float64)) {
		each(put, func(b kafkaclient.BrokerLoad) float64 { return b.Throttle.Seconds() })
	})
}

// exportMetrics says how each target of the export goes and what the cap cuts
// of each cluster; nothing when the export is off. A target is named by its
// kind, never by its address.
func (h *handlers) exportMetrics(metric func(string, string, string, func(func(string, float64)))) {
	if h.reg.export == nil {
		return
	}
	sinks, last := h.reg.export.Stats()
	perTarget := func(name, kind, help string, value func(s export.SinkStats) float64) {
		metric(name, kind, help, func(put func(string, float64)) {
			for _, s := range sinks {
				put(fmt.Sprintf("{target=%q}", s.Name), value(s))
			}
		})
	}
	perTarget("koncierge_export_last_success_timestamp_seconds", "gauge", "Unix time of the last period that went through to the target, 0 before the first.", func(s export.SinkStats) float64 {
		if s.LastSuccess.IsZero() {
			return 0
		}
		return float64(s.LastSuccess.Unix())
	})
	perTarget("koncierge_export_periods_sent_total", "counter", "Periods that went through to the target.", func(s export.SinkStats) float64 { return float64(s.PeriodsSent) })
	perTarget("koncierge_export_periods_skipped_total", "counter", "Periods not offered to the target because it was still busy with the last one.", func(s export.SinkStats) float64 {
		return float64(s.PeriodsSkipped)
	})
	perTarget("koncierge_export_errors_total", "counter", "Periods that failed to reach the target.", func(s export.SinkStats) float64 { return float64(s.Errors) })
	perTarget("koncierge_export_consecutive_errors", "gauge", "Periods that failed since the last one that went through.", func(s export.SinkStats) float64 {
		return float64(s.ConsecutiveErrors)
	})
	metric("koncierge_export_last_error", "gauge", "1 with the kind of the failure while the target fails.", func(put func(string, float64)) {
		for _, s := range sinks {
			if s.ConsecutiveErrors > 0 {
				put(fmt.Sprintf("{target=%q,kind=%q}", s.Name, s.LastErrorKind), 1)
			}
		}
	})
	perTarget("koncierge_export_series_sent_total", "counter", "Series of the periods that went through to the target.", func(s export.SinkStats) float64 { return float64(s.SeriesSent) })
	perTarget("koncierge_export_series_dropped_total", "counter", "Series cut by the cap from the periods offered to the target.", func(s export.SinkStats) float64 {
		return float64(s.SeriesDropped)
	})
	perTarget("koncierge_export_frames_unchanged_total", "counter", "Frames of a cluster not sent to the target because its reading had not moved since the last one that went through: the collection is stalled.", func(s export.SinkStats) float64 {
		return float64(s.FramesUnchanged)
	})
	perTarget("koncierge_export_events_sent_total", "counter", "Events that went through to the target.", func(s export.SinkStats) float64 { return float64(s.EventsSent) })
	perTarget("koncierge_export_events_rejected_total", "counter", "Events that the target refused for good and that were given up, so that they do not hold back the ones that follow.", func(s export.SinkStats) float64 {
		return float64(s.EventsRejected)
	})
	perTarget("koncierge_export_events_skipped_total", "counter", "Events that retention removed before they could be sent to the target; a gap of unknown size counts for one.", func(s export.SinkStats) float64 {
		return float64(s.EventsSkipped)
	})
	perTarget("koncierge_export_event_errors_total", "counter", "Sends of events to the target that failed, and reads of the events that failed.", func(s export.SinkStats) float64 {
		return float64(s.EventErrors)
	})
	// What the sinks count themselves: one metric per key, in the order of the
	// keys, each with the targets that have it. A key is documented in export.CounterHelp.
	var keys []string
	for _, s := range sinks {
		keys = append(keys, slices.Collect(maps.Keys(s.Counters))...)
	}
	slices.Sort(keys)
	for _, key := range slices.Compact(keys) {
		metric("koncierge_export_"+key+"_total", "counter", export.CounterHelp[key], func(put func(string, float64)) {
			for _, s := range sinks {
				if v, ok := s.Counters[key]; ok {
					put(fmt.Sprintf("{target=%q}", s.Name), float64(v))
				}
			}
		})
	}
	perCluster := func(name, help string, value func(c export.ClusterStats) float64) {
		metric(name, "gauge", help, func(put func(string, float64)) {
			for _, c := range last {
				put(fmt.Sprintf("{cluster=%q}", c.Cluster), value(c))
			}
		})
	}
	perCluster("koncierge_export_series", "Series of the cluster in the last period.", func(c export.ClusterStats) float64 { return float64(c.Series) })
	perCluster("koncierge_export_series_dropped", "Series of the cluster that the cap cut from the last period.", func(c export.ClusterStats) float64 { return float64(c.Dropped) })
}

// alertMetrics says how many alerts are open on each cluster.
func (h *handlers) alertMetrics(ctx context.Context, metric func(string, string, string, func(func(string, float64)))) {
	items, err := h.s.Store().Alerts(ctx, "")
	if err != nil {
		return
	}
	open := map[string]int{}
	for _, a := range items {
		open[a.Cluster]++
	}
	metric("koncierge_alerts_open", "gauge", "Alerts being followed.", func(put func(string, float64)) {
		for _, c := range h.reg.List() {
			put(fmt.Sprintf("{cluster=%q}", c.Cfg.ID), float64(open[c.Cfg.ID]))
		}
	})
}
