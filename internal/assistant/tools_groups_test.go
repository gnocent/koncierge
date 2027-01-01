package assistant

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"koncierge/internal/diag"
)

func groupBody(extra map[string]any) map[string]any {
	body := map[string]any{"at": t0.UnixMilli()}
	for k, v := range extra {
		body[k] = v
	}
	return map[string]any{"/clusters/c/groups/g": body}
}

// What each member reads, what waits for it and how late it is are those of the API, unknown left out rather than 0; a
// balanced load still counts the members that fall behind.
func TestGroupDetailSaysWhatEachMemberReads(t *testing.T) {
	m := runFake(t, groupBody(map[string]any{
		"group": map[string]any{"members": []any{map[string]any{"id": "m-1"}, map[string]any{"id": "m-2"}}},
		"balance": map[string]any{"state": "balanced", "behind": 1, "members": []any{
			map[string]any{"id": "m-1", "rate": 2.73, "read": 1.33, "lag": 500, "behind_ms": 90000},
			map[string]any{"id": "m-2", "rate": 2.7, "read": nil, "lag": nil, "behind_ms": nil}}},
	}), "group_detail", `{"cluster":"c","group":"g"}`)
	if lb := m["load_balance"].(map[string]any); lb["members_behind"] != 1.0 {
		t.Errorf("load_balance: %v", lb)
	}
	ms := m["members"].([]any)
	one, two := ms[0].(map[string]any), ms[1].(map[string]any)
	if one["read_msg_s"] != 1.3 || one["to_read_msg_s"] != 2.7 || one["lag"] != 500.0 || one["behind_s"] != 90.0 {
		t.Errorf("first member: %v", one)
	}
	for _, k := range []string{"read_msg_s", "lag", "behind_s"} {
		if _, ok := two[k]; ok {
			t.Errorf("%s of a member not measured: %v", k, two[k])
		}
	}
}

// The verdict of the consumer group is said, with the rebalances of the hour; a count cut at its ceiling says "at least".
func TestGroupDetailSaysAnUnsettledGroupAndItsRebalances(t *testing.T) {
	bodies := groupBody(map[string]any{"summary": map[string]any{
		"rebalances": map[string]any{"count": 200, "at_least": true, "longest_ms": 48000, "source": "stream", "over": true},
		"verdict": map[string]any{"name": "unsettled", "proofs": []any{map[string]any{"code": "rebalancing_often",
			"values": map[string]any{"count": 200, "longest_ms": 48000}, "text": "The group does not settle: 200 rebalances in the last hour."}}},
	}})
	m := runFake(t, bodies, "group_detail", `{"cluster":"c","group":"g"}`)
	rb, _ := m["rebalances"].(map[string]any)
	if rb["count"] != 200.0 || rb["at_least"] != true || rb["longest_s"] != 48.0 {
		t.Errorf("rebalances: %v", m["rebalances"])
	}
	out, _ := json.Marshal(m["verdict"])
	if !strings.Contains(string(out), `"unsettled"`) || !strings.Contains(string(out), "at least 200 rebalances") {
		t.Errorf("verdict: %s", out)
	}
	v := &apiVerdict{Proofs: []apiProof{{Code: "rebalancing_often", Values: map[string]any{"count": 200.0}}}}
	v.atLeast(&diag.RebalanceSummary{AtLeast: true})
	if fr := v.Proofs[0].french(0); !strings.Contains(fr, "au moins 200 rééquilibrages") {
		t.Errorf("fr: %s", fr)
	}
}

// The delay of a topic is the estimated age of its oldest unread message; not dated, it is left out rather than 0.
func TestGroupDetailLeavesAnUnknownDelayOut(t *testing.T) {
	m := runFake(t, groupBody(map[string]any{"readings": []any{map[string]any{"topic": "t", "lag": 5}}}), "group_detail", `{"cluster":"c","group":"g"}`)
	r := m["readings"].([]any)[0].(map[string]any)
	for _, k := range []string{"delay_s", "behind_s_at_least", "behind_s_at_most"} {
		if _, ok := r[k]; ok {
			t.Errorf("%s of a topic not dated: %v", k, r[k])
		}
	}
	if note := m["note"].(string); strings.Contains(note, "divided by the rate") || !strings.Contains(note, "estimated age of the oldest unread message") {
		t.Errorf("note: %s", note)
	}
}

func TestGroupDetailNamesTheFewPartitionsOfACrossing(t *testing.T) {
	bodies := groupBody(nil)
	bodies["/clusters/c/groups/g/topics/t"] = map[string]any{"verdict": map[string]any{"kind": "few", "partitions": []int{0, 4, 8}, "share": 0.99, "host": "10.0.0.1"}}
	m := runFake(t, bodies, "group_detail", `{"cluster":"c","group":"g","topic":"t"}`)
	v := m["crossing"].(map[string]any)["verdict"].(map[string]any)
	if v["share_of_lag"] != 0.99 || v["host"] != "10.0.0.1" || !strings.Contains(v["note"].(string), "kind few") {
		t.Errorf("verdict: %v", v)
	}
}

