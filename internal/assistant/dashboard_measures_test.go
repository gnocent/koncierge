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
		collector.KindGroupTotal, collector.KindGroupBehind, collector.KindGroupCommit, collector.KindTopicBytes,
		collector.KindTopicEnd, collector.KindTopicEst, collector.KindBrokerDisk, collector.KindBrokerLeaders,
		collector.KindBrokerOutOfISR, collector.KindBrokerEst,
	} {
		kinds[k] = true
	}
	for _, m := range dashboard.Measures {
		if m.Kind != "" && !kinds[m.Kind] {
			t.Errorf("%s: kind %q is not a collector constant", m.Name, m.Kind)
		}
		a, ok := measures[m.Name]
		if m.OfBroker != "" {
			// A rack sums the brokers: its own measure is the broker one's.
			a, ok = measures[m.OfBroker]
			if !ok {
				t.Errorf("%s: %s is not a measure of history", m.Name, m.OfBroker)
				continue
			}
			b, _ := dashboard.MeasureByName(m.OfBroker)
			if b.Kind != a.kind || b.Suffix != a.suffix || b.Counter != a.rate {
				t.Errorf("%s: differs from %s", m.Name, m.OfBroker)
			}
			continue
		}
		if !m.Series {
			continue
		}
		if !ok {
			t.Errorf("%s: not in the table of history", m.Name)
			continue
		}
		if m.Kind != a.kind || m.Suffix != a.suffix || m.Counter != a.rate || m.SumPairs != a.perTopic {
			t.Errorf("%s: dashboard {%s %q counter=%v pairs=%v}, history {%s %q rate=%v pairs=%v}", m.Name,
				m.Kind, m.Suffix, m.Counter, m.SumPairs, a.kind, a.suffix, a.rate, a.perTopic)
		}
	}
}
