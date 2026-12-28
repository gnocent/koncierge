package clusters

import (
	"net/http"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/diag"
	"koncierge/internal/security"
)

// The filters that the lists share, read from the query: absent or empty means no
// filter, so a request without them is answered as it always was; a value that
// does not mean anything is a 400, never an empty list.

// minParam reads a threshold: a whole number of 0 or more, 0 when absent (which
// keeps everything, as 0 does).
func minParam(r *http.Request, name string) (int64, error) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return 0, nil
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 0 {
		return 0, api.BadRequest("invalid " + name + "=" + v + " (expected a whole number, 0 or more)")
	}
	return n, nil
}

// choiceParam reads a parameter that takes one of a few values; the case is ignored
// and the value returned is the one of the list.
func choiceParam(r *http.Request, name string, allowed ...string) (string, error) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return "", nil
	}
	if i := slices.IndexFunc(allowed, func(a string) bool { return strings.EqualFold(a, v) }); i >= 0 {
		return allowed[i], nil
	}
	return "", api.BadRequest("invalid " + name + "=" + v + " (expected " + strings.Join(allowed, ", ") + ")")
}

// The values of the health of a topic, a group or a family.
var (
	topicHealths = []string{"ok", "under_replicated", "under_min_isr", "offline"}
	stateHealths = []string{diag.StateOK, diag.StateWarn, diag.StateBad}
	// groupStates are those that Kafka gives a group: the classic protocol's, those that the consumer protocol of
	// Kafka 4 adds (Assigning, Reconciling), NotReady (a streams group) and Unknown, which also stands for every
	// name that Koncierge does not list (group_nature.go).
	groupStates = []string{"Stable", "PreparingRebalance", "CompletingRebalance", "Empty", "Dead", "Assigning", "Reconciling", "NotReady", "Unknown"}
	// groupTypes are the types that Kafka 4 gives a group.
	groupTypes = []string{"classic", "consumer", "share", "streams"}
	// groupTrends are the slopes of the lag a list is filtered by (up_to_date: nothing waits).
	groupTrends = []string{diag.TrendRising, diag.TrendStable, diag.TrendFalling, trendUpToDate}
)

// groupType is the type of a group: a broker that does not say it (before ListGroups v5) has only
// classic groups.
func groupType(t string) string {
	if t == "" {
		return "classic"
	}
	return t
}

// topicFilters are those of the list of topics that need what a topic holds.
type topicFilters struct {
	health, readers                 string // readers is any or none
	minBytes, minLag, minPartitions int64
	minMeanSize                     int64 // a topic whose mean size is not known is not kept
}

func topicFiltersOf(r *http.Request) (f topicFilters, err error) {
	if f.health, err = choiceParam(r, "health", topicHealths...); err != nil {
		return f, err
	}
	if f.readers, err = choiceParam(r, "readers", "any", "none"); err != nil {
		return f, err
	}
	if f.minBytes, err = minParam(r, "min_bytes"); err != nil {
		return f, err
	}
	if f.minLag, err = minParam(r, "min_lag"); err != nil {
		return f, err
	}
	if f.minPartitions, err = minParam(r, "min_partitions"); err != nil {
		return f, err
	}
	f.minMeanSize, err = minParam(r, "min_mean_size")
	return f, err
}

func (f topicFilters) keep(o *topicOut) bool {
	if f.health != "" && !hasHealth(o, f.health) {
		return false
	}
	if (f.readers == "any" && o.Readers == 0) || (f.readers == "none" && (o.NoReader == nil || !*o.NoReader)) {
		return false
	}
	if f.minMeanSize > 0 && (o.MeanSize == nil || *o.MeanSize < f.minMeanSize) {
		return false
	}
	return orZero(o.Bytes) >= f.minBytes && o.Lag >= f.minLag && int64(o.Partitions) >= f.minPartitions
}

// hasHealth says whether a topic is in a state, by inclusion: a partition offline is also under its
// minimum ISR and under-replicated, so the topic that has one is found by each of the three; "ok" is
// a topic that has none of them.
func hasHealth(o *topicOut, health string) bool {
	switch health {
	case "offline":
		return o.Offline > 0
	case "under_min_isr":
		return o.UnderMinISR > 0 || o.Offline > 0
	case "under_replicated":
		return o.UnderReplicated > 0 || o.UnderMinISR > 0 || o.Offline > 0
	}
	return o.UnderReplicated == 0 && o.UnderMinISR == 0 && o.Offline == 0
}

// groupFilters are the state of a group in Kafka, its health and its lag, how it is
// coordinated, whether it runs and its verdict.
type groupFilters struct {
	state, health          string
	typ                    string   // one of groupTypes
	trend                  string   // one of groupTrends
	nature                 string   // one of groupNatures
	coordination, activity string   // manual or coordinated; active, inactive or unknown
	verdicts               []string // none: every verdict; else those of the filter
	minLag                 int64
	balance                string // one of balanceStates
}

