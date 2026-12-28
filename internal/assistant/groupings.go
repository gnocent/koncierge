package assistant

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"koncierge/internal/diag"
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
				"in trouble: \"which family takes the most space?\", \"where is the lag?\". list_topics with family then lists one. " +
				"produced_bytes_s and read_bytes_s are the two rates in bytes, estimates from the mean size of the messages, live only (floors with produced_bytes_partial, read_bytes_partial). Each also has the " +
				"state of its topics (topic_state, the worst of them; states counts them), the groups that read it, six at most, those that " +
				"make a topic late first (readers), and the team that owns all its topics. With team, " +
				"the families of one team (\"what does the team payments produce, family by family?\") with limit and sort, and how many the team has " +
				"in all (families_of_team): say \"5 of 9\" when the limit cuts them. Sorted by rate, the families of a team are a chart." + chartHint,
			Params: object(nil, map[string]any{
				"cluster": argCluster,
				"q":       prop("string", "Only the families whose name, or the name or team of one of their topics, contains this (kept whole)."),
				"state":   prop("string", "Only the families whose topic_state is one of these, several separated by commas: "+strings.Join(diag.TopicStates, ", ")+"."),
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
				"list_groups with family then lists one. read_partial: the speed of some consumer groups is not known, so read_msg_s is at least that; " +
				"read_msg_s is absent when none is known.",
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
				"under their minimum ISR (writes with acks=all refused) or lose a replica, which of these the stop adds to what is " +
				"already so, the leaders that would move and who takes them, the voters left of the quorum, and the topics most " +
				"affected. With scope all, every rack, machine and broker at once, without the topics: the most serious first, " +
				"three takers each, and how many are left out when they do not all fit. " +
				"\"What if rack B goes down?\", \"can I stop broker 4?\".",
			Params: object([]string{"scope"}, map[string]any{
				"cluster": argCluster,
				"scope":   enum("What is lost.", "rack", "machine", "broker", "all"),
				"name":    prop("string", "The name of the rack or of the machine, or the id of the broker; not with scope all."),
				"at":      argAt,
			}),
			run: whatIfLost,
		},
	}
}

// familyReader is a diag.FamilyReader with the units in its names, as the other figures of the answer.
type familyReader struct {
	Group   string   `json:"group"`
	Read    *float64 `json:"read_msg_s,omitempty"`
	Partial bool     `json:"rate_partial,omitempty"`
	bytesRead
	Age     *float64 `json:"age_s,omitempty"`
	Stopped bool     `json:"stopped,omitempty"`
}

// bytesRead is what is read in bytes, an estimate; with ReadBytesPartial it is a floor.
type bytesRead struct {
	ReadBytes        *float64 `json:"read_bytes_s,omitempty"`
	ReadBytesPartial bool     `json:"read_bytes_partial,omitempty"`
}

