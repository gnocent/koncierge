// Package rules holds the thresholds that the configuration sets itself (alerts.rules): a
// metric of the normalized catalogue, a comparator, a value and a duration. It validates them
// and follows, object by object, since when a rule holds and since when it does not, so that
// an object enters a problem once the rule has held for its duration and leaves once it has
// not held for as long. It reads nothing and raises nothing: the cluster gives the values, and
// builds the problem.
package rules

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/brokermetrics"
)

// Scope is what a metric is about, and so what the objects of a rule are.
type Scope string

const (
	ScopeBroker Scope = "broker" // objects: the brokers, named by id
	ScopeHost   Scope = "host"   // objects: the hosts, or "<host>:<mount point>" and "<host>:<device>"
	ScopeGroup  Scope = "group"  // objects: the consumer groups
	ScopeTopic  Scope = "topic"  // objects: the topics
)

// Metric is a metric a rule may be about: "<scope>.<name>", and the unit of the value a rule
// compares with.
type Metric struct {
	Name  string
	Scope Scope
	Unit  string
	Doc   string
}

// Names of the metrics that are not those of the agents of the brokers.
const (
	HostCPUBusy      = "host.cpu_busy"
	HostMemoryUsed   = "host.memory_used_ratio"
	HostFSUsed       = "host.fs_used_ratio"
	HostNetReceive   = "host.net_receive_bytes"
	HostNetTransmit  = "host.net_transmit_bytes"
	HostDiskRead     = "host.disk_read_bytes"
	HostDiskWritten  = "host.disk_written_bytes"
	GroupLagSeconds  = "group.lag_seconds"
	GroupLagMessages = "group.lag_messages"
	TopicProduced    = "topic.produced"
	TopicBytes       = "topic.bytes"
	TopicFillRatio   = "topic.fill_ratio"
	// BrokerRestarts24h is read in the log of the metadata (the returns of a broker over 24 hours), not in an agent: no series.
	BrokerRestarts24h = "broker.restarts_24h"
	// BrokerSlowWriteMs is worked out from the agents and the topology, judged at the present against the habit of the brokers (diag.Writes):
	// no series, so nothing to replay.
	BrokerSlowWriteMs = "broker.slow_write_ms"

	brokerPrefix = "broker."
)

var others = []Metric{
	{HostCPUBusy, ScopeHost, "ratio", "Share of the CPU time of the host that was busy, 0 to 1."},
	{HostMemoryUsed, ScopeHost, "ratio", "Share of the memory of the host that is not available, 0 to 1."},
	{HostFSUsed, ScopeHost, "ratio", "Share used of a file system, 0 to 1, as df says it. One object per mount point, \"<host>:<mount point>\"."},
	{HostNetReceive, ScopeHost, "bytes/s", "Bytes received by the host: the sum of its interfaces, the loopback left out."},
	{HostNetTransmit, ScopeHost, "bytes/s", "Bytes sent by the host: the sum of its interfaces, the loopback left out."},
	{HostDiskRead, ScopeHost, "bytes/s", "Bytes read from a disk. One object per device, \"<host>:<device>\"."},
	{HostDiskWritten, ScopeHost, "bytes/s", "Bytes written to a disk. One object per device, \"<host>:<device>\"."},
	{GroupLagSeconds, ScopeGroup, "seconds", "How far behind the group is in time, on its worst partition: the estimated age of its oldest unread message, as the screens of the groups tell it. Absent while the delay is not known."},
	{GroupLagMessages, ScopeGroup, "messages", "Messages the group has yet to read, over all its topics."},
	{TopicProduced, ScopeTopic, "messages/s", "Messages produced to the topic, as the last readings of its offsets say."},
	{TopicBytes, ScopeTopic, "bytes", "Size of the topic on disk, all its replicas added."},
	{BrokerRestarts24h, ScopeBroker, "restarts", "Times the broker came back in the last 24 hours, as the log of the metadata of the controllers tells it. Nothing for a cluster whose log is not read: that is not 0."},
	{BrokerSlowWriteMs, ScopeBroker, "ms", "How long a write lasts, in ms, on the broker that makes the others wait: the mean over the brokers that are slow because of it (at least three times their habit at this hour, over the limit of the rule), weighted by their lots. 0 for a broker that makes no one wait. Nothing for a broker whose agent is mute, or that is over the limit with no habit known yet (7 days of history needed)."},
	{TopicFillRatio, ScopeTopic, "ratio", "How full the topic is against its size limit: its biggest partition (the biggest copy of it) over retention.bytes, which is a limit per partition. Nothing for a topic without a size limit, compacted, on tiered storage, or whose configuration or size is not known."},
}

