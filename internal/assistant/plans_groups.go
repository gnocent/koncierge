package assistant

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"koncierge/internal/offsets"
)

// The plans on the consumer groups of lot B2a: the model prepares a jump or a relative reset through the
// preview of the API, and the person confirms from the page of the group, as for every plan. None is run here.

// resetPartsOf reads the list `parts` of a call: each {topic, partitions}. Nil when it is absent.
func resetPartsOf(a args) []map[string]any {
	list, _ := a["parts"].([]any)
	var out []map[string]any
	for _, v := range list {
		m, ok := v.(map[string]any)
		if !ok {
			continue
		}
		topic, _ := m["topic"].(string)
		var ids []int
		for _, p := range anyList(m["partitions"]) {
			if f, ok := p.(float64); ok {
				ids = append(ids, int(f))
			}
		}
		slices.Sort(ids)
		out = append(out, map[string]any{"topic": topic, "partitions": slices.Compact(ids)})
	}
	return out
}

func anyList(v any) []any {
	l, _ := v.([]any)
	return l
}

// positionsOf reads the list `positions` of a call: each {topic, partition, offset}, whole numbers.
func positionsOf(a args) ([]map[string]any, error) {
	list, present := a["positions"].([]any)
	if !present {
		return nil, nil
	}
	out := make([]map[string]any, 0, len(list))
	for _, v := range list {
		m, ok := v.(map[string]any)
		topic, _ := m["topic"].(string)
		part, okP := m["partition"].(float64)
		off, okO := m["offset"].(float64)
		if !ok || topic == "" || !okP || !okO || part != float64(int32(part)) || off != float64(int64(off)) {
			return nil, fmt.Errorf("positions: each one is {topic, partition, offset}, whole numbers")
		}
		out = append(out, map[string]any{"topic": topic, "partition": int32(part), "offset": int64(off)})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("positions is empty: leave it out, or give the positions")
	}
	return out, nil
}

// planGroupSkip prepares an offsets.skip of a group, on the partitions of one topic.
func planGroupSkip(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	group, topic := a.str("group"), a.str("topic")
	parts := ints(a, "partitions")
	count, hasCount := a.num("count")
	upTo, hasUpTo := a.num("up_to_offset")
	switch {
	case group == "" || topic == "" || len(parts) == 0:
		return nil, fmt.Errorf("group, topic and partitions are required")
	case hasCount == hasUpTo:
		return nil, fmt.Errorf("give one of count and up_to_offset")
	case hasUpTo && len(parts) > 1:
		// The message up to which it jumps is one message of one partition; the page opens the jump of several partitions with a count.
		return nil, fmt.Errorf("up_to_offset is for one partition: name it alone, or give a count for several partitions of the topic")
	}
	body := map[string]any{"kind": "offsets.skip", "group": group, "parts": []map[string]any{{"topic": topic, "partitions": parts}}}
	if hasCount {
		if count < 1 || count != float64(int64(count)) {
			return nil, fmt.Errorf("count is a whole number of messages, 1 or more")
		}
		body["to"] = fmt.Sprintf("shift:+%d", int64(count))
	} else {
		if len(parts) != 1 {
			return nil, fmt.Errorf("up_to_offset is for one partition: name it alone")
		}
		if upTo < 0 || upTo != float64(int64(upTo)) {
			return nil, fmt.Errorf("up_to_offset is the offset of a message, 0 or more")
		}
		body["to"] = "positions"
		body["positions"] = []map[string]any{{"topic": topic, "partition": int32(parts[0]), "offset": int64(upTo)}}
	}
	return x.prepare(id, body, "/c/"+esc(id)+"/g/"+esc(group))
}

// The machine and the new group of lot B2b: plan_offsets_reset resolves them as the web does, so that what the model prepares is
// the same call to the preview of the API, with the same positions.

// hostParts gives the partitions that the machine `host` reads (topics mixed), from the last assignment known of the group (the one in
// force, else the last capture with members, dated): the answer says when it was, and the tool says why it cannot when it is unknown.
func hostParts(x *exec, id, group, host string) ([]map[string]any, int64, error) {
	var as struct {
		Known  bool   `json:"known"`
		Reason string `json:"reason"`
		At     int64  `json:"at"`
		Hosts  []struct {
			Host  string `json:"host"`
			Parts []struct {
				Topic      string  `json:"topic"`
				Partitions []int32 `json:"partitions"`
			} `json:"parts"`
		} `json:"hosts"`
	}
	if err := x.get("/clusters/"+esc(id)+"/groups/"+esc(group)+"/assignment", nil, &as); err != nil {
		return nil, 0, err
	}
	if !as.Known {
		return nil, 0, fmt.Errorf("the assignment of %s is not known (%s): no scope by machine; name the partitions with parts", group, as.Reason)
	}
	var known []string
	for _, h := range as.Hosts {
		known = append(known, h.Host)
		if h.Host != host {
			continue
		}
		var out []map[string]any
		for _, p := range h.Parts {
			ids := make([]any, len(p.Partitions)) // as a call writes them, which resetPartsOf reads
			for i, id := range p.Partitions {
				ids[i] = float64(id)
			}
			out = append(out, map[string]any{"topic": p.Topic, "partitions": ids})
		}
		return out, as.At, nil
	}
	return nil, 0, fmt.Errorf("no machine %q in the assignment of %s (machines: %s)", host, group, strings.Join(known, ", "))
}

