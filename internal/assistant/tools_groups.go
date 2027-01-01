package assistant

import (
	"cmp"
	"encoding/json"
	"fmt"
	"koncierge/internal/diag"
	"maps"
	"math"
	"net/url"
	"slices"
	"sort"
	"strings"
)

// groupTools are the tools on the consumer groups.
func groupTools() []*Tool {
	return []*Tool{
		{
			Name: "list_groups",
			Description: "Consumer groups of a cluster sorted and filtered: lag (messages behind) and the topics most behind, whether " +
				"it grows, read rate, members, state, health. Filters: min_lag, stopped (no member and a lag), growing, topic " +
				"(the groups that read it), family, team, state, health, critical (the ones an operator marked critical in Koncierge). A group with a team says it, and one marked critical says critical. verdict is the one word of the Consumer groups screen (unknown: it could not be told; absent: not judged; neither is healthy). " +
				"Live, each group carries activity: its last commit and last member seen, and since when Koncierge watches (a signal with no date was not seen since then). " +
				"groups_partial is true when a coordinator did not answer: some groups are missing, matched and groups_in_cluster are floors.",
			Params: object(nil, map[string]any{
				"cluster":      argCluster,
				"q":            prop("string", "Only the groups whose name, or the name of a topic they read, contains this."),
				"sort":         enum("Criterion of the order, largest first (name, state: alphabetical). priority: the groups to deal with first (health warn or bad, lag rising or stable; critical ones, then rising, then the largest lag), then those that drain, then the others; trend: the lag that rises fastest first; retention: the retention nearest to deleting unread messages first; reprocess: the most messages to read again after a hard stop first, those whose window is not known last.", "lag", "rate", "members", "partitions", "topics", "name", "state", "priority", "trend", "retention", "reprocess"),
				"min_lag":      prop("number", "Only the groups at least that many messages behind."),
				"min_topics":   prop("number", "Only the groups that read at least that many topics."),
				"topic":        prop("string", "Only the groups that read this topic."),
				"family":       prop("string", "Only the groups of this family (group_families tool), such as the prefix of their names."),
				"topic_family": prop("string", "Only the consumer groups that read a topic of this family of topics (not family, that of the name of the consumer group)."),
				"team":         prop("string", "Only the groups this team owns (teams tool); - for those no team owns."),
				"critical":     prop("boolean", "Only the groups that an operator marked critical in Koncierge."),
				"stopped":      prop("boolean", "Only the groups stopped with messages left to read: no member, a lag."),
				"growing":      prop("boolean", "Only the groups whose lag grows on one of their topics at least."),
				"state":        prop("string", "Only the groups in this state: "+groupStatesList+". Unknown is the state Kafka cannot name, and any state that Koncierge does not list (the group keeps the name Kafka gave)."),
				"trend":        enum("Only the groups whose lag rises, stays (within 5 % of what is produced) or falls, or that are up to date.", groupTrends...),
				"nature":       enum("Only the applications (app), the groups of the sinks of Connect and of its workers (connect) or the Kafka Streams applications (streams).", groupNatures...),
				"health":       enum("Only the groups of this health: the level of the group, the one every screen shows (mute: not measured).", "ok", "warn", "bad", "mute"),
				"host":         prop("string", "Only the groups that have a member on this address (a machine of the clients, as the coordinator saw it)."),
				"net":          prop("string", "Only the groups that have a member on this subnet, a CIDR such as 10.20.3.0/24."),
				"coordinator":  prop("number", "Only the groups that this broker coordinates (its identifier)."),
				"broker":       prop("string", "Only the groups that read a partition led by one of these brokers (identifiers separated by commas)."),
				"balance":      enum("Only the groups by how evenly the load is shared between their members (balance_unmeasured: the rates are not known, which is never called balanced).", balanceStates...),
				"limit":        argLimit,
				"at":           argAt,
			}),
			run: listGroups,
		},
		{
			Name: "groups_board",
			Description: "All the consumer groups of a cluster on one board, the late first, as the Consumer groups screen draws it: which are late (their oldest unread message has waited 60 s or more), " +
				"since when, and what they have in common. summary and axes are of the whole cluster, whatever the filters: how many are late and lost to the retention, those without member, and on how many " +
				"machines, subnets, brokers (the leaders) and topics the late partitions sit (by_topic: at a past date the age is kept by topic only). late_easing is how many of the late groups drain. groups: state, verdict, class (to deal with or draining, drains_at: when a draining group has read what waits), members (absent when not known, never 0), " +
				"behind_s (age of the oldest unread message), lag, read_msg_s and produced_msg_s (absent when not known), late_hosts. by adds values, the late values of one axis for the groups the filters keep, " +
				"with the groups late on each (of: the values of the axis the group has, late_of: those where it is late); an empty value is the partitions no member holds, or with manual those of the groups " +
				"that assign theirs themselves; rest counts the values where none is late. groups_partial is true when a coordinator did not answer: some groups are missing and the counts are floors. Reads no message.",
			Params: object(nil, map[string]any{
				"cluster":      argCluster,
				"by":           enum("Adds the late values of this axis.", "host", "subnet", "broker", "topic"),
				"q":            prop("string", "Only the groups whose name, or the name of a topic they read, contains this."),
				"topic":        prop("string", "Only the groups that read this topic."),
				"family":       prop("string", "Only the groups of this family."),
				"topic_family": prop("string", "Only the consumer groups that read a topic of this family of topics (not family, that of the name of the consumer group)."),
				"team":         prop("string", "Only the groups this team owns; - for those no team owns."),
				"critical":     prop("boolean", "Only the groups that an operator marked critical in Koncierge."),
				"state":        prop("string", "Only the groups in this state: "+groupStatesList+"."),
				"health":       enum("Only the groups of this level (mute: not measured).", "ok", "warn", "bad", "mute"),
				"trend":        enum("Only the groups whose lag rises, stays or falls, or that are up to date.", groupTrends...),
				"nature":       enum("Only the applications (app), the groups of Connect (connect) or the Kafka Streams applications (streams).", groupNatures...),
				"min_lag":      prop("number", "Only the groups at least that many messages behind."),
				"host":         prop("string", "Only the groups that have a member on this address."),
				"net":          prop("string", "Only the groups that have a member on this subnet, a CIDR."),
				"coordinator":  prop("number", "Only the groups that this broker coordinates."),
				"broker":       prop("string", "Only the groups that read a partition led by one of these brokers (identifiers separated by commas)."),
				"balance":      enum("Only the groups by how evenly the load is shared between their members.", balanceStates...),
				"limit":        argLimit,
				"at":           argAt,
			}),
			run: groupsBoard,
		},
		{
			Name: "group_detail",
			Description: "One consumer group: state, members, and for each topic it reads its lag in messages, its delay in seconds " +
				"(the estimated age of its oldest unread message), its read rate and health; verdict (the one word the screens give the consumer group, with its proofs); " +
				"load_balance (how the production is shared between members, not whether they keep up: fair_rate_msgs_per_s is the fair share of one member in messages per second, the busiest member and the best possible split are given as multiples of it; members_behind counts those with a message waiting 60 s or more); the partitions most behind (commit is the position, end the end of the log, rate read and produced written, msg/s); its team when it has " +
				"one; critical when an operator marked it so in Koncierge; notes: the notes of the organization that speak of it (3 at most: title, link, to_review; never the text); the session timeout of each member when the stream of __consumer_offsets gives it. " +
				"For a group of the consumer protocol, lagging gives the members behind the epoch of the group, or holding what is no longer in their target, by member id with the date each was first seen so (live only; absent when none is; a member that only waits for partitions is never in it), and the member says its id; behind_epoch counts the members behind the epoch. A member behind also gives to_give_up, the partitions it must still give up by topic ({} for none), deduced from the last assignment Koncierge saw it hold while up to date, less its target; absent when Koncierge started during the move and never saw it up to date. " +
				"Live, activity gives the last commit and the last member Koncierge saw, kept without a limit, and since when it watches the cluster (a signal with no date was not seen since then, not necessarily never). With topic, the verdict on that crossing. The first call to answer \"why is this group late?\". " +
				"A group that reads two topics or more and is late has a flow: the lag by topic, from the topics to the group, a chart. " +
				"where_is_the_lag says where the lag sits (or, without lag, where the reading is unbalanced): a sentence, then the leading value of the first axes with its share and its load, and the axes that have a single value. " +
				"late_by_axis lists the values of each axis, most involved first (10 at most, fewer when the answer is full; values_cut counts the rest; value \"\" is no member or unknown, broker -1 no leader): partitions, late and beyond (those whose oldest unread message has waited 60 s, 300 s or more; beyond is not about the end of the log), behind_s (the worst age, seconds). The three are absent when no partition of the value has an age, late_by_axis when no value has one. At a past date (at) the speeds are means over the 15 minutes before it, ages and lost are read from the stored series; what was not measured is absent, never 0. " +
				"cross_rack: of the known partitions with both racks known, count are read from another rack than their leader's; absent when none is known. " +
				"read_bytes_s (bytes/s read, of the group and of each topic) and lag_bytes (bytes not read) are estimates from mean message sizes, absent when not known; bytes_partial: they are floors. " +
				"lost (of the group, and of a partition): messages of the lag deleted by the retention before they were read; absent when none or not known." + chartHint,
			Params: object([]string{"group"}, map[string]any{"cluster": argCluster, "group": prop("string", "Name of the group."),
				"topic":   prop("string", "One topic the group reads: adds its crossing, the verdict of Koncierge on the partition the group does not move on (kind blocked, hot, few (several partitions hold most of the lag), none, or unknown with its reason when it cannot tell: a group stopped, advances not known), what it ruled out, and the partitions that stand still with the date from which. Live only."),
				"holders": prop("boolean", "Adds holders: for each partition the member that holds it and since when (at most 100, the longest held first), with holders_total. since is the date of the handover when exact, towards it otherwise, a lower bound when at_least (the history cannot go further back: held longer, perhaps). A group that is not described has none. Read from the history, 7 days at most."),
				"at":      argAt, "open": argOpen}),
			run: groupDetail,
		},
	}
}

// groupActivityIn is the object activity of the API: what Koncierge has seen of a group, kept without a limit.
type groupActivityIn struct {
	LastCommit    *int64 `json:"last_commit"`
	LastMember    *int64 `json:"last_member"`
	ObservedSince int64  `json:"observed_since"`
}

// groupActivity says it in dates: the last commit and the last member seen, and since when Koncierge has watched; a
// signal never seen is said so, with that date, rather than left out.
func (x *exec) groupActivity(in *groupActivityIn) map[string]any {
	if in == nil {
		return nil
	}
	out := map[string]any{}
	if in.ObservedSince > 0 {
		out["observed_since"] = x.date(in.ObservedSince)
	}
	for name, at := range map[string]*int64{"last_commit": in.LastCommit, "last_member": in.LastMember} {
		switch {
		case at != nil:
			out[name] = x.date(*at)
		case in.ObservedSince > 0:
			out["no_"+name+"_seen_since_observed_since"] = true
		}
	}
	return out
}

