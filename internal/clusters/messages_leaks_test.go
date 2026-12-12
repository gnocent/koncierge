package clusters

import (
	"context"
	"fmt"
	"github.com/twmb/franz-go/pkg/kmsg"
	"net/http"
	"strings"
	"testing"

	"koncierge/internal/source"
	"time"
)

// Another context of the registry reads the identifier of a header as another schema: a rule on a field of the value would not find
// its field there. A caller whose masking aims at the topic never reads in a context: 403 on every route and with every filter; the
// exempted caller and a topic without a rule read it.
func TestSchemaContextRefusedWhereMaskingAims(t *testing.T) {
	m := newMaskRig(t)
	off := m.produce("orders", "k", []byte(`{"a":1}`))
	m.produce("hot-events", "k", []byte(`{"a":1}`))
	base := "/api/v1/clusters/demo/topics/orders"
	for _, route := range []string{
		fmt.Sprintf("/messages?partition=0&offset=%d&schema_context=.reprise-2025", off),
		"/messages?from=0&schema_context=.reprise-2025",
		fmt.Sprintf("/messages/export?partition=0&offset=%d&schema_context=.reprise-2025", off),
		fmt.Sprintf("/messages?partition=0&offset=%d&schema_context=.reprise-2025&field=customer.email:x", off),
		fmt.Sprintf("/messages?partition=0&offset=%d&schema_context=.reprise-2025&decoded=x", off),
		fmt.Sprintf("/messages?partition=0&offset=%d&schema_context=.reprise-2025&where=%%7B%%22and%%22%%3A%%5B%%7B%%22on%%22%%3A%%22field%%22%%2C%%22name%%22%%3A%%22customer.email%%22%%2C%%22op%%22%%3A%%22contains%%22%%2C%%22value%%22%%3A%%22x%%22%%7D%%5D%%7D", off),
		"/messages?from=0&schema_context=.reprise-2025&decoded=x",
	} {
		status, out := m.alice.do("GET", base+route, nil)
		if status != 403 || !strings.Contains(out, "schema_context_masked") {
			t.Errorf("alice, %s: %d %s", route, status, out)
		}
	}
	// The tail answers 200 when it opens: the refusal is a status, and a stream that opens is the leak.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, m.srv.URL+base+"/tail?schema_context=.reprise-2025", nil)
	if resp, err := m.alice.http.Do(req); err != nil || resp.StatusCode != 403 {
		t.Errorf("alice, tail: %v %v", err, resp)
	}
	if status, out := m.carol.do("GET", base+fmt.Sprintf("/messages?partition=0&offset=%d&schema_context=.reprise-2025", off), nil); status != 200 {
		t.Errorf("carol: %d %s", status, out)
	}
	if status, out := m.alice.do("GET", "/api/v1/clusters/demo/topics/hot-events/messages?partition=0&offset=0&schema_context=.reprise-2025", nil); status != 200 {
		t.Errorf("alice, topic without a rule: %d %s", status, out)
	}
}

// value_as=kafka never gives the bytes of a record of an internal topic: a value that cannot be read shows its size and says it did
// not read (as_failed), the page carries no RAW view, and the download of the bytes is closed on these topics.
func TestInternalValueAsKafkaGivesNoBytes(t *testing.T) {
	m := newMaskRigYAML(t, internalMaskYAML)
	ck := kmsg.OffsetCommitKey{Version: 1, Group: "g", Topic: "orders", Partition: 1}
	secret := []byte("SUBSCRIPTION-OF-A-CLIENT")
	off := m.produceInternal("__consumer_offsets", ck.AppendTo(nil), secret)
	got := m.page(m.carol, "__consumer_offsets", off, "&value_as=kafka")
	if len(got) != 1 {
		t.Fatalf("carol: %+v", got)
	}
	v := got[0].Value
	hexed := fmt.Sprintf("%x", secret[:8])
	if !v.AsFailed || v.Size != len(secret) || strings.Contains(v.Text, hexed) || strings.Contains(v.Text, "SUBSCRIPTION") {
		t.Errorf("value: %+v", v)
	}
	if got[0].Raw != nil {
		t.Errorf("a RAW view goes with value_as=kafka: %+v", got[0].Raw)
	}
	if status, _, _ := m.rawDownload(m.carol, "__consumer_offsets", off, "&part=value"); status != 403 {
		t.Errorf("download of the bytes of an internal topic: %d", status)
	}
	// The control: the RAW view stays where nothing is forced, on a topic that is not internal.
	at := m.produce("hot-events", "k", []byte(`{"a":1}`))
	if c := m.page(m.carol, "hot-events", at, ""); len(c) != 1 || c[0].Raw == nil {
		t.Errorf("control, no RAW view: %+v", c)
	}
}

