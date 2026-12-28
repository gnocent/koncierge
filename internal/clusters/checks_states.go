package clusters

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/checks"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// The state of each of the six checks, for the screen and the assistant: what was judged, what was not read, what is
// old. A check is "passed" only when nothing it looks at was left unread or old.

const (
	checkFound    = "found"
	checkUnjudged = "unjudged"
	checkPartial  = "partial"
	checkNothing  = "nothing"
	checkPassed   = "passed"
)

const (
	checkUnitBrokers = "brokers"
	checkUnitTopics  = "topics"

	listenersKey  = "listeners"
	uncleanKey    = "unclean.leader.election.enable"
	autoCreateKey = "auto.create.topics.enable"

	// minPeerListeners is the number of brokers diag needs to say which listeners are the odd ones.
	minPeerListeners = 3
	// topicConfigStale is the age beyond which the configuration of a topic is said old (never under two periods).
	topicConfigStale = 30 * time.Minute
)

type topicTally struct {
	Judged int `json:"judged"`
	Unread int `json:"unread"`
	Old    int `json:"old"`
	Of     int `json:"of"`
}

type familyTally struct {
	Same       int `json:"same"`
	Apart      int `json:"apart"`
	NoMajority int `json:"no_majority"`
	Partial    int `json:"partial"`
	Small      int `json:"small"`
}

// checkState is one check. Judged (the Old ones included), Unread, Old and Of count Unit.
type checkState struct {
	Check  string `json:"check"`
	State  string `json:"state"`
	Level  string `json:"level,omitempty"`
	Unit   string `json:"unit"`
	Judged int    `json:"judged"`
	Unread int    `json:"unread"`
	Old    int    `json:"old"`
	OldAt  int64  `json:"old_at,omitempty"`
	Of     int    `json:"of"`
	// Apart: the distinct brokers, or for family_outlier topics, that depart from the others.
	Apart int `json:"apart,omitempty"`
	// Few and Moving: min_isr_one, the topics under 3 replicas, which it does not look at, and those under
	// reassignment, which it cannot judge yet.
	Few    int `json:"few,omitempty"`
	Moving int `json:"moving,omitempty"`
	// NoAddress: listeners_differ, the brokers read that announce no address to compare.
	NoAddress int `json:"no_address,omitempty"`
	// Topics: unclean_election, which also looks at the topics.
	Topics    *topicTally  `json:"topics,omitempty"`
	Key       string       `json:"key,omitempty"`
	Value     string       `json:"value,omitempty"`
	AllowedBy *int         `json:"allowed_by,omitempty"`
	Tracked   *int         `json:"tracked,omitempty"`
	Families  *familyTally `json:"families,omitempty"`
}

// topicReading is what was read of one topic of the input.
type topicReading struct {
	unread   bool  // the configuration
	noFactor bool  // the replication factor
	oldAt    int64 // the date of a configuration kept from a past reading, 0 when it is of this one
}

func topicReadingOf(t *source.Topology, i int, ct checks.Topic, replicationUnread bool) topicReading {
	r := topicReading{unread: ct.ConfigUnread, noFactor: replicationUnread || (ct.Replication <= 0 && !ct.Reassigning)}
	// Nothing marks a failed reading of a topic: only the age of what is kept tells it. An unknown date says nothing.
	limit := max(topicConfigStale.Milliseconds(), 2*t.Config.EveryMs)
	if at := t.Topics[i].ConfigAt; !r.unread && at > 0 && t.At-at > limit {
		r.oldAt = at
	}
	return r
}

// oldest is the earliest of the dates that are known.
func oldest(a, b int64) int64 {
	if a == 0 || (b > 0 && b < a) {
		return b
	}
	return a
}

// boolHolders is the brokers that carry a boolean key: how many, those that permit it, and whether they split evenly.
func boolHolders(brokers []source.Broker, key string) (carry int, permit []int32, tie bool) {
	for _, b := range brokers {
		if v, ok := b.Config[key]; ok {
			carry++
			if v == "true" {
				permit = append(permit, b.ID)
			}
		}
	}
	return carry, permit, carry > 0 && 2*len(permit) == carry
}