func listGroups(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if err := x.at(a, q); err != nil {
		return nil, err
	}
	link := url.Values{}
	if v := q.Get("at"); v != "" {
		link.Set("at", v)
	}
	minLag, hasLag := a.num("min_lag")
	minTopics, hasTopics := a.num("min_topics")
	state, health := a.str("state"), a.str("health")
	topic, stopped, growing := a.str("topic"), a.flag("stopped"), a.flag("growing")
	sortBy := a.str("sort")
	switch {
	case sortBy != "":
	case hasTopics && !hasLag:
		sortBy = "topics"
	default:
		sortBy = "lag"
	}
	q.Set("sort", sortBy)
	// priority, trend and retention come ordered, the most urgent first: no reversal.
	if sortBy != "name" && sortBy != "state" && sortBy != "priority" && sortBy != "trend" && sortBy != "retention" {
		q.Set("desc", "true")
	}
	if state != "" {
		q.Set("state", state) // the server knows the states, and ranges those it does not list under Unknown
	}
	if v := a.str("trend"); v != "" {
		q.Set("trend", v)
	}
	if v := a.str("nature"); v != "" {
		q.Set("nature", v)
	}
	for _, f := range []string{"host", "net", "broker", "balance"} {
		if v := strings.TrimSpace(a.str(f)); v != "" {
			q.Set(f, v)
		}
	}
	if n, ok := a.num("coordinator"); ok {
		q.Set("coordinator", fmt.Sprint(int64(n)))
	}
	if s := a.str("q"); s != "" {
		q.Set("q", s)
	}
	if s := a.str("family"); s != "" {
		q.Set("family", s)
	}
	if s := a.str("topic_family"); s != "" {
		q.Set("topic_family", s)
	}
	if s := a.str("team"); s != "" {
		q.Set("team", s)
	}
	if topic != "" {
		q.Set("topic", topic)
	}
	if a.flag("critical") {
		q.Set("critical", "true")
	}
	q.Set("limit", "10000")
	q.Set("seen", "true")
	type lagOn struct {
		Topic string `json:"topic"`
		Lag   int64  `json:"lag"`
		Link  string `json:"link,omitempty"`
	}
	var list struct {
		Total int `json:"total"`
		Items []struct {
			Name       string   `json:"name"`
			State      string   `json:"state"`
			Members    int      `json:"members"`
			Topics     []string `json:"topics"`
			Lag        *int64   `json:"lag"`
			Partitions int      `json:"partitions"`
			Rate       float64  `json:"rate"`
			// RateUnknown says that no speed of reading is measured: Rate is then not a speed of 0.
			RateUnknown bool   `json:"rate_unknown"`
			Health      string `json:"health"`
			Verdict     *struct {
				Name string `json:"name"`
			} `json:"verdict"`
			Level *struct {
				State string `json:"state"`
			} `json:"level"`
			Growing     bool             `json:"growing"`
			Team        string           `json:"team"`
			Critical    bool             `json:"critical"`
			TopicsByLag []lagOn          `json:"topics_by_lag"`
			Activity    *groupActivityIn `json:"activity"`
			CatchUp     *catchUpIn       `json:"catchup"`
			Class       string           `json:"class"`
			Nature      string           `json:"nature"`
			Retention   *retentionLeftIn `json:"retention_left"`
			Context     *lagContextIn    `json:"lag_context"`
			Coordinator int32            `json:"coordinator"`
			Unreachable bool             `json:"coordinator_unreachable"`
			Balance     *balanceIn       `json:"balance"`
			// Reprocess is the window of reprocessing; ReprocessReason says why it is not known.
			Reprocess       *reprocessIn `json:"reprocess"`
			ReprocessReason string       `json:"reprocess_reason"`
			coordination
		} `json:"items"`
		At        int64 `json:"at"`
		Live      bool  `json:"live"`
		OffsetsAt int64 `json:"offsets_at"`
		Partial   bool  `json:"groups_partial"`
	}
	if err := x.get("/clusters/"+esc(id)+"/groups", q, &list); err != nil {
		return nil, err
	}
	limit := a.limit(20, 50)
	type out struct {
		Name     string   `json:"name"`
		State    string   `json:"state"`
		Health   string   `json:"health,omitempty"`
		Members  int      `json:"members"`
		Topics   int      `json:"topics"`
		Lag      *int64   `json:"lag,omitempty"`
		Team     string   `json:"team,omitempty"`
		Critical bool     `json:"critical,omitempty"`
		Growing  bool     `json:"lag_growing,omitempty"`
		Behind   []lagOn  `json:"topics_most_behind,omitempty"`
		Read     *float64 `json:"read_msg_s,omitempty"`
		Link     string   `json:"link"`
		// Verdict is the one word of the Consumer groups screen; absent when the group is not judged, which is not healthy.
		Verdict string `json:"verdict,omitempty"`
		// A group that assigns its partitions itself: it has no member, its commits say whether it runs.
		Coordination string `json:"coordination,omitempty"`
		Active       string `json:"active,omitempty"`
		// Activity is what Koncierge has seen of the group: its last commit and member, and since when it watches (live only).
		Activity map[string]any `json:"activity,omitempty"`
		// CatchUp: the slope and the time to empty with the hour; Class: to_deal_with or draining (a healthy group has none);
		// CoincidesWith: what coincides with the rise of a group to deal with; RetentionLeft: when the retention reaches what it has not read.
		CatchUp       *catchUpOut    `json:"catch_up,omitempty"`
		Class         string         `json:"class,omitempty"`
		CoincidesWith map[string]any `json:"coincides_with,omitempty"`
		RetentionLeft map[string]any `json:"retention_left,omitempty"`
		Nature        string         `json:"nature,omitempty"`
		// Coordinator is the broker that answers for the group; CoordinatorUnreachable says it cannot be reached.
		Coordinator            int32  `json:"coordinator"`
		CoordinatorUnreachable bool   `json:"coordinator_unreachable,omitempty"`
		LoadBalance            string `json:"load_balance,omitempty"` // the state alone: group_detail has the figures
		// Reprocess is what the group would read again after a hard stop (messages_about, from the jumps of its commits); when it is
		// not known, reprocess_unknown says why.
		Reprocess        map[string]any `json:"reprocess,omitempty"`
		ReprocessUnknown string         `json:"reprocess_unknown,omitempty"`
	}
	res := []out{}
	matched := 0
	for _, g := range list.Items {
		if g.Level != nil { // health says the one level of the group, the one every screen shows (v0.42)
			g.Health = g.Level.State
		}
		lag := int64(0)
		if g.Lag != nil {
			lag = *g.Lag
		}
		if (hasLag && (g.Lag == nil || float64(*g.Lag) < minLag)) || (hasTopics && float64(len(g.Topics)) < minTopics) ||
			(health != "" && g.Health != health) ||
			(stopped && (g.reads(g.Members) || lag == 0)) || (growing && !g.Growing) {
			continue
		}
		matched++
		if len(res) < limit {
			var behind []lagOn
			for _, t := range top(g.TopicsByLag, 3) {
				if t.Lag > 0 {
					t.Link = x.link("/c/"+esc(id)+"/g/"+esc(g.Name)+"/t/"+esc(t.Topic), link)
					behind = append(behind, t)
				}
			}
			// The readers of one topic: the link of their reading of it.
			path := "/c/" + esc(id) + "/g/" + esc(g.Name)
			if topic != "" {
				path += "/t/" + esc(topic)
			}
			var read *float64
			if !g.RateUnknown {
				r := round(g.Rate)
				read = &r
			}
			res = append(res, out{g.Name, g.State, g.Health, g.Members, len(g.Topics), g.Lag, g.Team, g.Critical, g.Growing, behind, read, x.link(path, link), "", g.Coordination, g.Active, x.groupActivity(g.Activity),
				g.CatchUp.outAt(x, readingAt(list.At, list.Live, list.OffsetsAt)), classWord(g.Class), g.Context.out(), g.Retention.out(), g.Nature, g.Coordinator, g.Unreachable, g.Balance.state(), x.reprocessOut(g.Reprocess), reprocessWords[g.ReprocessReason]})
			if g.Verdict != nil {
				res[len(res)-1].Verdict = g.Verdict.Name
			}
		}
	}
	ans := map[string]any{"cluster": id, "sort": sortBy, "matched": matched}
	// The total of the list is that of its filters: of the cluster only without any of those it is given.
	narrowed := slices.ContainsFunc([]string{"q", "family", "topic_family", "team", "topic", "critical", "state", "trend", "nature", "host", "net", "broker", "balance", "coordinator"}, q.Has)
	if !narrowed {
		ans["groups_in_cluster"] = list.Total
	}
	if list.Partial {
		ans["groups_partial"] = true
	}
	if matched > len(res) {
		ans["note"] = fmt.Sprintf("%d groups match, the first %d are listed", matched, len(res))
	}
	if list.Total > len(list.Items) {
		ans["warning"] = fmt.Sprintf("only the first %d of %d groups were read", len(list.Items), list.Total)
	}
	return fitClose(ans, "groups", res), nil
}

// boardValueGroups bounds the groups that a value of an axis names.
const boardValueGroups = 5

// groupsBoard is the route of the board, its ages in seconds and its speeds named by their unit.
func groupsBoard(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if err := x.at(a, q); err != nil {
		return nil, err
	}
	link := url.Values{"tab": {"groups"}}
	if v := q.Get("at"); v != "" {
		link.Set("at", v)
	}
	for _, f := range []string{"by", "q", "topic", "family", "topic_family", "team", "state", "trend", "nature", "host", "net", "broker", "balance"} {
		if v := strings.TrimSpace(a.str(f)); v != "" {
			q.Set(f, v)
		}
	}
	for _, f := range []string{"min_lag", "coordinator"} {
		if n, ok := a.num(f); ok {
			q.Set(f, fmt.Sprint(int64(n)))
		}
	}
	if a.flag("critical") {
		q.Set("critical", "true")
	}
	var b struct {
		At    int64 `json:"at"`
		Total int   `json:"total"`
		// Partial says that a coordinator did not answer: some groups are missing.
		Partial bool             `json:"groups_partial"`
		Summary map[string]any   `json:"summary"`
		Axes    map[string]any   `json:"axes"`
		Rows    []map[string]any `json:"rows"`
		Values  []map[string]any `json:"values"`
		More    int              `json:"more"`
		Rest    map[string]any   `json:"rest"`
	}
	if err := x.get("/clusters/"+esc(id)+"/consumers/board", q, &b); err != nil {
		return nil, err
	}
	rename := func(m map[string]any, from, to string) {
		if v, ok := m[from]; ok {
			delete(m, from)
			m[to] = v
		}
	}
	speeds := func(m map[string]any) {
		for _, side := range []string{"read", "produced"} {
			rename(m, side, side+"_msg_s")
			if v, ok := m[side+"_bytes"].(float64); ok {
				m[side+"_bytes"] = math.Round(v)
			}
			rename(m, side+"_bytes", side+"_bytes_s")
			rename(m, side+"_bytes_partial", side+"_bytes_s_partial")
		}
	}
	speeds(b.Summary)
	limit, health := a.limit(20, 50), a.str("health")
	rows, matched := []map[string]any{}, 0
	for _, row := range b.Rows {
		level, _ := row["level"].(map[string]any)
		if health != "" && (level == nil || level["state"] != health) {
			continue
		}
		matched++
		if len(rows) == limit {
			continue
		}
		if level != nil {
			row["level"] = level["state"]
		}
		if behind, ok := row["behind"].(map[string]any); ok {
			age, _ := behind["age"].(float64)
			row["behind_s"] = round(age / 1000)
			delete(row, "behind")
		}
		if at, ok := row["last_advance"].(float64); ok {
			row["last_advance"] = x.date(int64(at))
		}
		if at, ok := row["drains_at"].(float64); ok {
			row["drains_at"] = x.date(int64(at))
		}
		speeds(row)
		if hosts, ok := row["late_hosts"].([]any); ok {
			for _, h := range hosts {
				if m, ok := h.(map[string]any); ok {
					speeds(m)
				}
			}
		}
		name, _ := row["name"].(string)
		row["link"] = x.link("/c/"+esc(id)+"/g/"+esc(name), nil)
		rows = append(rows, row)
	}
	ans := map[string]any{"cluster": id, "at": x.date(b.At), "matched": matched, "summary": b.Summary, "axes": b.Axes}
	if by := q.Get("by"); by != "" {
		link.Set("by", by)
		values := b.Values[:min(len(b.Values), limit)]
		for _, v := range values {
			speeds(v)
			groups, _ := v["groups"].([]any)
			for _, g := range groups {
				if m, ok := g.(map[string]any); ok {
					speeds(m)
				}
			}
			if len(groups) > boardValueGroups {
				v["groups"], v["groups_total"] = groups[:boardValueGroups], len(groups)
			}
		}
		ans["values"], ans["values_left_out"], ans["rest"] = values, b.More+len(b.Values)-len(values), b.Rest
	}
	ans["link"] = x.link("/c/"+esc(id)+"/org", link)
	if b.Partial {
		ans["groups_partial"] = true
	}
	if matched > len(rows) {
		ans["note"] = fmt.Sprintf("%d groups match, the first %d are listed", matched, len(rows))
	}
	return fit(ans, "groups", rows), nil
}