// The records of an internal topic begin with a version, not with the header of the registry: the stats count no schema there.
func TestReadStatsCountNoSchemaOnInternalTopic(t *testing.T) {
	rec := source.Record{Value: []byte{0, 0, 0, 0, 5, 1, 2}}
	s := newReadStats(nil)
	s.internal = true
	s.add(rec, 7)
	if len(s.schemas) != 0 || s.none != 1 {
		t.Errorf("internal: schemas %v none %d", s.schemas, s.none)
	}
	c := newReadStats(nil)
	c.add(rec, 7)
	if len(c.schemas) != 1 {
		t.Errorf("control: %v", c.schemas)
	}
	// Through the route: a reading of an internal topic names no schema in its stats.
	m := newMaskRigYAML(t, internalMaskYAML)
	off := m.produceInternal("__transaction_state", (&kmsg.TxnMetadataKey{TransactionalID: "t"}).AppendTo(nil), []byte{0, 0, 0, 0, 9, 1})
	status, out := m.carol.do("GET", fmt.Sprintf("/api/v1/clusters/demo/topics/__transaction_state/messages?partition=0&offset=%d", off), nil)
	if status != 200 || strings.Contains(out, `"9":1`) {
		t.Errorf("route: %d %s", status, out)
	}
}

// The estimate answers as the reading does for value_as: 400 on a topic that is not internal, and no partition of an exact key
// where the key is read by offsetstream.
func TestEstimateAlignsOnValueAs(t *testing.T) {
	m := newMaskRigYAML(t, internalMaskYAML)
	where := `%7B%22and%22:%5B%7B%22on%22:%22key%22,%22op%22:%22eq%22,%22value%22:%22g%22%7D%5D%7D`
	est := "/messages/estimate?mode=last&last=10&where=" + where
	if status, out := m.carol.do("GET", "/api/v1/clusters/demo/topics/hot-events"+est+"&value_as=kafka", nil); status != 400 {
		t.Errorf("hot-events: %d %s", status, out)
	}
	if status, out := m.alice.do("GET", "/api/v1/clusters/demo/topics/__consumer_offsets"+est+"&value_as=kafka", nil); status != 403 {
		t.Errorf("alice, key rule: %d %s", status, out)
	}
	status, out := m.carol.do("GET", "/api/v1/clusters/demo/topics/__consumer_offsets"+est+"&value_as=kafka", nil)
	if status != 200 || strings.Contains(out, "key_partition") {
		t.Errorf("carol, internal: %d %s", status, out)
	}
	if status, out := m.carol.do("GET", "/api/v1/clusters/demo/topics/hot-events"+est, nil); status != 200 || !strings.Contains(out, "key_partition") {
		t.Errorf("control: %d %s", status, out)
	}
}

// The tail goes to the audit trail with the format and the context of its reading, as a page does.
func TestTailAuditNamesTheFormats(t *testing.T) {
	m := newMaskRig(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	m.tail(ctx, m.carol, "orders/tail?key_as=text&value_as=json&schema_context=.paris")
	var found bool
	for _, e := range exportAudits(t, m.server.Store(), "messages.tail") {
		d := detailsOf(t, e)
		found = found || d["key_as"] == "text" && d["value_as"] == "json" && d["schema_context"] == ".paris"
	}
	if !found {
		t.Error("the audit entry of the tail does not name key_as, value_as and schema_context")
	}
}

// The reasons that the presence of Streams gives are codes with a text on the screen (web/src/lib/streamsWhy.ts), not sentences.
func TestStreamsPresenceReasonIsACode(t *testing.T) {
	c := &Cluster{}
	if _, why := c.streamsPresenceOf(t.Context(), "app", 0); why != "no_history" {
		t.Errorf("why %q", why)
	}
}
