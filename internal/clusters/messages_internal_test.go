package clusters

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/source"
)

const internalMaskYAML = `
auth:
  mode: local
masking:
  rules:
    - {name: key-rule, topics: [__consumer_offsets], fields: [key], method: all, category: secret}
    - {name: value-rule, topics: [__transaction_state], fields: [value.x], method: all, category: secret}
  exempt:
    users: [carol]
clusters:
  - {id: demo, sim: small, schema_registry: {sim: true}}
`

func (m *maskRig) produceInternal(topic string, key, value []byte) int64 {
	m.t.Helper()
	_, off, err := m.sim.Produce(context.Background(), topic, source.Record{Partition: 0, Key: key, Value: value})
	if err != nil {
		m.t.Fatal(err)
	}
	return off
}

// value_as=kafka is read on an internal topic of Kafka only, and never where a rule of the masking aims at the key or the value (it
// decodes both): 400 elsewhere, 403 for the masked caller, on a partition, on all of them, in an export and in the tail; the exempted
// caller reads it, and so does a caller whose topic has no rule.
func TestInternalValueAsKafkaRefusals(t *testing.T) {
	m := newMaskRigYAML(t, internalMaskYAML)
	ck := kmsg.OffsetCommitKey{Version: 1, Group: "g", Topic: "orders", Partition: 1}
	cv := kmsg.OffsetCommitValue{Version: 3, Offset: 7, Metadata: "private", CommitTimestamp: 1_731_000_000_000}
	off := m.produceInternal("__consumer_offsets", ck.AppendTo(nil), cv.AppendTo(nil))
	m.produce("hot-events", "k", []byte(`{"a":1}`))

	// A rule aims at the key of __consumer_offsets: refused to the masked caller, on every route.
	for _, route := range []string{
		fmt.Sprintf("/messages?partition=0&offset=%d&value_as=kafka", off),
		"/messages?from=0&value_as=kafka",
		fmt.Sprintf("/messages/export?partition=0&offset=%d&value_as=kafka", off),
		"/tail?value_as=kafka",
	} {
		status, out := m.alice.do("GET", "/api/v1/clusters/demo/topics/__consumer_offsets"+route, nil)
		if status != 403 || !strings.Contains(out, "value_as_masked") || strings.Contains(out, "private") || strings.Contains(out, `"g"`) {
			t.Errorf("alice, key rule, %s: %d %s", route, status, out)
		}
	}
	// The exempted caller reads the decoding.
	got := m.page(m.carol, "__consumer_offsets", off, "&value_as=kafka")
	if len(got) != 1 || !strings.Contains(got[0].Key.Text, `"group": "g"`) || !strings.Contains(got[0].Value.Text, `"offset": 7`) || strings.Contains(got[0].Value.Text, "private") {
		t.Errorf("carol: %+v", got)
	}

	// A rule aims at the value of __transaction_state: the key is not masked, the value is, and the decoding is refused all the same.
	tk := kmsg.TxnMetadataKey{TransactionalID: "tx-1"}
	toff := m.produceInternal("__transaction_state", tk.AppendTo(nil), (&kmsg.TxnMetadataValue{ProducerID: 1}).AppendTo(nil))
	status, out := m.alice.do("GET", fmt.Sprintf("/api/v1/clusters/demo/topics/__transaction_state/messages?partition=0&offset=%d&value_as=kafka", toff), nil)
	if status != 403 || !strings.Contains(out, "value_as_masked") {
		t.Errorf("alice, value rule: %d %s", status, out)
	}

	// Not an internal topic: 400, for the exempted caller too.
	for _, p := range []*person{m.alice, m.carol} {
		status, out := p.do("GET", "/api/v1/clusters/demo/topics/hot-events/messages?partition=0&offset=0&value_as=kafka", nil)
		if status != 400 || !strings.Contains(out, "internal topics") {
			t.Errorf("hot-events: %d %s", status, out)
		}
		status, _ = p.do("GET", "/api/v1/clusters/demo/topics/hot-events/messages?from=0&value_as=kafka", nil)
		if status != 400 {
			t.Errorf("hot-events, all partitions: %d", status)
		}
	}
}

// With no rule on the topic, the masked caller reads the decoding, and the reading goes to the audit trail with its format.
func TestInternalValueAsKafkaWithoutRule(t *testing.T) {
	m := newMaskRigYAML(t, strings.Replace(internalMaskYAML, "topics: [__consumer_offsets]", "topics: [audit-log]", 1))
	ck := kmsg.OffsetCommitKey{Version: 0, Group: "g2", Topic: "orders", Partition: 0}
	off := m.produceInternal("__consumer_offsets", ck.AppendTo(nil), (&kmsg.OffsetCommitValue{Version: 1, Offset: 3, CommitTimestamp: 1}).AppendTo(nil))
	got := m.page(m.alice, "__consumer_offsets", off, "&value_as=kafka")
	if len(got) != 1 || !strings.Contains(got[0].Key.Text, `"group": "g2"`) || !strings.Contains(got[0].Value.Text, `"offset": 3`) {
		t.Fatalf("alice: %+v", got)
	}
	// A filter on the key looks at the decoding.
	if f := m.page(m.alice, "__consumer_offsets", off, "&value_as=kafka&key=g2"); len(f) != 1 {
		t.Errorf("filter on the decoded key: %d", len(f))
	}
	if f := m.page(m.alice, "__consumer_offsets", off, "&value_as=kafka&key=nobody"); len(f) != 0 {
		t.Errorf("filter on the decoded key: %d", len(f))
	}
	// The title says it: the reading is in the audit trail with its format.
	var found bool
	for _, e := range exportAudits(t, m.server.Store(), "messages.read") {
		found = found || e.Actor == "alice" && detailsOf(t, e)["value_as"] == "kafka"
	}
	if !found {
		t.Error("no entry of the audit trail names value_as=kafka")
	}
}