// classWord is the class of a group in the words of the tool: to deal with first, or draining.
func classWord(class string) string {
	switch class {
	case "act":
		return "to_deal_with"
	case "easing":
		return "draining"
	}
	return ""
}

func groupDetail(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	name := a.str("group")
	if name == "" {
		return nil, fmt.Errorf("group is required")
	}
	q := url.Values{}
	if err := x.at(a, q); err != nil {
		return nil, err
	}
	var g struct {
		At        int64 `json:"at"`
		Live      bool  `json:"live"`
		OffsetsAt int64 `json:"offsets_at"`
		Summary   struct {
			Level           *diag.Level      `json:"level"`
			State           string           `json:"state"`
			Type            string           `json:"type"`
			Protocol        string           `json:"protocol"`
			Members         int              `json:"members"`
			Lag             *int64           `json:"lag"`
			Team            string           `json:"team"`
			Critical        bool             `json:"critical"`
			CatchUp         *catchUpIn       `json:"catchup"`
			Activity        *groupActivityIn `json:"activity"`
			Class           string           `json:"class"`
			Nature          string           `json:"nature"`
			Retention       *retentionLeftIn `json:"retention_left"`
			Context         *lagContextIn    `json:"lag_context"`
			Reprocess       *reprocessIn     `json:"reprocess"`
			ReprocessReason string           `json:"reprocess_reason"`
			Verdict         *apiVerdict      `json:"verdict"`
			// Lost: how many messages of Lag the retention deleted before they were read; nil when not known.
			Lost *int64 `json:"lost"`
			// Behind: the age of the oldest message not read; said for a share group, whose readings are not kept at a date.
			Behind *ageIn `json:"behind"`
			// ReadBytes (bytes/s) and LagBytes are estimates, nil when not known; BytesPartial says they are floors.
			ReadBytes    *float64               `json:"read_bytes"`
			LagBytes     *float64               `json:"lag_bytes"`
			BytesPartial bool                   `json:"bytes_partial"`
			Rebalances   *diag.RebalanceSummary `json:"rebalances"`
			// PositionsRead: at a past date, how many positions had their series read when it is fewer than the group holds.
			PositionsRead *int `json:"positions_read"`
			// The crossings whose verdict is blocked, one a topic: given without asking for a topic.
			Blocked []struct {
				Topic     string  `json:"topic"`
				Partition int32   `json:"partition"`
				Lag       *int64  `json:"lag"`
				Since     int64   `json:"since"`
				NoCommit  bool    `json:"no_commit"`
				Others    []int32 `json:"others"`
			} `json:"blocked"`
			coordination
		} `json:"summary"`
		// Lagging: the members of a group of the consumer protocol that are behind its epoch, or hold what is no longer in their
		// target, by member id, with the date (ms) they were first seen so. Live only; absent when none is.
		Lagging  map[string]int64     `json:"lagging"`
		Roles    rolesIn              `json:"roles"`
		Balance  balanceFullIn        `json:"balance"`
		Timeouts map[string]timeoutIn `json:"timeouts"`
		// Axes: where the lag sits, as the route worked it out (nothing is recomputed here); absent for a route that does not give it.
		Axes  *diag.Concentration `json:"axes"`
		Group struct {
			Coordinator int32 `json:"coordinator"`
			// Epoch is the epoch of the group (consumer and share protocols), 0 for a classic group.
			Epoch int32 `json:"epoch"`
			// AssignmentEpoch is the epoch of the target assignment, 0 when not given.
			AssignmentEpoch int32 `json:"assignment_epoch"`
			Members         []struct {
				ID         string                     `json:"id"`
				ClientID   string                     `json:"client_id"`
				ClientHost string                     `json:"client_host"`
				InstanceID string                     `json:"instance_id"`
				Assigned   map[string]json.RawMessage `json:"assigned"`
				// MemberEpoch and Target: absent for a classic group; a target {} is a member that must give everything up.
				MemberEpoch *int32              `json:"member_epoch"`
				Target      *map[string][]int32 `json:"target"`
				// ToGiveUp: what a member behind must still give up, when known (see the same field of the member in the route).
				ToGiveUp *map[string][]int32 `json:"to_give_up"`
			} `json:"members"`
		} `json:"group"`
		// One page of the positions, the most behind; the lag of each topic is that of its readings.
		Positions []struct {
			Topic     string `json:"topic"`
			Partition int32  `json:"partition"`
			Lag       *int64 `json:"lag"`
			Member    string `json:"member"`
			// Commit and End are offsets, Rate what is read of it and Produced what is written into it (msg/s): nil when not known.
			Commit   *int64   `json:"commit"`
			End      *int64   `json:"end"`
			Rate     *float64 `json:"rate"`
			Produced *float64 `json:"produced"`
			Lost     *int64   `json:"lost"`
			// RetentionLeftMs: the time before the retention deletes the message the position is about to read (absent when not known).
			RetentionLeftMs *int64 `json:"retention_left_ms"`
			RetentionOpen   bool   `json:"retention_left_open"`
			RetentionBytes  bool   `json:"retention_bytes_too"`
			// Behind (ms): 0 up to date, null not dated.
			Behind *int64 `json:"behind"`
		} `json:"positions"`
		// Topics: at a date, the lag and the age of each topic of a share group; live, the mean size of the messages of each topic.
		Topics []struct {
			Topic    string `json:"topic"`
			Lag      int64  `json:"lag"`
			Behind   *int64 `json:"behind"`
			MeanSize *int64 `json:"mean_size"`
		} `json:"topics"`
		PositionsTotal int `json:"positions_total"`
		// What the page adds in the v32: the brokers the group reads from, the static members probably gone, the note on the assignor.
		Brokers      []groupBrokerIn `json:"brokers"`
		StaticGone   []staticGoneIn  `json:"static_gone"`
		StaticReason string          `json:"static_reason"`
		Eager        *eagerIn        `json:"eager"`
		// What the follow of the client names says (v33): nil when nothing follows the group yet.
		Clients *struct {
			New        []string `json:"new"`
			NewTotal   int      `json:"new_total"`
			Gone       []string `json:"gone"`
			GoneTotal  int      `json:"gone_total"`
			Churning   bool     `json:"churning"`
			Unread     bool     `json:"unread"`
			SinceMs    int64    `json:"since_ms"`
			ReadyMs    int64    `json:"ready_ms"`
			GoneFromMs int64    `json:"gone_from_ms"`
			New24h     int      `json:"new_24h"`
			ReadMs     int64    `json:"read_ms"`
			StartedMs  int64    `json:"started_ms"`
			GoneMinMs  int64    `json:"gone_min_ms"`
			GoneMaxMs  int64    `json:"gone_max_ms"`
		} `json:"clients"`
		// The session timeout each member declared (ms, by member id), when the stream gives it.
		SessionTimeouts map[string]int32 `json:"session_timeouts"`
		Readings        []struct {
			Topic   string     `json:"topic"`
			Health  string     `json:"health"`
			Rate    float64    `json:"rate"`
			Lag     int64      `json:"lag"`
			Delay   *float64   `json:"delay"`
			CatchUp *catchUpIn `json:"catchup"`
			Behind  *struct {
				Lo   int64 `json:"lo"`
				Hi   int64 `json:"hi"`
				Open bool  `json:"open"`
			} `json:"behind"`
		} `json:"readings"`
	}
	detailQ := url.Values{"seen": {"true"}}
	for k, v := range q {
		detailQ[k] = v
	}
	if err := x.get("/clusters/"+esc(id)+"/groups/"+esc(name), detailQ, &g); err != nil {
		return nil, err
	}
	link := url.Values{}
	if v := q.Get("at"); v != "" {
		link.Set("at", v)
	}
	type reading struct {
		Topic  string  `json:"topic"`
		Health string  `json:"health"`
		Read   float64 `json:"read_msg_s"`
		// ReadBytes is Read in bytes/s, an estimate from the mean size of the messages of the topic; left out when not known.
		ReadBytes *float64 `json:"read_bytes_s,omitempty"`
		Lag       int64    `json:"lag"`
		// Delay is the estimated age of the oldest unread message; BehindLo and BehindHi are its bounds. Left out when not dated.
		Delay    *float64    `json:"delay_s,omitempty"`
		CatchUp  *catchUpOut `json:"catch_up,omitempty"`
		BehindLo *float64    `json:"behind_s_at_least,omitempty"`
		BehindHi *float64    `json:"behind_s_at_most,omitempty"`
		// Open: the position is older than the marks kept, the delay is
		// behind_s_at_least or more, with no known end.
		Open bool   `json:"open,omitempty"`
		Link string `json:"link"`
	}
	sort.SliceStable(g.Readings, func(i, j int) bool { return g.Readings[i].Lag > g.Readings[j].Lag })
	rs := []reading{}
	var flow []ChartItem
	var flowTotal float64
	late := 0                      // the topics the group is late on: the only ones of the flow
	for _, r := range g.Readings { // the whole lot, before the cut to 20
		flowTotal += float64(r.Lag)
		if r.Lag > 0 {
			late++
		}
	}
	means := map[string]*int64{}
	for _, t := range g.Topics {
		means[t.Topic] = t.MeanSize
	}
	for _, r := range top(g.Readings, 20) {
		e := reading{Topic: r.Topic, Health: r.Health, Read: round(r.Rate), Lag: r.Lag, CatchUp: r.CatchUp.out(),
			Link: x.link("/c/"+esc(id)+"/g/"+esc(name)+"/t/"+esc(r.Topic), link)}
		if mean := means[r.Topic]; mean != nil && r.Rate > 0 {
			v := round(r.Rate * float64(*mean))
			e.ReadBytes = &v
		}
		if r.Delay != nil {
			d := round(*r.Delay)
			e.Delay = &d
		}
		if b := r.Behind; b != nil {
			lo, hi := float64(b.Lo)/1000, float64(b.Hi)/1000
			if b.Open {
				hi = lo // as the screens do: at least lo, no "at most 0"
			}
			e.BehindLo, e.BehindHi, e.Open = &lo, &hi, b.Open
		}
		rs = append(rs, e)
	}
	for _, r := range rs[:min(len(rs), maxFlowBands)] {
		if r.Lag > 0 {
			flow = append(flow, ChartItem{Label: r.Topic, Value: float64(r.Lag), Link: r.Link})
		}
	}
	type position struct {
		Topic     string `json:"topic"`
		Partition int32  `json:"partition"`
		Lag       int64  `json:"lag"`
		Member    string `json:"member,omitempty"`
		// Commit is the position, End the end of the log (offsets), Rate what is read and Produced what is written (msg/s).
		Commit   *int64   `json:"commit,omitempty"`
		End      *int64   `json:"end,omitempty"`
		Rate     *float64 `json:"rate,omitempty"`
		Produced *float64 `json:"produced,omitempty"`
		// Lost: messages of Lag deleted by the retention before they were read; left out when none or not known.
		Lost *int64 `json:"lost,omitempty"`
		// RetentionLeftS is the time before the retention by time deletes the message this partition is about to read: at the earliest,
		// except when RetentionLeftOpen (the message is older than anything remembered, so it is at most); absent when not known.
		RetentionLeftS *float64 `json:"retention_left_s,omitempty"`
		// RetentionLeftOpen: the age of the message is only a minimum, so retention_left_s is a most. RetentionBytesToo: the topic
		// also has a retention in bytes, which can delete before.
		RetentionLeftOpen bool `json:"retention_left_open,omitempty"`
		RetentionBytesToo bool `json:"retention_bytes_too,omitempty"`
		// BehindS: the age of the oldest message not read, said for a share group.
		BehindS *float64 `json:"behind_s,omitempty"`
	}
	var ps []position
	share := g.Summary.Type == "share"
	unassigned := 0
	for _, p := range g.Positions {
		if p.Lag != nil {
			pos := position{Topic: p.Topic, Partition: p.Partition, Lag: *p.Lag, Member: p.Member,
				Commit: p.Commit, End: p.End, Rate: rounded(p.Rate), Produced: rounded(p.Produced)}
			if share {
				pos.BehindS = seconds(p.Behind)
			}
			if p.Lost != nil && *p.Lost > 0 {
				pos.Lost = p.Lost
			}
			if p.RetentionLeftMs != nil {
				left := float64(*p.RetentionLeftMs) / 1000
				pos.RetentionLeftS, pos.RetentionLeftOpen, pos.RetentionBytesToo = &left, p.RetentionOpen, p.RetentionBytes
			}
			ps = append(ps, pos)
		}
		if p.Member == "" {
			unassigned++
		}
	}
	sort.SliceStable(ps, func(i, j int) bool { return ps[i].Lag > ps[j].Lag })
	type member struct {
		// ID is said only for a member in lagging, to match the two.
		ID       string `json:"id,omitempty"`
		ClientID string `json:"client_id"`
		Host     string `json:"host"`
		// InstanceID is the static identity of the member (group.instance.id), absent for a dynamic member: what group.remove_member names.
		InstanceID string `json:"instance_id,omitempty"`
		Partitions int    `json:"topics_assigned"`
		// SessionTimeoutS is the session timeout the member declared: past it without a heartbeat the group drops it.
		SessionTimeoutS float64 `json:"session_timeout_s,omitempty"`
		// RebalanceTimeoutS is the delay the member declared to give its partitions up in a rebalance; the high ones are said.
		RebalanceTimeoutS float64 `json:"rebalance_timeout_s,omitempty"`
		LongDelays        string  `json:"long_delays,omitempty"`
		// MemberEpoch is the epoch the member has reached (consumer and share protocols); behind the one of the group, it has not
		// taken the last assignment yet. Target is the assignment the group decided for it (consumer protocol): {} when it must give
		// everything up. Both absent for a classic group.
		// What it reads and what is produced into its partitions (msg/s), what waits on them and the age of the oldest
		// message it has not read: left out when not measured.
		ReadMsgS   *float64 `json:"read_msg_s,omitempty"`
		ToReadMsgS *float64 `json:"to_read_msg_s,omitempty"`
		Lag        *int64   `json:"lag,omitempty"`
		BehindS    *float64 `json:"behind_s,omitempty"`

		MemberEpoch *int32              `json:"member_epoch,omitempty"`
		Target      *map[string][]int32 `json:"target,omitempty"`
		// TargetPartitions is the total of the target, always said when the member has one; Target itself is said only for a member
		// behind the epoch or whose target differs from its assignment (otherwise it is the assignment), cut at maxTargetPartitions.
		TargetPartitions *int `json:"target_partitions,omitempty"`
		// ToGiveUp is what a member behind must still give up (topic -> partitions, {} for nothing), deduced from the last
		// assignment the collection saw it hold up to date; absent for a member up to date and when that is not known.
		ToGiveUp *map[string][]int32 `json:"to_give_up,omitempty"`
	}
	const maxTargetPartitions = 200
	ms := []member{}
	// The members behind the epoch of the group come first, so that the cut never hides one.
	members := slices.Clone(g.Group.Members)
	target := g.Group.AssignmentEpoch
	if target == 0 {
		target = g.Group.Epoch
	}
	isBehind := func(e *int32) bool { return e != nil && *e >= 0 && *e < target }
	behindEpoch := 0
	for _, m := range members {
		if isBehind(m.MemberEpoch) {
			behindEpoch++
		}
	}
	sort.SliceStable(members, func(i, j int) bool { return isBehind(members[i].MemberEpoch) && !isBehind(members[j].MemberEpoch) })
	shares := map[string]diag.BalanceMember{}
	for _, m := range g.Balance.Members {
		shares[m.ID] = m
	}
	for _, m := range top(members, 15) {
		mb := member{ClientID: m.ClientID, Host: m.ClientHost, InstanceID: m.InstanceID, Partitions: len(m.Assigned), SessionTimeoutS: float64(g.SessionTimeouts[m.ID]) / 1000,
			MemberEpoch: m.MemberEpoch, ToGiveUp: m.ToGiveUp}
		if s, ok := shares[m.ID]; ok {
			mb.ReadMsgS, mb.ToReadMsgS, mb.Lag = rounded(s.Read), rounded(s.Rate), s.Lag
			if s.BehindMs != nil {
				v := float64(*s.BehindMs) / 1000
				mb.BehindS = &v
			}
		}
		if _, ok := g.Lagging[m.ID]; ok {
			mb.ID = m.ID
		}
		if m.Target != nil {
			total := 0
			for _, ps := range *m.Target {
				total += len(ps)
			}
			mb.TargetPartitions = &total
			if isBehind(m.MemberEpoch) || !sameAsAssigned(*m.Target, m.Assigned) {
				cut := map[string][]int32{}
				left := maxTargetPartitions
				for _, tp := range slices.Sorted(maps.Keys(*m.Target)) {
					if left == 0 {
						break
					}
					ps := (*m.Target)[tp]
					if len(ps) > left {
						ps = ps[:left]
					}
					cut[tp], left = ps, left-len(ps)
				}
				mb.Target = &cut
			}
		}
		if t, ok := g.Timeouts[m.ID]; ok {
			mb.RebalanceTimeoutS = float64(t.RebalanceMs) / 1000
			switch {
			case t.SessionHigh && t.RebalanceHigh:
				mb.LongDelays = "session over 60 s, rebalance over 10 min"
			case t.SessionHigh:
				mb.LongDelays = "session over 60 s"
			case t.RebalanceHigh:
				mb.LongDelays = "rebalance over 10 min"
			}
		}
		ms = append(ms, mb)
	}
	self := x.link("/c/"+esc(id)+"/g/"+esc(name), link)
	note := "catch_up says when the group catches up, in one formula: the lag over what it reads less what is produced into the topic, for the longest of its topics (drain_s, with its base read_msg_s and produced_msg_s), when it reads at least 5% faster than the topic is written; within 5% of what is produced it keeps pace (state keeping_pace: the lag is stable, no time, no hypothesis); under it by more than 5% it does not catch up (state never: the lag rises). trend is the slope of the lag read in that same formula (rising, stable, falling) and net_pct (production less reading, over production, in %) is positive when the lag rises; drains_at is the hour it empties at: the date of the reading of the offsets plus drain_s (an old reading gives an old hour, nothing is extrapolated). class says whether the group is to deal with (health warn or bad, the lag rises or stays) or draining; coincides_with, for a group to deal with, says what coincides with its rise (production above its usual of the hour, reading below its own), a coincidence and never a cause, or why no habit is known; retention_left is the time before the retention deletes messages the group has not read, at the earliest; in partitions_most_behind, retention_left_s is the same for one partition (at the earliest, but a most when retention_left_open: the message is older than anything remembered; retention_bytes_too: a retention in bytes can delete before). For such a group, hypothesis says what it would take at its usual speed of reading (the 95th percentile over 7 days): a hypothesis, never an exact time. delay_s is another figure: the estimated age of the oldest unread message, which the state of health rests on, not a time to catch up; behind_s_at_least and behind_s_at_most are its bounds (behind_s_at_least or more when open)."
	if g.PositionsTotal > len(g.Positions) {
		// The route gives the most behind only: the count of those without a member is theirs.
		note += fmt.Sprintf(" The group has a position on %d partitions: partitions_without_member counts among the %d most behind only.", g.PositionsTotal, len(g.Positions))
	}
	// The lag by topic, from the topics to the group: none for a group that is late on a single topic or on none.
	flowID := x.deposit(flowChart("lag_by_topic", name, id, x.env.Now.UnixMilli(), flow, late-len(flow), flowTotal))
	ans := map[string]any{
		"cluster": id, "group": name, "at": x.date(g.At), "state": g.Summary.State, "type": g.Summary.Type,
		"protocol": g.Summary.Protocol, "coordinator": g.Group.Coordinator, "members": ms, "members_total": g.Summary.Members,
		"lag": g.Summary.Lag, "readings": rs, "topics_read": len(g.Readings), "partitions_most_behind": top(ps, 10),
		"partitions_without_member": unassigned,
		"note":                      note,
		"link":                      self,
	}
	if flowID != "" {
		ans["chart_id"] = flowID
	}
	if share {
		ans["note"] = note + shareNote
		g.Summary.Behind.into(ans)
		if len(g.Readings) == 0 && len(g.Topics) > 0 {
			type aged struct {
				Topic   string   `json:"topic"`
				Lag     int64    `json:"lag"`
				BehindS *float64 `json:"behind_s,omitempty"`
			}
			ts := []aged{}
			for _, t := range top(g.Topics, 20) {
				ts = append(ts, aged{t.Topic, t.Lag, seconds(t.Behind)})
			}
			ans["topics"] = ts
		}
	}
	if g.Group.Epoch > 0 {
		ans["epoch"] = g.Group.Epoch
		if g.Group.AssignmentEpoch > 0 {
			ans["assignment_epoch"] = g.Group.AssignmentEpoch
		}
	}
	if behindEpoch > 0 {
		ans["behind_epoch"] = behindEpoch
	}
	if len(g.Lagging) > 0 {
		dated := map[string]string{}
		for id, at := range g.Lagging {
			dated[id] = x.date(at)
		}
		ans["lagging"] = dated
	}
	if a.flag("holders") {
		ans["holders"], ans["holders_total"] = x.groupHolders(id, name, q)
	}
	if c := g.Summary.CatchUp.outAt(x, readingAt(g.At, g.Live, g.OffsetsAt)); c != nil {
		ans["catch_up"] = c
	}
	if c := classWord(g.Summary.Class); c != "" {
		ans["class"] = c
	}
	for k, v := range x.rolesOut(id, g.Roles) {
		ans[k] = v
	}
	ans["load_balance"] = g.Balance.out()
	if w := whereIsTheLag(g.Axes, g.Summary.Members, x.env.Lang == "fr"); w != nil {
		ans["where_is_the_lag"] = w
	}
	if g.Axes != nil && g.Axes.CrossRack != nil {
		ans["cross_rack"] = g.Axes.CrossRack
	}
	if v := g.Summary.ReadBytes; v != nil {
		ans["read_bytes_s"] = math.Round(*v)
	}
	if v := g.Summary.LagBytes; v != nil {
		ans["lag_bytes"] = math.Round(*v)
	}
	if g.Summary.BytesPartial {
		ans["bytes_partial"] = true
	}
	if v := g.Summary.Lost; v != nil && *v > 0 {
		ans["lost"] = *v
	}
	if r := g.Summary.Rebalances; r != nil {
		ans["rebalances"] = x.rebalancesOut(r)
	}
	if v := g.Summary.Verdict; v != nil {
		v.erased(g.Summary.Lost)
		v.atLeast(g.Summary.Rebalances)
		ans["verdict"] = v.out(x, g.At)
		for _, p := range g.Summary.Verdict.Proofs {
			if p.Code == "hot_partition" && p.Values["member"] != nil {
				ans["hot_partition_held_by"] = map[string]any{"member": p.Values["member"], "client_id": p.Values["client_id"], "host": p.Values["host"], "rack": p.Values["rack"],
					"topic": p.Values["topic"], "partition": p.Values["partition"]}
			}
		}
	}
	if g.Summary.Nature != "" {
		ans["nature"] = g.Summary.Nature
	}
	if r := g.Summary.Retention.out(); r != nil {
		ans["retention_left"] = r
	}
	if c := g.Summary.Context.out(); c != nil {
		ans["coincides_with"] = c
	}
	if q.Get("at") == "" {
		if as := x.groupAssignment(id, name); as != nil {
			ans["assignment"] = as
		}
	}
	if r := x.reprocessOut(g.Summary.Reprocess); r != nil {
		ans["reprocess"] = r
	} else if w := reprocessWords[g.Summary.ReprocessReason]; w != "" {
		ans["reprocess_unknown"] = w
	}
	x.groupSuiteOut(ans, g.Brokers, g.StaticGone, g.StaticReason, g.Eager)
	if c := g.Clients; c != nil {
		ans["clients"] = x.clientsOut(c.New, c.NewTotal, c.Gone, c.GoneTotal, c.Churning, c.Unread, c.SinceMs, c.ReadyMs, c.GoneFromMs)
		x.followFacts(ans["clients"].(map[string]any), c.New24h, c.ReadMs, c.StartedMs, c.GoneMinMs, c.GoneMaxMs)
	}
	if g.Summary.Team != "" {
		ans["team"] = g.Summary.Team
	}
	if g.Summary.Critical {
		ans["critical"] = true
	}
	if act := x.groupActivity(g.Summary.Activity); act != nil {
		ans["activity"] = act
	}
	if len(g.Summary.Blocked) > 0 {
		// The verdict of the crossings that are blocked, without asking for a topic one by one (the page of the group says it at its top).
		type blocked struct {
			Topic        string `json:"topic"`
			Partition    int32  `json:"partition"`
			Lag          *int64 `json:"lag,omitempty"`
			StalledSince string `json:"stalled_since,omitempty"`
			Note         string `json:"stalled_since_note,omitempty"`
			// OtherPartitions are the other partitions of the topic that stand still too: a jump of several partitions takes them all.
			OtherPartitions []int32 `json:"other_stalled_partitions,omitempty"`
			Link            string  `json:"link"`
		}
		bs := []blocked{}
		for _, b := range g.Summary.Blocked {
			e := blocked{Topic: b.Topic, Partition: b.Partition, Lag: b.Lag, OtherPartitions: b.Others, Link: x.link("/c/"+esc(id)+"/g/"+esc(name)+"/t/"+esc(b.Topic), link)}
			if b.Since > 0 {
				e.StalledSince = x.date(b.Since)
				if b.NoCommit {
					e.Note = "no advance was ever seen: this is the date from which Koncierge watches"
				}
			}
			bs = append(bs, e)
		}
		ans["blocked_crossings"] = bs
		note = fmt.Sprint(ans["note"]) + " blocked_crossings lists the topics whose crossing with this group has a blocked verdict (the partition the group does not move on, from when); pass topic for the whole verdict."
		ans["note"] = note
	}
	g.Summary.into(ans)
	if n := g.Summary.PositionsRead; n != nil && g.PositionsTotal > *n {
		ans["positions_read"], ans["positions_total"] = *n, g.PositionsTotal
		if x.env.Lang == "fr" {
			ans["note"] = fmt.Sprint(ans["note"]) + fmt.Sprintf(" À cette date passée, %d des %d partitions du groupe ont leurs séries lues, les plus en retard : les vitesses, tendances et durées ne portent que sur elles.", *n, g.PositionsTotal)
		} else {
			ans["note"] = fmt.Sprint(ans["note"]) + fmt.Sprintf(" At this past date, %d of the group's %d partitions had their series read, the most behind: speeds, trends and times hold for those only.", *n, g.PositionsTotal)
		}
	}
	if g.Summary.manual() {
		ans["note"] = fmt.Sprint(ans["note"]) + " This group assigns its partitions itself, so it has no member: `active` says from its commits whether it runs (active, inactive, or unknown while fewer than two advances of its position were seen); active_source stream is every commit read, captures one reading every 15 s, which cannot tell a consumer that stopped from one that is stuck or commits rarely."
	}
	if c := groupCommits(x, id, name, q); c != nil {
		ans["commits"] = c
	}
	if topic := a.str("topic"); topic != "" {
		c, err := groupCrossing(x, id, name, topic, q, link)
		if err != nil {
			return nil, err
		}
		ans["crossing"] = c
	}
	x.putNotes(ans, id, "group", name, q)
	putLevel(ans, g.Summary.Level)
	ans = opening(a, ans, self)
	putLateByAxis(ans, g.Axes)
	return ans, nil
}

