//go:build bench

package recette

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"
)

type shown struct {
	Text   string `json:"text"`
	Format string `json:"format"`
}

type page struct {
	Items []struct {
		Partition int32 `json:"partition"`
		Offset    int64 `json:"offset"`
		Timestamp int64 `json:"timestamp"`
		Key       shown `json:"key"`
		Value     shown `json:"value"`
	} `json:"items"`
	Next    int64  `json:"next"`
	Scanned int    `json:"scanned"`
	Stopped string `json:"stopped"`
}

// consume reads with the Kafka tools, the oracle of criterion 5.
func consume(t *testing.T, topic string, partition, offset, n int) [][2]string {
	t.Helper()
	out, err := exec.Command("docker", "exec", "-e", "JMX_PORT=", "-e", "KAFKA_JMX_PORT=", "kafka-a-1",
		"/opt/kafka/bin/kafka-console-consumer.sh", "--bootstrap-server", "kafka-a:9092", "--topic", topic,
		"--partition", fmt.Sprint(partition), "--offset", fmt.Sprint(offset), "--max-messages", fmt.Sprint(n),
		"--property", "print.key=true", "--property", "key.separator=|", "--timeout-ms", "15000").Output()
	if err != nil {
		t.Fatalf("kafka-console-consumer: %v\n%s", err, out)
	}
	var rows [][2]string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if strings.HasPrefix(line, "Option --property is deprecated") {
			continue // Kafka 4.x says so; 3.9 knows only this option
		}
		k, v, ok := strings.Cut(line, "|")
		if !ok {
			t.Fatalf("line: %q", line)
		}
		rows = append(rows, [2]string{k, v})
	}
	return rows
}

