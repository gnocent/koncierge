package assistant

import (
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