// maxAxisValues is how many values of an axis late_by_axis lists, the first as the route ranks them.
const maxAxisValues = 10

// putLateByAxis says the late partitions of each value of each axis, as the route counted them; nothing when no value has an
// age. Put last: the ceiling of values goes down until the whole answer fits.
func putLateByAxis(ans map[string]any, c *diag.Concentration) {
	if c == nil || !slices.ContainsFunc(c.Axes, func(a diag.ConcentrationAxis) bool {
		return slices.ContainsFunc(a.Values, func(v diag.ConcentrationValue) bool { return v.Behind != nil })
	}) {
		return
	}
	type value struct {
		Value      string   `json:"value"`
		Partitions int      `json:"partitions"`
		Late       *int     `json:"late,omitempty"`
		Beyond     *int     `json:"beyond,omitempty"`
		BehindS    *float64 `json:"behind_s,omitempty"`
	}
	type axis struct {
		Axis   string  `json:"axis"`
		Values []value `json:"values"`
		Cut    int     `json:"values_cut,omitempty"`
	}
	for n := maxAxisValues; ; n = n * 3 / 4 {
		out := make([]axis, 0, len(c.Axes))
		for _, a := range c.Axes {
			e := axis{Axis: a.Axis, Values: []value{}, Cut: max(len(a.Values)-n, 0)}
			for _, v := range top(a.Values, n) {
				item := value{Value: v.Key, Partitions: v.Partitions, Late: v.Late, Beyond: v.Beyond}
				if v.Behind != nil {
					s := float64(*v.Behind) / 1000
					item.BehindS = &s
				}
				e.Values = append(e.Values, item)
			}
			out = append(out, e)
		}
		ans["late_by_axis"] = out
		if b, err := json.Marshal(ans); err != nil || len(b) <= MaxResult-256 || n == 0 {
			return
		}
	}
}

