package dashboard

import (
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

// expectedMeasures are the 53 measures of the catalogue (plans/v056-notes/mesures.md), written here on purpose: a
// measure added or lost by mistake fails this list, and the page checks the labels of the same names.
var expectedMeasures = strings.Fields(`
group_lag group_delay group_read topic_size topic_rate topic_bytes_in topic_growth broker_disk broker_leaders
broker_out_of_isr broker_in broker_out broker_replicated rack_disk rack_in rack_out cluster_issues cluster_partitions cluster_alerts
group_commits topic_readers_lag topic_readers group_parts broker_messages_in broker_disk_ratio broker_replicas rack_leaders
rack_out_of_isr cluster_rate cluster_size cluster_lag group_topic_delay
broker_produce_p99_ms broker_fetch_consumer_p99_ms broker_request_handler_idle broker_network_idle broker_request_queue_size
broker_produce_failed broker_fetch_failed broker_process_cpu broker_heap_used_bytes broker_fd_used_ratio
broker_under_replicated_partitions broker_offline_partitions broker_isr_shrinks broker_isr_expands
host_cpu_busy host_memory_used_ratio host_fs_used_ratio host_disk_read_bytes host_disk_written_bytes host_disk_io_seconds
host_net_receive_bytes host_net_transmit_bytes`)

// unitPrefixes are the starts of Measure.Unit that the page knows how to format (lib/dashboardChart.ts, chartUnit).
var unitPrefixes = []string{"percent", "milliseconds", "bytes per second", "bytes", "messages per second", "messages", "seconds",
	"commits per second", "requests per second", "changes per second",
	"partitions", "replicas", "groups", "requests queued", "problems", "open alerts"}

// instantMeasures have no series: they are read at the instant, from the topology or from the diagnostics.
var instantMeasures = []string{"topic_growth", "topic_readers", "cluster_issues", "cluster_partitions", "cluster_alerts", "cluster_lag"}

// measureRow is what the page reads of the catalogue (web/unit/dashboardMeasures.test.ts).
type measureRow struct {
	Name   string `json:"name"`
	Object string `json:"object"`
	Unit   string `json:"unit"`
	Series bool   `json:"series"`
	Family string `json:"family"`
	Agent  string `json:"agent"`
}

func TestCatalogueComplete(t *testing.T) {
	if len(expectedMeasures) != 54 {
		t.Fatalf("the list expected has %d names", len(expectedMeasures))
	}
	var rows []measureRow
	seen := map[string]bool{}
	for _, m := range Measures {
		if seen[m.Name] {
			t.Errorf("%s: twice in the catalogue", m.Name)
		}
		seen[m.Name] = true
		if !slices.Contains(expectedMeasures, m.Name) {
			t.Errorf("%s: not in the list expected", m.Name)
		}
		// A readable source: a series comes from a kind or from the brokers it sums; the others are read at the instant.
		switch {
		case m.Series && m.Kind == "" && m.OfBroker == "":
			t.Errorf("%s: a series with no source", m.Name)
		case !m.Series && !slices.Contains(instantMeasures, m.Name):
			t.Errorf("%s: no series and not an instant measure", m.Name)
		case !m.Series && (m.Kind != "" || m.OfBroker != ""):
			t.Errorf("%s: a source for a measure with no series", m.Name)
		}
		if !slices.ContainsFunc(unitPrefixes, func(p string) bool { return strings.HasPrefix(m.Unit, p) }) {
			t.Errorf("%s: the unit %q is not in the table", m.Name, m.Unit)
		}
		wantAgent := map[string]string{"broker_metric": AgentBroker, "host_metric": AgentHost}[m.Kind]
		if m.Agent != wantAgent {
			t.Errorf("%s: agent %q for the kind %q", m.Name, m.Agent, m.Kind)
		}
		if (m.Agent == AgentHost) != (m.Object == ObjHost) {
			t.Errorf("%s: agent %q on the object %s", m.Name, m.Agent, m.Object)
		}
		if !slices.Contains(Families, m.Family) {
			t.Errorf("%s: family %q", m.Name, m.Family)
		}
		rows = append(rows, measureRow{m.Name, m.Object, m.Unit, m.Series, m.Family, m.Agent})
	}
	for _, n := range expectedMeasures {
		if !seen[n] {
			t.Errorf("%s: missing from the catalogue", n)
		}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", " ")
	if err := enc.Encode(rows); err != nil {
		t.Fatal(err)
	}
	const path = "testdata/measures.json"
	if *update {
		if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	have, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(have, buf.Bytes()) {
		t.Errorf("%s is not what the code gives: run go test -run CatalogueComplete -update", path)
	}
}
