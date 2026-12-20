package checks

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// familyKeys are the settings family_outlier compares, in report order.
var familyKeys = []string{KeyRetentionMs, KeyCleanupPolicy, KeyReplication, KeyMinISR}

// familyValue is the value of key for t, or ok false when t is not judged on it: unread, not known, a replication
// factor during a reassignment, the retention of a compacted topic.
func familyValue(t Topic, key string) (string, bool) {
	if t.ConfigUnread {
		return "", false
	}
	switch key {
	case KeyReplication:
		if t.Replication <= 0 || t.Reassigning {
			return "", false
		}
		return strconv.Itoa(t.Replication), true
	case KeyRetentionMs:
		if strings.Contains(t.Settings[KeyCleanupPolicy], "compact") {
			return "", false
		}
	}
	v, ok := t.Settings[key]
	return v, ok && v != ""
}

// deadLetter says that a segment of the name (separated by . - or _) marks a dead-letter or retry topic: dlq, dlt,
// retry, retries, deadletter, or dead followed by letter, error or errors. Such topics keep their own retention.
func deadLetter(name string) bool {
	segs := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool { return r == '.' || r == '-' || r == '_' })
	for i, s := range segs {
		switch s {
		case "dlq", "dlt", "retry", "retries", "deadletter":
			return true
		case "dead":
			if i+1 < len(segs) && (segs[i+1] == "letter" || segs[i+1] == "error" || segs[i+1] == "errors") {
				return true
			}
		}
	}
	return false
}

// familyOutliers: in a family of at least familyMinTopics topics judged on a key, the topics that differ from the value
// held by at least familyShare of them. Without such a value the key goes to Skipped when the family is not uniform.
func (r *Report) familyOutliers(in Input) {
	fams := map[string][]Topic{}
	declared := map[string]bool{} // a family declared by a rule is a decision: its outliers are a warning
	excluded := map[string][]string{}
	for _, t := range in.Topics {
		if t.Family != "" && !t.Skip {
			if deadLetter(t.Name) {
				excluded[t.Family] = append(excluded[t.Family], t.Name)
				continue
			}
			fams[t.Family] = append(fams[t.Family], t)
			declared[t.Family] = declared[t.Family] || t.FamilyDeclared
		}
	}
	names := make([]string, 0, len(fams))
	for f := range fams {
		names = append(names, f)
	}
	slices.Sort(names)
	if in.ReplicationUnread && len(names) > 0 {
		r.skip(CheckFamilyOutlier, ReasonReplicationUnread, KeyReplication)
	}
	for _, fam := range names {
		for _, key := range familyKeys {
			if in.ReplicationUnread && key == KeyReplication {
				continue
			}
			byValue := map[string][]string{}
			n := 0
			for _, t := range fams[fam] {
				if v, ok := familyValue(t, key); ok {
					byValue[v] = append(byValue[v], t.Name)
					n++
				}
			}
			if n < familyMinTopics {
				continue
			}
			major, majorN := "", 0
			for v, ts := range byValue {
				if len(ts) > majorN || (len(ts) == majorN && v < major) {
					major, majorN = v, len(ts)
				}
			}
			if len(byValue) == 1 {
				continue
			}
			if float64(majorN) < familyShare*float64(n) {
				r.skip(CheckFamilyOutlier, ReasonNoMajority, fam+" "+key)
				continue
			}
			sev := Info
			if declared[fam] {
				sev = Warn
			}
			expected := fmt.Sprintf("%s=%s (%d of %d topics of %s)", key, display(key, major), majorN, n, fam)
			for v, ts := range byValue {
				if v != major {
					f := r.add(CheckFamilyOutlier, sev, ScopeFamily, slices.Clone(ts), expected,
						fmt.Sprintf("%s=%s (%d of %d)", key, display(key, v), len(ts), n))
					f.Key, f.Values = key, []Value{NewValue(v, false, ts)}
					f.MajorityValue, f.MajorityCount, f.Of = major, majorN, n
					f.Family, f.Declared = fam, declared[fam]
					if key == KeyRetentionMs {
						f.ValueMs, f.MajorityMs = ms(v), ms(major)
					}
					ex := slices.Clone(excluded[fam])
					slices.Sort(ex)
					f.ExcludedTotal = len(ex)
					if len(ex) > MaxObjects {
						ex = ex[:MaxObjects]
					}
					f.Excluded = ex
				}
			}
		}
	}
}

// ms parses a retention in milliseconds; nil when it is without limit (negative) or not a number.
func ms(v string) *int64 {
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 0 {
		return nil
	}
	return &n
}

// display makes a value readable: retention.ms as a duration.
func display(key, v string) string {
	if key != KeyRetentionMs {
		return v
	}
	ms, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return v
	}
	if ms < 0 {
		return "no limit"
	}
	for _, u := range []struct {
		ms   int64
		name string
	}{{86400000, "day"}, {3600000, "hour"}, {60000, "minute"}, {1000, "second"}} {
		if ms >= u.ms && ms%u.ms == 0 {
			n := ms / u.ms
			if n > 1 {
				return fmt.Sprintf("%d %ss", n, u.name)
			}
			return fmt.Sprintf("%d %s", n, u.name)
		}
	}
	return v + " ms"
}