// groupCrossing is the crossing of a group and a topic as the screen draws it: the verdict (the partition the group does not move on, what
// was ruled out, or why there is none) and the partitions that stand still with the date from which. Nothing of a past date: the verdict is live.
func groupCrossing(x *exec, id, name, topic string, q, link url.Values) (any, error) {
	var c struct {
		Live    bool `json:"live"`
		Members int  `json:"members"`
		Verdict *struct {
			Kind      string          `json:"kind"`
			Reason    string          `json:"reason"`
			Partition *int32          `json:"partition"`
			Lag       *int64          `json:"lag"`
			Since     int64           `json:"since"`
			NoCommit  bool            `json:"no_commit"`
			Blocked   int             `json:"blocked"`
			RuledOut  json.RawMessage `json:"ruled_out"`

			Partitions []int32 `json:"partitions"`
			Share      float64 `json:"share"`
			Host       string  `json:"host"`
			Member     string  `json:"member"`
			Others     *struct {
				Partitions int   `json:"partitions"`
				Min        int64 `json:"min"`
				Max        int64 `json:"max"`
			} `json:"others"`
		} `json:"verdict"`
		Positions []struct {
			Partition    int32    `json:"partition"`
			Lag          *int64   `json:"lag"`
			Member       string   `json:"member"`
			StalledSince *int64   `json:"stalled_since"`
			Trend        string   `json:"trend"`
			NetRate      *float64 `json:"net_rate"`
		} `json:"positions"`
		TrendWindow *struct {
			Read   int    `json:"read"`
			Of     int    `json:"of"`
			Absent string `json:"absent"`
		} `json:"trend_window"`
	}
	// The trend of each partition is read over the 24 hours the screen shows, live only.
	asked := url.Values{}
	for k, v := range q {
		asked[k] = v
	}
	if q.Get("at") == "" {
		now := x.env.Now.UnixMilli()
		asked.Set("from", fmt.Sprint(now-24*3600*1000))
		asked.Set("to", fmt.Sprint(now))
	}
	q = asked
	if err := x.get("/clusters/"+esc(id)+"/groups/"+esc(name)+"/topics/"+esc(topic), q, &c); err != nil {
		return nil, err
	}
	type still struct {
		Partition    int32  `json:"partition"`
		Lag          *int64 `json:"lag,omitempty"`
		StalledSince string `json:"stalled_since"`
		Member       string `json:"member,omitempty"`
	}
	var stills []still
	type slope struct {
		Partition int32    `json:"partition"`
		Lag       *int64   `json:"lag,omitempty"`
		NetRate   *float64 `json:"net_msg_per_s"`
	}
	var rising []slope
	counts := map[string]int{}
	for _, p := range c.Positions {
		if p.Trend != "" {
			counts[p.Trend]++
			if p.Trend == "rising" {
				rising = append(rising, slope{p.Partition, p.Lag, p.NetRate})
			}
		}
		if p.StalledSince != nil {
			stills = append(stills, still{p.Partition, p.Lag, x.date(*p.StalledSince), p.Member})
		}
	}
	out := map[string]any{
		"topic": topic, "partitions_standing_still": top(stills, 20), "link": x.link("/c/"+esc(id)+"/g/"+esc(name)+"/t/"+esc(topic), link),
	}
	if len(stills) > 20 {
		out["partitions_standing_still_total"] = len(stills)
	}
	if w := c.TrendWindow; w != nil && w.Absent == "" {
		slices.SortFunc(rising, func(a, b slope) int { return cmp.Compare(*b.NetRate, *a.NetRate) })
		trend := map[string]any{
			"window": "the last 24 hours", "partitions": counts, "rising": top(rising, 20), "partitions_read": w.Read, "of": w.Of,
			"note": "The slope of the lag of each partition over the window, by the speeds averaged over it and the same thresholds as the group's (read above 105 % of what is produced: it falls; under 95 %: it rises); net_msg_per_s is produced less read, positive when the lag rises. A partition left out was not measured, or the topic has more partitions than are read. A correlation with the lag, not a cause.",
		}
		if len(rising) > 20 {
			trend["rising_total"] = len(rising)
		}
		out["trend"] = trend
	} else if w != nil {
		out["trend"] = "none: " + map[string]string{"past": "a view at a date has no trend", "share": "a share group has no commit to read a speed from"}[w.Absent]
	}
	if v := c.Verdict; v == nil {
		out["verdict"] = "none given: the verdict is read live, from what the collection holds"
	} else {
		verdict := map[string]any{"kind": v.Kind, "partitions_standing_still": v.Blocked}
		if v.Reason != "" {
			verdict["reason"] = v.Reason
		}
		if v.Partition != nil {
			verdict["partition"], verdict["lag"] = *v.Partition, v.Lag
			if v.Since > 0 {
				verdict["stalled_since"] = x.date(v.Since)
				if v.NoCommit {
					verdict["stalled_since_note"] = "no advance was ever seen: this is the date from which Koncierge watches"
				}
			}
		}
		if len(v.Partitions) > 0 {
			verdict["partitions"], verdict["share_of_lag"] = top(v.Partitions, 20), v.Share
			if len(v.Partitions) > 20 {
				verdict["partitions_total"] = len(v.Partitions)
			}
			if v.Host != "" {
				verdict["host"] = v.Host
			}
			if v.Member != "" {
				verdict["member"] = v.Member
			}
		}
		if o := v.Others; o != nil {
			verdict["others"] = map[string]any{"partitions": o.Partitions, "lag_min": o.Min, "lag_max": o.Max}
		}
		if r := string(v.RuledOut); r != "" && r != "null" && r != "[]" {
			verdict["ruled_out"] = v.RuledOut
		}
		verdict["note"] = "ruled_out says only what was checked and does not hold (stalled: every partition advances; hot: no single partition holds more than half of the lag; rebalance: none in the window); what could not be checked is not in it. kind few: the fewest partitions that hold 90% of the lag, share_of_lag from 0 to 1, host and member only when they read them all. kind unknown is no verdict, with its reason (stopped: nobody reads, so every partition stands still; no_activity: the advances are not known yet): it is never \"no partition in cause\". A correlation, not a cause."
		out["verdict"] = verdict
	}
	return out, nil
}