// Catalog lists the metrics a rule may be about, by scope: those of the brokers (the catalogue
// of internal/brokermetrics), then the others.
func Catalog() []Metric {
	out := make([]Metric, 0, 44)
	for _, d := range brokermetrics.Catalog() {
		out = append(out, Metric{Name: brokerPrefix + string(d.Metric), Scope: ScopeBroker, Unit: d.Unit, Doc: d.Doc})
	}
	for _, d := range brokermetrics.DerivedCatalog() {
		out = append(out, Metric{Name: brokerPrefix + string(d.Metric), Scope: ScopeBroker, Unit: d.Unit, Doc: d.Doc})
	}
	return append(out, others...)
}

// Lookup finds a metric by its name.
func Lookup(name string) (Metric, bool) {
	for _, m := range Catalog() {
		if m.Name == name {
			return m, true
		}
	}
	return Metric{}, false
}

// References a relative rule may look back to, and the metrics that keep no series to look
// back in (their value is a delta read once, nothing is stored).
var (
	vsValues      = []string{"1h", "1d"}
	noSeriesNames = []string{HostNetReceive, HostNetTransmit, TopicFillRatio, BrokerRestarts24h, BrokerSlowWriteMs}
)

// NoSeriesReason is why a rule on this metric cannot be replayed: "journal" for what is counted in the log of the metadata
// (nothing to replay), "usual" for what is judged at the present against the habit (nothing to replay it with), "no_series" for the
// other metrics that keep none. Empty when the metric may have a series.
func NoSeriesReason(metric string) string {
	switch {
	case metric == BrokerRestarts24h:
		return "journal"
	case metric == BrokerSlowWriteMs:
		return "usual"
	case slices.Contains(noSeriesNames, metric):
		return "no_series"
	}
	return ""
}

// AllowsPeers says that a rule on this metric may be compared with the other brokers of the rack: a metric of brokers that keeps a series.
func AllowsPeers(m Metric) bool { return m.Scope == ScopeBroker && AllowsVs(m.Name) }

// VsPeers is the reference of a rule on a broker that is not a time but the other brokers: the median of
// the other brokers measured in the rack of the broker, at the same reading.
const VsPeers = "peers"

// AllowsVs says that a rule on this metric may be relative (vs): the metrics that keep no series to look back in
// do not.
func AllowsVs(metric string) bool { return !slices.Contains(noSeriesNames, metric) }

// Severities of a rule, the levels of the problems of the diagnosis.
var severities = []string{"info", "warn", "severe"}

// DefaultSeverity is that of a rule that names none.
const DefaultSeverity = "warn"

// Spec is a rule as the file writes it (alerts.rules).
type Spec struct {
	// Name is unique and goes into the id of the problem: lowercase letters, digits, dashes.
	Name string `yaml:"name"`
	// Metric is "<scope>.<metric>", see Catalog.
	Metric string `yaml:"metric"`
	// Op is <, <=, > or >=, and Value the threshold, in the unit of the metric.
	Op    string   `yaml:"op"`
	Value *float64 `yaml:"value"`
	// Vs makes the rule relative: "1h" or "1d", the same quantity an hour earlier, or the day
	// before at the same hour; "peers" (a metric of brokers only), the median of the other brokers of the rack. Value is then a variation in % from that reference, and Floor
	// (unit of the metric) the reference under which the rule is ignored. Floor needs Vs.
	Vs    string   `yaml:"vs"`
	Floor *float64 `yaml:"floor"`
	// For is how long the rule must hold to be a problem, and not hold to stop being one; 0:
	// at once.
	For time.Duration `yaml:"for"`
	// Severity is info, warn (the default) or severe.
	Severity string `yaml:"severity"`
	// Clusters limits the rule to some clusters (all by default), Brokers to some brokers or to
	// the hosts that run them, Match to the objects whose name the regular expression finds
	// (hosts, groups, topics).
	Clusters []string `yaml:"clusters"`
	Brokers  []int32  `yaml:"brokers"`
	Match    string   `yaml:"match"`
	// Except is a regular expression that, found in the name of an object, sets it aside (Go
	// regular expressions have no negation). Like Match, it does not go with a broker metric.
	Except string `yaml:"except"`
	// OffIn lists the environments where the rule is not followed (Environments, and
	// EnvUndeclared for the clusters that declare none); empty: followed everywhere.
	OffIn []string `yaml:"off_in"`
	// And are conditions added to the main one: the rule holds for an object when all of them hold for it.
	And []Condition `yaml:"and"`
}

