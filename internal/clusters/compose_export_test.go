package clusters

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"koncierge/internal/auth"
)

func TestComposeExportIsAuditedAndRecipientsHideAddressesFromAReader(t *testing.T) {
	r, alice, bob := composeRig(t)
	withRelay(t, r)
	_, base := readyDraft(t, alice, "mail")
	status, out := alice.do("POST", base+"/export", map[string]any{})
	if status != 200 || !strings.Contains(out, "Billing lag") || strings.Contains(out, "<script") || strings.Contains(out, "oncall@example") {
		t.Errorf("export: %d %.200s", status, out)
	}
	found := false
	all, _ := r.st.Audits(context.Background(), 50, 0)
	for _, a := range all {
		found = found || a.Action == "alert.message_export"
	}
	if !found {
		t.Error("the export is not in the journal")
	}
	if status, _ := bob.do("POST", base+"/export", map[string]any{}); status != 404 {
		t.Errorf("export of another account's draft: %d", status)
	}
	// an operator reads the addresses; a reader the names only
	var page struct{ Items []recipientOut }
	_, out = alice.do("GET", "/api/v1/messages/recipients", nil)
	json.Unmarshal([]byte(out), &page)
	if len(page.Items) != 2 || len(page.Items[0].Addresses) == 0 || !strings.Contains(out, "pay@example") {
		t.Errorf("operator: %s", out)
	}
	_, out = bob.do("GET", "/api/v1/messages/recipients", nil)
	if !strings.Contains(out, "team:pay:mail") || strings.Contains(out, "@example") {
		t.Errorf("reader: %s", out)
	}
	_ = auth.RoleNone
}