// groupCommits says what the stream of __consumer_offsets knows of the commits of a group, live only
// and when it reads them: the time of the last one, the rate, and the partitions committed the
// longest ago. Nothing otherwise, rather than an empty answer.
func groupCommits(x *exec, id, name string, q url.Values) any {
	if q.Get("at") != "" {
		return nil
	}
	var c struct {
		Source          string   `json:"source"`
		LastCommit      int64    `json:"last_commit"`
		CommitsTotal    int64    `json:"commits_total"`
		Rate            *float64 `json:"rate"`
		Since           int64    `json:"since"`
		PartitionsTotal int      `json:"partitions_total"`
		Partitions      []struct {
			Topic     string `json:"topic"`
			Partition int32  `json:"partition"`
			At        int64  `json:"at"`
		} `json:"partitions"`
	}
	if x.get("/clusters/"+esc(id)+"/groups/"+esc(name)+"/commits", url.Values{"limit": {"5"}}, &c) != nil || c.Source != "stream" {
		return nil
	}
	type oldest struct {
		Topic     string `json:"topic"`
		Partition int32  `json:"partition"`
		At        string `json:"committed_at"`
	}
	var os []oldest
	for _, p := range c.Partitions {
		os = append(os, oldest{p.Topic, p.Partition, x.date(p.At)})
	}
	out := map[string]any{
		"source": "the stream of __consumer_offsets, exact", "since": x.date(c.Since), "commits_since": c.CommitsTotal,
		"last_commit": x.date(c.LastCommit), "partitions_committed": c.PartitionsTotal, "partitions_committed_longest_ago": os,
		"link": x.link("/c/"+esc(id)+"/g/"+esc(name), url.Values{"view": {"history"}}),
		"note": "A group with no commit since 'since' committed nothing since Koncierge began to read the topic.",
	}
	if c.Rate != nil {
		out["commits_per_minute"] = round(*c.Rate)
	}
	return out
}

// catchUpIn is the catch-up as the routes give it (diag.CatchUp).
type catchUpIn struct {
	State    string   `json:"state"`
	ETA      int64    `json:"eta_ms"`
	Topic    string   `json:"topic"`
	Read     *float64 `json:"read"`
	Produced *float64 `json:"produced"`
	Trend    string   `json:"trend"`
	NetPct   *float64 `json:"net_pct"`
	NetRate  *float64 `json:"net_rate"`
	Since    int64    `json:"since"`
	// The speeds of the topic alone, for a group that reads several; Partial: the sums leave out a position whose speed is not measured.
	TopicRead     *float64 `json:"topic_read"`
	TopicProduced *float64 `json:"topic_produced"`
	TopicNetRate  *float64 `json:"topic_net_rate"`
	Partial       bool     `json:"partial"`
	Hypothesis    *struct {
		ETA      int64   `json:"eta_ms"`
		ReadP95  float64 `json:"read_p95"`
		Produced float64 `json:"produced"`
		Days     int     `json:"days"`
	} `json:"hypothesis"`
}

// catchUpOut is the catch-up in the answer of a tool: the state, the time in seconds when there is one, its base,
// and for a group that does not catch up the hypothesis at its usual speed.
type catchUpOut struct {
	State    string   `json:"state"`
	DrainS   *float64 `json:"drain_s,omitempty"`
	Topic    string   `json:"topic,omitempty"`
	Read     *float64 `json:"read_msg_s,omitempty"`
	Produced *float64 `json:"produced_msg_s,omitempty"`
	// For a group that reads several topics, Read, Produced, NetPct, NetRate and Trend are those of all of them added up
	// (Partial: without the positions whose speed is not measured); the topic that decides the state has its own speeds.
	TopicRead     *float64 `json:"topic_read_msg_s,omitempty"`
	TopicProduced *float64 `json:"topic_produced_msg_s,omitempty"`
	TopicNetRate  *float64 `json:"topic_net_rate_msg_s,omitempty"`
	Partial       bool     `json:"partial,omitempty"`
	// Trend is the slope of the lag read in the same formula: rising, stable or falling; absent when up to date or a speed is
	// not measured. NetPct is (production - reading) over production in %, positive when the lag rises; NetRate the same in
	// msg/s; RisingSince when the rise began; DrainsAt (with DrainS) the hour it empties at, the date of the reading plus InS.
	Trend       string   `json:"trend,omitempty"`
	NetPct      *float64 `json:"net_pct,omitempty"`
	NetRate     *float64 `json:"net_rate_msg_s,omitempty"`
	RisingSince string   `json:"rising_since,omitempty"`
	DrainsAt    string   `json:"drains_at,omitempty"`
	// Hypothesis: a group that does not catch up, at its usual speed of reading (not a measure).
	Hypothesis *catchUpHypothesis `json:"hypothesis,omitempty"`
}

type catchUpHypothesis struct {
	DrainS      *float64 `json:"drain_s,omitempty"`
	UsualRead   float64  `json:"usual_read_msg_s_p95_7d"`
	Produced    float64  `json:"produced_msg_s"`
	DaysOfUsual int      `json:"days_of_usual"`
}

func (c *catchUpIn) out() *catchUpOut {
	if c == nil {
		return nil
	}
	o := &catchUpOut{State: c.State, Topic: c.Topic, Read: c.Read, Produced: c.Produced, Trend: c.Trend, NetPct: c.NetPct, NetRate: c.NetRate,
		TopicRead: c.TopicRead, TopicProduced: c.TopicProduced, TopicNetRate: c.TopicNetRate, Partial: c.Partial}
	if c.State == "eta" {
		in := float64(c.ETA) / 1000
		o.DrainS = &in
	}
	if h := c.Hypothesis; h != nil {
		o.Hypothesis = &catchUpHypothesis{UsualRead: h.ReadP95, Produced: h.Produced, DaysOfUsual: h.Days}
		if h.ETA > 0 {
			in := float64(h.ETA) / 1000
			o.Hypothesis.DrainS = &in
		}
	}
	return o
}

// readingAt is the date of the reading that a catch-up stands on: the offsets live (0 before a first reading of them: no hour is
// told), the date of the view at a date.
func readingAt(at int64, live bool, offsetsAt int64) int64 {
	if live {
		return offsetsAt
	}
	return at
}

// outAt is out with the dates: when the rise began, and the hour the group empties at, the date of the reading it comes from
// plus the time (no extrapolation: an old reading gives an old hour).
func (c *catchUpIn) outAt(x *exec, at int64) *catchUpOut {
	o := c.out()
	if o == nil {
		return nil
	}
	if c.Trend == "rising" && c.Since > 0 {
		o.RisingSince = x.date(c.Since)
	}
	if c.State == "eta" && at > 0 {
		o.DrainsAt = x.date(at + c.ETA)
	}
	return o
}

// retentionLeftIn is the time the retention leaves a group before it deletes messages it has not read (diag.RetentionLeftOut).
type retentionLeftIn struct {
	Ms          *int64 `json:"ms"`
	RetentionMs int64  `json:"retention_ms"`
	Topic       string `json:"topic"`
	Open        bool   `json:"open"`
	Lost        bool   `json:"lost"`
	Reason      string `json:"reason"`
	BytesToo    bool   `json:"bytes_too"`
	Basis       string `json:"basis"`
}