// Each position says where it stands, the end of the log, what it reads and what is produced, left out when not measured.
func TestGroupDetailSaysThePositionOfEachPartition(t *testing.T) {
	m := runFake(t, groupBody(map[string]any{"positions": []any{
		map[string]any{"topic": "t", "partition": 0, "commit": 0, "end": 90, "lag": 90, "rate": 1.33, "produced": 2.73, "member": "m-1"},
		map[string]any{"topic": "t", "partition": 1, "lag": 4}}}), "group_detail", `{"cluster":"c","group":"g"}`)
	ps := m["partitions_most_behind"].([]any)
	one, two := ps[0].(map[string]any), ps[1].(map[string]any)
	if one["commit"] != 0.0 || one["end"] != 90.0 || one["rate"] != 1.3 || one["produced"] != 2.7 {
		t.Errorf("first: %v", one)
	}
	for _, k := range []string{"commit", "end", "rate", "produced"} {
		if _, ok := two[k]; ok {
			t.Errorf("%s not measured: %v", k, two[k])
		}
	}
}

// What the page of a consumer group late on one machine says: the late partitions of each value of an axis, the reading
// across racks, the bytes and the messages deleted before they were read, all as the route serves them.
func TestGroupDetailSaysLateByAxisCrossRackBytesAndLost(t *testing.T) {
	m := runFake(t, groupBody(map[string]any{
		"summary": map[string]any{"read_bytes": 1234.6, "lag_bytes": 5000000, "bytes_partial": true, "lost": 40},
		"axes": map[string]any{"cross_rack": map[string]any{"count": 8, "known": 12}, "axes": []any{
			map[string]any{"axis": "host", "values": []any{
				map[string]any{"key": "10.0.0.1", "partitions": 4, "late": 3, "beyond": 1, "behind": 420500},
				map[string]any{"key": "10.0.0.2", "partitions": 4, "late": 0, "beyond": 0, "behind": 0},
				map[string]any{"key": "10.0.0.3", "partitions": 4}}}}},
		"positions": []any{
			map[string]any{"topic": "t", "partition": 0, "lag": 90, "lost": 40},
			map[string]any{"topic": "t", "partition": 1, "lag": 4, "lost": 0}},
	}), "group_detail", `{"cluster":"c","group":"g"}`)
	ax := m["late_by_axis"].([]any)[0].(map[string]any)
	vs := ax["values"].([]any)
	one, two, three := vs[0].(map[string]any), vs[1].(map[string]any), vs[2].(map[string]any)
	if ax["axis"] != "host" || one["value"] != "10.0.0.1" || one["partitions"] != 4.0 || one["late"] != 3.0 || one["beyond"] != 1.0 || one["behind_s"] != 420.5 {
		t.Errorf("late machine: %v", ax)
	}
	if two["late"] != 0.0 || two["behind_s"] != 0.0 {
		t.Errorf("machine up to date: %v", two)
	}
	for _, k := range []string{"late", "beyond", "behind_s"} {
		if _, ok := three[k]; ok {
			t.Errorf("%s of a machine not dated: %v", k, three[k])
		}
	}
	if _, ok := ax["values_cut"]; ok {
		t.Errorf("nothing cut: %v", ax)
	}
	if x := m["cross_rack"].(map[string]any); x["count"] != 8.0 || x["known"] != 12.0 {
		t.Errorf("cross_rack: %v", x)
	}
	if m["read_bytes_s"] != 1235.0 || m["lag_bytes"] != 5000000.0 || m["bytes_partial"] != true || m["lost"] != 40.0 {
		t.Errorf("bytes and lost: %v %v %v %v", m["read_bytes_s"], m["lag_bytes"], m["bytes_partial"], m["lost"])
	}
	ps := m["partitions_most_behind"].([]any)
	if ps[0].(map[string]any)["lost"] != 40.0 {
		t.Errorf("lost of a partition: %v", ps[0])
	}
	if _, ok := ps[1].(map[string]any)["lost"]; ok {
		t.Errorf("nothing lost: %v", ps[1])
	}
}

