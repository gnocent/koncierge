package clusters

import (
	"encoding/json"
	"maps"
	"slices"
	"strconv"

	"koncierge/internal/api"
	"koncierge/internal/model"
	"koncierge/internal/placement"
	"koncierge/internal/source"
)

// A rebalance may be limited to a part of the cluster: a family of topics, a team, or some topics. The plan is then computed on
// the partitions of that part alone (all the brokers are kept: they are where the copies go), and what the plan is judged by,
// the disks of the brokers and what blocks it, is the cluster whole.

// maxScopeTopics bounds the topics a scope names.
const maxScopeTopics = 100

// placementScope is the part of the cluster a rebalance is limited to: one of Family, Team and Topics. The topics that Kafka
// declares internal (__consumer_offsets and the like) are left out unless Internal says otherwise, however the part is named.
type placementScope struct {
	Family   string   `json:"family,omitempty"`
	Team     string   `json:"team,omitempty"`
	Topics   []string `json:"topics,omitempty"`
	Internal bool     `json:"internal,omitempty"`
}

// checkScope refuses a scope or avoided brokers where they do not belong, or ill formed.
func checkScope(b actionBody) error {
	if b.Kind != actRebalance {
		if b.Within != nil {
			return api.BadRequest("within applies to a rebalance, not to " + b.Kind)
		}
		if len(b.Avoid) > 0 {
			return api.BadRequest("avoid applies to a rebalance, not to " + b.Kind)
		}
		return nil
	}
	if sc := b.Within; sc != nil {
		named := 0
		for _, set := range []bool{sc.Family != "", sc.Team != "", len(sc.Topics) > 0} {
			if set {
				named++
			}
		}
		if named != 1 {
			return api.BadRequest("a scope names a family, a team or topics, one of them")
		}
		if len(sc.Topics) > maxScopeTopics {
			return api.BadRequest("a scope names " + strconv.Itoa(maxScopeTopics) + " topics at most")
		}
		seen := map[string]bool{}
		for _, t := range sc.Topics {
			if t == "" || seen[t] {
				return api.BadRequest("a topic is named once in a scope, and has a name")
			}
			seen[t] = true
		}
	}
	seen := map[int32]bool{}
	for _, id := range b.Avoid {
		if seen[id] {
			return api.BadRequest("a broker is avoided once")
		}
		seen[id] = true
	}
	return nil
}

// scopeSel is a scope resolved on a reading of the cluster.
type scopeSel struct {
	scope placementScope
	in    map[string]bool // the topics of the part
	left  []string        // the internal topics that the scope covers and leaves out, sorted
}

// scopeOf resolves the scope of a request on the topics of a reading: a family, a team or a topic that is not there is a 400.
func (c *Cluster) scopeOf(topo *source.Topology, sc *placementScope) (*scopeSel, error) {
	if sc == nil {
		return nil, nil
	}
	sel := &scopeSel{scope: *sc, in: map[string]bool{}}
	var match func(name string) bool
	switch {
	case sc.Family != "":
		fam := model.NewFamilies(c.Cfg.Families)
		match = func(name string) bool { return fam.Topic(name) == sc.Family }
	case sc.Team != "":
		ts := c.teamsNow()
		if ts == nil || !slices.Contains(ts.Names(), sc.Team) {
			return nil, api.BadRequest("unknown team " + sc.Team)
		}
		match = func(name string) bool { return ts.Topic(name) == sc.Team }
	default:
		match = func(string) bool { return false }
	}
	known := map[string]bool{}
	found := false
	for _, tp := range topo.Topics {
		known[tp.Name] = true
		if len(sc.Topics) == 0 && match(tp.Name) {
			found = true
		}
		if !(len(sc.Topics) > 0 && slices.Contains(sc.Topics, tp.Name) || len(sc.Topics) == 0 && match(tp.Name)) {
			continue
		}
		if tp.Internal && !sc.Internal {
			sel.left = append(sel.left, tp.Name)
			continue
		}
		sel.in[tp.Name] = true
	}
	if sc.Family != "" && !found {
		return nil, api.BadRequest("unknown family " + sc.Family)
	}
	for _, t := range sc.Topics {
		if !known[t] {
			return nil, api.BadRequest("unknown topic " + t)
		}
	}
	slices.Sort(sel.left)
	return sel, nil
}

