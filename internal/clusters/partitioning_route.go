package clusters

import (
	"cmp"
	"net/http"
	"slices"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/model"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// heavyShown is how many of the heaviest partitions the view lists by measure.
const heavyShown = 50

// partRow is a topic of the lists "under partitioned" and "over partitioned".
type partRow struct {
	Topic      string        `json:"topic"`
	Partitions int           `json:"partitions"`
	Team       string        `json:"team,omitempty"`
	Reasons    []partReason  `json:"reasons"`
	Shares     *partShares   `json:"shares,omitempty"`
	Proposal   *partProposal `json:"proposal,omitempty"`
	NoProposal string        `json:"no_proposal,omitempty"`
}

// heavyRow is one of the heaviest partitions of the cluster.
type heavyRow struct {
	Topic     string  `json:"topic"`
	Partition int32   `json:"partition"`
	Value     float64 `json:"value"`
	Leader    int32   `json:"leader"`
	Team      string  `json:"team,omitempty"`
	// Single says that the topic has this one partition: more partitions would spread it, and nothing can be said of an
	// unequal share.
	Single bool `json:"single,omitempty"`
}

type concRow struct {
	Topic      string `json:"topic"`
	Partitions int    `json:"partitions"`
	Team       string `json:"team,omitempty"`
	// Brokers is how many brokers hold a replica of the topic.
	Brokers int `json:"brokers"`
	// RuleBroken is how many of its partitions break the rule of the racks.
	RuleBroken int `json:"rule_broken"`
}

type partHeader struct {
	Judged       int `json:"judged"`
	Under        int `json:"under"`
	Over         int `json:"over"`
	Fine         int `json:"fine"`
	Unknown      int `json:"unknown"`
	Concentrated int `json:"concentrated"`
	RuleBroken   int `json:"rule_broken"`
	// RuleBrokenTopics is how many topics have a partition that breaks the rule of the racks (RuleBroken counts the partitions).
	RuleBrokenTopics int            `json:"rule_broken_topics"`
	Brokers          int            `json:"brokers"`
	Thresholds       partThresholds `json:"thresholds"`
}

// partitioningView is the answer of GET /clusters/{id}/partitioning.
type partitioningView struct {
	Live         bool       `json:"live"`
	Header       partHeader `json:"header"`
	Under        []partRow  `json:"under"`
	Over         []partRow  `json:"over"`
	Concentrated []concRow  `json:"concentrated"`
	Heaviest     struct {
		Produced []heavyRow `json:"produced"`
		Read     []heavyRow `json:"read"`
		Size     []heavyRow `json:"size"`
	} `json:"heaviest"`
}

// worstUnder orders the under partitioned topics: the highest figure over its threshold first.
func worstUnder(r partRow) float64 {
	worst := 0.0
	for _, x := range r.Reasons {
		if x.Threshold > 0 {
			worst = max(worst, x.Value/x.Threshold)
		}
	}
	return worst
}

// partitioningViewOf builds the view over a world, for the topics that keep selects.
func partitioningViewOf(w *partWorld, keep func(*source.Topic) bool, team func(string) string) *partitioningView {
	out := &partitioningView{Live: true, Under: []partRow{}, Over: []partRow{}, Concentrated: []concRow{}}
	out.Header.Brokers, out.Header.Thresholds = len(w.topo.Brokers), thresholdsOf(w.c.partitioningCfg())
	for _, h := range []*[]heavyRow{&out.Heaviest.Produced, &out.Heaviest.Read, &out.Heaviest.Size} {
		*h = []heavyRow{}
	}
	var produced, read, size []heavyRow
	for i := range w.topo.Topics {
		tp := &w.topo.Topics[i]
		if !keep(tp) {
			continue
		}
		d := w.summaries()[tp.Name]
		v := d.Verdict
		out.Header.Judged++
		switch v.Verdict {
		case "under", "over":
			row := partRow{Topic: tp.Name, Partitions: len(tp.Partitions), Team: team(tp.Name), Reasons: v.Reasons, Shares: v.Shares, Proposal: v.Proposal, NoProposal: v.NoProposal}
			if v.Verdict == "under" {
				out.Header.Under++
				out.Under = append(out.Under, row)
			} else {
				out.Header.Over++
				out.Over = append(out.Over, row)
			}
		case "fine":
			out.Header.Fine++
		default:
			out.Header.Unknown++
		}
		out.Header.RuleBroken += d.RuleBroken
		if d.RuleBroken > 0 {
			out.Header.RuleBrokenTopics++
		}
		if d.Concentrated {
			out.Header.Concentrated++
			holding := map[int32]bool{}
			for _, p := range tp.Partitions {
				for _, id := range p.Replicas {
					holding[id] = true
				}
			}
			out.Concentrated = append(out.Concentrated, concRow{Topic: tp.Name, Partitions: len(tp.Partitions), Team: team(tp.Name), Brokers: len(holding), RuleBroken: d.RuleBroken})
		}
		for _, l := range w.loads[tp.Name] {
			row := heavyRow{Topic: tp.Name, Partition: l.Partition, Leader: l.Leader, Team: team(tp.Name), Single: len(tp.Partitions) == 1}
			if l.MsgIn >= 0 {
				r := row
				r.Value = l.MsgIn
				produced = append(produced, r)
			}
			if l.MsgOut >= 0 {
				r := row
				r.Value = l.MsgOut
				read = append(read, r)
			}
			if l.Size >= 0 {
				r := row
				r.Value = float64(l.Size)
				size = append(size, r)
			}
		}
	}
	slices.SortFunc(out.Under, func(a, b partRow) int {
		return cmp.Or(-cmp.Compare(worstUnder(a), worstUnder(b)), cmp.Compare(a.Topic, b.Topic))
	})
	slices.SortFunc(out.Over, func(a, b partRow) int {
		return cmp.Or(-cmp.Compare(a.Partitions, b.Partitions), cmp.Compare(a.Topic, b.Topic))
	})
	slices.SortFunc(out.Concentrated, func(a, b concRow) int {
		return cmp.Or(cmp.Compare(a.Brokers, b.Brokers), cmp.Compare(a.Topic, b.Topic))
	})
	top := func(rows []heavyRow) []heavyRow {
		slices.SortFunc(rows, func(a, b heavyRow) int {
			return cmp.Or(-cmp.Compare(a.Value, b.Value), cmp.Compare(a.Topic, b.Topic), cmp.Compare(a.Partition, b.Partition))
		})
		return rows[:min(len(rows), heavyShown)]
	}
	out.Heaviest.Produced, out.Heaviest.Read, out.Heaviest.Size = top(produced), top(read), top(size)
	for _, h := range []*[]heavyRow{&out.Heaviest.Produced, &out.Heaviest.Read, &out.Heaviest.Size} {
		if *h == nil {
			*h = []heavyRow{}
		}
	}
	return out
}

// partitioning answers GET /clusters/{id}/partitioning: the topics under and over partitioned, the heaviest partitions and the
// topics held by few brokers. Live only: the rates and the lag are those of the collection.
func (h *handlers) partitioning(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	if !v.Live {
		api.WriteJSON(w, http.StatusOK, &partitioningView{Live: false, Under: []partRow{}, Over: []partRow{}, Concentrated: []concRow{}})
		return
	}
	nature, err := choiceParam(r, "nature", topicNatures...)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	// The same filters as the list of the topics, so that the counts are those of the list: the nature (the topics of the users, or all
	// of them for a search by name), the name, the family, the team and the tag.
	q := strings.ToLower(r.URL.Query().Get("q"))
	if nature == "" {
		nature = NatureUser
		if api.BoolParam(r, "internal", false) || q != "" {
			nature = NatureAll
		}
	}
	family := r.URL.Query().Get("family")
	team, byTeam := teamParam(r)
	tag := tagParam(r)
	var catalog map[string]store.CatalogEntry
	if tag != "" {
		if catalog, err = h.catalogByTopic(r, c.Cfg.ID); err != nil {
			h.s.Fail(w, r, err)
			return
		}
	}
	families := model.NewFamilies(c.Cfg.Families)
	teams := h.reg.teamsNow()
	declared := c.declaredTopics()
	keep := func(tp *source.Topic) bool {
		return (nature == NatureAll || declared.natureOf(tp) == nature) && (family == "" || families.Topic(tp.Name) == family) &&
			(!byTeam || teams.Topic(tp.Name) == team) && (q == "" || strings.Contains(strings.ToLower(tp.Name), q)) &&
			(tag == "" || slices.Contains(catalog[tp.Name].Tags, tag))
	}
	key := nature + "|" + family + "|" + team + "|" + q + "|" + tag
	if byTeam {
		key += "|t"
	}
	out := c.partMemo.viewOf(r.Context(), c, v, key, func(w *partWorld) *partitioningView {
		return partitioningViewOf(w, keep, teams.Topic)
	})
	api.WriteJSON(w, http.StatusOK, out)
}