// Environments are the environments a cluster may declare, from the most to the least
// important: the order is the priority (config.Environments is this list).
var Environments = []string{"production", "backup", "preproduction", "qualification", "integration", "development"}

// EnvUndeclared names, in off_in, the clusters that declare no environment.
const EnvUndeclared = "undeclared"

// Rule is a rule that was checked.
type Rule struct {
	Name     string
	Def      Metric
	Op       string
	Value    float64
	For      time.Duration
	Severity string
	// Vs is "1h" or "1d" for a relative rule, empty for an absolute one; Value is then a
	// variation in %, and Floor the reference under which the rule says nothing.
	Vs    string
	Floor float64
	// And are the conditions added to the main one, in the same space of objects.
	And []Cond

	clusters []string
	brokers  []int32
	match    *regexp.Regexp
	except   *regexp.Regexp
	offIn    []string
}

var namePattern = regexp.MustCompile(`^[a-z0-9-]+$`)

// Compile checks a rule. Every error names the rule.
func Compile(s Spec) (*Rule, error) { return compile(s, false) }

// compile is Compile; shipped lets the name of a shipped threshold (with its underscore) through.
func compile(s Spec, shipped bool) (*Rule, error) {
	where := "alerts.rules"
	if s.Name != "" {
		where += fmt.Sprintf(" %q", s.Name)
	}
	failE := func(field, code, format string, args ...any) error {
		return &FieldError{Field: field, Code: code, msg: fmt.Sprintf("%s: %s: %s", where, field, fmt.Sprintf(format, args...))}
	}
	fail := func(field, code, format string, args ...any) (*Rule, error) {
		return nil, failE(field, code, format, args...)
	}
	if !shipped && !namePattern.MatchString(s.Name) {
		return fail("name", "bad_name", "%q: expected lowercase letters, digits and dashes", s.Name)
	}
	def, ok := Lookup(s.Metric)
	if !ok {
		if !strings.Contains(s.Metric, ".") {
			return fail("metric", "bad_metric", "%q: expected scope.metric, such as broker.network_idle (%s)", s.Metric, known(""))
		}
		scope, _, _ := strings.Cut(s.Metric, ".")
		return fail("metric", "unknown_metric", "%q: unknown (%s)", s.Metric, known(scope))
	}
	switch s.Op {
	case "<", "<=", ">", ">=":
	case "":
		return fail("op", "op_required", "is required: one of <, <=, >, >= (quote it: a bare > opens a block in YAML)")
	default:
		return fail("op", "bad_op", "%q: expected one of the operators <, <=, >, >=", s.Op)
	}
	if s.Value == nil {
		return fail("value", "value_required", "value is required")
	}
	if bad(*s.Value) {
		return fail("value", "bad_number", "value: expected a finite number, not NaN or infinity")
	}
	if s.Floor != nil && bad(*s.Floor) {
		return fail("floor", "bad_number", "floor: expected a finite number, not NaN or infinity")
	}
	if s.For < 0 {
		return fail("for", "negative_for", "%s: cannot be negative", s.For)
	}
	if s.Vs != "" && s.Vs != VsPeers && !slices.Contains(vsValues, s.Vs) {
		return fail("vs", "bad_vs", "%q: expected %s, or %s for a metric of brokers", s.Vs, strings.Join(vsValues, " or "), VsPeers)
	}
	if s.Vs == VsPeers && def.Scope != ScopeBroker {
		return fail("vs", "peers_scope", "%s: the other brokers of the rack are a reference for a metric of brokers only, not %s", VsPeers, s.Metric)
	}
	if s.Vs == "" && s.Floor != nil {
		return fail("floor", "floor_needs_vs", "needs vs: a floor is the reference under which a relative rule is ignored")
	}
	if s.Vs != "" && slices.Contains(noSeriesNames, s.Metric) {
		return fail("vs", "vs_without_series", "does not go with %s: it keeps no series to look back in", s.Metric)
	}
	if s.Floor != nil && *s.Floor < 0 {
		return fail("floor", "negative_floor", "%v: cannot be negative", *s.Floor)
	}
	sev := s.Severity
	if sev == "" {
		sev = DefaultSeverity
	}
	if !slices.Contains(severities, sev) {
		return fail("severity", "bad_severity", "%q: expected %s", s.Severity, strings.Join(severities, ", "))
	}
	r := &Rule{Name: s.Name, Def: def, Op: s.Op, Value: *s.Value, For: s.For, Severity: sev, Vs: s.Vs, clusters: slices.Clone(s.Clusters), brokers: slices.Clone(s.Brokers)}
	if s.Floor != nil {
		r.Floor = *s.Floor
	}
	for _, id := range s.Brokers {
		if id < 0 {
			return fail("brokers", "negative_broker", "%d: a broker id is not negative", id)
		}
	}
	if len(s.Brokers) > 0 && def.Scope != ScopeBroker && def.Scope != ScopeHost {
		return fail("brokers", "brokers_scope", "only a metric of brokers or of hosts (the hosts that run them) goes with brokers, not %s", s.Metric)
	}
	if s.Match != "" {
		if def.Scope == ScopeBroker {
			return fail("match", "match_for_broker", "does not go with %s: name the brokers in brokers", s.Metric)
		}
		re, err := regexp.Compile(s.Match)
		if err != nil {
			return fail("match", "bad_pattern", "%q: %v", s.Match, err)
		}
		r.match = re
	}
	if s.Except != "" {
		if def.Scope == ScopeBroker {
			return fail("except", "match_for_broker", "does not go with %s: name the brokers in brokers", s.Metric)
		}
		re, err := regexp.Compile(s.Except)
		if err != nil {
			return fail("except", "bad_pattern", "%q: %v", s.Except, err)
		}
		r.except = re
	}
	for i, env := range s.OffIn {
		if env != EnvUndeclared && !slices.Contains(Environments, env) {
			return fail("off_in", "unknown_environment", "%q: expected one of %s, or %s", env, strings.Join(Environments, ", "), EnvUndeclared)
		}
		if slices.Contains(s.OffIn[:i], env) {
			return fail("off_in", "duplicate_environment", "%q: written twice", env)
		}
	}
	r.offIn = slices.Clone(s.OffIn)
	and, err := compileAnd(def, s.Op, s.And, failE)
	if err != nil {
		return nil, err
	}
	r.And = and
	return r, nil
}

