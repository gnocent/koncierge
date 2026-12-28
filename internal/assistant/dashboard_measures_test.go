package assistant

import (
	"testing"

	"koncierge/internal/collector"
	"koncierge/internal/dashboard"
)

// The dashboard catalogue says where each series comes from; the assistant reads the same series through its own
// table. The two must not drift.
func TestDashboardMeasuresMatchHistory(t *testing.T) {
	// Same name in both tables, except the pair measure of a group, which the assistant keeps under group_topic_lag
	// for the lag; group_read is on both.
	kinds := map[string]bool{}
	for _, k := range []string{
		collector.KindGroupTotal, collector.KindGroupBehind, collector.KindGroupCommit, collector.KindGroupCommits, collector.KindTopicBytes,
		collector.KindTopicEnd, collector.KindTopicEst, collector.KindBrokerDisk, collector.KindBrokerLeaders,
		collector.KindBrokerOutOfISR, collector.KindBrokerEst, "broker_rate", // a reading of the clusters, not a series of the collector
	} {
		kinds[k] = true
	}
	// The history does not follow the measures added by the lot M (agents, machines, cluster, readers...): only the
	// measures it already knows, by their own name or by the broker measure a rack sums, are compared.
	for _, m := range dashboard.Measures {
		a, ok := measures[m.Name]
		if m.OfBroker != "" {
			// A rack sums the brokers: its own measure is the broker one's.
			a, ok = measures[m.OfBroker]
			if !ok {
				continue
			}
			b, _ := dashboard.MeasureByName(m.OfBroker)
			if b.Kind != a.kind || b.Suffix != a.suffix || b.Counter != a.rate {
				t.Errorf("%s: differs from %s", m.Name, m.OfBroker)
			}
			continue
		}
		if !m.Series || !ok {
			continue
		}
		if m.Kind != "" && !kinds[m.Kind] {
			t.Errorf("%s: kind %q is not a collector constant", m.Name, m.Kind)
		}
		if m.Kind != a.kind || m.Suffix != a.suffix || m.Counter != a.rate || m.SumPairs != a.perTopic {
			t.Errorf("%s: dashboard {%s %q counter=%v pairs=%v}, history {%s %q rate=%v pairs=%v}", m.Name,
				m.Kind, m.Suffix, m.Counter, m.SumPairs, a.kind, a.suffix, a.rate, a.perTopic)
		}
	}
}
