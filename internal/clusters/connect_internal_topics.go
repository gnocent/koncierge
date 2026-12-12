package clusters

import (
	"regexp"
	"slices"
	"strings"
	"sync/atomic"

	"koncierge/internal/config"
	"koncierge/internal/source"
)

// The internal topics of a Connect cluster (config, offsets, status). Connect's API does not name them: they are recognised by their
// name (three topics of the same prefix, ending in -config(s), -offset(s), -status(es), with - _ or .), and attached only when there is
// one triplet and one Connect cluster. Never a guess between several.

var internalTopicName = regexp.MustCompile(`^(.+)[-_.](configs?|offsets?|status(?:es)?)$`)

// internalRoles are the roles in the order they are shown.
var internalRoles = []string{"config", "offsets", "status"}

// internalDefect is a control that failed. Value is the figure it is about (the partitions, the replication, the min ISR, a count of
// partitions); none for not_compacted and config_unread.
type internalDefect struct {
	Code  string `json:"code"`
	Value int64  `json:"value,omitempty"`
}

type internalTopic struct {
	Role    string           `json:"role"`
	Topic   string           `json:"topic"`
	Defects []internalDefect `json:"defects"`
}

// internalTopicsOut is the answer: Found with its items, or Reason ("none": no triplet; "ambiguous": several triplets or several
// Connect clusters) and no item. Not read at all (no topology) is nil, left to the caller.
type internalTopicsOut struct {
	Found bool `json:"found"`
	// Declared says that the administrator named the three topics: they win over the recognition by name.
	Declared bool            `json:"declared,omitempty"`
	Reason   string          `json:"reason,omitempty"`
	Items    []internalTopic `json:"items"`
}

// internalTopicsFor is what a Connect cluster says of its internal topics when its administrator declared them (they are controlled
// as found, a topic that does not exist is the defect "absent"), and the recognition by name otherwise.
func internalTopicsFor(topo *source.Topology, cn config.Connect, connects int) internalTopicsOut {
	if !cn.InternalTopics.Declared() {
		return internalTopicsOf(topo, connects)
	}
	byName := make(map[string]*source.Topic, len(topo.Topics))
	for i := range topo.Topics {
		byName[topo.Topics[i].Name] = &topo.Topics[i]
	}
	want := min(3, len(topo.Brokers))
	out := internalTopicsOut{Found: true, Declared: true, Items: []internalTopic{}}
	for _, it := range []struct{ role, name string }{{"config", cn.InternalTopics.Config}, {"offsets", cn.InternalTopics.Offsets}, {"status", cn.InternalTopics.Status}} {
		item := internalTopic{Role: it.role, Topic: it.name}
		if tp := byName[it.name]; tp == nil {
			item.Defects = []internalDefect{{Code: "absent"}}
		} else {
			item.Defects = internalDefects(tp, it.role, want)
		}
		out.Items = append(out.Items, item)
	}
	return out
}

// declaredTopics are the topics that the Connect clusters of a cluster declare as their internal topics. They come from the
// configuration alone: no read, one pass per request.
// Each name maps to the name of the Connect cluster that declares it (the first one in the configuration order).
type declaredTopics map[string]string

func declaredTopicsOf(cfgs []config.Connect) declaredTopics {
	var out declaredTopics
	for _, cn := range cfgs {
		if !cn.InternalTopics.Declared() {
			continue
		}
		if out == nil {
			out = declaredTopics{}
		}
		for _, n := range []string{cn.InternalTopics.Config, cn.InternalTopics.Offsets, cn.InternalTopics.Status} {
			if _, ok := out[n]; !ok {
				out[n] = cn.Name
			}
		}
	}
	return out
}

// internalViewsBuilt counts the topologies filtered of the declared topics (one per plan): the test that a request builds one.
var internalViewsBuilt atomic.Int64

// internalPlan is what a request computes once for all the Connect clusters of a cluster: the topology without the topics that a
// Connect declared, and the number of Connect clusters.
type internalPlan struct {
	topo     *source.Topology
	view     *source.Topology
	connects int
}