func bytesReadOf(r *float64, partial bool) bytesRead {
	b := wholeBytes(r, partial)
	return bytesRead{b, b != nil && partial}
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
	if s := a.str("state"); s != "" {
		q.Set("state", s)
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
			Technical       int      `json:"technical"`
			Partitions      int      `json:"partitions"`
			Bytes           int64    `json:"bytes"`
			Rate            *float64 `json:"rate"`
			Read            float64  `json:"read"`
			Groups          int      `json:"groups"`
			Lag             int64    `json:"lag"`
			Delay           *float64 `json:"delay"`
			Trouble         int      `json:"trouble"`
			UnderReplicated int      `json:"under_replicated"`
			Offline         int      `json:"offline"`

			TopicState  string              `json:"topic_state"`
			States      map[string]int      `json:"states"`
			Readers     []diag.FamilyReader `json:"readers"`
			Team        string              `json:"team"`
			RatePartial bool                `json:"rate_partial"`
			ReadPartial bool                `json:"read_partial"`

			BytesRate        *float64 `json:"bytes_rate"`
			BytesPartial     bool     `json:"bytes_partial"`
			ReadBytesRate    *float64 `json:"read_bytes_rate"`
			ReadBytesPartial bool     `json:"read_bytes_partial"`
		} `json:"items"`
	}
	if err := x.get("/clusters/"+esc(id)+"/families", q, &page); err != nil {
		return nil, err
	}
	type out struct {
		Name            string   `json:"name"`
		Topics          int      `json:"topics"`
		Technical       int      `json:"technical,omitempty"`
		Partitions      int      `json:"partitions"`
		DiskBytes       int64    `json:"disk_bytes"`
		Produced        *float64 `json:"produced_msg_s,omitempty"`
		Read            float64  `json:"read_msg_s"`
		Groups          int      `json:"groups_reading"`
		Lag             int64    `json:"lag,omitempty"`
		Delay           *float64 `json:"delay_s,omitempty"`
		Late            int      `json:"readings_in_trouble,omitempty"`
		UnderReplicated int      `json:"partitions_under_replicated,omitempty"`
		Offline         int      `json:"partitions_offline,omitempty"`
		Link            string   `json:"link"`

		TopicState string         `json:"topic_state"`
		States     map[string]int `json:"states"`
		Readers    []familyReader `json:"readers,omitempty"`
		Team       string         `json:"team,omitempty"`
		// Partial sums are floors; produced_msg_s is absent when no topic is measured.
		ProducedPartial bool `json:"produced_partial,omitempty"`
		ReadPartial     bool `json:"read_partial,omitempty"`
		// The two rates in bytes, estimates, live only.
		ProducedBytes        *float64 `json:"produced_bytes_s,omitempty"`
		ProducedBytesPartial bool     `json:"produced_bytes_partial,omitempty"`
		bytesRead
	}
	link := url.Values{"tab": {"topics"}}
	if v := q.Get("at"); v != "" {
		link.Set("at", v)
	}
	res := []out{}
	for _, f := range page.Items {
		link.Set("family", f.Name)
		var readers []familyReader
		for _, r := range f.Readers {
			fr := familyReader{Group: r.Group, Partial: r.RatePartial, Age: r.Age, Stopped: r.Stopped, bytesRead: bytesReadOf(r.BytesRate, r.BytesPartial)}
			if r.Rate != nil {
				v := round(*r.Rate)
				fr.Read = &v
			}
			readers = append(readers, fr)
		}
		var produced *float64
		if f.Rate != nil {
			v := round(*f.Rate)
			produced = &v
		}
		o := out{f.Name, f.Topics, f.Technical, f.Partitions, f.Bytes, produced, round(f.Read), f.Groups, f.Lag, nil, f.Trouble, f.UnderReplicated, f.Offline,
			x.link("/c/"+esc(id)+"/org", link), f.TopicState, f.States, readers, f.Team, f.RatePartial, f.ReadPartial,
			wholeBytes(f.BytesRate, f.BytesPartial), false, bytesReadOf(f.ReadBytesRate, f.ReadBytesPartial)}
		o.ProducedBytesPartial = o.ProducedBytes != nil && f.BytesPartial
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
			var bars []ChartItem
			for _, f := range res {
				if f.Produced != nil {
					bars = append(bars, ChartItem{Label: f.Name, Value: *f.Produced, Link: f.Link})
				}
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
			Unknown bool    `json:"rate_unknown"`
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
		Name    string `json:"name"`
		Groups  int    `json:"groups"`
		Lag     int64  `json:"lag"`
		Stopped int    `json:"stopped_with_lag,omitempty"`
		Growing int    `json:"lag_growing,omitempty"`
		// Read is absent when no group has a measured speed; with some unmeasured it is a floor, ReadPartial.
		Read        *float64 `json:"read_msg_s,omitempty"`
		ReadPartial bool     `json:"read_partial,omitempty"`
		Worst       []ref    `json:"most_behind"`
		Link        string   `json:"link"`
		worst       []behind
		read        float64
		measured    bool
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
		if g.Unknown {
			f.ReadPartial = true
		} else {
			f.read += g.Rate
			f.measured = true
		}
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
		if f.measured {
			v := round(f.read)
			f.Read = &v
		} else {
			f.ReadPartial = false
		}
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
		"read": func(f *family) float64 {
			if !f.measured {
				return -1
			}
			return f.read
		},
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

// lossAnswer is what the exposure route says of one failure domain.
type lossAnswer struct {
	Name             string  `json:"name"`
	Brokers          []int32 `json:"brokers"`
	Offline          int     `json:"offline"`
	UnderMinISR      int     `json:"under_min_isr"`
	OfflineAdded     int     `json:"offline_added"`
	UnderMinISRAdded int     `json:"under_min_isr_added"`
	OfflineBefore    int     `json:"offline_before"`
	UnderReplicated  int     `json:"under_replicated"`
	LeadersMoved     int     `json:"leaders_moved"`
	Takers           []struct {
		Broker  int32 `json:"broker"`
		Leaders int   `json:"leaders"`
	} `json:"takers"`
	Quorum *struct {
		Voters  int `json:"voters"`
		Kept    int `json:"kept"`
		Need    int `json:"need"`
		Unknown int `json:"unknown,omitempty"`
	} `json:"quorum"`
	Topics []struct {
		Name             string `json:"name"`
		Partitions       int    `json:"partitions"`
		Offline          int    `json:"offline"`
		UnderMinISR      int    `json:"under_min_isr"`
		OfflineAdded     int    `json:"offline_added"`
		UnderMinISRAdded int    `json:"under_min_isr_added"`
		UnderReplicated  int    `json:"under_replicated"`
	} `json:"topics"`
	TopicsTotal int `json:"topics_total"`
	TopicsHit   int `json:"topics_hit"`
	TopicsLost  int `json:"topics_lost"`
	MinUnknown  int `json:"min_unknown"`
	// QuorumUnread and TopicsUnread: what the route could not read.
	QuorumUnread bool `json:"quorum_unread"`
	TopicsUnread int  `json:"topics_unread"`
}

// answer blames the stop for what it adds only: what is closed or offline already is said apart.
func (e lossAnswer) answer() map[string]any {
	verdict := "safe: every partition keeps enough replicas in sync"
	switch {
	case e.Quorum != nil && e.Quorum.Kept+e.Quorum.Unknown < e.Quorum.Need:
		verdict = "the metadata quorum would lose its majority: no leader could be elected any more"
	case e.OfflineAdded > 0:
		verdict = "partitions would go offline: reading and writing them would fail"
	case e.UnderMinISRAdded > 0:
		verdict = "partitions would fall under their minimum ISR: writes with acks=all would be refused"
	case e.TopicsUnread > 0:
		verdict = "what the stop would do is not known: the partitions of some topics are not read"
	case e.QuorumUnread:
		verdict = "whether the metadata quorum keeps its majority is not known: the quorum is not read"
	case e.Quorum != nil && e.Quorum.Kept < e.Quorum.Need:
		verdict = "whether the metadata quorum keeps its majority is not known: where some of its voters run is not known"
	case e.MinUnknown > 0:
		verdict = "no partition would go offline, but whether writes keep being accepted is not known: the minimum ISR of some topics is not read"
	case e.Offline+e.UnderMinISR+e.OfflineBefore > 0:
		verdict = "no further partition would go offline or under its minimum ISR, but some are already so"
	case e.UnderReplicated > 0:
		verdict = "every partition stays available, with fewer copies until it comes back"
	}
	out := map[string]any{"name": e.Name, "brokers_lost": e.Brokers, "verdict": verdict,
		"partitions_offline": e.Offline, "partitions_under_min_isr": e.UnderMinISR,
		"partitions_offline_added": e.OfflineAdded, "partitions_under_min_isr_added": e.UnderMinISRAdded,
		"partitions_under_replicated": e.UnderReplicated, "leaders_moved": e.LeadersMoved, "leaders_taken_by": e.Takers,
		"topics_affected": e.TopicsTotal, "topics_with_a_copy_there": e.TopicsHit, "topics_the_stop_takes_down": e.TopicsLost}
	if e.MinUnknown > 0 {
		out["topics_min_isr_unknown"] = e.MinUnknown
	}
	if e.QuorumUnread {
		out["quorum_unread"] = true
	}
	if e.TopicsUnread > 0 {
		out["topics_unread"] = e.TopicsUnread
	}
	if e.OfflineBefore > 0 {
		out["partitions_offline_already"] = e.OfflineBefore
	}
	if e.Quorum != nil {
		out["quorum"] = e.Quorum
	}
	return out
}

// severity orders the stops, the most serious first.
func (e lossAnswer) severity() []int {
	lost := 0
	if q := e.Quorum; q != nil && q.Kept+q.Unknown < q.Need {
		lost = 1
	}
	return []int{lost, e.OfflineAdded, e.UnderMinISRAdded, e.Offline + e.UnderMinISR + e.OfflineBefore, e.UnderReplicated, e.LeadersMoved}
}

// allLosses is every domain of the cluster within the bound of an answer: of each kind the most serious first, the first
// three takers of each, and how many domains are left out. The longest list is cut first.
func allLosses(racks, machines, brokers []lossAnswer, link func(scope, name string) string) map[string]any {
	kinds := [3]struct{ key, scope string }{{"racks", "rack"}, {"machines", "machine"}, {"brokers", "broker"}}
	var lists [3][]map[string]any
	for i, domains := range [3][]lossAnswer{racks, machines, brokers} {
		slices.SortStableFunc(domains, func(a, b lossAnswer) int { return slices.Compare(b.severity(), a.severity()) })
		lists[i] = make([]map[string]any, 0, len(domains))
		for _, d := range domains {
			d.Takers = top(d.Takers, 3)
			m := d.answer()
			m["link"] = link(kinds[i].scope, d.Name)
			lists[i] = append(lists[i], m)
		}
	}
	ans, left := map[string]any{}, map[string]int{}
	for {
		longest := 0
		for i := range lists {
			ans[kinds[i].key] = lists[i]
			if len(lists[i]) > len(lists[longest]) {
				longest = i
			}
		}
		// The margin is for what the caller adds: the cluster, the scope and the note.
		if b, err := json.Marshal(ans); err != nil || len(b) <= MaxResult-512 || len(lists[longest]) == 0 {
			return ans
		}
		lists[longest] = lists[longest][:len(lists[longest])-1]
		left[kinds[longest].key]++
		ans["left_out"] = left
	}
}

const lossNote = "Computed on the replicas in sync now; the exposure guide sheet says how to spread them better (plan_move, plan_rebalance)."

func whatIfLost(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	scope, name := a.str("scope"), a.str("name")
	if scope != "rack" && scope != "machine" && scope != "broker" && scope != "all" {
		return nil, fmt.Errorf("scope must be rack, machine, broker or all")
	}
	if (name == "") != (scope == "all") {
		return nil, fmt.Errorf("name is required, the rack, the machine or the id of the broker, except with scope all")
	}
	q := url.Values{"scope": {scope}}
	if name != "" {
		q.Set("name", name)
	}
	if err := x.at(a, q); err != nil {
		return nil, err
	}
	screen := map[string]string{"rack": "/rack/", "machine": "/m/", "broker": "/b/"}
	link := func(scope, name string) string { return x.link("/c/"+esc(id)+screen[scope]+esc(name), nil) }
	path := "/clusters/" + esc(id) + "/exposure"
	if scope == "all" {
		var all struct{ Racks, Machines, Brokers []lossAnswer }
		if err := x.get(path, q, &all); err != nil {
			return nil, err
		}
		ans := allLosses(all.Racks, all.Machines, all.Brokers, link)
		ans["cluster"], ans["scope"], ans["note"] = id, scope, lossNote
		return ans, nil
	}
	var e lossAnswer
	if err := x.get(path, q, &e); err != nil {
		return nil, err
	}
	type affected struct {
		Name             string `json:"name"`
		Partitions       int    `json:"partitions"`
		Offline          int    `json:"offline,omitempty"`
		UnderMinISR      int    `json:"under_min_isr,omitempty"`
		OfflineAdded     int    `json:"offline_added,omitempty"`
		UnderMinISRAdded int    `json:"under_min_isr_added,omitempty"`
		UnderReplicated  int    `json:"under_replicated,omitempty"`
		Link             string `json:"link"`
	}
	topics := []affected{}
	for _, t := range top(e.Topics, 20) {
		topics = append(topics, affected{t.Name, t.Partitions, t.Offline, t.UnderMinISR, t.OfflineAdded, t.UnderMinISRAdded,
			t.UnderReplicated, x.link("/c/"+esc(id)+"/t/"+esc(t.Name), nil)})
	}
	e.Name = name
	out := e.answer()
	out["cluster"], out["scope"], out["topics_most_affected"] = id, scope, topics
	out["note"], out["link"] = lossNote, link(scope, name)
	return out, nil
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
