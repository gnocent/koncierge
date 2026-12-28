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
	// LargestDiskShare: see partitioning.
	LargestDiskShare *float64 `json:"largest_disk_share,omitempty"`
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
	// Lists says what the lists of topics hold in all, when top cut them.
	Lists *partLists `json:"lists,omitempty"`
}

type partLists struct {
	Under        partList `json:"under"`
	Over         partList `json:"over"`
	Concentrated partList `json:"concentrated"`
}

// partList is what a whole list holds: its topics by family, the most first, and the reason that more than half of them share.
type partList struct {
	Families []partFamily `json:"families"`
	Cause    *partCause   `json:"cause,omitempty"`
	// Shares is what the whole list of the over partitioned topics weighs: their added parts of the replicas of the cluster and of
	// its writes. Absent for the other lists and when no topic of the list has its shares.
	Shares *partShares `json:"shares,omitempty"`
}

type partFamily struct {
	Family string `json:"family"`
	Topics int    `json:"topics"`
}

type partCause struct {
	Kind   string `json:"kind"`
	Group  string `json:"group,omitempty"`
	Topics int    `json:"topics"`
}

// overSharesOf adds up the shares of the rows that have them; nil when none has.
func overSharesOf(rows []partRow) *partShares {
	var sum *partShares
	for _, r := range rows {
		if r.Shares == nil {
			continue
		}
		if sum == nil {
			sum = &partShares{}
		}
		sum.Replicas += r.Shares.Replicas
		sum.Writes += r.Shares.Writes
	}
	return sum
}

// partListOf sums up the n rows of a list, the topic and the reasons of each given by row.
func partListOf(n int, row func(int) (string, []partReason), family func(string) string) partList {
	families, causes := map[string]int{}, map[partCause]int{}
	for i := range n {
		topic, reasons := row(i)
		families[family(topic)]++
		seen := map[partCause]bool{}
		for _, x := range reasons {
			if k := (partCause{Kind: x.Kind, Group: x.Group}); !seen[k] {
				seen[k] = true
				causes[k]++
			}
		}
	}
	out := partList{Families: []partFamily{}}
	for f, topics := range families {
		out.Families = append(out.Families, partFamily{f, topics})
	}
	slices.SortFunc(out.Families, func(a, b partFamily) int {
		return cmp.Or(cmp.Compare(b.Topics, a.Topics), cmp.Compare(a.Family, b.Family))
	})
	// Several reasons may pass the half: the most shared one, then by name.
	for k, topics := range causes {
		k.Topics = topics
		if c := out.Cause; 2*topics > n && (c == nil || cmp.Or(cmp.Compare(topics, c.Topics), cmp.Compare(c.Kind, k.Kind), cmp.Compare(c.Group, k.Group)) > 0) {
			out.Cause = &k
		}
	}
	return out
}

// top is a copy of the view with each list cut to its first n, and what the lists of topics hold in all. The view itself is
// the one of the memo: it is left as it is.
func (v *partitioningView) top(n int, family func(string) string) *partitioningView {
	out := *v
	out.Lists = &partLists{
		Under:        partListOf(len(v.Under), func(i int) (string, []partReason) { return v.Under[i].Topic, v.Under[i].Reasons }, family),
		Over:         partListOf(len(v.Over), func(i int) (string, []partReason) { return v.Over[i].Topic, v.Over[i].Reasons }, family),
		Concentrated: partListOf(len(v.Concentrated), func(i int) (string, []partReason) { return v.Concentrated[i].Topic, nil }, family),
	}
	out.Lists.Over.Shares = overSharesOf(v.Over)
	out.Under, out.Over, out.Concentrated = v.Under[:min(n, len(v.Under))], v.Over[:min(n, len(v.Over))], v.Concentrated[:min(n, len(v.Concentrated))]
	h := &out.Heaviest
	h.Produced, h.Read, h.Size = h.Produced[:min(n, len(h.Produced))], h.Read[:min(n, len(h.Read))], h.Size[:min(n, len(h.Size))]
	return &out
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
			row := partRow{Topic: tp.Name, Partitions: len(tp.Partitions), Team: team(tp.Name), Reasons: v.Reasons, Shares: v.Shares, Proposal: v.Proposal, NoProposal: v.NoProposal, LargestDiskShare: v.LargestDiskShare}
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
	top, err := api.IntParam(r, "top", 0, 1, 10000)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	// The same filters as the list of the topics, so that the counts are those of the list: the nature (the topics of the users, or all
	// of them for a search by name), the name, the family, the team and the tag.
	q := strings.ToLower(r.URL.Query().Get("q"))
	if nature == "" {
		nature = NatureUser
		if api.BoolParam(r, "internal", false) || q != "" || r.URL.Query().Get("group") != "" {
			nature = NatureAll
		}
	}
	family := r.URL.Query().Get("family")
	scope, err := c.topicScopeOf(r, v, nil)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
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
		return scope.keeps(tp) && (nature == NatureAll || declared.natureOf(tp) == nature) && (family == "" || families.Topic(tp.Name) == family) &&
			(!byTeam || teams.Topic(tp.Name) == team) && (q == "" || topicMatches(q, tp.Name, families.Topic(tp.Name), teams.Topic(tp.Name))) &&
			(tag == "" || slices.Contains(catalog[tp.Name].Tags, tag))
	}
	key := nature + "|" + family + "|" + team + "|" + q + "|" + tag + "|" + scope.key()
	if byTeam {
		key += "|t"
	}
	out := c.partMemo.viewOf(r.Context(), c, v, key, func(w *partWorld) *partitioningView {
		return partitioningViewOf(w, keep, teams.Topic)
	})
	if top > 0 {
		out = out.top(top, families.Topic)
	}
	api.WriteJSON(w, http.StatusOK, out)
}