// brokersApart is, by broker, the checks where it departs from the others: the findings bound their objects, this does
// not. A tie puts nobody apart.
func brokersApart(t *source.Topology) map[int32][]string {
	out := map[int32][]string{}
	for _, g := range diag.ComparePeers(t.Brokers, t.At).Gaps {
		if g.Tie {
			continue
		}
		for _, v := range g.Differ {
			if !slices.Contains(out[v.Broker], checks.CheckBrokerConfigDiffers) {
				out[v.Broker] = append(out[v.Broker], checks.CheckBrokerConfigDiffers)
			}
		}
	}
	for id, i := range diag.Identities(t) {
		if slices.Contains(i.Odd, diag.OddListeners) {
			out[id] = append(out[id], checks.CheckListenersDiffer)
		}
	}
	for _, c := range []struct{ check, key string }{{checks.CheckAutoCreate, autoCreateKey}, {checks.CheckUncleanElection, uncleanKey}} {
		if _, permit, tie := boolHolders(t.Brokers, c.key); !tie {
			for _, id := range permit {
				out[id] = append(out[id], c.check)
			}
		}
	}
	return out
}

// brokerUnjudged lists the checks of the brokers that could not look at b, as checkStates counts them.
func brokerUnjudged(b source.Broker, identity diag.Identity) []string {
	var out []string
	if len(b.Config) == 0 {
		out = append(out, checks.CheckBrokerConfigDiffers)
	}
	if identity.Source == diag.IdentityCollected {
		out = append(out, checks.CheckListenersDiffer)
	}
	if _, ok := b.Config[autoCreateKey]; !ok {
		out = append(out, checks.CheckAutoCreate)
	}
	if _, ok := b.Config[uncleanKey]; !ok {
		out = append(out, checks.CheckUncleanElection)
	}
	return out
}

