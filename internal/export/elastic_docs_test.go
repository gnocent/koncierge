package export

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// esLine is a document as a _bulk request carries it, read back from JSON: the
// numbers are float64 and the objects maps, as Elasticsearch sees them.
type esLine struct {
	Index string
	ID    string
	Doc   map[string]any
}

// collectDocs makes the documents of a frame without sending them.
func collectDocs(t *testing.T, f Frame) []esLine {
	t.Helper()
	var out []esLine
	err := esFrameDocs(&f, func(stream, id string, doc map[string]any) error {
		out = append(out, esLine{Index: stream, ID: id, Doc: roundTrip(t, doc)})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func roundTrip(t *testing.T, doc map[string]any) map[string]any {
	t.Helper()
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// at reads a field by its dotted path.
func at(doc map[string]any, path string) (any, bool) {
	var cur any = doc
	for _, p := range strings.Split(path, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		if cur, ok = m[p]; !ok {
			return nil, false
		}
	}
	return cur, true
}

func sameJSON(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return bytes.Equal(x, y)
}

// expect checks the fields of a document: a value for a field that has to be
// there, nil for one that has to be left out.
func expect(t *testing.T, what string, doc map[string]any, fields map[string]any) {
	t.Helper()
	for path, want := range fields {
		got, ok := at(doc, path)
		switch {
		case want == nil && ok:
			t.Errorf("%s: %s is %v, left out expected", what, path, got)
		case want != nil && !ok:
			t.Errorf("%s: %s is missing, %v expected", what, path, want)
		case want != nil && !sameJSON(got, want):
			t.Errorf("%s: %s is %v, %v expected", what, path, got, want)
		}
	}
}

// pick gives the documents of a dataset that have a field with that value.
func pick(lines []esLine, dataset, path string, value any) []esLine {
	var out []esLine
	for _, l := range lines {
		if d, _ := at(l.Doc, "event.dataset"); d != dataset {
			continue
		}
		if got, ok := at(l.Doc, path); ok && sameJSON(got, value) {
			out = append(out, l)
		}
	}
	return out
}

func byDataset(lines []esLine, dataset string) []esLine {
	var out []esLine
	for _, l := range lines {
		if d, _ := at(l.Doc, "event.dataset"); d == dataset {
			out = append(out, l)
		}
	}
	return out
}

// only gives the one document that is there.
func only(t *testing.T, what string, lines []esLine) map[string]any {
	t.Helper()
	if len(lines) != 1 {
		t.Fatalf("%s: %d documents, 1 expected", what, len(lines))
	}
	return lines[0].Doc
}

// handFrame is a frame whose figures are written by hand, with the figures that
// are Unknown and the cases a sink has to take: a broker with no host, a lost
// broker, a partition with no leader, with no replica listed, and a group that
// the cap left out.
func handFrame() Frame {
	return Frame{
		Cluster: "prod", Name: "Production", KafkaID: "kid", At: at0, Period: time.Minute,
		Totals: Totals{BrokersOnline: 2, BrokersLost: 1, Topics: 2, Partitions: 3, Groups: 2, Severe: 1, Warn: 2, Info: 3},
		Brokers: []Broker{
			{ID: 1, Rack: "a", Host: "h1", Port: 9092, Online: true, DiskUsed: 400, DiskTotal: 1000, Partitions: 2, Leaders: 1},
			{ID: 2, Online: true, DiskUsed: Unknown, DiskTotal: Unknown, Partitions: 1, Leaders: 1},
			{ID: 3, Rack: "c", Host: "h3", Port: 9092, DiskUsed: Unknown, DiskTotal: Unknown, Partitions: 1},
		},
		Topics: []Topic{
			{Name: "orders", Partitions: 2, Bytes: 3000, Rate: 12.5, UnderReplicated: 1},
			{Name: "idle", Partitions: 1, Bytes: 0, Rate: Unknown},
		},
		Groups: []Group{
			{ID: "g1", State: "Stable", Members: 2, Lag: 300, Read: 8, Behind: &Behind{Lo: 1500, Hi: 2500}},
			{ID: "g2", State: "Empty", Lag: Unknown, Behind: &Behind{Lo: 4000, Open: true}},
		},
		Pairs: []Pair{
			{Group: "g1", Topic: "orders", Lag: 300, Read: 8, Behind: &Behind{Lo: 1500, Hi: 2500}, Retention: 3_600_000},
			{Group: "g2", Topic: "orders", Lag: 5000, Read: Unknown, Behind: &Behind{Lo: 4000, Open: true}, Lost: true},
			{Group: "g3", Topic: "idle", Lag: 0, Read: 0},
			{Group: "g1", Topic: "idle", Lag: Unknown, Read: Unknown},
		},
		Partitions: []Partition{
			{Topic: "orders", ID: 0, Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1}, Bytes: 2000, ReplicaBytes: []int64{1000, 1000},
				Newest: 1000, Oldest: 10, Rate: 7.5},
			{Topic: "orders", ID: 1, Leader: -1, Replicas: []int32{3}, Bytes: Unknown, ReplicaBytes: []int64{Unknown},
				Newest: Unknown, Oldest: Unknown, Rate: Unknown},
			{Topic: "idle", ID: 0, Leader: 2, Bytes: 0, Newest: 0, Oldest: Unknown, Rate: Unknown},
		},
		Positions: []Position{
			{Group: "g1", Topic: "orders", Partition: 0, Committed: 900, Lag: 100},
			{Group: "g2", Topic: "orders", Partition: 0, Committed: 5, Lag: Unknown},
		},
		Problems: []Problem{
			{ID: "broker_lost:3", Kind: "broker_lost", Severity: "severe", Subject: "3", Total: 1, Since: at0.Add(-time.Hour)},
			{ID: "x", Kind: "growing_lag", Severity: "info", Total: 2},
		},
	}
}
