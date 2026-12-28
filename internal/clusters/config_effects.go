package clusters

import "strconv"

// ConfigEffect is what a setting of a topic does here: a code the screen and the assistant word, with its figures.
type ConfigEffect struct {
	OK bool `json:"ok"`
	// Level is "warn" or "bad" when the setting bites, absent when OK.
	Level  string         `json:"level,omitempty"`
	Code   string         `json:"code"`
	Params map[string]any `json:"params,omitempty"`
}

// effectInput is what is known of the topic whose settings are judged.
type effectInput struct {
	// Partitions and Replicas (the replication factor) of the topic; 0 when unknown.
	Partitions, Replicas int
	// Erase says that the cleanup policy deletes: a topic only compacted is not.
	Erase bool
	// Retention is the effective retention, nil when it is not measured.
	Retention *EffectiveRetention
	// Eaten is the reader that the retention has caught up with or is about to, nil without one.
	Eaten *effectReader
}

type effectReader struct {
	Group string
	// BehindMs is the age of what it has not read, 0 when it is not dated.
	BehindMs int64
}

// configEffect judges the four settings that can bite; nil for any other key, and when what it takes is not measured.
func configEffect(key, value string, in effectInput) *ConfigEffect {
	ok := func(code string, params map[string]any) *ConfigEffect {
		return &ConfigEffect{OK: true, Code: code, Params: params}
	}
	bites := func(level, code string, params map[string]any) *ConfigEffect {
		return &ConfigEffect{Level: level, Code: code, Params: params}
	}
	if key == "unclean.leader.election.enable" {
		switch value {
		case "false":
			return ok("never_stale", nil)
		case "true":
			return bites("bad", "stale_leader", nil)
		}
		return nil
	}
	v, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return nil
	}
	ret := in.Retention
	switch key {
	case "retention.bytes":
		if v < 0 || !in.Erase {
			return ok("unlimited", nil)
		}
		if ret == nil {
			return nil
		}
		if ret.Counts[RetSize] > 0 {
			return sizeFirst(ret)
		}
		// A partition without a size, or at its limit without a rate, may have reached it.
		if ret.FillMax == nil || ret.Unknown[ReasonNoSize] > 0 || ret.Unknown[ReasonNoRate] > 0 {
			return nil
		}
		return ok("not_reached", map[string]any{"fill": *ret.FillMax})
	case "retention.ms":
		switch {
		case !in.Erase:
			return ok("not_applied", nil)
		case v < 0:
			return ok("forever", nil)
		case in.Eaten != nil:
			params := map[string]any{"group": in.Eaten.Group}
			if in.Eaten.BehindMs > 0 {
				params["behind_ms"] = in.Eaten.BehindMs
			}
			return bites("bad", "reader_at_end", params)
		case ret == nil || in.Partitions == 0 || ret.Unknown[ReasonNoConfig] > 0 || ret.Unknown[ReasonNoSize] > 0 || ret.Unknown[ReasonNoRate] > 0:
			return nil
		}
		return ok("kept", map[string]any{"kept": in.Partitions - ret.Early, "of": in.Partitions})
	case "min.insync.replicas":
		rf := in.Replicas
		switch {
		case rf <= 0:
			return nil
		case int(v) >= rf && v > 1:
			return bites("warn", "none_may_stop", map[string]any{"replicas": rf})
		case v < 2:
			return bites("warn", "one_copy", nil)
		}
		return ok("may_stop", map[string]any{"brokers": rf - int(v)})
	}
	return nil
}

// sizeFirst says which partitions the size limit erases from: those that lose time set, when there are some (to watch),
// else all those at their limit.
func sizeFirst(ret *EffectiveRetention) *ConfigEffect {
	n := 0
	var first int32
	var shortest *int64
	for _, p := range ret.Partitions {
		if p.Verdict != RetSize || p.KeptMs == nil || (ret.Early > 0 && !early(p, ret.SetMs)) {
			continue
		}
		n, first = n+1, p.Partition
		if shortest == nil || *p.KeptMs < *shortest {
			shortest = p.KeptMs
		}
	}
	if n == 0 {
		return nil
	}
	e := &ConfigEffect{OK: ret.Early == 0, Code: "size_first", Params: map[string]any{"partitions": n, "kept_ms": *shortest}}
	if n == 1 {
		e.Params["partition"] = first
	}
	if !e.OK {
		e.Level = "warn"
	}
	return e
}
