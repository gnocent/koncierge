package offsetstream

import "testing"

// The stream keeps the session timeout that each member declared, and gives it back with the membership; a
// membership seeded by another source has none.
func TestTheStreamKeepsTheDeclaredSessionTimeout(t *testing.T) {
	st, clk := newTestState()
	st.feed(clk.Now(), groupRecord("g", 3, clk.Now(), 3, testMember{id: "m1", topic: "t"}, testMember{id: "m2", instance: "pod-2", topic: "t"}))
	gi, ok := st.group("g", clk.Now())
	if !ok || len(gi.Members) != 2 {
		t.Fatalf("group: %+v %v", gi, ok)
	}
	for _, m := range gi.Members {
		if m.SessionTimeoutMs != 45000 {
			t.Errorf("%s: %d ms", m.ID, m.SessionTimeoutMs)
		}
	}
	st.seed("seeded", Membership{Generation: -1, Members: []Member{{ID: "x"}}}, clk.Now(), clk.Now())
	if gi, _ := st.group("seeded", clk.Now()); len(gi.Members) != 1 || gi.Members[0].SessionTimeoutMs != 0 {
		t.Errorf("seeded: %+v", gi.Members)
	}
}
