package clusters

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

// remove deletes a reading as the person (a request without a body names itself: X-Requested-With).
func (m *maskRig) remove(p *person, path string) (int, string) {
	m.t.Helper()
	req, _ := http.NewRequest("DELETE", p.r.srv.URL+path, nil)
	req.Header.Set("X-CSRF-Token", p.csrf)
	req.Header.Set("X-Requested-With", "koncierge")
	resp, err := p.http.Do(req)
	if err != nil {
		m.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func (m *maskRig) change(p *person, topic string, id int64, name string, shared bool, spec string) (int, string) {
	m.t.Helper()
	body := map[string]any{"name": name, "shared": shared}
	if spec != "" {
		body["spec"] = json.RawMessage(spec)
	}
	return p.do("PUT", readingsPath(topic, id), body)
}

// A masked operator renames a shared reading whose filters it does not see, and changes its scope: the filters are intact in the base and
// are not in the answer. With an address (spec) it is refused, for it would erase what the account cannot see.
func TestReadingsRenameByAMaskedOperatorKeepsTheFilters(t *testing.T) {
	m := readingsRig(t)
	_, made, _ := m.keep(m.carol, "legacy-events", "secrets", true, rdSecretSpec(""))
	before := m.storedReading(made.ID).Spec
	st, body := m.change(m.alice, "legacy-events", made.ID, "renamed", true, "")
	if st != 200 {
		t.Fatalf("%d %s", st, body)
	}
	noReadingSecret(t, "answer of the renaming", body)
	audits, _ := m.server.Store().AuditsOf(context.Background(), "demo/legacy-events", 20, 0)
	var updated bool
	for _, e := range audits {
		raw, _ := json.Marshal(e)
		noReadingSecret(t, "audit "+e.Action, string(raw))
		updated = updated || e.Action == "messages.saved.update"
	}
	if !updated {
		t.Error("no entry messages.saved.update")
	}
	got := m.storedReading(made.ID)
	if got.Name != "renamed" || string(got.Spec) != string(before) {
		t.Errorf("the renaming erased something: %+v (was %s)", got, before)
	}
	if st, body := m.change(m.alice, "legacy-events", made.ID, "renamed", true, `{"mode":"tail"}`); st != 409 {
		t.Errorf("a new address over hidden filters: %d %s", st, body)
	}
	if string(m.storedReading(made.ID).Spec) != string(before) {
		t.Error("the refused change was applied")
	}
	if st, body := m.change(m.carol, "legacy-events", made.ID, "renamed", true, `{"mode":"tail"}`); st != 200 || strings.Contains(body, "filters") {
		t.Errorf("the author replaces its address: %d %s", st, body)
	}
	if s := m.storedReading(made.ID).Spec; strings.Contains(string(s), rdSecretKey) || !strings.Contains(string(s), "tail") {
		t.Errorf("replaced: %s", s)
	}
}

// The author changes its own; an operator changes a shared one, not a private one of another; the name is unique by author.
func TestReadingsWhoMayChange(t *testing.T) {
	m := readingsRig(t)
	_, priv, _ := m.keep(m.alice, "hot-events", "priv", false, `{}`)
	_, shared, _ := m.keep(m.alice, "hot-events", "shared", true, `{}`)
	if st, _ := m.change(m.carol, "hot-events", priv.ID, "x", false, ""); st != 404 {
		t.Errorf("a private one of another: %d", st)
	}
	if st, _ := m.remove(m.carol, readingsPath("hot-events", priv.ID)); st != 404 {
		t.Errorf("delete a private one of another: %d", st)
	}
	if st, _ := m.change(m.carol, "hot-events", shared.ID, "by-carol", false, ""); st != 200 {
		t.Errorf("an operator, a shared one: %d", st)
	}
	if got := m.storedReading(shared.ID); got.Name != "by-carol" || got.Author != "alice" || got.Shared {
		t.Errorf("%+v", got)
	}
	if st, _ := m.change(m.alice, "hot-events", priv.ID, "by-carol", false, ""); st != 409 {
		t.Errorf("name taken by the author: %d", st)
	}
	if st, _ := m.change(m.alice, "orders", priv.ID, "x", false, ""); st != 404 {
		t.Errorf("another topic: %d", st)
	}
	if st, _ := m.change(m.alice, "hot-events", 9999, "x", false, ""); st != 404 {
		t.Errorf("gone: %d", st)
	}
	if st, _ := m.change(m.alice, "hot-events", priv.ID, "", false, ""); st != 400 {
		t.Errorf("no name: %d", st)
	}
}

// Deleting: the author, or an operator for a shared one; the journal says it without the address.
func TestReadingsDeleteAndItsAudit(t *testing.T) {
	m := readingsRig(t)
	_, a, _ := m.keep(m.carol, "legacy-events", "a", true, rdSecretSpec(""))
	_, b, _ := m.keep(m.alice, "legacy-events", "b", false, `{"filters":{"key":"`+rdSecretKey+`"}}`)
	if st, _ := m.remove(m.alice, readingsPath("legacy-events", a.ID)); st != 204 {
		t.Errorf("an operator, a shared one: %d", st)
	}
	if st, _ := m.remove(m.alice, readingsPath("legacy-events", b.ID)); st != 204 {
		t.Errorf("the author: %d", st)
	}
	if st, _ := m.remove(m.alice, readingsPath("legacy-events", b.ID)); st != 404 {
		t.Errorf("twice: %d", st)
	}
	if left, _ := m.readings(m.carol, "legacy-events"); len(left) != 0 {
		t.Errorf("%+v", left)
	}
	all, _ := m.server.Store().AuditsOf(context.Background(), "demo/legacy-events", 20, 0)
	kinds := map[string]bool{}
	for _, e := range all {
		raw, _ := json.Marshal(e)
		noReadingSecret(t, "audit "+e.Action, string(raw))
		kinds[e.Action] = true
	}
	if !kinds["messages.saved.delete"] {
		t.Errorf("no entry messages.saved.delete: %v", kinds)
	}
}