// An axis of more values than the ceiling keeps the first ones as served and counts the others; with every axis full of
// long names, the answer still fits.
func TestGroupDetailCutsTheValuesOfALongAxis(t *testing.T) {
	long := strings.Repeat("x", 150)
	body := func(name string) map[string]any {
		var axes []any
		for _, a := range diag.ConcentrationAxes {
			var vs []any
			for i := range 2000 {
				vs = append(vs, map[string]any{"key": fmt.Sprintf("%s-%04d", name, i), "partitions": 1, "late": 1, "beyond": 1, "behind": 400000})
			}
			axes = append(axes, map[string]any{"axis": a, "values": vs})
		}
		return groupBody(map[string]any{"axes": map[string]any{"axes": axes}})
	}
	for _, c := range []struct {
		name string
		full bool
	}{{"v", true}, {long, false}} {
		m := runFake(t, body(c.name), "group_detail", `{"cluster":"c","group":"g"}`) // runFake fails past MaxResult
		for _, a := range m["late_by_axis"].([]any) {
			ax := a.(map[string]any)
			vs := ax["values"].([]any)
			if c.full && len(vs) != maxAxisValues || !c.full && len(vs) >= maxAxisValues || ax["values_cut"] != float64(2000-len(vs)) {
				t.Fatalf("%.10s: %d values, cut %v", c.name, len(vs), ax["values_cut"])
			}
			if len(vs) > 0 && vs[0].(map[string]any)["value"] != c.name+"-0000" {
				t.Errorf("order: %v", vs[0])
			}
		}
	}
}

// A consumer group whose bytes are not known, at a date for instance: absent, never 0.
func TestGroupDetailLeavesUnknownBytesOut(t *testing.T) {
	m := runFake(t, groupBody(map[string]any{
		"summary":   map[string]any{"lag": 5},
		"axes":      map[string]any{"axes": []any{map[string]any{"axis": "topic", "values": []any{map[string]any{"key": "t", "partitions": 1}}}}},
		"positions": []any{map[string]any{"topic": "t", "partition": 0, "lag": 5}},
	}), "group_detail", `{"cluster":"c","group":"g"}`)
	for _, k := range []string{"read_bytes_s", "lag_bytes", "bytes_partial", "lost", "cross_rack", "late_by_axis"} {
		if _, ok := m[k]; ok {
			t.Errorf("%s not known: %v", k, m[k])
		}
	}
}

// Kafka gives no protocol outside the state Stable: a group that rebalances without one is not said to stop everyone nor
// to move partitions without it; a cooperative assignor or the protocol of KIP-848 says it moves them; an eager one, that it stops.
func TestDiagnoseGroupSaysWhetherARebalanceStopsOnlyWhenItKnows(t *testing.T) {
	say := func(summary map[string]any) string {
		summary["state"], summary["members"] = "PreparingRebalance", 2
		bodies := groupBody(map[string]any{"summary": summary})
		bodies["/clusters/c/issues"] = map[string]any{"items": []any{}}
		out, _ := json.Marshal(runFake(t, bodies, "diagnose_group", `{"cluster":"c","group":"g"}`))
		return string(out)
	}
	if s := say(map[string]any{}); strings.Contains(s, "without stopping everyone") || strings.Contains(s, "reads nothing") || !strings.Contains(s, "changes of state or members") {
		t.Errorf("unknown assignor: %s", s)
	}
	if s := say(map[string]any{"protocol": "cooperative-sticky"}); !strings.Contains(s, "without stopping everyone") {
		t.Errorf("cooperative: %s", s)
	}
	if s := say(map[string]any{"type": "consumer"}); !strings.Contains(s, "without stopping everyone") {
		t.Errorf("KIP-848: %s", s)
	}
	if s := say(map[string]any{"stops": true, "protocol": "range"}); !strings.Contains(s, "reads nothing") {
		t.Errorf("eager: %s", s)
	}
}

// At a past date a group of more partitions than the reading takes has the most behind read: the answer says how many of how
// many, and that what is said of speeds holds for those.
func TestGroupDetailSaysHowManyPositionsWereReadAtAPastDate(t *testing.T) {
	m := runFake(t, groupBody(map[string]any{
		"summary":         map[string]any{"positions_read": 2000},
		"positions_total": 3400,
		"positions":       []any{map[string]any{"topic": "t", "partition": 0, "lag": 4}}}), "group_detail", `{"cluster":"c","group":"g"}`)
	if m["positions_read"] != 2000.0 || m["positions_total"] != 3400.0 {
		t.Errorf("positions_read %v of %v, want 2000 of 3400", m["positions_read"], m["positions_total"])
	}
	if note := fmt.Sprint(m["note"]); !strings.Contains(note, "2000 of the group's 3400") {
		t.Errorf("note without the count: %s", note)
	}
	if m := runFake(t, groupBody(map[string]any{"positions_total": 3400}), "group_detail", `{"cluster":"c","group":"g"}`); m["positions_read"] != nil {
		t.Errorf("positions_read %v said though the route does not", m["positions_read"])
	}
}