// checkStates gives the six checks, in the order of the screen, from the report of the same topology.
func (c *Cluster) checkStates(t *source.Topology, rep checks.Report) []checkState {
	in := c.checksInput(t)
	level := map[string]string{}
	rank := map[string]int{checks.Info: 1, checks.Warn: 2, checks.Severe: 3}
	worsen := func(check, sev string) {
		if rank[sev] > rank[level[check]] {
			level[check] = sev
		}
	}
	for _, f := range rep.Findings {
		worsen(f.Check, f.Severity)
	}

	// broker is the tally of a check of the brokers: judged says which brokers were read for it.
	broker := func(check string, judged func(source.Broker) bool) checkState {
		s := checkState{Check: check, Unit: checkUnitBrokers, Of: len(t.Brokers)}
		for _, b := range t.Brokers {
			if !judged(b) {
				s.Unread++
				continue
			}
			s.Judged++
			if b.ConfigErr != nil {
				s.Old++
				s.OldAt = oldest(s.OldAt, b.ConfigAt)
			}
		}
		return s
	}
	// settle gives the state, the first that holds.
	settle := func(s checkState, tie, nothing bool) checkState {
		unread, old := s.Unread+s.Moving, s.Old
		if s.Topics != nil {
			unread, old = unread+s.Topics.Unread, old+s.Topics.Old
		}
		switch {
		case level[s.Check] != "":
			s.State, s.Level = checkFound, level[s.Check]
		case s.Judged == 0 && (s.Unit == checkUnitBrokers || unread > 0):
			s.State = checkUnjudged
		case unread > 0 || old > 0 || tie:
			s.State = checkPartial
		case nothing:
			s.State = checkNothing
		default:
			s.State = checkPassed
		}
		if s.State != checkPassed {
			s.Value = ""
		}
		return s
	}

	apart := map[string]int{checks.CheckFamilyOutlier: rep.TopicsApart}
	for _, list := range brokersApart(t) {
		for _, check := range list {
			apart[check]++
		}
	}

	read := func(b source.Broker) bool { return len(b.Config) > 0 }
	differs := broker(checks.CheckBrokerConfigDiffers, read)
	if differs.Judged > 0 {
		n := diag.ComparePeers(t.Brokers, t.At).Tracked
		differs.Tracked = &n
	}

	ids := diag.Identities(t)
	addressed := func(b source.Broker) bool { return ids[b.ID].Source != diag.IdentityCollected }
	listening := func(b source.Broker) bool { return addressed(b) || ids[b.ID].Unaddressed }
	listeners := broker(checks.CheckListenersDiffer, listening)
	listeners.Key = listenersKey
	sets := map[string]int{}
	for _, b := range t.Brokers {
		if !addressed(b) {
			if listening(b) {
				listeners.NoAddress++
			}
			continue
		}
		var names []string
		for _, l := range ids[b.ID].Listeners {
			names = append(names, l.Name)
		}
		slices.Sort(names)
		sets[strings.Join(names, ",")]++
	}
	compared := listeners.Judged - listeners.NoAddress
	split := len(sets) > 1
	for set, n := range sets {
		split = split && 2*n <= compared
		listeners.Value = set // the only one when it passes
	}

	// boolean is a check of a setting that permits something: one broker that permits it against the others is found
	// here, with the severity given; a majority that permits it is a finding of the report.
	boolean := func(check, key, apartSev string) (checkState, bool) {
		s := broker(check, func(b source.Broker) bool { _, ok := b.Config[key]; return ok })
		carry, permit, tie := boolHolders(t.Brokers, key)
		s.Key, s.Value = key, strconv.FormatBool(false)
		if carry > 0 {
			n := len(permit)
			s.AllowedBy = &n
		}
		if len(permit) > 0 && 2*len(permit) < carry {
			worsen(check, apartSev)
		}
		return s, tie
	}
	auto, autoTie := boolean(checks.CheckAutoCreate, autoCreateKey, checks.Info)
	unclean, uncleanTie := boolean(checks.CheckUncleanElection, uncleanKey, checks.Warn)

	unclean.Topics = &topicTally{Of: len(in.Topics)}
	minISR := checkState{Check: checks.CheckMinISROne, Unit: checkUnitTopics, Of: len(in.Topics), Key: checks.KeyMinISR}
	family := checkState{Check: checks.CheckFamilyOutlier, Unit: checkUnitTopics, Families: &familyTally{}}
	lowest := 0
	// The topics of a family too small to be compared are not of this check, read or not.
	tooFew := map[string]bool{}
	for _, f := range rep.Families {
		tooFew[f.Name] = f.TooFew()
	}
	for i, ct := range in.Topics {
		r := topicReadingOf(t, i, ct, in.ReplicationUnread)
		if r.unread {
			unclean.Topics.Unread++
		} else {
			unclean.Topics.Judged++
			if r.oldAt > 0 {
				unclean.Topics.Old++
				unclean.OldAt = oldest(unclean.OldAt, r.oldAt)
			}
		}
		switch {
		case r.unread || r.noFactor:
			minISR.Unread++
		case ct.Reassigning:
			minISR.Moving++
		case ct.Replication < 3:
			minISR.Few++
		default:
			minISR.Judged++
			if r.oldAt > 0 {
				minISR.Old++
				minISR.OldAt = oldest(minISR.OldAt, r.oldAt)
			}
			if v, err := strconv.Atoi(ct.Settings[checks.KeyMinISR]); err == nil && (lowest == 0 || v < lowest) {
				lowest = v
			}
		}
		if r.oldAt > 0 && !tooFew[ct.Family] && checks.ReadInFamily(ct, in.ReplicationUnread) {
			family.Old++
			family.OldAt = oldest(family.OldAt, r.oldAt)
		}
	}
	if lowest > 0 {
		minISR.Value = strconv.Itoa(lowest)
	}

	familiesCompared, noMajority := false, false
	for _, f := range rep.Families {
		if !f.TooFew() {
			family.Of += f.Topics
			family.Unread += f.Unread
			family.Judged += f.Topics - f.Unread
		}
		familiesCompared = familiesCompared || len(f.Compared) > 0
		switch f.State {
		case checks.FamilySame:
			family.Families.Same++
		case checks.FamilyApart:
			family.Families.Apart++
		case checks.FamilyNoMajority:
			family.Families.NoMajority++
			noMajority = true
		case checks.FamilyPartial:
			family.Families.Partial++
		case checks.FamilySmall:
			family.Families.Small++
		}
		// A family apart on one setting can lack a norm on another.
		for _, k := range f.Compared {
			noMajority = noMajority || k.Value == ""
		}
	}

	familyState := settle(family, noMajority, !familiesCompared)
	// What the report skips for the factor not read is not judged, even with nothing to compare: the morning check says so.
	if familyState.State == checkNothing && slices.ContainsFunc(rep.Skipped, func(s checks.Skipped) bool {
		return s.Check == checks.CheckFamilyOutlier && s.Reason == checks.ReasonReplicationUnread
	}) {
		familyState.State = checkUnjudged
	}

	out := []checkState{
		settle(differs, false, differs.Judged < 2),
		settle(listeners, split, compared < minPeerListeners),
		settle(auto, autoTie, false),
		settle(unclean, uncleanTie, false),
		settle(minISR, false, minISR.Judged == 0),
		familyState,
	}
	for i := range out {
		out[i].Apart = apart[out[i].Check]
	}
	return out
}
