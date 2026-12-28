package clusters

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
	"time"

	"koncierge/internal/store"
)

type momentLog struct{ entries []store.AuditEntry }

func (l *momentLog) put(minute int, actor, action, target, details string) int64 {
	e := store.AuditEntry{ID: int64(len(l.entries) + 1), Ts: (time.Duration(minute) * time.Minute).Milliseconds(), Actor: actor, Action: action, Target: target}
	if details != "" {
		e.Details = json.RawMessage(details)
	}
	l.entries = append(l.entries, e)
	return e.ID
}

// off marks an entry as outside the usual hours of its actor.
func (l *momentLog) off(id int64) {
	yes := true
	l.entries[id-1].Off = &yes
}

func newOnly(names ...string) func(string) bool {
	return func(a string) bool { return slices.Contains(names, a) }
}

const operatorGiven = `{"role":"operator","before":{"role":"reader"}}`

func TestAuditMomentRefusedThenEntered(t *testing.T) {
	var l momentLog
	l.put(0, "Secours", "login.failure", "10.0.0.9", "")
	l.put(1, "secours", "login.failure", "10.0.0.9", "")
	l.put(2, "SECOURS", "login.failure", "10.0.0.9", "")
	l.put(3, "secours", "login.rescue", "10.0.0.9", "")
	in := l.put(3, "secours", "login", "", `{"ip":"10.0.0.9"}`)
	give := l.put(20, "cli", "user.role", "mallory", operatorGiven)
	l.put(25, "mallory", "action.topic.config", "atelier/early", "") // within its hours
	then := l.put(30, "mallory", "action.topic.delete", "atelier/orders", "")
	l.off(then)

	got := auditMoment(l.entries, newOnly(), true)
	if got == nil {
		t.Fatal("no moment")
	}
	min := time.Minute.Milliseconds()
	want := AuditMoment{From: 0, To: 30 * min, Actor: "secours", Refused: 3, RefusedFrom: new(int64),
		Entered: &MomentEntry{Entry: in, At: 3 * min, IP: "10.0.0.9", Rescue: true},
		Gives:   &MomentGive{Entry: give, At: 20 * min, To: "mallory", By: "cli", Change: &RoleChange{Role: "operator", Before: &RoleSet{Role: "reader"}}},
		Then:    &MomentThen{Entry: then, At: 30 * min, Actor: "mallory", Action: "action.topic.delete", Target: "atelier/orders", Cluster: "atelier"},
		// A role given on the command line: nothing says that who entered gave it.
		Links: []MomentLink{{From: "entered", To: "gives", Link: "time"}, {From: "gives", To: "then", Link: "established"}},
	}
	if !reflect.DeepEqual(*got, want) {
		a, _ := json.Marshal(got)
		b, _ := json.Marshal(want)
		t.Errorf("got  %s\nwant %s", a, b)
	}
}

func TestAuditMomentNewAccount(t *testing.T) {
	var l momentLog
	in := l.put(0, "eve", "login", "", "")
	l.put(5, "eve", "user.role", "eve2", `{"role":"reader","clusters":{"atelier":"operator","quai":"operator"},"before":{"role":"reader","clusters":{"atelier":"operator"}}}`)
	then := l.put(10, "eve2", "action.topic.delete", "atelier/orders", "")
	l.off(then)
	l.put(200, "eve", "login", "", "") // the same account again: one moment
	got := auditMoment(l.entries, newOnly("eve"), true)
	if got == nil || got.Entered.Entry != in || !got.New || got.Others != 0 || got.Then.Entry != then {
		t.Fatalf("got %+v", got)
	}
	// Who entered gave the right; it was operator on the cluster already.
	if want := []MomentLink{{"entered", "gives", "established"}, {"gives", "then", "time"}}; !reflect.DeepEqual(got.Links, want) {
		t.Errorf("links %+v", got.Links)
	}
}

func TestAuditMomentNewestAndOthers(t *testing.T) {
	var l momentLog
	l.put(0, "eve", "login", "", "")
	l.put(90, "zoe", "login", "", "")
	got := auditMoment(l.entries, newOnly("eve", "zoe"), true)
	if got == nil || got.Actor != "zoe" || got.Others != 1 || got.Gives != nil || got.Then != nil || len(got.Links) != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestAuditMomentWithoutLogins(t *testing.T) {
	var l momentLog
	first := l.put(0, "eve", "action.topic.delete", "atelier/orders", "")
	l.put(1, "eve", "action.topic.delete", "atelier/billing", "")
	l.put(2, "cli", "user.add", "bob", "")
	got := auditMoment(l.entries, newOnly("eve", "cli"), false)
	if got == nil || got.Entered != nil || got.Then.Entry != first || got.Actor != "eve" || !got.New || got.Others != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestAuditMomentNothing(t *testing.T) {
	var l momentLog
	l.put(0, "bob", "login.failure", "10.0.0.1", "")
	l.put(1, "bob", "login.failure", "10.0.0.1", "")
	l.put(2, "bob", "login", "", "")                  // two refusals only
	l.put(10, "ann", "login.failure", "10.0.0.2", "") // three, then in too late
	l.put(11, "ann", "login.failure", "10.0.0.2", "")
	l.put(12, "ann", "login.failure", "10.0.0.2", "")
	l.put(40, "ann", "login", "", "")
	l.put(41, "cli", "user.role", "bob", operatorGiven)
	for _, logins := range []bool{true, false} {
		if got := auditMoment(l.entries, newOnly(), logins); got != nil {
			t.Errorf("logins %v: %+v", logins, got)
		}
	}
}

// A window with the three: the chain goes first though it is the oldest, then refusals and a right, the arrival alone last.
func TestAuditMomentRank(t *testing.T) {
	var all []store.AuditEntry
	off := true
	at := int64(1_700_000_000_000)
	put := func(min int64, actor, action, target, details string) {
		e := store.AuditEntry{ID: int64(len(all) + 1), Ts: at + min*60_000, Actor: actor, Action: action, Target: target, Details: []byte(details)}
		if action == "action.topic.delete" {
			e.Off = &off
		}
		all = append(all, e)
	}
	enter := func(min int64, who string) {
		for i := range 3 {
			put(min+int64(i), who, "login.failure", "10.0.0.9", "{}")
		}
		put(min+3, who, "login", "", "{}")
	}
	isNew := func(who string) bool { return who == "newcomer" }
	enter(0, "chain")
	put(10, "cli", "user.role", "mallory", operatorGiven)
	put(20, "mallory", "action.topic.delete", "a/orders", "{}")
	enter(100, "given")
	put(110, "cli", "user.role", "eve", operatorGiven)
	put(200, "newcomer", "login", "", "{}")
	if m := auditMoment(all, isNew, true); m == nil || m.Actor != "chain" || m.Then == nil || m.Others != 2 {
		t.Errorf("chain: %+v", m)
	}
	if m := auditMoment(all[6:], isNew, true); m == nil || m.Actor != "given" || m.Others != 1 {
		t.Errorf("refusals and a right: %+v", m)
	}
	if m := auditMoment(all[len(all)-1:], isNew, true); m == nil || m.Actor != "newcomer" {
		t.Errorf("arrival alone: %+v", m)
	}
}
