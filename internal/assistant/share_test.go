package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// shareBodies are the answers of an API for a share group: no commit, so positions without a member
// named, and a lag that the broker counts.
func shareBodies(verdict map[string]any, members int, lag any, unreadable string) map[string]any {
	summary := map[string]any{"state": "Empty", "type": "share", "members": members, "verdict": verdict}
	if lag != nil {
		summary["lag"] = lag
	}
	if unreadable != "" {
		summary["lag_unreadable"] = unreadable
	}
	return map[string]any{
		"/clusters/c/groups/g": map[string]any{"at": t0.UnixMilli(), "summary": summary,
			"positions": []any{
				map[string]any{"topic": "a", "partition": 0, "lag": 300, "start_offset": 0, "members": members},
				map[string]any{"topic": "a", "partition": 1, "lag": 0, "start_offset": 0, "members": members},
				map[string]any{"topic": "a", "partition": 2, "lag": 0, "start_offset": 0, "members": members},
			}, "positions_total": 3,
			"readings": []any{map[string]any{"topic": "a", "lag": 300, "health": "bad"}}},
		"/clusters/c/topics/a": map[string]any{"summary": map[string]any{"partitions": 3, "rate": 50.0}},
		"/clusters/c/issues":   map[string]any{"items": []any{}},
	}
}

// The diagnosis of a share group says its type and proposes none of the actions on offsets: no plan
// tool on any cause, and no remedy that tells of a reset, which Koncierge does not make for it; nor
// does it call a partition that no member is named for "assigned to no member", nor a group with no
// speed of consumption "slower than the producers".
func TestDiagnoseAShareGroupProposesNoActionOnItsOffsets(t *testing.T) {
	stopped := map[string]any{"name": "stopped", "proofs": proofs(map[string]any{"code": "no_member", "values": map[string]any{"lag": 300},
		"text": "No member is connected and 300 messages wait: nothing reads, the lag can only grow."})}
	for lang, note := range map[string]string{"": "share group", "fr": "Koncierge ne remet pas à zéro un share group"} {
		d := diagnoseIn(t, shareBodies(stopped, 0, 300, ""), lang)
		if d["type"] != "share" || !strings.Contains(d["note"].(string), "This is a share group") {
			t.Errorf("%q: type %v, note %v", lang, d["type"], d["note"])
		}
		c := causeNamed(d, "stopped")
		if c == nil || c["plan_tool"] != nil || !strings.Contains(c["remedy"].(string), note) || strings.Contains(c["remedy"].(string), "reset to latest") {
			t.Errorf("%q: stopped cause %v", lang, c)
		}
		for _, name := range []string{"partitions_without_member", "slower_than_producers", "one_partition_behind"} {
			if causeNamed(d, name) != nil {
				t.Errorf("%q: %s is told of a share group", lang, name)
			}
		}
		for _, c := range d["causes"].([]any) {
			if c.(map[string]any)["plan_tool"] != nil {
				t.Errorf("%q: a plan tool on %v", lang, c)
			}
		}
	}

	// A group that is not a share one keeps the plan tool of its cause.
	bodies := shareBodies(stopped, 0, 300, "")
	bodies["/clusters/c/groups/g"].(map[string]any)["summary"].(map[string]any)["type"] = "classic"
	if c := causeNamed(diagnoseIn(t, bodies, ""), "stopped"); c == nil || c["plan_tool"] != "plan_offsets_reset" {
		t.Errorf("classic: %v", c)
	}
}

