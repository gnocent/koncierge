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

// additiveMeasures are the measures whose values of several objects add up; the 54 are classed, so a measure added
// without a decision fails here.
var additiveMeasures = map[string]bool{
	"group_lag": true, "group_delay": false, "group_read": true, "topic_size": true, "topic_rate": true, "topic_bytes_in": true,
	"topic_growth": true, "broker_disk": true, "broker_leaders": true, "broker_out_of_isr": true, "broker_in": true,
	"broker_out": true, "broker_replicated": true, "rack_disk": true, "rack_in": true, "rack_out": true, "group_commits": true,
	"topic_readers_lag": true, "topic_readers": true, "group_topic_delay": false, "group_parts": true, "broker_messages_in": true,
	"broker_disk_ratio": false, "broker_replicas": true, "rack_leaders": true, "rack_out_of_isr": true, "cluster_issues": true,
	"cluster_partitions": true, "cluster_alerts": true, "cluster_rate": true, "cluster_size": true, "cluster_lag": true,
	"broker_produce_p99_ms": false, "broker_fetch_consumer_p99_ms": false, "broker_request_handler_idle": false,
	"broker_network_idle": false, "broker_request_queue_size": true, "broker_produce_failed": true, "broker_fetch_failed": true,
	"broker_process_cpu": false, "broker_heap_used_bytes": true, "broker_fd_used_ratio": false,
	"broker_under_replicated_partitions": true, "broker_offline_partitions": true, "broker_isr_shrinks": true,
	"broker_isr_expands": true, "host_cpu_busy": false, "host_memory_used_ratio": false, "host_fs_used_ratio": false,
	"host_disk_read_bytes": true, "host_disk_written_bytes": true, "host_disk_io_seconds": false,
	"host_net_receive_bytes": true, "host_net_transmit_bytes": true,
}

func TestEveryMeasureIsClassedAdditiveOrNot(t *testing.T) {
	if len(additiveMeasures) != len(Measures) {
		t.Fatalf("%d measures classed, %d in the catalogue", len(additiveMeasures), len(Measures))
	}
	for _, m := range Measures {
		want, ok := additiveMeasures[m.Name]
		if !ok {
			t.Errorf("%s: not classed", m.Name)
		} else if m.Additive != want {
			t.Errorf("%s: Additive = %v, want %v", m.Name, m.Additive, want)
		}
	}
}

func TestSumOfAMeasureThatDoesNotAddUpIsRefused(t *testing.T) {
	f, _ := FormByName("indicator")
	b := Block{Measure: "broker_disk_ratio", Reduce: "sum"}
	if _, err := checkReduce(b, f); err == nil {
		t.Error("the sum of a share of fill is accepted")
	}
	b.Reduce = "max"
	if _, err := checkReduce(b, f); err != nil {
		t.Errorf("the worst of a share of fill is refused: %v", err)
	}
	b.Measure, b.Reduce = "broker_in", "sum"
	if _, err := checkReduce(b, f); err != nil {
		t.Errorf("the sum of a rate is refused: %v", err)
	}
}
