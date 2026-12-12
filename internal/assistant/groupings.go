package assistant

import (
	"cmp"
	"fmt"
	"net/url"
	"slices"
	"strings"
)

// The groupings answer in one call what a list would make the model add up
// over pages, wrongly past its first fifty lines: the families of topics and
// of groups, and what the loss of a rack, a machine or a broker would do.

func groupingTools() []*Tool {
	return []*Tool{
		{
			Name: "families",
			Description: "The families of topics of a cluster (the prefix of their names, or the rules of the configuration), each " +
				"with its topics, partitions, size, produced and read rates, the consumer groups that read it, their lag, and its partitions " +
				"in trouble: \"which family takes the most space?\", \"where is the lag?\". list_topics with family then lists one. With team, " +
				"the families of one team (\"what does the team payments produce, family by family?\") with limit and sort, and how many the team has " +
				"in all (families_of_team): say \"5 of 9\" when the limit cuts them. Sorted by rate, the families of a team are a chart." + chartHint,
			Params: object(nil, map[string]any{
				"cluster": argCluster,
				"q":       prop("string", "Only the families whose name contains this."),
				"team":    prop("string", "Only the families of the topics this team owns (teams tool), each counting those topics only; - for the topics no team owns."),
				"sort":    enum("Criterion of the order, largest first (name: alphabetical).", "size", "rate", "read", "lag", "topics", "partitions", "groups", "name"),
				"limit":   argLimit,
				"at":      argAt,
			}),
			run: families,
		},
		{
			Name: "group_families",
			Description: "The families of consumer groups of a cluster (the prefix of their names), each with its consumer groups, their lag " +
				"added up, how many are stopped with a lag or have a growing lag, and what they read: \"which teams are behind?\". " +
				"list_groups with family then lists one.",
			Params: object(nil, map[string]any{
				"cluster": argCluster,
				"q":       prop("string", "Only the families whose name contains this."),
				"sort":    enum("Criterion of the order, largest first (name: alphabetical).", "lag", "groups", "stopped", "growing", "read", "name"),
				"limit":   argLimit,
				"at":      argAt,
			}),
			run: groupFamilies,
		},
		{
			Name: "what_if_lost",
			Description: "What the loss of a rack, a machine or a broker would do now: the partitions that would go offline, fall " +
				"under their minimum ISR (writes with acks=all refused) or lose a replica, the leaders that would move, and the " +
				"topics most affected. \"What if rack B goes down?\", \"can I stop broker 4?\".",
			Params: object([]string{"scope", "name"}, map[string]any{
				"cluster": argCluster,
				"scope":   enum("What is lost.", "rack", "machine", "broker"),
				"name":    prop("string", "The name of the rack or of the machine, or the id of the broker."),
				"at":      argAt,
			}),
			run: whatIfLost,
		},
	}
}

func families(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if err := x.at(a, q); err != nil {
		return nil, err
	}
	sortBy := a.str("sort")
	if sortBy == "" {
		sortBy = "size"
	}
	key := map[string]string{"size": "bytes"}[sortBy]
	if key == "" {
		key = sortBy
	}
	q.Set("sort", key)
	if sortBy != "name" {
		q.Set("desc", "true")
	}
	if s := a.str("q"); s != "" {
		q.Set("q", s)
	}
	team := a.str("team")
	if team != "" {
		q.Set("team", team)
	}
	limit := a.limit(20, 50)
	q.Set("limit", fmt.Sprint(limit))
	var page struct {
		At    int64 `json:"at"`
		Total int   `json:"total"`
		Items []struct {
			Name            string   `json:"name"`
			Topics          int      `json:"topics"`
			Partitions      int      `json:"partitions"`
			Bytes           int64    `json:"bytes"`
			Rate            float64  `json:"rate"`
			Read            float64  `json:"read"`
			Groups          int      `json:"groups"`
			Lag             int64    `json:"lag"`
			Delay           *float64 `json:"delay"`
			Trouble         int      `json:"trouble"`
			UnderReplicated int      `json:"under_replicated"`
			Offline         int      `json:"offline"`
		} `json:"items"`
	}
	if err := x.get("/clusters/"+esc(id)+"/families", q, &page); err != nil {
		return nil, err
	}
	type out struct {
		Name            string   `json:"name"`
		Topics          int      `json:"topics"`
		Partitions      int      `json:"partitions"`
		DiskBytes       int64    `json:"disk_bytes"`
		Produced        float64  `json:"produced_msg_s"`
		Read            float64  `json:"read_msg_s"`
		Groups          int      `json:"groups_reading"`
		Lag             int64    `json:"lag,omitempty"`
		Delay           *float64 `json:"delay_s,omitempty"`
		Late            int      `json:"readings_in_trouble,omitempty"`
		UnderReplicated int      `json:"partitions_under_replicated,omitempty"`
		Offline         int      `json:"partitions_offline,omitempty"`
		Link            string   `json:"link"`
	}
	link := url.Values{"tab": {"topics"}}
	if v := q.Get("at"); v != "" {
		link.Set("at", v)
	}
	res := []out{}
	for _, f := range page.Items {
		link.Set("family", f.Name)
		o := out{f.Name, f.Topics, f.Partitions, f.Bytes, round(f.Rate), round(f.Read), f.Groups, f.Lag, nil, f.Trouble, f.UnderReplicated, f.Offline,
			x.link("/c/"+esc(id)+"/org", link)}
		if f.Delay != nil {
			d := round(*f.Delay)
			o.Delay = &d
		}
		res = append(res, o)
	}
	ans := map[string]any{"cluster": id, "sort": sortBy, "families_in_cluster": page.Total,
		"note": "disk_bytes counts every replica; read_msg_s adds up the consumer groups (a topic read by two groups is read twice)."}
	if team != "" {
		// The families of the topics a team owns, each counting only those: the total is the team's, said as such.
		delete(ans, "families_in_cluster")
		ans["team"], ans["families_of_team"] = team, page.Total
		ans["note"] = fmt.Sprintf("%v Each family counts only the topics of the team; families_of_team is how many it has, %d are listed.", ans["note"], len(res))
		// A chart for the question about what a team produces: the families it has, by produced rate.
		if sortBy == "rate" && len(res) > 0 {
			bars := make([]ChartItem, len(res))
			for i, f := range res {
				bars[i] = ChartItem{Label: f.Name, Value: f.Produced, Link: f.Link}
			}
			at := page.At
			if at == 0 {
				at = x.env.Now.UnixMilli()
			}
			if cid := x.deposit(barsChart("families_rate", "messages/s", id, 0, at, at, bars, page.Total)); cid != "" {
				ans["chart_id"] = cid
			}
		}
	}
	return fit(ans, "families", res), nil
}