// known lists the metrics of a scope (all the scopes when it is not one).
func known(scope string) string {
	var names []string
	for _, m := range Catalog() {
		if scope == "" || string(m.Scope) == scope {
			names = append(names, m.Name)
		}
	}
	if len(names) == 0 {
		return "expected a metric of broker, host, group or topic"
	}
	return "expected " + strings.Join(names, ", ")
}

// CompileAll checks the rules of a file, and that their names are unique.
func CompileAll(specs []Spec) ([]*Rule, error) {
	out := make([]*Rule, 0, len(specs))
	seen := make(map[string]bool, len(specs))
	for _, s := range specs {
		r, err := Compile(s)
		if err != nil {
			return nil, err
		}
		if seen[r.Name] {
			return nil, &FieldError{Field: "name", Code: "duplicate_name", msg: fmt.Sprintf("alerts.rules %q: name used twice", r.Name)}
		}
		seen[r.Name] = true
		out = append(out, r)
	}
	return out, nil
}

// Relative says whether the rule compares a value with its reference (vs).
func (r *Rule) Relative() bool { return r.Vs != "" }

// Change is the variation of a value from its reference, in %: (v - ref) / ref * 100. It is
// not known (false) without a reference, or when the reference is zero, negative or under the
// floor of the rule: the rule then says nothing, as for a value that was not measured.
func (r *Rule) Change(v float64, ref *float64) (float64, bool) {
	if ref == nil || *ref <= 0 || *ref < r.Floor {
		return 0, false
	}
	return (v - *ref) / *ref * 100, true
}

