package clusters

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/store"
)

// Every kind of action of a cluster has the line of what it is done to, however it ended.
func TestGestureLine(t *testing.T) {
	want := map[string][]string{
		"topics": {actTopicCreate, actTopicConfig, actTopicPartitions, actTopicDelete, actTopicPurge, actTopicCopy, actTopicReplay, actProduce},
		"groups": {actOffsetsReset, actOffsetsAlign, actOffsetsDelete, actOffsetsClean, actOffsetsRestore, actOffsetsTransfer, actOffsetsSkip,
			actGroupDelete, actGroupRemoveMember},
		"brokers": {actMove, actDrain, actReplication, actLeaders, actRebalance, actUndo, actCancel, actRetry, actUnthrottle},
		"access":  {actACLCreate, actACLDelete, actSCRAMUpsert, actSCRAMDelete, actQuotaSet, actQuotaDelete},
		"schemas": {actSchemaCompat, actSchemaRegister, actSchemaDelete},
		"connect": {actConnectorPause, actConnectorResume, actConnectorRestart, actTaskRestart, actConnectorCreate, actConnectorConfig,
			actConnectorDelete, actConnectorStop, actConnectorOffsets, actConnectorBulk, actConnectorLog},
	}
	for line, kinds := range want {
		for _, kind := range kinds {
			for _, prefix := range []string{"action.", "action.started.", "action.failed.", "action.partial."} {
				if got := gestureLine(store.AuditEntry{Action: prefix + kind}); got != line {
					t.Errorf("%s%s: line %s, want %s", prefix, kind, got, line)
				}
			}
		}
	}
	for action, line := range map[string]string{"login.failure": lineOwn, "settings.change": lineOwn, "alert.taken": "alerts", "catalog.set": "topics"} {
		if got := gestureLine(store.AuditEntry{Action: action}); got != line {
			t.Errorf("%s: line %s, want %s", action, got, line)
		}
	}
	denied := store.AuditEntry{Action: "auth.denied", Details: json.RawMessage(`{"route":"POST /api/v1/clusters/{id}/groups/{name}"}`)}
	if got := gestureLine(denied); got != "groups" {
		t.Errorf("refusal: line %s", got)
	}
	for _, k := range lanesKinds {
		if changeLines[k.name] == "" {
			t.Errorf("no line for the changes of %s", k.name)
		}
	}
}

// The route lines up the journal of the cluster by actor or by object for its operators, and tells a reader nothing.
func TestChronicleGesturesRoute(t *testing.T) {
	r := sharedRolesRig(t)
	alice, bob := r.must("alice", ldaptest.AlicePassword), r.must("bob", ldaptest.BobPassword)
	now := r.clk.Now().UnixMilli()
	for _, e := range []struct{ actor, action, target, details string }{
		{"carol", "action.topic.config", "e/orders", `{}`},
		{"carol", "action.failed.offsets.reset", "e/billing", `{"error":"boom"}`},
		{"dave", "auth.denied", "e/orders", `{"route":"/api/v1/clusters/{id}/topics/{name}"}`},
		{"koncierge", "action.placement.move", "e/orders", `{}`},
		{"mallory", "action.topic.config", "elsewhere/orders", `{}`},
	} {
		if _, err := r.st.Meta.Exec(`INSERT INTO audit(ts, actor, action, target, details) VALUES (?, ?, ?, ?, ?)`, now-1000, e.actor, e.action, e.target, e.details); err != nil {
			t.Fatal(err)
		}
	}
	r.clk.Advance(time.Minute)
	get := func(query string) gestureRowsAnswer {
		status, out := alice.do("GET", "/api/v1/clusters/e/chronicle/gestures"+query, nil)
		var a gestureRowsAnswer
		if err := json.Unmarshal([]byte(out), &a); err != nil || status != 200 || strings.Contains(out, "mallory") {
			t.Fatalf("%s: %d %s", query, status, out)
		}
		return a
	}
	keys := func(a gestureRowsAnswer) (out []string) {
		for _, row := range a.Rows {
			if row.Key != rowOutside {
				out = append(out, fmt.Sprintf("%s:%s:%d", row.Key, row.Kind, row.Total))
			}
		}
		return out
	}
	a := get("?show=actions&actor=carol")
	if got := fmt.Sprint(keys(a)); got != "[carol:person:2]" || a.Natures["failed"] != 1 || a.Natures["gesture"] != 1 || len(a.Rows[0].Items) != 2 {
		t.Errorf("one actor: %s %+v", got, a)
	}
	a = get("?rows=1")
	if a.Rows[0].Key != "dave" || a.Rows[0].Denied != 1 || a.Rest == nil || a.People < 3 {
		t.Errorf("refusals first: %+v", a)
	}
	got := strings.Join(keys(get("?by=object&show=denied")), " ") + " " + strings.Join(keys(get("?by=object&actor=carol")), " ")
	if got != "topics::1 groups::1 topics::1" {
		t.Errorf("by object: %q", got)
	}
	for path, want := range map[string]int{"e": 403, "nowhere": 404} {
		if status, out := bob.do("GET", "/api/v1/clusters/"+path+"/chronicle/gestures", nil); status != want || strings.Contains(out, "carol") {
			t.Errorf("reader on %s: %d %s", path, status, out)
		}
	}
}

// The entry chosen is listed even in a line cut to its refusals, and its line is not left to the rest.
func TestChronicleGesturesKeep(t *testing.T) {
	r := sharedRolesRig(t)
	alice := r.must("alice", ldaptest.AlicePassword)
	now := r.clk.Now().UnixMilli()
	add := func(actor string) int64 {
		res, err := r.st.Meta.Exec(`INSERT INTO audit(ts, actor, action, target, details) VALUES (?, ?, 'action.topic.config', 'e/orders', '{}')`, now-1000, actor)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		return id
	}
	first := add("zoe")
	for range 30 {
		add("carol")
	}
	old := add("carol")
	for range gestureRowMost {
		add("carol")
	}
	r.clk.Advance(time.Minute)
	for _, keep := range []int64{first, old} {
		_, out := alice.do("GET", fmt.Sprintf("/api/v1/clusters/e/chronicle/gestures?rows=1&keep=%d", keep), nil)
		var a gestureRowsAnswer
		if err := json.Unmarshal([]byte(out), &a); err != nil || len(a.Rows) != 1 {
			t.Fatalf("%v %s", err, out)
		}
		if !slices.ContainsFunc(a.Rows[0].Items, func(l lanesGesture) bool { return l.ID == keep }) {
			t.Errorf("keep=%d: not listed in %s", keep, a.Rows[0].Key)
		}
	}
}