// verdictsParam reads the verdict filter: one or several verdicts, repeated (verdict=a&verdict=b) or
// separated by commas (verdict=a,b), the case and the spaces around a value ignored. A value that is not
// a verdict is a 400, never an empty list.
func verdictsParam(r *http.Request) ([]string, error) {
	var out []string
	for _, v := range r.URL.Query()["verdict"] {
		for _, name := range strings.Split(v, ",") {
			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}
			i := slices.IndexFunc(diag.VerdictNames, func(a string) bool { return strings.EqualFold(a, name) })
			if i < 0 {
				return nil, api.BadRequest("invalid verdict=" + name + " (expected " + strings.Join(diag.VerdictNames, ", ") + ")")
			}
			if !slices.Contains(out, diag.VerdictNames[i]) {
				out = append(out, diag.VerdictNames[i])
			}
		}
	}
	return out, nil
}

func groupFiltersOf(r *http.Request) (f groupFilters, err error) {
	if f.state, err = choiceParam(r, "state", groupStates...); err != nil {
		return f, err
	}
	if f.health, err = choiceParam(r, "health", stateHealths...); err != nil {
		return f, err
	}
	if f.typ, err = choiceParam(r, "type", groupTypes...); err != nil {
		return f, err
	}
	if f.trend, err = choiceParam(r, "trend", groupTrends...); err != nil {
		return f, err
	}
	if f.nature, err = choiceParam(r, "nature", groupNatures...); err != nil {
		return f, err
	}
	if f.coordination, err = choiceParam(r, "coordination", diag.CoordManual, diag.CoordCoordinated); err != nil {
		return f, err
	}
	if f.activity, err = choiceParam(r, "activity", diag.ActivityActive, diag.ActivityInactive, diag.ActivityUnknown); err != nil {
		return f, err
	}
	if f.verdicts, err = verdictsParam(r); err != nil {
		return f, err
	}
	if f.balance, err = choiceParam(r, "balance", balanceStates...); err != nil {
		return f, err
	}
	f.minLag, err = minParam(r, "min_lag")
	return f, err
}

// groupCoordination is how a group is coordinated: "manual" when the API says so, else "coordinated".
func groupCoordination(o *groupOut) string {
	if o.Coordination == diag.CoordManual {
		return diag.CoordManual
	}
	return diag.CoordCoordinated
}

// groupActivity says whether a group runs: a coordinated group by its members, a manual one by what
// its commits say; unknown for a manual group that is not judged (a view at a date, or live before the
// first reading): the column of the list says "unknown (not judged)", and the block that counts it is
// Unknown.
func groupActivity(o *groupOut) string {
	if o.Coordination != diag.CoordManual {
		if o.Members > 0 {
			return diag.ActivityActive
		}
		return diag.ActivityInactive
	}
	if o.Active == "" {
		return diag.ActivityUnknown
	}
	return o.Active
}

// groupCounts are the groups by value of the filters that have blocks, each counted with the
// other filters on (its own off), so that a block says what it would give.
type groupCounts struct {
	// Type has a key for each type present: the four types of Kafka 4 at 0, and any other that a group has.
	Type         map[string]int `json:"type"`
	Coordination map[string]int `json:"coordination"`
	Activity     map[string]int `json:"activity"`
	Verdict      map[string]int `json:"verdict"`
	// Class counts the groups to deal with and those that drain, every filter on: no block owns it, and `none` those that have no class (healthy,
	// up to date, not judged, a speed not measured), so that the three add up to the groups listed. Trend has the
	// four slopes and `unmeasured` (no position, or a speed not measured: no block, so that the blocks add up to the total), the
	// others on and its own off.
	Class map[string]int `json:"class"`
	Trend map[string]int `json:"trend"`
	// Late counts the groups listed whose oldest unread message has waited lateAgeMs or more: the late ones of the board.
	Late int `json:"late"`
	// Nature has app, connect and streams; State the five states of the classic protocol always, and the others
	// (Assigning, Reconciling, NotReady, Unknown) when a group is in one. The other filters on, its own off.
	Nature map[string]int `json:"nature"`
	State  map[string]int `json:"state"`
	// Balance has the six states of the balance of the load between the members, the other filters on and its own off.
	Balance map[string]int `json:"balance"`
}

// classNone is the count of the groups that have no class.
const classNone = "none"

func newGroupCounts() groupCounts {
	c := groupCounts{
		Type:         make(map[string]int, len(groupTypes)),
		Coordination: map[string]int{diag.CoordCoordinated: 0, diag.CoordManual: 0},
		Activity:     map[string]int{diag.ActivityActive: 0, diag.ActivityInactive: 0, diag.ActivityUnknown: 0},
		Verdict:      make(map[string]int, len(diag.VerdictNames)),
		Class:        map[string]int{diag.ClassAct: 0, diag.ClassEasing: 0, classNone: 0},
		Trend:        make(map[string]int, len(groupTrends)),
		Nature:       map[string]int{natureApp: 0, natureConnect: 0, natureStreams: 0},
		State:        newStateCounts(),
		Balance:      make(map[string]int, len(balanceStates)),
	}
	for _, name := range balanceStates {
		c.Balance[name] = 0
	}
	for _, name := range groupTrends {
		c.Trend[name] = 0
	}
	c.Trend[trendUnmeasured] = 0
	for _, name := range diag.VerdictNames {
		c.Verdict[name] = 0
	}
	for _, t := range groupTypes {
		c.Type[t] = 0
	}
	return c
}

