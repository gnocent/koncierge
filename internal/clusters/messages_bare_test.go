package clusters

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"
)

// A reading "bare" (the ribbon of the jump) carries the offset, the date, the key and the size of the value: never the value, nor a view of it,
// nor the headers. It goes to the audit trail all the same, and says it was bare.
func TestABareReadingCarriesNoValue(t *testing.T) {
	r := aroundRig(t, 50)
	var p pageOut
	if status := r.get(ordersMessages+"&around=20&before=2&after=2&bare=true", &p); status != 200 || len(p.Items) != 5 {
		t.Fatalf("bare: %d, %d messages", status, len(p.Items))
	}
	raw, _ := json.Marshal(p)
	if strings.Contains(string(raw), "pad") || strings.Contains(string(raw), `"raw"`) || strings.Contains(string(raw), `"cells"`) {
		t.Errorf("the answer carries the value: %s", raw)
	}
	for _, m := range p.Items {
		if m.Value.Size == 0 || m.Value.Text != "" || m.Key.Text == "" || m.Headers != nil || m.Raw != nil || m.Cells != nil {
			t.Errorf("message %d: %+v", m.Offset, m)
		}
	}
	// The same reading without it carries the value.
	var full pageOut
	r.get(ordersMessages+"&around=20&before=2&after=2", &full)
	if raw, _ := json.Marshal(full); !strings.Contains(string(raw), "pad") {
		t.Errorf("the usual reading lost its value: %s", raw)
	}
	reads := exportAudits(t, r.server.Store(), "messages.read")
	if len(reads) != 2 || !strings.Contains(string(reads[1].Details), `"bare":true`) || strings.Contains(string(reads[0].Details), `"bare"`) {
		t.Errorf("audit: %+v", reads)
	}
}

// A reading "bare" goes with the last N offsets and with a filter: the messages are judged, then the values are taken away; the audit says
// both. Without a partition it is refused, not read in full.
func TestABareReadingGoesWithLastAndWhere(t *testing.T) {
	r := newRig(t)
	r.run(2)
	var p lastPage
	where := url.QueryEscape(`{"and":[{"on":"value","op":"contains","value":"PAID"}]}`)
	if status := r.get(ordersMessages+"&last=100&bare=true&where="+where, &p); status != 200 || len(p.Items) == 0 || len(p.Items) >= 100 || p.Last == nil {
		t.Fatalf("bare with last and where: %d, %d messages", status, len(p.Items))
	}
	raw, _ := json.Marshal(p)
	if strings.Contains(string(raw), "PAID") || strings.Contains(string(raw), `"raw"`) || strings.Contains(string(raw), `"cells"`) {
		t.Errorf("the answer carries the value: %s", raw)
	}
	for _, m := range p.Items {
		if m.Value.Text != "" || m.Value.Size == 0 || m.Headers != nil || m.Raw != nil || m.Cells != nil {
			t.Errorf("message %d: %+v", m.Offset, m)
		}
	}
	reads := exportAudits(t, r.server.Store(), "messages.read")
	if len(reads) != 1 || !strings.Contains(string(reads[0].Details), `"bare":true`) || !strings.Contains(string(reads[0].Details), `"last"`) {
		t.Errorf("audit: %+v", reads)
	}
	if status := r.get("/api/v1/clusters/demo/topics/orders/messages?bare=true&limit=5", nil); status != 400 {
		t.Errorf("bare without a partition: %d, want 400", status)
	}
}
