// Package checks judges the configuration of a cluster from values already read: it is pure (no network, no store, no
// clusters package), so that the same judgement serves the route, the morning check and the assistant. A configuration
// that was not read never produces a finding: the check goes to Report.Skipped with the reason.
package checks

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"

	"koncierge/internal/diag"
)

// Identifiers of the checks. broker_config_differs and listeners_differ are converted from diag.ComparePeers and
// diag.Identities by the caller; the type Finding carries them like the others.
const (
	CheckBrokerConfigDiffers = "broker_config_differs"
	CheckListenersDiffer     = "listeners_differ"
	CheckUncleanElection     = "unclean_election"
	CheckMinISROne           = "min_isr_one"
	CheckAutoCreate          = "auto_create"
	CheckFamilyOutlier       = "family_outlier"
)

// Severities, the same text as diag's.
const (
	Severe = diag.Severe
	Warn   = diag.Warn
	Info   = diag.Info
)

// Scopes of a finding.
const (
	ScopeCluster = "cluster"
	ScopeBroker  = "broker"
	ScopeTopic   = "topic"
	ScopeFamily  = "family"
)

// Reasons of a skipped check.
const (
	ReasonConfigUnread = "config_unread"
	ReasonNoMajority   = "no_majority"
	ReasonNoBrokerRead = "no_broker_read"
	// ReasonReplicationUnread: the moves were not read, so the replication factor of the topics is not known.
	ReasonReplicationUnread = "replication_unread"
)

// Keys of the settings a Topic carries in force.
const (
	KeyRetentionMs   = "retention.ms"
	KeyCleanupPolicy = "cleanup.policy"
	KeyMinISR        = "min.insync.replicas"
	KeyReplication   = "replication.factor"
	keyUnclean       = "unclean.leader.election.enable"
	keyAutoCreate    = "auto.create.topics.enable"
)

// MaxObjects bounds Finding.Objects; Total says how many there were.
const MaxObjects = 50

// Thresholds of family_outlier.
const (
	familyMinTopics = 5
	familyShare     = 0.8
)

// BrokerConfig is the configuration of one broker; an empty Config means not read.
type BrokerConfig struct {
	ID     int32             `json:"id"`
	Config map[string]string `json:"config,omitempty"`
}

// Topic is what the checks need of a topic, already read. Settings holds the values in force that were read, by key
// (KeyRetentionMs in milliseconds, KeyCleanupPolicy, KeyMinISR; the replication factor comes from Replication); a key
// absent was not read. Set holds the keys the topic sets itself. Skip is true for a topic that is internal or belongs
// to Kafka Streams: only family_outlier leaves it out. Family is empty for a topic without one; FamilyDeclared is true
// when a rule of the configuration gave it, false when it is the default (the first segments of the name).
type Topic struct {
	Name           string            `json:"name"`
	ConfigUnread   bool              `json:"config_unread,omitempty"`
	Replication    int               `json:"replication,omitempty"`
	Reassigning    bool              `json:"reassigning,omitempty"`
	Partitions     int               `json:"partitions,omitempty"`
	Skip           bool              `json:"skip,omitempty"`
	Family         string            `json:"family,omitempty"`
	FamilyDeclared bool              `json:"family_declared,omitempty"`
	Settings       map[string]string `json:"settings,omitempty"`
	Set            map[string]string `json:"set,omitempty"`
	// Bytes is the size of the topic on the disks, nil when not read.
	Bytes *int64 `json:"bytes,omitempty"`
}

// Input is everything Run judges.
type Input struct {
	Brokers []BrokerConfig `json:"brokers"`
	Topics  []Topic        `json:"topics"`
	// ReplicationUnread is true when the replication factor of the topics was not read (Topic.Replication is then 0): the
	// checks that need it are skipped, not judged on an unknown.
	ReplicationUnread bool `json:"replication_unread,omitempty"`
}

