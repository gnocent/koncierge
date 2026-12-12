package assistant

import (
	"fmt"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// planTopicConfig prepares a topic.config of a topic through the preview of the API: the keys to set with their raw
// values, the keys whose override goes. Nothing runs; the person confirms on the page of the topic.
func planTopicConfig(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	topic := strings.TrimSpace(a.str("topic"))
	if topic == "" {
		return nil, fmt.Errorf("topic is required")
	}
	config := map[string]any{}
	set, _ := a["set"].(map[string]any)
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if strings.TrimSpace(k) == "" {
			return nil, fmt.Errorf("set: a key is empty")
		}
		switch v := set[k].(type) {
		case string:
			config[k] = v
		case bool:
			config[k] = strconv.FormatBool(v)
		case float64:
			if v != float64(int64(v)) {
				return nil, fmt.Errorf("set.%s: a number is a whole number (retention.ms in milliseconds, retention.bytes in bytes); give a text for any other value", k)
			}
			config[k] = strconv.FormatInt(int64(v), 10)
		default:
			return nil, fmt.Errorf("set.%s: a text, a whole number or a boolean", k)
		}
	}
	unset := strs(a, "unset")
	slices.Sort(unset)
	for _, k := range slices.Compact(unset) {
		if _, dup := config[k]; dup {
			return nil, fmt.Errorf("%s is in set and in unset: give one or the other", k)
		}
		config[k] = nil // the override is removed
	}
	if len(config) == 0 {
		return nil, fmt.Errorf("nothing to change: give set or unset")
	}
	return x.prepare(id, map[string]any{"kind": "topic.config", "topic": topic, "config": config}, "/c/"+esc(id)+"/t/"+esc(topic))
}

// planTopicPurge prepares the purge of a topic: up to a bound, or up to the positions of a group.
func planTopicPurge(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	topic := strings.TrimSpace(a.str("topic"))
	if topic == "" {
		return nil, fmt.Errorf("topic is required")
	}
	bounds := 0
	for _, k := range []string{"keep_last", "date", "offset", "group"} {
		if a.given(k) {
			bounds++
		}
	}
	if bounds != 1 {
		return nil, fmt.Errorf("give one bound: keep_last, date, offset or group")
	}
	body := map[string]any{"kind": "topic.purge", "topic": topic}
	if parts := ints(a, "partitions"); len(parts) > 0 {
		body["only"] = parts
	}
	switch {
	case a.given("keep_last"):
		n, err := whole(a, "keep_last")
		if err != nil || n < 0 {
			return nil, fmt.Errorf("keep_last is a whole number, 0 or more")
		}
		body["to"] = "keep:" + strconv.FormatInt(n, 10)
	case a.given("offset"):
		n, err := whole(a, "offset")
		if err != nil || n < 0 {
			return nil, fmt.Errorf("offset is a whole number, 0 or more")
		}
		body["to"] = strconv.FormatInt(n, 10)
	case a.given("date"):
		t, err := time.Parse(time.RFC3339, strings.TrimSpace(a.str("date")))
		if err != nil {
			return nil, fmt.Errorf("date: RFC 3339 with its offset, such as 2026-11-28T09:00:00+01:00")
		}
		body["to"] = "date:" + strconv.FormatInt(t.UnixMilli(), 10)
	default:
		group := strings.TrimSpace(a.str("group"))
		var cross struct {
			Positions []struct {
				Partition int32  `json:"partition"`
				Commit    *int64 `json:"commit"`
			} `json:"positions"`
		}
		if err := x.get("/clusters/"+esc(id)+"/groups/"+esc(group)+"/topics/"+esc(topic), url.Values{"limit": {"1000"}}, &cross); err != nil {
			return nil, err
		}
		only := map[int32]bool{}
		for _, p := range ints(a, "partitions") {
			only[int32(p)] = true
		}
		var positions []map[string]any
		for _, p := range cross.Positions {
			if p.Commit != nil && (len(only) == 0 || only[p.Partition]) {
				positions = append(positions, map[string]any{"topic": topic, "partition": p.Partition, "offset": *p.Commit})
			}
		}
		body["to"], body["group"], body["positions"] = "positions", group, positions
	}
	return x.prepare(id, body, "/c/"+esc(id)+"/t/"+esc(topic))
}

// planTopicPartitions prepares the addition of partitions to a topic.
func planTopicPartitions(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	topic := strings.TrimSpace(a.str("topic"))
	total, err := whole(a, "total")
	if topic == "" || err != nil || total < 1 {
		return nil, fmt.Errorf("topic and total (a whole number, the new number of partitions) are required")
	}
	return x.prepare(id, map[string]any{"kind": "topic.partitions", "topic": topic, "partitions": total}, "/c/"+esc(id)+"/t/"+esc(topic))
}

// planTopicCopy prepares the copy of a topic.
func planTopicCopy(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	source, topic := strings.TrimSpace(a.str("source")), strings.TrimSpace(a.str("topic"))
	if source == "" || topic == "" {
		return nil, fmt.Errorf("source and topic are required")
	}
	body := map[string]any{"kind": "topic.copy", "source": source, "topic": topic}
	if a.given("partitions") {
		n, err := whole(a, "partitions")
		if err != nil || n < 1 {
			return nil, fmt.Errorf("partitions is a whole number, 1 or more")
		}
		body["partitions"] = n
	}
	if a.given("replication") {
		n, err := whole(a, "replication")
		if err != nil || n < 1 {
			return nil, fmt.Errorf("replication is a whole number, 1 or more")
		}
		body["replication"] = n
	}
	return x.prepare(id, body, "/c/"+esc(id)+"/t/"+esc(source))
}