// out says it in seconds, as a lower bound: "at the earliest".
func (r *retentionLeftIn) out() map[string]any {
	if r == nil {
		return nil
	}
	o := map[string]any{}
	switch {
	case r.Lost:
		o["lost"] = true
		o["note"] = "the position stands before the start of the log: the retention deleted messages the group had not read"
	case r.Ms != nil:
		o["at_the_earliest_in_s"] = *r.Ms / 1000
		if r.RetentionMs > 0 {
			o["retention_s"] = r.RetentionMs / 1000
		}
		if r.Basis != "" {
			o["basis"] = r.Basis
		}
		if r.Basis == "size" {
			o["note"] = "the purge by retention.bytes, projected from the last 24 h, reaches the messages not read before the retention by time does: a projection, not a guarantee"
		} else if r.Open {
			o["note"] = "the age of the oldest message not read has no known end: this is a most, not a least"
		} else {
			o["note"] = "a lower bound: retention less the age of the oldest message not read, on the worst partition; a group that reads grows older less fast than the clock; Kafka deletes a whole segment once its newest message is older than the retention, the segment being written too, so the deletion can come later, never sooner"
		}
		if r.BytesToo && r.Basis != "size" {
			o["by_time_only"] = "retention.bytes is positive: it can delete before the retention by time"
		}
	default:
		o["no_figure"] = r.Reason // compacted, age_unknown, no_retention
		if r.Reason == "age_unknown" && r.Topic != "" {
			o["note"] = "no bound: the age of the oldest message not read is not known yet on topic, so the shortest time left is not known either, however near the others are"
		}
	}
	if r.Topic != "" {
		o["topic"] = r.Topic
	}
	return o
}

// lagContextIn is what coincides with the rise of the lag of a group to deal with (diag.LagContextOut).
type lagContextIn struct {
	Burst            *float64 `json:"burst"`
	BurstFromSilence bool     `json:"burst_from_silence"`
	Slow             *float64 `json:"slow"`
	UsualMissing     string   `json:"usual_missing"`
	AgeDays          int      `json:"age_days"`
}

// out says it, never as a cause.
func (l *lagContextIn) out() map[string]any {
	if l == nil {
		return nil
	}
	o := map[string]any{"note": "a coincidence over the same hour of the days of the same kind (working or weekend) of the 14 days before (the 7 days before when they are too few), not a cause"}
	switch {
	case l.Burst == nil && !l.BurstFromSilence && l.Slow == nil && l.UsualMissing != "":
		o["usual_missing"] = l.UsualMissing
		if l.AgeDays > 0 {
			o["series_age_days"] = l.AgeDays
		}
	case l.Burst == nil && !l.BurstFromSilence && l.Slow == nil:
		o["nothing_unusual"] = true
	}
	if l.BurstFromSilence {
		o["production_burst_on_a_usually_silent_topic"] = true // no ratio: its usual of the hour is 0
	}
	if l.Burst != nil {
		o["production_times_its_usual"] = *l.Burst
	}
	if l.Slow != nil {
		o["reading_share_of_its_usual"] = *l.Slow
	}
	return o
}

// groupAssignment is the last assignment known of a group, dated: by machine (the address its members connect from), with the
// partitions each reads. The one in force when the group has members, else the one of the last capture with members; absent when none is known.
func (x *exec) groupAssignment(id, name string) map[string]any {
	var as struct {
		Known  bool   `json:"known"`
		Reason string `json:"reason"`
		Live   bool   `json:"live"`
		At     int64  `json:"at"`
		Hosts  []struct {
			Host    string `json:"host"`
			Members int    `json:"members"`
			Parts   []struct {
				Topic      string  `json:"topic"`
				Partitions []int32 `json:"partitions"`
			} `json:"parts"`
		} `json:"hosts"`
	}
	if err := x.get("/clusters/"+esc(id)+"/groups/"+esc(name)+"/assignment", nil, &as); err != nil {
		return nil
	}
	if !as.Known {
		return map[string]any{"known": false, "reason": as.Reason}
	}
	type machine struct {
		Host       string            `json:"host"`
		Members    int               `json:"members"`
		Partitions map[string]string `json:"partitions"`
	}
	var ms []machine
	for _, h := range as.Hosts {
		m := machine{Host: h.Host, Members: h.Members, Partitions: map[string]string{}}
		for _, p := range top(h.Parts, 10) {
			// A wide group holds thousands of partitions: the first ones are named, the others counted.
			ids := make([]string, 0, 12)
			for _, id := range top(p.Partitions, 12) {
				ids = append(ids, fmt.Sprint(id))
			}
			text := strings.Join(ids, ",")
			if len(p.Partitions) > len(ids) {
				text += fmt.Sprintf(" and %d more (%d in all)", len(p.Partitions)-len(ids), len(p.Partitions))
			}
			m.Partitions[p.Topic] = text
		}
		ms = append(ms, m)
	}
	if len(ms) > 10 {
		ms = ms[:10]
	}
	out := map[string]any{"known": true, "live": as.Live, "at": x.date(as.At), "machines": ms}
	if !as.Live {
		out["note"] = "The group has no member now: this is the assignment of the last capture in which it had some, at the date given. The machine is the address its members connect from, which is all Kafka says."
	}
	return out
}

// balanceStates are the values of the balance of the load between the members, as the list of the API gives them.
var balanceStates = []string{"balanced", "unbalanced", "idle", "no_member", "unmeasured", "not_applicable"}

// balanceIn is the balance of a group in the list.
type balanceIn struct {
	State  string   `json:"state"`
	WorstX *float64 `json:"worst_x"`
	Idle   int      `json:"idle"`
}

// state is the state of the balance, left out for a group that has none to tell (a share or a manual group).
func (b *balanceIn) state() string {
	if b == nil || b.State == "not_applicable" {
		return ""
	}
	return b.State
}

// rolesIn, balanceFullIn and timeoutIn are what the page of a group says of the two roles, of the share of the load and of the delays.
type rolesIn struct {
	Coordinator struct {
		ID          int32  `json:"id"`
		Rack        string `json:"rack"`
		Host        string `json:"host"`
		Unreachable bool   `json:"unreachable"`
		Coordinated int    `json:"coordinated"`
	} `json:"coordinator"`
	Leader *struct {
		Member     string `json:"member"`
		ClientID   string `json:"client_id"`
		Host       string `json:"host"`
		AssignMs   *int64 `json:"assign_ms"`
		AssignSlow bool   `json:"assign_slow"`
		At         int64  `json:"at"`
		From       string `json:"from"`
	} `json:"leader"`
	LeaderReason string `json:"leader_reason"`
}

type balanceFullIn struct {
	State      string   `json:"state"`
	FairRate   *float64 `json:"fair_rate"`
	WorstX     *float64 `json:"worst_x"`
	BestX      *float64 `json:"best_x"`
	BestApprox bool     `json:"best_approx"`
	Idle       int      `json:"idle"`
	Cause      string   `json:"cause"`
	Even       *struct {
		Partitions int   `json:"partitions"`
		Members    []int `json:"members"`
	} `json:"even"`
	Members []diag.BalanceMember `json:"members"`
	Behind  *int                 `json:"behind"`
}

type timeoutIn struct {
	SessionMs     int64 `json:"session_ms"`
	RebalanceMs   int64 `json:"rebalance_ms"`
	SessionHigh   bool  `json:"session_high"`
	RebalanceHigh bool  `json:"rebalance_high"`
}

// rolesOut says who coordinates a group and who leads it, in the words of the tool.
func (x *exec) rolesOut(id string, r rolesIn) map[string]any {
	co := map[string]any{"broker": r.Coordinator.ID, "groups_it_coordinates": r.Coordinator.Coordinated, "link": x.link("/c/"+esc(id)+"/b/"+fmt.Sprint(r.Coordinator.ID), nil)}
	if r.Coordinator.Rack != "" {
		co["rack"] = r.Coordinator.Rack
	}
	if r.Coordinator.Unreachable {
		co["unreachable"] = "the broker is no broker of the reading or the collection set it aside: what is shown of the group is the last it gave"
	}
	out := map[string]any{"coordinator": co}
	if l := r.Leader; l != nil {
		lm := map[string]any{"member": l.Member, "client_id": l.ClientID, "host": l.Host, "read_from": l.From}
		if l.AssignMs != nil {
			lm["assignment_took_s"] = round(float64(*l.AssignMs) / 1000)
			if l.AssignSlow {
				lm["assignment_slow"] = true
			}
		}
		out["leader"] = lm
	} else if r.LeaderReason != "" {
		out["no_leader"] = leaderReasons[r.LeaderReason]
	}
	return out
}

// leaderReasons say why a group has no known leader.
var leaderReasons = map[string]string{
	"no_stream": "the stream of __consumer_offsets is not read",
	"not_held":  "the stream does not hold the metadata of this group",
	"no_member": "the group has no leader recorded (no member)",
	"no_event":  "no rebalance of the group was recorded before this date",
	"consumer":  "a group of the consumer protocol: the broker computes the assignment, there is no leader",
	"none":      "a share or a Streams group: no leader to name",
}

// rebalancesOut says the rebalances of the last hour.
func (x *exec) rebalancesOut(r *diag.RebalanceSummary) map[string]any {
	m := map[string]any{"window": "the last hour", "count": r.Count, "restarts": r.Restarts, "restarts_threshold": r.Threshold, "source": r.Source, "too_many_or_too_long": r.Over}
	if r.AtLeast {
		m["at_least"] = true
	}
	if r.Source == diag.RebalanceEpoch {
		m["count_is"] = "changes of assignment, not rebalances: one restart of a member makes two"
	}
	if r.LongestMs > 0 {
		m["longest_s"] = float64(r.LongestMs) / 1000
	}
	if r.Last > 0 {
		m["last"] = x.date(r.Last)
	}
	if r.TopMember != "" {
		m["top_member"], m["top_member_moves"] = r.TopMember, r.TopMemberMoves
	}
	return m
}

// balanceOut says how the load is shared between the members: the state, the fair share of a member (messages per second), the busiest member against it, why, and what would make it even.
func (b balanceFullIn) out() map[string]any {
	m := map[string]any{"state": b.State}
	if b.FairRate != nil {
		m["fair_rate_msgs_per_s"] = round(*b.FairRate)
	}
	if b.WorstX != nil {
		m["busiest_member_over_fair_share"] = round(*b.WorstX)
	}
	if b.BestX != nil {
		m["best_possible_over_fair_share"] = round(*b.BestX)
		if b.BestApprox {
			m["best_possible_is_approximate"] = true
		}
	}
	if b.Behind != nil {
		m["members_behind"] = *b.Behind
	}
	if b.Idle > 0 {
		m["members_without_partition"] = b.Idle
	}
	switch b.Cause {
	case "partitions":
		m["cause"] = "the partitions: whole partitions cannot be shared better between these members"
		if b.Even != nil {
			m["would_be_even_with"] = map[string]any{"partitions": b.Even.Partitions, "or_members": b.Even.Members,
				"note": "adding partitions is a gesture of the topic, not made here"}
		}
	case "assignment":
		m["cause"] = "the assignment: a better split of the same partitions exists"
	}
	return m
}