// freshPositions gives the positions a new group starts from, by the start that the call names: positions (as given), start or end of
// the log of each topic (the extent that the collection holds), or at (a date, which the preview of the API resolves; it is never run).
func freshPositions(x *exec, a args, id string, topics []string, given []map[string]any) ([]map[string]any, error) {
	start := a.str("start")
	switch start {
	case "positions":
		if len(given) == 0 {
			return nil, fmt.Errorf("start positions needs positions")
		}
		return given, nil
	case "start", "end":
		var out []map[string]any
		for _, t := range topics {
			var lg struct {
				Partitions []struct {
					Partition int32  `json:"partition"`
					Start     *int64 `json:"start"`
					End       *int64 `json:"end"`
				} `json:"partitions"`
			}
			if err := x.get("/clusters/"+esc(id)+"/topics/"+esc(t)+"/log", nil, &lg); err != nil {
				return nil, err
			}
			for _, p := range lg.Partitions {
				at := p.Start
				if start == "end" {
					at = p.End
				}
				if at == nil {
					return nil, fmt.Errorf("the %s of %s/%d is not known: the collection has not read it", start, t, p.Partition)
				}
				out = append(out, map[string]any{"topic": t, "partition": p.Partition, "offset": *at})
			}
		}
		return out, nil
	case "at":
		ms, err := x.when(a, "at")
		if err != nil {
			return nil, fmt.Errorf("at: a date (RFC 3339 with its offset, or -2h)")
		}
		var plan struct {
			Changes []struct {
				Topic     string `json:"topic"`
				Partition int32  `json:"partition"`
				New       int64  `json:"new"`
			} `json:"changes"`
			ChangesTotal int `json:"changes_total"`
			Blockers     []struct {
				Code   string `json:"code"`
				Detail string `json:"detail"`
			} `json:"blockers"`
		}
		body := map[string]any{"kind": "offsets.reset", "group": a.str("group"), "fresh": true, "topics": topics, "to": fmt.Sprintf("date:%d", ms)}
		if err := x.call("POST", "/clusters/"+esc(id)+"/actions/plan", nil, body, &plan); err != nil {
			return nil, err
		}
		// A date that does not give a position to every partition of the topics is not a start: the partitions left out are named.
		for _, bl := range plan.Blockers {
			switch bl.Code {
			case "offsets_unread", "fresh_date_unresolved":
				return nil, fmt.Errorf("the date does not resolve every partition of the topics (%s: %s): nothing is prepared, try again in a moment or start from start, end or positions", bl.Code, bl.Detail)
			}
		}
		if plan.ChangesTotal > len(plan.Changes) {
			return nil, fmt.Errorf("the date resolves %d positions, more than the preview lists (%d): name fewer topics", plan.ChangesTotal, len(plan.Changes))
		}
		var out []map[string]any
		for _, ch := range plan.Changes {
			out = append(out, map[string]any{"topic": ch.Topic, "partition": ch.Partition, "offset": ch.New})
		}
		return out, nil
	}
	return nil, fmt.Errorf("start is one of positions, start, end, at")
}