// Crossed says whether a value is on the wrong side of the threshold. It is for an absolute
// rule; a relative rule needs a reference, see CrossedRef, and is not crossed without one.
func (r *Rule) Crossed(v float64) bool { return r.CrossedRef(v, nil) }

// CrossedRef says whether a value is on the wrong side of the threshold: the value itself for
// an absolute rule (the reference is not looked at), its variation from the reference for a
// relative one, which is never crossed when that variation is not known.
func (r *Rule) CrossedRef(v float64, ref *float64) bool {
	if r.Relative() {
		c, ok := r.Change(v, ref)
		if !ok {
			return false
		}
		v = c
	}
	switch r.Op {
	case "<":
		return v < r.Value
	case "<=":
		return v <= r.Value
	case ">":
		return v > r.Value
	default:
		return v >= r.Value
	}
}

// Applies says whether the rule is about a cluster.
func (r *Rule) Applies(cluster string) bool {
	return len(r.clusters) == 0 || slices.Contains(r.clusters, cluster)
}

// ClustersListed are the clusters the rule is limited to, none for all.
func (r *Rule) ClustersListed() []string { return r.clusters }

// BrokersListed are the brokers the rule is limited to, none for all.
func (r *Rule) BrokersListed() []int32 { return slices.Clone(r.brokers) }

// MatchListed is the regular expression of the match, empty for none.
func (r *Rule) MatchListed() string {
	if r.match == nil {
		return ""
	}
	return r.match.String()
}

// AppliesEnv says whether the rule is followed on the clusters of an environment ("" for a
// cluster that declares none).
func (r *Rule) AppliesEnv(env string) bool {
	if env == "" {
		env = EnvUndeclared
	}
	return !slices.Contains(r.offIn, env)
}

// OffInListed are the environments where the rule is not followed, none for all.
func (r *Rule) OffInListed() []string { return slices.Clone(r.offIn) }

// ExceptListed is the regular expression of the exception, empty for none.
func (r *Rule) ExceptListed() string {
	if r.except == nil {
		return ""
	}
	return r.except.String()
}

// Wants says whether the name of an object passes the match of the rule, and is not set aside by
// its exception.
func (r *Rule) Wants(object string) bool {
	return (r.match == nil || r.match.MatchString(object)) && (r.except == nil || !r.except.MatchString(object))
}

// WantsBroker says whether the rule is about a broker.
func (r *Rule) WantsBroker(id int32) bool {
	return len(r.brokers) == 0 || slices.Contains(r.brokers, id)
}

// WantsAny says whether the rule is about one of the brokers (a host runs several).
func (r *Rule) WantsAny(ids []int32) bool {
	if len(r.brokers) == 0 {
		return true
	}
	return slices.ContainsFunc(ids, r.WantsBroker)
}

// Describe writes the condition: "broker.network_idle < 0.3 for 5m", and for a relative rule
// "topic.produced vs 1d < -50% (floor 10) for 10m"; the conditions added follow the main one, "host.cpu_busy > 0.9 and
// host.memory_used_ratio >= 0.85 for 10m".
func (r *Rule) Describe() string {
	s := r.Def.Name
	if r.Relative() {
		s += " vs " + r.Vs
	}
	s += " " + r.Op + " " + strconv.FormatFloat(r.Value, 'g', -1, 64)
	if r.Relative() {
		s += "%"
		if r.Floor > 0 {
			s += " (floor " + strconv.FormatFloat(r.Floor, 'g', -1, 64) + ")"
		}
	}
	for _, c := range r.And {
		s += " and " + c.Def.Name + " " + c.Op + " " + strconv.FormatFloat(c.Value, 'g', -1, 64)
	}
	if r.For > 0 {
		d := r.For.String() // 5m0s, 1h0m0s: the zeros of the units that are not there are noise
		if strings.HasSuffix(d, "m0s") {
			d = d[:len(d)-2]
		}
		if strings.HasSuffix(d, "h0m") {
			d = d[:len(d)-2]
		}
		s += " for " + d
	}
	return s
}

// bad is a value that is not a finite number: it compares false with everything, or always.
func bad(v float64) bool { return math.IsNaN(v) || math.IsInf(v, 0) }