// reduce keeps the partitions of the part and all the brokers.
func (s *scopeSel) reduce(pc placement.Cluster) placement.Cluster {
	out := placement.Cluster{Brokers: pc.Brokers}
	for _, p := range pc.Partitions {
		if s.in[p.Topic] {
			out.Partitions = append(out.Partitions, p)
		}
	}
	return out
}

// target names the job: family:<name>, team:<name>, topics:<n>.
func (s *scopeSel) target() string {
	switch {
	case s.scope.Family != "":
		return "family:" + s.scope.Family
	case s.scope.Team != "":
		return "team:" + s.scope.Team
	}
	return "topics:" + strconv.Itoa(len(s.in))
}

// scopeView is what the preview says of the part: which, how much of the cluster it is, and what it leaves alone.
type scopeView struct {
	Kind              string   `json:"kind"` // family, team, topics
	Name              string   `json:"name,omitempty"`
	Topics            []string `json:"topics,omitempty"` // for a scope of topics, those it covers, sorted: the internal ones left out are not there
	Internal          bool     `json:"internal,omitempty"`
	InternalLeft      []string `json:"internal_left,omitempty"` // the internal topics that the scope covers and leaves out, sorted
	TopicCount        int      `json:"topic_count"`
	Partitions        int      `json:"partitions"`
	Bytes             int64    `json:"bytes"`
	ClusterPartitions int      `json:"cluster_partitions"`
	ClusterBytes      int64    `json:"cluster_bytes"`
	// OutsideRule counts the partitions outside the part that break the rule of the racks: a rebalance of the part leaves them be, a
	// rebalance of the cluster puts them right.
	OutsideRule int `json:"outside_rule,omitempty"`
}

func (s *scopeSel) view(full placement.Cluster) *scopeView {
	v := &scopeView{Internal: s.scope.Internal, TopicCount: len(s.in), ClusterPartitions: len(full.Partitions)}
	switch {
	case s.scope.Family != "":
		v.Kind, v.Name = "family", s.scope.Family
	case s.scope.Team != "":
		v.Kind, v.Name = "team", s.scope.Team
	default:
		v.Kind, v.Topics = "topics", slices.Sorted(maps.Keys(s.in))
	}
	v.InternalLeft = slices.Clone(s.left)
	for _, p := range full.Partitions {
		stored := p.Size * int64(len(p.Replicas))
		v.ClusterBytes += stored
		if s.in[p.Topic] {
			v.Partitions++
			v.Bytes += stored
		}
	}
	v.OutsideRule = placement.RuleBroken(full, func(p placement.Partition) bool { return !s.in[p.Topic] })
	return v
}

// jobRequest is what a rebalance asked, as its job keeps it.
type jobRequest struct {
	Within   *placementScope       `json:"within,omitempty"`
	Avoid    []int32               `json:"avoid,omitempty"`
	Criteria []placement.Criterion `json:"criteria,omitempty"`
	CapCPU   float64               `json:"cap_cpu,omitempty"`
	CapNet   int64                 `json:"cap_net,omitempty"`
	Rate     int64                 `json:"rate"`
}

// requestOf is what a rebalance asked, kept in its job: the next plan is prepared from it, and the end of the job is measured against
// its criteria. nil for the other kinds.
func requestOf(b actionBody, rate int64) json.RawMessage {
	if b.Kind != actRebalance {
		return nil
	}
	out, err := json.Marshal(jobRequest{b.Within, b.Avoid, b.Criteria, b.CapCPU, b.CapNet, rate})
	if err != nil {
		return nil
	}
	return out
}