func sameJSON(a, b string) bool {
	var x, y any
	if json.Unmarshal([]byte(a), &x) != nil || json.Unmarshal([]byte(b), &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

// TestC5Messages is criterion 5 on the bench: the messages of a partition
// against the Kafka tools, by offset, by date, filtered, with their rights.
func TestC5Messages(t *testing.T) {
	s := start(t, ldapAuth(), benchCluster("banc"))
	alice := s.client()
	if status, _ := alice.login("alice", "alice-banc"); status != 200 {
		t.Fatalf("alice: %d", status)
	}
	base := "/api/v1/clusters/banc/topics/orders/messages"
	var p page
	waitFor(t, "the first reading", 30*time.Second, func() bool {
		return alice.get(base+"?partition=2&offset=100&limit=5", &p) == 200
	})
	oracle := consume(t, "orders", 2, 100, 5)
	if len(p.Items) != 5 || len(oracle) != 5 || p.Next != 105 || p.Stopped != "limit" {
		t.Fatalf("%d messages, oracle %d, next %d, %s", len(p.Items), len(oracle), p.Next, p.Stopped)
	}
	for i, m := range p.Items {
		if m.Offset != int64(100+i) || m.Key.Text != oracle[i][0] || !sameJSON(m.Value.Text, oracle[i][1]) || m.Value.Format != "json" {
			t.Errorf("offset %d: %q %s; oracle %q", m.Offset, m.Key.Text, m.Value.Text, oracle[i])
		}
	}

	// From a date: the timestamp of a message leads to it, or to its elders
	// when they share that millisecond.
	var dated page
	path := fmt.Sprintf("%s?partition=2&from=%d&limit=200", base, p.Items[4].Timestamp)
	if status := alice.get(path, &dated); status != 200 || len(dated.Items) == 0 {
		t.Fatalf("from a date: %d %+v", status, dated)
	}
	found := false
	for _, m := range dated.Items {
		found = found || m.Offset == 104
		if m.Timestamp < p.Items[4].Timestamp {
			t.Errorf("offset %d is before the date", m.Offset)
		}
	}
	if !found {
		t.Errorf("from a date: offset 104 not reached from %d", dated.Items[0].Offset)
	}

	// Filtered on the value and on the key.
	var filtered page
	alice.get(base+"?partition=2&value=SHIPPED&limit=200", &filtered)
	if len(filtered.Items) == 0 || filtered.Scanned <= len(filtered.Items) {
		t.Fatalf("filter: %d of %d", len(filtered.Items), filtered.Scanned)
	}
	for _, m := range filtered.Items {
		if !strings.Contains(m.Value.Text, "shipped") {
			t.Errorf("kept: %s", m.Value.Text)
		}
	}
	key := p.Items[0].Key.Text
	var byKey page
	alice.get(base+"?partition=2&key="+key, &byKey)
	if len(byKey.Items) == 0 || byKey.Items[0].Key.Text != key {
		t.Errorf("by key %s: %+v", key, byKey.Items)
	}

	// A reader sees the log, not the contents; the reading is on the record.
	bob := s.client()
	if status, _ := bob.login("bob", "bob-banc"); status != 200 {
		t.Fatalf("bob: %d", status)
	}
	var log struct {
		Readable   bool `json:"readable"`
		Partitions []struct {
			End    int64 `json:"end"`
			Groups []struct {
				Group string `json:"group"`
			} `json:"groups"`
		} `json:"partitions"`
	}
	if status := bob.get("/api/v1/clusters/banc/topics/orders/log", &log); status != 200 || log.Readable || len(log.Partitions) != 6 || log.Partitions[2].End == 0 {
		t.Errorf("log for a reader: %d %+v", status, log)
	}
	if status := bob.get(base+"?partition=2", nil); status != 403 {
		t.Errorf("messages for a reader: %d", status)
	}
	if status := alice.get("/api/v1/clusters/banc/topics/orders/log", &log); status != 200 || !log.Readable {
		t.Errorf("log for an operator: %d %+v", status, log)
	}
	var audit []struct {
		Actor  string `json:"actor"`
		Action string `json:"action"`
		Target string `json:"target"`
	}
	if status := alice.get("/api/v1/audit", &audit); status != 200 {
		t.Fatalf("audit: %d", status)
	}
	seen := 0
	for _, e := range audit {
		if e.Action == "messages.read" && e.Actor == "alice" && e.Target == "banc/orders/2" {
			seen++
		}
	}
	if seen < 4 {
		t.Errorf("%d readings on the record: %+v", seen, audit)
	}

	// The whole configuration of a topic and of a broker.
	var cfg struct {
		Items []struct {
			Key, Value, Source string
		} `json:"items"`
	}
	if status := alice.get("/api/v1/clusters/banc/topics/audit-log/config", &cfg); status != 200 || cfg.Items[0].Key != "cleanup.policy" || cfg.Items[0].Value != "compact" {
		t.Errorf("topic config: %d %+v", status, cfg.Items[:min(2, len(cfg.Items))])
	}
	if status := alice.get("/api/v1/clusters/banc/brokers/1/config", &cfg); status != 200 || len(cfg.Items) < 100 {
		t.Errorf("broker config: %d, %d keys", status, len(cfg.Items))
	}
}

// TestMessagesRights: a cluster can open the contents to the readers, or
// close them to everybody.
func TestMessagesRights(t *testing.T) {
	path := "/api/v1/clusters/banc/topics/orders/messages?partition=0&limit=1"
	for _, tc := range []struct {
		name, yaml       string
		operator, reader int
	}{
		{"open to the readers", "    messages: {readers: true}\n", 200, 200},
		{"closed", "    messages: {enabled: false}\n", 403, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := start(t, ldapAuth(), benchCluster("banc")+tc.yaml)
			alice, bob := s.client(), s.client()
			alice.login("alice", "alice-banc")
			bob.login("bob", "bob-banc")
			waitFor(t, "the first reading", 30*time.Second, func() bool {
				return alice.get("/api/v1/clusters/banc/summary", nil) == 200
			})
			if status := alice.get(path, nil); status != tc.operator {
				t.Errorf("operator: %d", status)
			}
			if status := bob.get(path, nil); status != tc.reader {
				t.Errorf("reader: %d", status)
			}
		})
	}
}