func groupFamilies(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	q := url.Values{"limit": {"10000"}}
	if err := x.at(a, q); err != nil {
		return nil, err
	}
	var list struct {
		Total int `json:"total"`
		Items []struct {
			Name    string  `json:"name"`
			Family  string  `json:"family"`
			Members int     `json:"members"`
			Lag     *int64  `json:"lag"`
			Rate    float64 `json:"rate"`
			Growing bool    `json:"growing"`
			Health  string  `json:"health"`
			coordination
		} `json:"items"`
	}
	if err := x.get("/clusters/"+esc(id)+"/groups", q, &list); err != nil {
		return nil, err
	}
	type behind struct {
		name string
		lag  int64
	}
	type family struct {
		Name    string  `json:"name"`
		Groups  int     `json:"groups"`
		Lag     int64   `json:"lag"`
		Stopped int     `json:"stopped_with_lag,omitempty"`
		Growing int     `json:"lag_growing,omitempty"`
		Read    float64 `json:"read_msg_s"`
		Worst   []ref   `json:"most_behind"`
		Link    string  `json:"link"`
		worst   []behind
	}
	by := map[string]*family{}
	needle := strings.ToLower(a.str("q"))
	for _, g := range list.Items {
		if needle != "" && !strings.Contains(strings.ToLower(g.Family), needle) {
			continue
		}
		f := by[g.Family]
		if f == nil {
			f = &family{Name: g.Family}
			by[g.Family] = f
		}
		var lag int64
		if g.Lag != nil {
			lag = *g.Lag
		}
		f.Groups++
		f.Lag += lag
		f.Read += g.Rate
		if !g.reads(g.Members) && lag > 0 {
			f.Stopped++
		}
		if g.Growing {
			f.Growing++
		}
		if lag > 0 {
			f.worst = append(f.worst, behind{g.Name, lag})
		}
	}
	link := url.Values{"tab": {"groups"}}
	if v := q.Get("at"); v != "" {
		link.Set("at", v)
	}
	res := []*family{}
	for _, f := range by {
		slices.SortFunc(f.worst, func(a, b behind) int { return cmp.Or(cmp.Compare(b.lag, a.lag), cmp.Compare(a.name, b.name)) })
		f.Worst = []ref{}
		for _, w := range top(f.worst, 3) {
			f.Worst = append(f.Worst, ref{Name: w.name, Value: w.lag, Link: x.link("/c/"+esc(id)+"/g/"+esc(w.name), nil)})
		}
		f.Read = round(f.Read)
		link.Set("family", f.Name)
		f.Link = x.link("/c/"+esc(id)+"/org", link)
		res = append(res, f)
	}
	sortBy := a.str("sort")
	if sortBy == "" {
		sortBy = "lag"
	}
	measure := map[string]func(f *family) float64{
		"lag": func(f *family) float64 { return float64(f.Lag) }, "groups": func(f *family) float64 { return float64(f.Groups) },
		"stopped": func(f *family) float64 { return float64(f.Stopped) }, "growing": func(f *family) float64 { return float64(f.Growing) },
		"read": func(f *family) float64 { return f.Read },
	}[sortBy]
	slices.SortFunc(res, func(a, b *family) int {
		if measure == nil {
			return cmp.Compare(a.Name, b.Name)
		}
		return cmp.Or(cmp.Compare(measure(b), measure(a)), cmp.Compare(a.Name, b.Name))
	})
	ans := map[string]any{"cluster": id, "sort": sortBy, "families_in_cluster": len(res)}
	if list.Total > len(list.Items) {
		ans["warning"] = fmt.Sprintf("only the first %d of %d groups were read", len(list.Items), list.Total)
	}
	return fit(ans, "families", top(res, a.limit(20, 50))), nil
}