func newInternalPlan(topo *source.Topology, cfgs []config.Connect) *internalPlan {
	p := &internalPlan{topo: topo, view: topo, connects: len(cfgs)}
	if taken := declaredTopicsOf(cfgs); len(taken) > 0 {
		internalViewsBuilt.Add(1)
		view := *topo
		view.Topics = make([]source.Topic, 0, len(topo.Topics))
		for _, tp := range topo.Topics {
			if taken[tp.Name] == "" {
				view.Topics = append(view.Topics, tp)
			}
		}
		p.view = &view
	}
	return p
}

// of is internalTopicsFor for one Connect cluster among those of the cluster: the recognition by name of one that declares nothing
// counts every Connect cluster (a triplet left by a declaring one is not given to the other: the rule of an undeclared cluster is unchanged), and never takes a topic that another declared.
func (p *internalPlan) of(cn config.Connect) internalTopicsOut {
	if cn.InternalTopics.Declared() {
		return internalTopicsFor(p.topo, cn, p.connects)
	}
	return internalTopicsFor(p.view, cn, p.connects)
}

// internalTopicsAmong is the plan for one Connect cluster alone (tests); a request builds the plan once.
func internalTopicsAmong(topo *source.Topology, cfgs []config.Connect, cn config.Connect) internalTopicsOut {
	return newInternalPlan(topo, cfgs).of(cn)
}

// internalTopicsOf recognises the triplet in the topology and controls it. connects is the number of Connect clusters of the cluster.
func internalTopicsOf(topo *source.Topology, connects int) internalTopicsOut {
	triplets := map[string]map[string]*source.Topic{}
	for i := range topo.Topics {
		tp := &topo.Topics[i]
		m := internalTopicName.FindStringSubmatch(tp.Name)
		if m == nil || tp.Internal {
			continue
		}
		role := map[byte]string{'c': "config", 'o': "offsets", 's': "status"}[m[2][0]]
		if triplets[m[1]] == nil {
			triplets[m[1]] = map[string]*source.Topic{}
		}
		if triplets[m[1]][role] == nil {
			triplets[m[1]][role] = tp
		}
	}
	var whole []map[string]*source.Topic
	for _, p := range slices.Sorted(mapKeys(triplets)) {
		if len(triplets[p]) == len(internalRoles) {
			whole = append(whole, triplets[p])
		}
	}
	out := internalTopicsOut{Items: []internalTopic{}}
	switch {
	case len(whole) == 0:
		out.Reason = "none"
		return out
	case len(whole) > 1 || connects != 1:
		out.Reason = "ambiguous"
		return out
	}
	out.Found = true
	want := min(3, len(topo.Brokers))
	for _, role := range internalRoles {
		tp := whole[0][role]
		out.Items = append(out.Items, internalTopic{Role: role, Topic: tp.Name, Defects: internalDefects(tp, role, want)})
	}
	return out
}

func mapKeys[V any](m map[string]V) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// internalDefects runs the controls on one topic; want is the replication it should have (3, or the number of brokers when fewer).
func internalDefects(tp *source.Topic, role string, want int) []internalDefect {
	d := []internalDefect{}
	if tp.ConfigUnread {
		d = append(d, internalDefect{Code: "config_unread"})
	} else if !strings.Contains(tp.Config["cleanup.policy"], "compact") {
		d = append(d, internalDefect{Code: "not_compacted"})
	}
	if role == "config" && len(tp.Partitions) != 1 {
		d = append(d, internalDefect{Code: "config_partitions", Value: int64(len(tp.Partitions))})
	}
	rf := 0
	var under, noLeader int64
	for i, p := range tp.Partitions {
		if i == 0 || len(p.Replicas) < rf {
			rf = len(p.Replicas)
		}
		if len(p.ISR) < len(p.Replicas) {
			under++
		}
		if p.Leader < 0 {
			noLeader++
		}
	}
	if len(tp.Partitions) > 0 && rf < want {
		d = append(d, internalDefect{Code: "replication", Value: int64(rf)})
	}
	if !tp.ConfigUnread && tp.MinISR > 0 && rf > 0 && int(tp.MinISR) >= rf {
		d = append(d, internalDefect{Code: "min_isr", Value: int64(tp.MinISR)})
	}
	if under > 0 {
		d = append(d, internalDefect{Code: "under_replicated", Value: under})
	}
	if noLeader > 0 {
		d = append(d, internalDefect{Code: "no_leader", Value: noLeader})
	}
	return d
}