// verdictName is the name of the verdict of a group, empty when it has none.
func verdictName(o *groupOut) string {
	if o.Verdict == nil {
		return ""
	}
	return o.Verdict.Name
}

// keep says whether a group passes every filter, and counts it. A count has every other filter on and its own off,
// except the classes, which have all of them on.
func (f groupFilters) keep(o *groupOut, c *groupCounts) bool {
	if !((f.health == "" || o.Health == f.health) && orZero(o.Lag) >= f.minLag) {
		return false
	}
	coord, act, verdict, trend, nature, state := groupCoordination(o), groupActivity(o), verdictName(o), groupTrendOf(o), rowNature(o), normState(o.State)
	typ := groupType(o.Type)
	balance := ""
	if o.Balance != nil {
		balance = o.Balance.State
	}
	// Each filter, whether the group passes it.
	const (
		fType = iota
		fCoord
		fAct
		fVerdict
		fTrend
		fNature
		fState
		fBalance
		filters
		none = -1
	)
	oks := [filters]bool{
		fType:    f.typ == "" || f.typ == typ,
		fCoord:   f.coordination == "" || f.coordination == coord,
		fAct:     f.activity == "" || f.activity == act,
		fVerdict: len(f.verdicts) == 0 || slices.Contains(f.verdicts, verdict),
		fTrend:   f.trend == "" || f.trend == trend,
		fNature:  f.nature == "" || f.nature == nature,
		fState:   f.state == "" || strings.EqualFold(f.state, state),
		fBalance: f.balance == "" || f.balance == balance,
	}
	// others says whether the group passes every filter but the one skipped.
	others := func(skip int) bool {
		for i, ok := range oks {
			if i != skip && !ok {
				return false
			}
		}
		return true
	}
	if others(fCoord) {
		c.Coordination[coord]++
	}
	if others(fAct) {
		c.Activity[act]++
	}
	if others(fVerdict) {
		c.Verdict[verdict]++
	}
	if others(fType) {
		c.Type[typ]++
	}
	if others(fTrend) {
		if trend == "" {
			trend = trendUnmeasured
		}
		c.Trend[trend]++
	}
	if others(fNature) {
		c.Nature[nature]++
	}
	if others(fState) {
		c.State[state]++
	}
	if others(fBalance) && balance != "" {
		c.Balance[balance]++
	}
	keep := others(none)
	if keep {
		if o.Class == "" {
			c.Class[classNone]++
		} else {
			c.Class[o.Class]++
		}
		if o.Behind != nil && o.Behind.Age() >= lateAgeMs {
			c.Late++
		}
	}
	return keep
}

// familyFilters are the health of a family, its lag and its size.
type familyFilters struct {
	health          string
	minLag, minSize int64
}

func familyFiltersOf(r *http.Request) (f familyFilters, err error) {
	if f.health, err = choiceParam(r, "health", stateHealths...); err != nil {
		return f, err
	}
	if f.minLag, err = minParam(r, "min_lag"); err != nil {
		return f, err
	}
	f.minSize, err = minParam(r, "min_bytes")
	return f, err
}

func (f familyFilters) keep(v *diag.FamilyView) bool {
	return (f.health == "" || v.State == f.health) && v.Lag >= f.minLag && v.Bytes >= f.minSize
}

// accountFilters are the mechanism of an account, the team that owns it and whether
// no ACL names it.
type accountFilters struct {
	mechanism string
	noACL     bool
}

func accountFiltersOf(r *http.Request) (f accountFilters, err error) {
	if f.mechanism, err = choiceParam(r, "mechanism", "SCRAM-SHA-256", "SCRAM-SHA-512"); err != nil {
		return f, err
	}
	switch v := strings.ToLower(r.URL.Query().Get("no_acl")); v {
	case "", "0", "false", "no", "off":
	case "1", "true", "yes", "on":
		f.noACL = true
	default:
		return f, api.BadRequest("invalid no_acl=" + v + " (expected 1 or 0)")
	}
	return f, nil
}

func (f accountFilters) keep(u security.SCRAMUser) bool {
	return f.mechanism == "" || slices.ContainsFunc(u.Mechanisms, func(m security.SCRAMMechanism) bool { return m.Mechanism == f.mechanism })
}

// quotaTeam is the team of a quota: that of the principal User:<name> that it names.
// A quota of a client, of an address or of the default user has none, no team
// being tied to anything but a principal.
func (h *handlers) quotaTeam(q security.Quota) string {
	for _, e := range q.Entity {
		if e.Type == security.QuotaUser && e.Name != "" {
			return h.reg.teamsNow().Principal(security.Principal(e.Name))
		}
	}
	return ""
}