func whatIfLost(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	scope, name := a.str("scope"), a.str("name")
	if scope != "rack" && scope != "machine" && scope != "broker" {
		return nil, fmt.Errorf("scope must be rack, machine or broker")
	}
	if name == "" {
		return nil, fmt.Errorf("name is required: the rack, the machine or the id of the broker")
	}
	q := url.Values{"scope": {scope}, "name": {name}}
	if err := x.at(a, q); err != nil {
		return nil, err
	}
	var e struct {
		Brokers         []int32 `json:"brokers"`
		Offline         int     `json:"offline"`
		UnderMinISR     int     `json:"under_min_isr"`
		UnderReplicated int     `json:"under_replicated"`
		LeadersMoved    int     `json:"leaders_moved"`
		Topics          []struct {
			Name            string `json:"name"`
			Partitions      int    `json:"partitions"`
			Offline         int    `json:"offline"`
			UnderMinISR     int    `json:"under_min_isr"`
			UnderReplicated int    `json:"under_replicated"`
		} `json:"topics"`
		TopicsTotal int `json:"topics_total"`
	}
	if err := x.get("/clusters/"+esc(id)+"/exposure", q, &e); err != nil {
		return nil, err
	}
	type affected struct {
		Name            string `json:"name"`
		Partitions      int    `json:"partitions"`
		Offline         int    `json:"offline,omitempty"`
		UnderMinISR     int    `json:"under_min_isr,omitempty"`
		UnderReplicated int    `json:"under_replicated,omitempty"`
		Link            string `json:"link"`
	}
	topics := []affected{}
	for _, t := range top(e.Topics, 20) {
		topics = append(topics, affected{t.Name, t.Partitions, t.Offline, t.UnderMinISR, t.UnderReplicated, x.link("/c/"+esc(id)+"/t/"+esc(t.Name), nil)})
	}
	screen := map[string]string{"rack": "/rack/", "machine": "/m/", "broker": "/b/"}[scope] + esc(name)
	verdict := "safe: every partition keeps enough replicas in sync"
	switch {
	case e.Offline > 0:
		verdict = "partitions would go offline: reading and writing them would fail"
	case e.UnderMinISR > 0:
		verdict = "partitions would fall under their minimum ISR: writes with acks=all would be refused"
	case e.UnderReplicated > 0:
		verdict = "every partition stays available, with fewer copies until it comes back"
	}
	return map[string]any{"cluster": id, "scope": scope, "name": name, "brokers_lost": e.Brokers, "verdict": verdict,
		"partitions_offline": e.Offline, "partitions_under_min_isr": e.UnderMinISR, "partitions_under_replicated": e.UnderReplicated,
		"leaders_moved": e.LeadersMoved, "topics_most_affected": topics, "topics_affected": e.TopicsTotal,
		"note": "Computed on the replicas in sync now; the exposure guide sheet says how to spread them better (plan_move, plan_rebalance).",
		"link": x.link("/c/"+esc(id)+screen, nil)}, nil
}

// coordination is what the API says of a group that assigns its partitions itself (assign(), Flink,
// Spark): Kafka sees no member in it, so its commits say whether it runs. Empty for the others.
type coordination struct {
	Coordination  string `json:"coordination"`
	Active        string `json:"active"`
	ActiveSource  string `json:"active_source"`
	Indiscernible bool   `json:"indiscernible"`
}

func (c coordination) manual() bool { return c.Coordination == "manual" }

// notJudged: a manual group that the API does not judge, which it does in a view at a date.
func (c coordination) notJudged() bool { return c.manual() && c.Active == "" }

// reads says whether someone reads: members, or a manual group whose commits move.
func (c coordination) reads(members int) bool {
	return members > 0 || (c.manual() && c.Active == "active")
}

// into adds what is said of a manual group to an answer.
func (c coordination) into(ans map[string]any) {
	if !c.manual() {
		return
	}
	ans["coordination"] = "manual"
	if c.Active != "" {
		ans["active"] = c.Active
		ans["active_source"] = c.ActiveSource
	}
	if c.Indiscernible {
		ans["stopped_or_stuck_indistinguishable"] = true
	}
}