// The objects the API adds to a group in the v32.
type (
	reprocessIn struct {
		Messages int64 `json:"messages"`
		EveryMs  int64 `json:"every_ms"`
		At       int64 `json:"at"`
	}
	groupBrokerIn struct {
		ID         int32  `json:"id"`
		Rack       string `json:"rack"`
		Partitions int    `json:"partitions"`
		Lag        *int64 `json:"lag"`
	}
	staticGoneIn struct {
		Instance   string   `json:"instance"`
		Partitions []string `json:"partitions"`
		LastCommit int64    `json:"last_commit"`
		NotBefore  int64    `json:"not_before"`
		NotAfter   int64    `json:"not_after"`
	}
	eagerIn struct {
		Assignor string `json:"assignor"`
		Count    int    `json:"count"`
		Members  int    `json:"members"`
		AtLeast  bool   `json:"at_least"`
	}
)

// reprocessWords says why the window of reprocessing of a group is not known.
var reprocessWords = map[string]string{
	"stream_off": "the stream of __consumer_offsets is not read on this cluster",
	"capped":     "the stream holds no offsets (its limit is reached)",
	"untracked":  "the stream left this group out",
	"unseen":     "fewer than two commits that moved forward were read since Koncierge started",
}

// reprocessOut says the window of reprocessing in the words of the tool. The offsets jumped are said as messages, about: a compacted
// topic or transactions make them differ.
func (x *exec) reprocessOut(r *reprocessIn) map[string]any {
	if r == nil {
		return nil
	}
	return map[string]any{"messages_about": r.Messages, "commit_every_s": round(float64(r.EveryMs) / 1000), "last_commit": x.date(r.At)}
}

// groupSuiteOut adds to a group the brokers it reads from, the static members probably gone and the note on its assignor.
func (x *exec) groupSuiteOut(ans map[string]any, brokers []groupBrokerIn, gone []staticGoneIn, reason string, eager *eagerIn) {
	if len(brokers) > 0 {
		type broker struct {
			Broker     int32  `json:"broker"`
			Rack       string `json:"rack,omitempty"`
			Partitions int    `json:"partitions_read"`
			Lag        *int64 `json:"lag,omitempty"`
		}
		bs := make([]broker, 0, len(brokers))
		for _, b := range top(brokers, 20) {
			bs = append(bs, broker{b.ID, b.Rack, b.Partitions, b.Lag})
		}
		ans["brokers"] = map[string]any{"read_from": bs, "note": "the brokers that lead the partitions the group has a position on, most partitions first: a group that leans on one broker is hit when it goes down"}
	}
	if len(gone) > 0 {
		type member struct {
			Instance   string   `json:"instance_id"`
			Partitions []string `json:"partitions"`
			LastCommit string   `json:"last_commit"`
			NotBefore  string   `json:"expired_at_the_earliest"`
			NotAfter   string   `json:"expired_by"`
		}
		ms := make([]member, 0, len(gone))
		for _, g := range top(gone, 10) {
			ms = append(ms, member{g.Instance, top(g.Partitions, 20), x.date(g.LastCommit), x.date(g.NotBefore), x.date(g.NotAfter)})
		}
		ans["static_members_probably_gone"] = map[string]any{"members": ms, "note": "a member with a static instance (group.instance.id) that has validated nothing for longer than its group's habit while the others did, and whose partitions are behind: the coordinator keeps its place until its session ends, between the two dates, so nobody reads them meanwhile; a probability from the commits, never a certainty"}
	} else if reason == "session_unknown" {
		ans["static_members_not_judged"] = "the session delay of the static members is not known since Koncierge started: the stream has not seen the group join"
	}
	if eager != nil {
		ans["assignor_note"] = map[string]any{"assignor": eager.Assignor, "rebalances_24h": eager.Count, "rebalances_24h_at_least": eager.AtLeast, "members": eager.Members,
			"note": "this assignor stops every member at each rebalance, and the group rebalanced often in 24 hours: a cooperative assignor (cooperative-sticky) moves only the partitions that change hands. Changing it is done in the clients, outside Koncierge"}
	}
}

// clientsOut shapes the follow of the client names of a group: the names (20 at most each way) with their whole totals, the dates the
// follow says of itself. A group not read at the last reading says it, which is not "nothing". It tells what changed, never why.
func (x *exec) clientsOut(newNames []string, newTotal int, gone []string, goneTotal int, churning, unread bool, sinceMs, readyMs, goneFromMs int64) map[string]any {
	out := map[string]any{"followed_since": x.date(sinceMs),
		"note": "client names (client.id without its UUID or Streams suffix, the final number kept) new or no longer seen in the last 24 hours; a change can coincide with a deployment, which is a coincidence and never a cause; nothing is told new before the follow has watched the group for 24 hours"}
	switch {
	case unread:
		out["unread"] = true
		out["unread_note"] = "the group was not read at the last reading: no name is told new or gone, which is not the same as nothing changed"
	case churning:
		out["churning"] = true
		out["churning_note"] = "the names change too often to be followed one by one: none is told new or gone"
	default:
		out["new"], out["new_total"] = orEmpty(newNames), newTotal
		out["gone"], out["gone_total"] = orEmpty(gone), goneTotal
	}
	if readyMs > 0 {
		out["new_told_from"] = x.date(readyMs)
	}
	if goneFromMs > 0 {
		out["gone_told_from"] = x.date(goneFromMs)
	}
	return out
}

// followFacts adds to the follow (of a group or of the addresses) the values that explain its silences, each only when the route says
// it: how many were new in 24 hours (when the names change too fast to be listed), the last reading (when it was not read), the
// start of Koncierge (while "gone" waits for it), and the shortest and longest time the gone were seen over, in seconds.
func (x *exec) followFacts(out map[string]any, new24h int, readMs, startedMs, goneMinMs, goneMaxMs int64) {
	if new24h > 0 {
		out["new_in_24h"] = new24h
	}
	if readMs > 0 {
		out["last_read"] = x.date(readMs)
	}
	if startedMs > 0 {
		out["koncierge_started"] = x.date(startedMs)
	}
	if goneMaxMs > 0 {
		out["gone_seen_for_min_s"], out["gone_seen_for_max_s"] = goneMinMs/1000, goneMaxMs/1000
	}
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// groupHolders reads the route of "held since" and shapes it: the longest held first, 100 at most, the whole count beside. A reading
// that fails says nothing of the holders (an empty list would read as "no holder").
func (x *exec) groupHolders(id, name string, q url.Values) (any, any) {
	var h holdersAnswer
	if err := x.get("/clusters/"+esc(id)+"/groups/"+esc(name)+"/holders", q, &h); err != nil {
		return "not read: " + err.Error(), nil
	}
	return x.holdersOut(h)
}

// holdersAnswer is what the route of "held since" answers.
type holdersAnswer struct {
	Holders []struct {
		Topic     string `json:"topic"`
		Partition int32  `json:"partition"`
		Member    string `json:"member"`
		Instance  string `json:"instance"`
		Since     int64  `json:"since"`
		Exact     bool   `json:"exact"`
		AtLeast   bool   `json:"at_least"`
	} `json:"holders"`
	From   int64 `json:"from"`
	Unread bool  `json:"unread"`
}

// holdersOut shapes the answer. A group that was not read has no holder said: "not read", never an empty list that would read as "nobody".
func (x *exec) holdersOut(h holdersAnswer) (any, any) {
	if h.Unread {
		return "not read: the group was not described at that date (a right is missing, or its coordinator was not reached): its holders are not known, which is not the same as none", nil
	}
	sort.SliceStable(h.Holders, func(i, j int) bool { return h.Holders[i].Since < h.Holders[j].Since })
	type holder struct {
		Topic      string `json:"topic"`
		Partition  int32  `json:"partition"`
		Member     string `json:"member"`
		InstanceID string `json:"instance_id,omitempty"`
		Since      string `json:"since"`
		Exact      bool   `json:"exact,omitempty"`
		AtLeast    bool   `json:"at_least,omitempty"`
	}
	out := []holder{}
	for _, w := range top(h.Holders, 100) {
		out = append(out, holder{w.Topic, w.Partition, w.Member, w.Instance, x.date(w.Since), w.Exact, w.AtLeast})
	}
	return out, len(h.Holders)
}

// sameAsAssigned says whether a target is exactly the assignment of the member (the partitions of each topic, in any order).
func sameAsAssigned(target map[string][]int32, assigned map[string]json.RawMessage) bool {
	nonEmpty := 0
	for _, ps := range target {
		if len(ps) > 0 {
			nonEmpty++
		}
	}
	got := 0
	for topic, raw := range assigned {
		var ps []int32
		if json.Unmarshal(raw, &ps) != nil {
			return false
		}
		if len(ps) == 0 {
			continue
		}
		got++
		want := slices.Clone(target[topic])
		slices.Sort(ps)
		slices.Sort(want)
		if !slices.Equal(ps, want) {
			return false
		}
	}
	return got == nonEmpty
}

// whereIsTheLag words the radiography the route gives: its conclusion in a sentence (the one of the route, written in diag), the leading
// value of the first three axes that are not common, and the common axes. Every figure is the one of the route; nil when the route gives none.
func whereIsTheLag(c *diag.Concentration, members int, fr bool) map[string]any {
	if c == nil || c.Conclusion == "" || len(c.Axes) == 0 {
		return nil
	}
	var common []string
	type lead struct {
		Axis     string `json:"axis"`
		Value    string `json:"value"`
		SharePct int    `json:"share_pct"`
		LoadPct  int    `json:"load_pct"`
	}
	leads := []lead{}
	for _, a := range c.Axes {
		if a.Common {
			common = append(common, a.Axis)
		} else if len(leads) < 3 && len(a.Values) > 0 {
			v := a.Values[0]
			for _, w := range a.Values { // the value the route designates, not the largest share
				if w.Key == a.Top {
					v = w
					break
				}
			}
			leads = append(leads, lead{a.Axis, v.Key, int(math.Round(v.Share * 100)), int(math.Round(v.Load * 100))})
		}
	}
	say := c.Sentence
	if say == nil {
		w := c.Say(members)
		say = &w
	}
	s := say.EN
	if fr {
		s = say.FR
	}
	if s == "" {
		return nil
	}
	out := map[string]any{"sentence": s, "conclusion": c.Conclusion, "mode": c.Mode, "base": c.Base, "first_axes": leads}
	if c.ConclusionAxis != "" {
		out["axis"], out["value"] = c.ConclusionAxis, c.ConclusionValue
	}
	if len(common) > 0 {
		out["common_axes"] = common
	}
	return out
}

// rounded is round for a figure that may be unknown.
func rounded(v *float64) *float64 {
	if v == nil {
		return nil
	}
	r := round(*v)
	return &r
}

// seconds gives a duration in milliseconds in seconds; nil stays unknown.
func seconds(ms *int64) *float64 {
	if ms == nil {
		return nil
	}
	v := float64(*ms) / 1000
	return &v
}