// resetCSV is the file of a plan of a reset: offsets.ResetFile, the same rule as the file of the screen (a line for every partition of the
// topics of the plan, the position of the plan for those it moves and the one the group holds for the others). A plan that the preview cuts
// (1,000 lines), that erases positions, or that leaves a partition with no position is not a file: the reason is told.
func resetCSV(x *exec, id string, body map[string]any) (string, string) {
	var plan struct {
		Changes []struct {
			Topic     string `json:"topic"`
			Partition int32  `json:"partition"`
			New       int64  `json:"new"`
		} `json:"changes"`
		ChangesTotal int `json:"changes_total"`
	}
	if err := x.call("POST", "/clusters/"+esc(id)+"/actions/plan", nil, body, &plan); err != nil {
		return "", err.Error()
	}
	if plan.ChangesTotal > len(plan.Changes) {
		return "", fmt.Sprintf("the plan is cut at %d lines of %d: a file is made of the whole plan", len(plan.Changes), plan.ChangesTotal)
	}
	var group struct {
		Positions []struct {
			Topic     string `json:"topic"`
			Partition int32  `json:"partition"`
			Commit    *int64 `json:"commit"`
		} `json:"positions"`
		PositionsTotal int `json:"positions_total"`
	}
	if err := x.get("/clusters/"+esc(id)+"/groups/"+esc(fmt.Sprint(body["group"])), nil, &group); err != nil {
		return "", err.Error()
	}
	if len(group.Positions) < group.PositionsTotal {
		return "", fmt.Sprintf("the consumer group holds %d positions, too many to be read at once: the file would not hold them all", group.PositionsTotal)
	}
	var moves []offsets.Change
	var topics []string
	for _, ch := range plan.Changes {
		moves = append(moves, offsets.Change{Topic: ch.Topic, Partition: ch.Partition, New: ch.New})
		if !slices.Contains(topics, ch.Topic) {
			topics = append(topics, ch.Topic)
		}
	}
	// Every partition of the topics of the plan, as the topic lists them.
	partitions := map[string][]int32{}
	for _, topic := range topics {
		var tp struct {
			Partitions []struct {
				ID int32 `json:"id"`
			} `json:"partitions"`
		}
		if err := x.get("/clusters/"+esc(id)+"/topics/"+esc(topic), nil, &tp); err != nil {
			return "", err.Error()
		}
		for _, p := range tp.Partitions {
			partitions[topic] = append(partitions[topic], p.ID)
		}
	}
	current := map[string]map[int32]int64{}
	for _, p := range group.Positions {
		if p.Commit != nil && slices.Contains(topics, p.Topic) {
			if current[p.Topic] == nil {
				current[p.Topic] = map[int32]int64{}
			}
			current[p.Topic][p.Partition] = *p.Commit
		}
	}
	file, err := offsets.ResetFile(topics, partitions, moves, current)
	if err != nil {
		return "", err.Error()
	}
	return file, ""
}

// planGroupDelete prepares group.delete: the preview lists the positions erased and what an application would meet; the person types the
// name of the group on the page. Nothing runs.
func planGroupDelete(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	group := a.str("group")
	if group == "" {
		return nil, fmt.Errorf("group is required")
	}
	return x.prepare(id, map[string]any{"kind": "group.delete", "group": group}, "/c/"+esc(id)+"/g/"+esc(group))
}

// planGroupRemoveMember prepares group.remove_member of a static member, named by its instance: the tool reads the identifier of the
// member that holds it now (the preview sends it, and Kafka refuses a member that came back under another one).
func planGroupRemoveMember(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	group, instance := a.str("group"), a.str("instance_id")
	if group == "" || instance == "" {
		return nil, fmt.Errorf("group and instance_id are required: the static identity (group.instance.id) of the member, as group_detail lists it")
	}
	var g struct {
		Group struct {
			Members []struct {
				ID         string `json:"id"`
				InstanceID string `json:"instance_id"`
			} `json:"members"`
		} `json:"group"`
	}
	if err := x.get("/clusters/"+esc(id)+"/groups/"+esc(group), nil, &g); err != nil {
		return nil, err
	}
	member := ""
	for _, m := range g.Group.Members {
		if m.InstanceID == instance {
			member = m.ID
		}
	}
	if member == "" {
		// The preview of the API says it the same way, and the person reads the same blocker.
		return map[string]any{"kind": "group.remove_member", "target": group + "/" + instance, "blockers": []map[string]string{{"code": "member_unknown", "detail": instance}},
			"note": "No member of this consumer group holds this instance now: nothing is prepared. group_detail lists the members with their instance."}, nil
	}
	body := map[string]any{"kind": "group.remove_member", "group": group, "member": member, "instance": instance}
	return x.prepare(id, body, "/c/"+esc(id)+"/g/"+esc(group))
}

// planOffsetsRestore prepares offsets.restore of an entry of the journal (a reset, a jump, a deletion of offsets, or the deletion of a group:
// the group is then made again at the positions of the entry).
func planOffsetsRestore(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	n, ok := a.num("audit_id")
	if !ok || n < 1 || n != float64(int64(n)) {
		return nil, fmt.Errorf("audit_id is the number of the entry of the journal to restore")
	}
	out, err := x.prepare(id, map[string]any{"kind": "offsets.restore", "audit_id": int64(n)}, "/c/"+esc(id)+"/journal")
	var af *apiFailure
	if errors.As(err, &af) && (af.code == "bad_request" || af.code == "not_found") {
		// An entry that is no gesture on positions is a blocker like the others, not a failure of the tool.
		return map[string]any{"kind": "offsets.restore", "target": fmt.Sprintf("journal:%d", int64(n)), "blockers": []map[string]string{{"code": "not_restorable", "detail": err.Error()}},
			"note": "Nothing is prepared: this entry of the journal does not hold positions that can be put back."}, nil
	}
	return out, err
}