// Finding is one configuration found abnormal. Objects holds at most MaxObjects names, sorted; Total is their number.
type Finding struct {
	Check    string   `json:"check"`
	Severity string   `json:"severity"`
	Scope    string   `json:"scope"`
	Objects  []string `json:"objects"`
	Total    int      `json:"total"`
	Expected string   `json:"expected"`
	Found    string   `json:"found"`
	Remedy   string   `json:"remedy,omitempty"`

	// Structured fields, so that a screen need not read Expected and Found. Key is the setting concerned. Values holds
	// each value found that departs from the majority (or the one found, for a cluster-wide boolean), with the objects
	// that carry it. MajorityCount is 0 when there is no majority (a tie); Of is the number of objects compared.
	Key            string  `json:"key,omitempty"`
	Values         []Value `json:"values,omitempty"`
	MajorityValue  string  `json:"majority_value,omitempty"`
	MajorityAbsent bool    `json:"majority_absent,omitempty"`
	MajorityCount  int     `json:"majority_count,omitempty"`
	Of             int     `json:"of,omitempty"`
	// Tie is true when no value is held by more brokers than every other: there is no majority to compare to.
	Tie bool `json:"tie,omitempty"`

	// family_outlier only. Declared is true when a rule of the configuration gave the family, false when it was guessed.
	// ValueMs and MajorityMs are the retention found and the majority's in milliseconds, absent when without limit (or
	// when the key is not a retention). Excluded names the topics of the family left out of the comparison (dead letter,
	// retry), MaxObjects at most; ExcludedTotal says how many there were.
	Family        string   `json:"family,omitempty"`
	Declared      bool     `json:"declared,omitempty"`
	ValueMs       *int64   `json:"value_ms,omitempty"`
	MajorityMs    *int64   `json:"majority_ms,omitempty"`
	Excluded      []string `json:"excluded,omitempty"`
	ExcludedTotal int      `json:"excluded_total,omitempty"`

	// min_isr_one only: the number of partitions of each topic of Objects, by name.
	ObjectPartitions map[string]int `json:"object_partitions,omitempty"`
	// family_outlier only: the size of each topic of Objects, by name; no entry when not read.
	ObjectBytes map[string]int64 `json:"object_bytes,omitempty"`
}

// Value is one value found for a setting, the objects that carry it and their number (Objects holds MaxObjects at most).
// Absent is true when the setting is not set on those objects (Value is then empty).
type Value struct {
	Value   string   `json:"value"`
	Absent  bool     `json:"absent,omitempty"`
	Objects []string `json:"objects"`
	Total   int      `json:"total"`
}

// NewValue builds a Value with its objects sorted and bounded.
func NewValue(v string, absent bool, objects []string) Value {
	objects = slices.Clone(objects)
	slices.Sort(objects)
	total := len(objects)
	if total > MaxObjects {
		objects = objects[:MaxObjects]
	}
	if objects == nil {
		objects = []string{}
	}
	return Value{Value: v, Absent: absent, Objects: objects, Total: total}
}

// Skipped is a check not judged, and why. Detail names what it was about (a family and key, a count) when useful.
type Skipped struct {
	Check  string `json:"check"`
	Reason string `json:"reason"`
	Detail string `json:"detail,omitempty"`
}

// Report is the answer of Run: never nil slices, sorted, deterministic.
type Report struct {
	Findings []Finding `json:"findings"`
	Skipped  []Skipped `json:"skipped"`
	// Families is every family judged, not only those with a finding; the route serves it apart.
	Families []Family `json:"-"`
	// TopicsApart counts the distinct topics that family_outlier names, past the bound of the objects of a finding.
	TopicsApart int `json:"-"`
}

// Run judges the input.
func Run(in Input) Report {
	r := Report{Findings: []Finding{}, Skipped: []Skipped{}}
	r.clusterBool(in, CheckUncleanElection, keyUnclean, Severe, "false")
	r.clusterBool(in, CheckAutoCreate, keyAutoCreate, Info, "false")
	r.uncleanTopics(in)
	r.minISROne(in)
	r.familyOutliers(in)
	r.sortAll()
	return r
}

func (r *Report) sortAll() {
	slices.SortStableFunc(r.Findings, func(a, b Finding) int {
		return cmp.Or(cmp.Compare(a.Check, b.Check), cmp.Compare(a.Scope, b.Scope), cmp.Compare(a.Expected, b.Expected),
			cmp.Compare(a.Found, b.Found), slices.Compare(a.Objects, b.Objects))
	})
	slices.SortStableFunc(r.Skipped, func(a, b Skipped) int {
		return cmp.Or(cmp.Compare(a.Check, b.Check), cmp.Compare(a.Reason, b.Reason), cmp.Compare(a.Detail, b.Detail))
	})
}

