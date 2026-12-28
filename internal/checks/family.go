package checks

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// familyKeys are the settings family_outlier compares, in report order.
var familyKeys = []string{KeyRetentionMs, KeyCleanupPolicy, KeyReplication, KeyMinISR}

// States of a Family. A family of fewer than 5 topics is never compared: small. Else the first that holds: a topic differs; a setting has no value held by enough topics; a topic was
// not read; no setting applies to enough topics; all agree.
const (
	FamilyApart      = "apart"
	FamilyNoMajority = "no_majority"
	FamilyPartial    = "partial"
	FamilySmall      = "small"
	FamilySame       = "same"
)

// Family is what the comparison of one family found. Topics counts those compared, Unread those among them of which a
// compared setting is not known; Excluded names the dead-letter and retry topics left out, MaxObjects at most.
type Family struct {
	Name          string     `json:"name"`
	Declared      bool       `json:"declared"`
	State         string     `json:"state"`
	Topics        int        `json:"topics"`
	Unread        int        `json:"unread"`
	Excluded      []string   `json:"excluded"`
	ExcludedTotal int        `json:"excluded_total"`
	Compared      []Compared `json:"compared"`
	// UnreadKeys counts, by setting compared, the topics where it was not read.
	UnreadKeys map[string]int `json:"unread_keys,omitempty"`
}

// Compared is one setting that had enough topics to be judged: Count of the Of topics hold the most frequent value,
// which is Value only when they are enough to be the norm.
type Compared struct {
	Key   string `json:"key"`
	Value string `json:"value,omitempty"`
	Count int    `json:"count"`
	Of    int    `json:"of"`
}

// Uncompared lists the settings on which t is not compared with its family: not read, or without meaning for it.
func Uncompared(t Topic, replicationUnread bool) []string {
	var out []string
	for _, key := range familyKeys {
		if _, ok := familyValue(t, key); !ok || (replicationUnread && key == KeyReplication) {
			out = append(out, key)
		}
	}
	return out
}

// unreadKeys is Uncompared without what a topic has nothing to compare on: the retention of a compacted topic, the
// factor of one under reassignment.
func unreadKeys(t Topic, replicationUnread bool) []string {
	return slices.DeleteFunc(Uncompared(t, replicationUnread), func(key string) bool {
		compacted := key == KeyRetentionMs && !t.ConfigUnread && strings.Contains(t.Settings[KeyCleanupPolicy], "compact")
		return compacted || (key == KeyReplication && t.Reassigning)
	})
}

// TooFew says that the family has too few topics to ever be compared.
func (f Family) TooFew() bool { return f.Topics < familyMinTopics }

// UnreadOf says that a setting compared, and which applies to t, is not known.
func UnreadOf(t Topic, replicationUnread bool) bool {
	if t.ConfigUnread || replicationUnread || (t.Replication <= 0 && !t.Reassigning) {
		return true
	}
	policy := t.Settings[KeyCleanupPolicy]
	if policy == "" || t.Settings[KeyMinISR] == "" {
		return true
	}
	return !strings.Contains(policy, "compact") && t.Settings[KeyRetentionMs] == ""
}

// IsDeadLetter says that the name is that of a dead-letter or retry topic, left out of its family.
func IsDeadLetter(name string) bool { return deadLetter(name) }

// ReadInFamily says that t is compared within a family and that all of its compared settings are known.
func ReadInFamily(t Topic, replicationUnread bool) bool {
	return t.Family != "" && !t.Skip && !deadLetter(t.Name) && !UnreadOf(t, replicationUnread)
}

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
		ex := slices.Clone(excluded[fam])
		slices.Sort(ex)
		out := Family{Name: fam, Declared: declared[fam], Topics: len(fams[fam]), ExcludedTotal: len(ex), Compared: []Compared{}}
		out.Excluded = append([]string{}, ex[:min(len(ex), MaxObjects)]...)
		size := map[string]*int64{}
		for _, t := range fams[fam] {
			size[t.Name] = t.Bytes
			if UnreadOf(t, in.ReplicationUnread) {
				out.Unread++
			}
			for _, key := range unreadKeys(t, in.ReplicationUnread) {
				if out.UnreadKeys == nil {
					out.UnreadKeys = map[string]int{}
				}
				out.UnreadKeys[key]++
			}
		}
		apart, noMajority := false, false
		odd := map[string]bool{}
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
			norm := float64(majorN) >= familyShare*float64(n)
			c := Compared{Key: key, Count: majorN, Of: n}
			if norm {
				c.Value = major
			}
			out.Compared = append(out.Compared, c)
			if len(byValue) == 1 {
				continue
			}
			if !norm {
				noMajority = true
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
					apart = true
					for _, name := range ts {
						odd[name] = true
					}
					f := r.add(CheckFamilyOutlier, sev, ScopeFamily, slices.Clone(ts), expected,
						fmt.Sprintf("%s=%s (%d of %d)", key, display(key, v), len(ts), n))
					f.Key, f.Values = key, []Value{NewValue(v, false, ts)}
					f.MajorityValue, f.MajorityCount, f.Of = major, majorN, n
					f.Family, f.Declared = fam, declared[fam]
					if key == KeyRetentionMs {
						f.ValueMs, f.MajorityMs = ms(v), ms(major)
					}
					f.ExcludedTotal = len(ex)
					f.Excluded = slices.Clone(ex[:min(len(ex), MaxObjects)])
					for _, name := range f.Objects {
						if b := size[name]; b != nil {
							if f.ObjectBytes == nil {
								f.ObjectBytes = map[string]int64{}
							}
							f.ObjectBytes[name] = *b
						}
					}
				}
			}
		}
		r.TopicsApart += len(odd)
		switch {
		case out.TooFew():
			out.State = FamilySmall
		case apart:
			out.State = FamilyApart
		case noMajority:
			out.State = FamilyNoMajority
		case out.Unread > 0:
			out.State = FamilyPartial
		case len(out.Compared) == 0:
			out.State = FamilySmall
		default:
			out.State = FamilySame
		}
		r.Families = append(r.Families, out)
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
