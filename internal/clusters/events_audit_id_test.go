package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"koncierge/internal/store"
)

// The entry of the audit trail (audit_id) is for an operator: a reader of the events sees who did it (by, actor) and not the
// entry, whatever the type that carries it (offsets_rewound, acl_added, connector.*).
func TestAReaderOfTheEventsDoesNotSeeTheEntryOfTheAuditTrail(t *testing.T) {
	h := newHistoryRig(t)
	for _, typ := range []string{store.EvOffsetsRewound, store.EvOffsetsRemoved, store.EvACLAdded, store.EvConnectorStateChanged, store.EvConnectorRecovered} {
		d := map[string]any{"by": "koncierge", "actor": "anne", "audit_id": 41, "n": 1}
		if _, err := h.cluster().History().RecordEvent(context.Background(), typ, store.SevInfo, "main/orders-sink", 0, d); err != nil {
			t.Fatal(typ, err)
		}
	}
	path := fmt.Sprintf("/api/v1/clusters/a/events?limit=50&from=%d&to=%d", h.now-3_600_000, h.now+3_600_000)
	for who, p := range map[string]*person{"reader": h.rita, "operator": h.oscar} {
		status, body := p.do("GET", path, nil)
		var page struct {
			Items []struct {
				Type    string
				Details map[string]any
			}
		}
		if status != 200 || json.Unmarshal([]byte(body), &page) != nil || len(page.Items) != 5 {
			t.Fatalf("%s: %d %s", who, status, body)
		}
		for _, it := range page.Items {
			_, has := it.Details["audit_id"]
			if has != (who == "operator") {
				t.Errorf("%s, %s: audit_id present %v (%v)", who, it.Type, has, it.Details)
			}
			if it.Details["by"] != "koncierge" || it.Details["actor"] != "anne" || it.Details["n"] != float64(1) {
				t.Errorf("%s, %s: who did it and the rest are kept: %v", who, it.Type, it.Details)
			}
		}
		if who == "reader" && strings.Contains(body, "audit_id") {
			t.Errorf("a reader gets audit_id: %s", body)
		}
	}
}
