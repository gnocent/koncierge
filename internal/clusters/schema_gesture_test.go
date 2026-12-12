package clusters

import (
	"testing"

	"koncierge/internal/store"
)

// A version registered by a gesture of Koncierge is told in the history at once, dated by the gesture and signed; the same schema
// registered again, which the subject already holds, changes nothing of the history of its version.
func TestAGestureThatRegistersIsDatedAndSigned(t *testing.T) {
	r, _ := writeRig(t)
	r.run(1)
	body := register("orders-value", orderCompatible)
	p := r.plan(body)
	if status, out := r.execute(body, p.Fingerprint, ""); status != 200 {
		t.Fatalf("execute: %d %s", status, out)
	}
	rows := schemaRows(t, r, "orders-value")
	v3 := find(rows, store.SchemaRegistered, 3)
	if v3 == nil || v3.Source != store.SchemaSourceGesture || v3.AtMs != r.clk.Now().UnixMilli() || v3.SchemaID == 0 {
		t.Fatalf("version 3: %+v", v3)
	}
	var list schemasOut
	if r.get("/api/v1/clusters/demo/schemas?q=orders-value", &list); len(list.Items) != 1 || list.Items[0].Version != 3 {
		t.Errorf("the list does not show the version at once: %+v", list.Items)
	}
	again := r.plan(body)
	r.execute(body, again.Fingerprint, "")
	if after := find(schemaRows(t, r, "orders-value"), store.SchemaRegistered, 3); after == nil || *after != *v3 {
		t.Errorf("registering the same schema again moved its history: %+v", after)
	}
}

// Who a gesture is of: the person connected, or the author of an approved request with the person who approved it.
func TestTheAuthorOfAGesture(t *testing.T) {
	if a, ap, id := schemaAuthor("alice", nil); a != "alice" || ap != "" || id != 0 {
		t.Errorf("%q %q %d", a, ap, id)
	}
	if a, ap, id := schemaAuthor("bob", map[string]any{"requested_by": "alice", "approval": int64(7)}); a != "alice" || ap != "bob" || id != 7 {
		t.Errorf("%q %q %d", a, ap, id)
	}
}
