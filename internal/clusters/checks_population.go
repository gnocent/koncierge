package clusters

import (
	"cmp"
	"slices"
	"strconv"

	"koncierge/internal/checks"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// What the six checks look at, element by element, for the drawing of the screen: asked with population=1.

// maxPopulationTopics bounds the topics listed: past it, only those with a risk on their copies or an unclean
// election are, and the counts say the rest.
const maxPopulationTopics = 3000

// maxPopulationFamilies bounds the families listed: those apart, without a majority or read in part come first.
const maxPopulationFamilies = 200

type populationBroker struct {
	ID   int32  `json:"id"`
	Rack string `json:"rack"`
	// Config is read, old (the last reading failed, the values are kept) or unread.
	Config   string   `json:"config"`
	ConfigAt int64    `json:"config_at,omitempty"`
	Reason   string   `json:"reason,omitempty"`
	Apart    []string `json:"apart"`
	// Unjudged: the checks of the brokers that could not look at this one.
	Unjudged []string `json:"unjudged,omitempty"`
}

type populationTopic struct {
	Name string `json:"name"`
	// Family is the rank in families, nil without one.
	Family   *int   `json:"family,omitempty"`
	LeftOut  string `json:"left_out,omitempty"`
	MinISR   int    `json:"min_isr,omitempty"`
	Replicas int    `json:"replicas,omitempty"`
	Copies   string `json:"copies,omitempty"`
	Unclean  bool   `json:"unclean,omitempty"`
	// Uncompared: the settings on which it is not compared with its family.
	Uncompared []string `json:"uncompared,omitempty"`
}

type copiesTally struct {
	OK     int `json:"ok"`
	Weak   int `json:"weak"`
	Few    int `json:"few"`
	Moving int `json:"moving"`
	Unread int `json:"unread"`
}

type checksPopulation struct {
	Brokers       []populationBroker `json:"brokers"`
	Families      []checks.Family    `json:"families"`
	FamiliesTotal int                `json:"families_total"`
	Topics        []populationTopic  `json:"topics"`
	Copies        copiesTally        `json:"copies"`
	TopicsTotal   int                `json:"topics_total"`
}

// boundFamilies gives the families to list, and the rank of each by its name: one left out has none.
func boundFamilies(all []checks.Family) ([]checks.Family, map[string]int) {
	list := append([]checks.Family{}, all...)
	if len(list) > maxPopulationFamilies {
		order := map[string]int{checks.FamilyApart: 0, checks.FamilyNoMajority: 1, checks.FamilyPartial: 2}
		after := func(f checks.Family) int {
			if n, ok := order[f.State]; ok {
				return n
			}
			return len(order)
		}
		slices.SortStableFunc(list, func(a, b checks.Family) int { return cmp.Compare(after(a), after(b)) })
		list = list[:maxPopulationFamilies]
	}
	rank := make(map[string]int, len(list))
	for i, f := range list {
		rank[f.Name] = i
	}
	return list, rank
}

func compareNames(a, b populationTopic) int { return cmp.Compare(a.Name, b.Name) }

func (c *Cluster) checksPopulation(t *source.Topology, rep checks.Report) *checksPopulation {
	families, rank := boundFamilies(rep.Families)
	p := &checksPopulation{Brokers: make([]populationBroker, 0, len(t.Brokers)), Families: families,
		FamiliesTotal: len(rep.Families), Topics: make([]populationTopic, 0, len(t.Topics))}
	apart := brokersApart(t)
	ids := diag.Identities(t)
	for _, b := range t.Brokers {
		out := populationBroker{ID: b.ID, Rack: b.Rack, Config: "read", ConfigAt: b.ConfigAt, Apart: append([]string{}, apart[b.ID]...), Unjudged: brokerUnjudged(b, ids[b.ID])}
		if b.ConfigErr != nil {
			out.Config, out.Reason = "old", b.ConfigErr.Reason
		}
		if len(b.Config) == 0 {
			out.Config, out.ConfigAt = "unread", 0
		}
		p.Brokers = append(p.Brokers, out)
	}
	slices.SortFunc(p.Brokers, func(a, b populationBroker) int { return cmp.Or(cmp.Compare(a.Rack, b.Rack), cmp.Compare(a.ID, b.ID)) })

	declared := c.declaredTopics()
	in := c.checksInput(t)
	for i, ct := range in.Topics {
		out := populationTopic{Name: ct.Name, Replicas: ct.Replication, Unclean: ct.Set[uncleanKey] == "true"}
		if n, ok := rank[ct.Family]; ok {
			out.Family = &n
		}
		switch nature := declared.natureOf(&t.Topics[i]); {
		case nature == NatureStreams:
			out.LeftOut, out.Family = "streams", nil
		case nature != NatureUser:
			out.LeftOut, out.Family = "internal", nil
		case ct.Family != "" && checks.IsDeadLetter(ct.Name):
			out.LeftOut = "dead_letter"
		}
		if out.Family != nil && out.LeftOut == "" {
			out.Uncompared = checks.Uncompared(ct, in.ReplicationUnread)
		}
		// The minimum read, never the default that a refused topic is given.
		out.MinISR, _ = strconv.Atoi(ct.Settings[checks.KeyMinISR])
		switch {
		case ct.ConfigUnread || in.ReplicationUnread || (ct.Replication <= 0 && !ct.Reassigning):
			out.Copies = "unread"
			p.Copies.Unread++
		case ct.Reassigning:
			out.Copies = "moving"
			p.Copies.Moving++
		case ct.Replication < 3:
			out.Copies = "few"
			p.Copies.Few++
		case out.MinISR == 1:
			out.Copies = "weak"
			p.Copies.Weak++
		default:
			p.Copies.OK++
		}
		p.Topics = append(p.Topics, out)
	}
	p.TopicsTotal = len(p.Topics)
	if len(p.Topics) > maxPopulationTopics {
		p.Topics = slices.DeleteFunc(p.Topics, func(tp populationTopic) bool { return tp.Copies == "" && !tp.Unclean })
		if len(p.Topics) > maxPopulationTopics {
			risk := func(tp populationTopic) int {
				if tp.Unclean || tp.Copies == "weak" {
					return 0
				}
				return 1
			}
			slices.SortFunc(p.Topics, func(a, b populationTopic) int { return cmp.Or(cmp.Compare(risk(a), risk(b)), compareNames(a, b)) })
			p.Topics = p.Topics[:maxPopulationTopics]
		}
	}
	slices.SortFunc(p.Topics, compareNames)
	return p
}