// Merge adds findings judged elsewhere (the comparison of the brokers, which diag makes): Objects is bounded and
// Total set as for the others, and the report is sorted again.
func (r *Report) Merge(fs ...Finding) {
	for _, f := range fs {
		n := r.add(f.Check, f.Severity, f.Scope, slices.Clone(f.Objects), f.Expected, f.Found)
		objects, total := n.Objects, n.Total
		*n = f
		n.Objects, n.Total = objects, total
		slices.SortFunc(n.Values, func(a, b Value) int {
			return cmp.Or(cmp.Compare(a.Value, b.Value), cmp.Compare(b2i(a.Absent), b2i(b.Absent)))
		})
	}
	r.sortAll()
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// add appends a finding and returns it, for the caller to fill the structured fields.
func (r *Report) add(check, sev, scope string, objects []string, expected, found string) *Finding {
	slices.Sort(objects)
	total := len(objects)
	if total > MaxObjects {
		objects = objects[:MaxObjects]
	}
	if objects == nil {
		objects = []string{}
	}
	r.Findings = append(r.Findings, Finding{Check: check, Severity: sev, Scope: scope, Objects: objects, Total: total, Expected: expected, Found: found})
	return &r.Findings[len(r.Findings)-1]
}

func (r *Report) skip(check, reason, detail string) {
	r.Skipped = append(r.Skipped, Skipped{Check: check, Reason: reason, Detail: detail})
}

// clusterValue is the value of key held by most brokers that carry it: a broker read without the key is unknown, not
// "false". ok is false when no broker carries the key; tie is true when no value holds more brokers than every other.
func clusterValue(brokers []BrokerConfig, key string) (value string, holders []string, ok, tie bool) {
	count := map[string]int{}
	by := map[string][]string{}
	for _, b := range brokers {
		if len(b.Config) == 0 {
			continue
		}
		v, has := b.Config[key]
		if !has {
			continue
		}
		count[v]++
		by[v] = append(by[v], strconv.Itoa(int(b.ID)))
	}
	if len(count) == 0 {
		return "", nil, false, false
	}
	best, bestN, ties := "", 0, 0
	for v, n := range count {
		switch {
		case n > bestN:
			best, bestN, ties = v, n, 1
		case n == bestN:
			ties++
		}
	}
	return best, by[best], true, ties > 1
}

// carriers is the number of brokers read that carry key.
func carriers(brokers []BrokerConfig, key string) int {
	n := 0
	for _, b := range brokers {
		if _, has := b.Config[key]; has {
			n++
		}
	}
	return n
}

func anyRead(brokers []BrokerConfig) bool {
	for _, b := range brokers {
		if len(b.Config) > 0 {
			return true
		}
	}
	return false
}

// clusterBool: a boolean key whose majority value across the brokers read is "true" is one finding of cluster scope.
func (r *Report) clusterBool(in Input, check, key, sev, expected string) {
	v, holders, ok, tie := clusterValue(in.Brokers, key)
	switch {
	case !ok && !anyRead(in.Brokers):
		r.skip(check, ReasonNoBrokerRead, "")
	case !ok:
		r.skip(check, ReasonConfigUnread, key)
	case tie:
		r.skip(check, ReasonNoMajority, key)
	case v == "true":
		f := r.add(check, sev, ScopeCluster, holders, key+"="+expected, key+"=true")
		f.Key, f.MajorityValue, f.MajorityCount, f.Of = key, v, len(holders), carriers(in.Brokers, key)
		f.Values = []Value{NewValue(v, false, holders)}
	}
}

// uncleanTopics: a topic that sets the key to true is a finding; one that sets false, or none, is not.
func (r *Report) uncleanTopics(in Input) {
	var names []string
	unread := 0
	for _, t := range in.Topics {
		switch {
		case t.ConfigUnread:
			unread++
		case t.Set[keyUnclean] == "true":
			names = append(names, t.Name)
		}
	}
	if len(names) > 0 {
		f := r.add(CheckUncleanElection, Severe, ScopeTopic, names, keyUnclean+"=false", keyUnclean+"=true")
		f.Key, f.Values = keyUnclean, []Value{NewValue("true", false, names)}
	}
	if unread > 0 {
		r.skip(CheckUncleanElection, ReasonConfigUnread, fmt.Sprintf("%d topics", unread))
	}
}

// minISROne: min.insync.replicas=1 in force on a topic replicated 3 times or more. Topics that set it themselves are
// one finding of topic scope; the others inherit the default of the cluster and make one finding of cluster scope.
func (r *Report) minISROne(in Input) {
	if in.ReplicationUnread {
		r.skip(CheckMinISROne, ReasonReplicationUnread, KeyReplication)
		return
	}
	var own, inherited []string
	unread := 0
	for _, t := range in.Topics {
		if t.ConfigUnread {
			unread++
			continue
		}
		if t.Reassigning || t.Replication < 3 || t.Settings[KeyMinISR] != "1" {
			continue
		}
		if _, set := t.Set[KeyMinISR]; set {
			own = append(own, t.Name)
		} else {
			inherited = append(inherited, t.Name)
		}
	}
	exp := KeyMinISR + ">=2"
	if len(inherited) > 0 {
		f := r.add(CheckMinISROne, Warn, ScopeCluster, inherited, exp, KeyMinISR+"=1 (cluster default)")
		r.fillMinISR(f, in, inherited)
	}
	if len(own) > 0 {
		f := r.add(CheckMinISROne, Warn, ScopeTopic, own, exp, KeyMinISR+"=1")
		r.fillMinISR(f, in, own)
	}
	if unread > 0 {
		r.skip(CheckMinISROne, ReasonConfigUnread, fmt.Sprintf("%d topics", unread))
	}
}

// fillMinISR sets the structured fields of a min_isr_one finding: the value, the topics and their partitions.
func (r *Report) fillMinISR(f *Finding, in Input, names []string) {
	f.Key, f.Values = KeyMinISR, []Value{NewValue("1", false, names)}
	f.ObjectPartitions = map[string]int{}
	for _, n := range f.Objects {
		for _, t := range in.Topics {
			if t.Name == n {
				f.ObjectPartitions[n] = t.Partitions
				break
			}
		}
	}
}