// A lag that the broker did not give is told unknown, with its cause, not as 0.
func TestDiagnoseAShareGroupWithoutItsLag(t *testing.T) {
	cause := "GROUP_AUTHORIZATION_FAILED: Group authorization failed."
	unknown := map[string]any{"name": "unknown", "proofs": proofs(map[string]any{"code": "lag_unreadable", "values": map[string]any{"cause": cause},
		"text": "The broker did not give the lag of the group (" + cause + "): whether anything waits cannot be told."})}
	bodies := shareBodies(unknown, 2, nil, cause)
	bodies["/clusters/c/groups/g"].(map[string]any)["readings"] = []any{}
	bodies["/clusters/c/groups/g"].(map[string]any)["positions"] = []any{}
	bodies["/clusters/c/groups/g"].(map[string]any)["positions_total"] = 0
	d := diagnoseIn(t, bodies, "")
	if lag, present := d["lag"]; !present || lag != nil || d["lag_unreadable"] != cause {
		t.Errorf("lag %v (%v), cause %v", d["lag"], present, d["lag_unreadable"])
	}
	if c := causeNamed(d, "lag_unreadable"); c == nil || !strings.Contains(c["evidence"].(string), cause) || c["plan_tool"] != nil {
		t.Errorf("cause: %v", c)
	}
	fr := diagnoseIn(t, bodies, "fr")
	if c := causeNamed(fr, "lag_unreadable"); c == nil || !strings.Contains(c["evidence"].(string), "Le broker n’a pas donné le retard du groupe") {
		t.Errorf("French: %v", c)
	}
}

// Members read, the lag does not grow, and a message has waited: the verdict slow is a cause, not
// "nothing abnormal", with the age said as an estimate; a retention at risk never tells to start
// consumers that run.
func TestDiagnoseAShareGroupSaysTheAgeOfItsOldestMessage(t *testing.T) {
	old := map[string]any{"name": "slow", "proofs": proofs(map[string]any{"code": "oldest_unread",
		"values": map[string]any{"topic": "a", "topics": 1, "lag": 300, "age_ms": 3060000},
		"text":   "The oldest unread message of a has waited for 51 min, with 300 messages waiting."})}
	bodies := shareBodies(old, 2, 300, "")
	bodies["/clusters/c/groups/g"].(map[string]any)["summary"].(map[string]any)["behind"] = map[string]any{"lo": 3000000, "hi": 3120000, "age": 3060000}
	d := diagnoseIn(t, bodies, "")
	if c := causeNamed(d, "share_oldest_unread"); c == nil || !strings.Contains(c["evidence"].(string), "51 min") || c["plan_tool"] != nil {
		t.Errorf("cause: %v", d["causes"])
	}
	if causeNamed(d, "nothing_abnormal") != nil || d["oldest_unread_s"] != 3060.0 || !strings.Contains(d["note"].(string), "estimate") {
		t.Errorf("causes %v, age %v, note %v", d["causes"], d["oldest_unread_s"], d["note"])
	}

	risk := map[string]any{"name": "retention", "proofs": proofs(map[string]any{"code": "retention_close",
		"values": map[string]any{"topic": "a", "topics": 1, "age_ms": 3060000, "retention_ms": 3600000, "remaining_ms": 540000, "lag": 300},
		"text":   "The oldest message not read on a will be purged soon."})}
	for lang, start := range map[string]string{"": "Acknowledge faster", "fr": "Acquitter plus vite"} {
		c := causeNamed(diagnoseIn(t, shareBodies(risk, 2, 300, ""), lang), "retention_risk")
		if c == nil || c["plan_tool"] != nil || !strings.HasPrefix(c["remedy"].(string), start) {
			t.Errorf("%q: %v", lang, c)
		}
	}
}

// group_detail gives the age of the oldest message of a share group: of the group, of its partitions live,
// and of its topics at a date, where no reading is kept.
func TestGetGroupGivesTheAgeOfAShareGroup(t *testing.T) {
	bodies := shareBodies(nil, 2, 300, "")
	g := bodies["/clusters/c/groups/g"].(map[string]any)
	g["summary"].(map[string]any)["behind"] = map[string]any{"lo": 3000000, "open": true, "age": 3000000}
	g["positions"] = []any{map[string]any{"topic": "a", "partition": 0, "lag": 300, "behind": 3000000},
		map[string]any{"topic": "a", "partition": 1, "lag": 0, "behind": 0}}
	g["readings"] = []any{}
	g["topics"] = []any{map[string]any{"topic": "a", "lag": 300, "behind": 3000000}}
	out, err := New(&fakeAPI{bodies: bodies}).Run(context.Background(), Env{Now: t0}, "group_detail", json.RawMessage(`{"cluster":"c","group":"g"}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"oldest_unread_s":3000`, `"oldest_unread_at_least":true`, `"behind_s":3000`, `"behind_s":0`,
		`"topics":[{"topic":"a","lag":300,"behind_s":3000}]`, "estimate"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("%s missing in %s", want, out)
		}
	}
}
