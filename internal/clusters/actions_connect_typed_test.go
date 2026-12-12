package clusters

import (
	"encoding/json"
	"strings"
	"testing"

	connectfake "koncierge/internal/connect/fake"
)

// A connector whose plugin types a setting PASSWORD although its name does not say so (api.key):
// the value is never read in the clear, on the detail, the deletion (the preview and the audit
// trail), and a change of another setting sent back as it was read keeps it at Connect.
func vaultRig(t *testing.T) (*rig, *connectfake.Connect) {
	t.Helper()
	f := connectfake.Demo()
	f.AddPlugin(vaultPlugin())
	f.Add(connectfake.Spec{Name: "vault-sink", Type: "sink", Tasks: 1, Topics: []string{"orders"}, Config: map[string]string{
		"connector.class": "x.VaultSinkConnector", "topics": "orders", "api.key": typedKey, "endpoint": "https://vault.internal/v1",
	}})
	return connectActing(t, f), f
}

func TestAPasswordTypedSettingIsNotReadInTheClearOnTheDetail(t *testing.T) {
	r, _ := vaultRig(t)
	status, raw := r.rawGet("/api/v1/clusters/demo/connect/main/vault-sink")
	if status != 200 {
		t.Fatalf("detail: %d %s", status, raw)
	}
	noSecret(t, "the detail", string(raw), typedKey)
	var d struct{ Config map[string]string }
	if err := json.Unmarshal(raw, &d); err != nil || d.Config["api.key"] != "********" || d.Config["endpoint"] != "https://vault.internal/v1" {
		t.Errorf("config: %v %v", d.Config, err)
	}
	list, _ := json.Marshal(r.connectList(""))
	noSecret(t, "the list", string(list), typedKey)
}

func TestAPasswordTypedSettingIsNotInThePreviewNorTheAuditOfADeletion(t *testing.T) {
	r, f := vaultRig(t)
	body := connectBody(actConnectorDelete, "vault-sink")
	raw := r.rawPlan(body)
	noSecret(t, "the plan", raw, typedKey)
	var p planIn
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatal(err)
	}
	var before struct{ Settings map[string]string }
	if err := json.Unmarshal(p.Before, &before); err != nil || before.Settings["api.key"] != "********" {
		t.Errorf("before: %s %v", p.Before, err)
	}
	if status, out := r.execute(body, p.Fingerprint, "vault-sink"); status != 200 {
		t.Fatalf("execute: %d %s", status, out)
	}
	if _, _, ok := f.State("vault-sink"); ok {
		t.Error("still there")
	}
	for _, e := range r.audits() {
		noSecret(t, "the audit "+e.Action, string(e.Details), typedKey)
	}
	a := r.lastAudit()
	if a.Action != "action.connector.delete" || !strings.Contains(string(a.Details), `"api.key":"********"`) {
		t.Errorf("audit: %s %s", a.Action, a.Details)
	}
}

func TestAPasswordTypedSettingIsKeptWhenAnotherOneIsChanged(t *testing.T) {
	r, f := vaultRig(t)
	read := r.readMasked("vault-sink")
	if read["api.key"] != "********" {
		t.Fatalf("read: %v", read)
	}
	body := configBody(read, "vault-sink", map[string]string{"endpoint": "https://vault.internal/v2"})
	raw := r.rawPlan(body)
	noSecret(t, "the plan", raw, typedKey)
	var p planIn
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatal(err)
	}
	if len(p.Blockers) != 0 {
		t.Fatalf("plan: %+v", p.Blockers)
	}
	status, out := r.execute(body, p.Fingerprint, "")
	if status != 200 {
		t.Fatalf("execute: %d %s", status, out)
	}
	noSecret(t, "the answer", string(out), typedKey)
	if held, _ := f.Config("vault-sink"); held["api.key"] != typedKey || held["endpoint"] != "https://vault.internal/v2" {
		t.Errorf("Connect holds: %v", held)
	}
	for _, e := range r.audits() {
		noSecret(t, "the audit "+e.Action, string(e.Details), typedKey)
	}
}
