package assistant

import (
	"fmt"
	"net/url"
	"strings"
)

// topologyTools are the tools of the topology of the consumers: where the members run and who coordinates their groups.
func topologyTools() []*Tool {
	return []*Tool{{
		Name: "consumer_topology",
		Description: "Where the consumers run and who coordinates their consumer groups, as the axes Machine and Broker of the screen Consumer groups draw them. side=machines (default): the machines " +
			"(a machine is the address of a client, as the coordinator saw it: Kafka gives no name), grouped by subnet (group_by 24 or 0 for none; /64 for IPv6), with for each its members, " +
			"groups, topics, lag, the longest delay, what its members read, the consumer groups it leads, its idle members, the states and classes of its consumer groups and the three most frequent roots of the client.id of its members. " +
			"An address that is shared by 20 members or more is said (a NAT or a network of pods). Live, it also says the addresses new in the last 24 hours (new_since on a machine) and gone (gone_hosts, with its total), since when the follow runs and from when new and gone are told, unread or churning when none can be told. side=brokers: for each broker the consumer groups it coordinates, the partitions of __consumer_offsets it leads " +
			"(where the validations of those consumer groups arrive), the validations per second that reach it and its share (live, with the stream of __consumer_offsets read; at a date there is none), " +
			"the consumer groups that validate the most through it with what they read, the consumer groups that read a partition it leads, and whether the collection set it aside. " +
			"The filters are those of list_groups (state, health, trend, nature, topic, family, team, min_lag, host, net, coordinator, broker, balance). " +
			"A coordinator is a broker, a leader a member of the consumer group: the topology counts both. Reads no message.",
		Params: object(nil, map[string]any{
			"cluster":      argCluster,
			"side":         enum("The machines where the members run (default) or the brokers that coordinate.", "machines", "brokers"),
			"group_by":     enum("The width of the subnets of the machines: 24 (a /24) or 0 (none).", "24", "0"),
			"sort":         enum("How the machines are ordered, the most first: lag (default), members, groups, leaders.", "lag", "members", "groups", "leaders"),
			"state":        prop("string", "Only the consumer groups in this state: "+groupStatesList+"."),
			"health":       enum("Only the consumer groups of this health.", "ok", "warn", "bad"),
			"trend":        enum("Only the consumer groups whose lag rises, stays or falls, or that are up to date.", groupTrends...),
			"nature":       enum("Only the applications (app), the consumer groups of the sinks of Connect (connect) or the Kafka Streams applications (streams).", groupNatures...),
			"topic":        prop("string", "Only the consumer groups that read this topic."),
			"family":       prop("string", "Only the consumer groups of this family."),
			"topic_family": prop("string", "Only the consumer groups that read a topic of this family of topics."),
			"team":         prop("string", "Only the consumer groups this team owns; - for those no team owns."),
			"min_lag":      prop("number", "Only the consumer groups at least that many messages behind."),
			"host":         prop("string", "Only the consumer groups that have a member on this address."),
			"net":          prop("string", "Only the consumer groups that have a member on this subnet, a CIDR such as 10.20.3.0/24."),
			"coordinator":  prop("number", "Only the consumer groups that this broker coordinates."),
			"broker":       prop("string", "Only the consumer groups that read a partition led by one of these brokers (identifiers separated by commas)."),
			"balance":      enum("Only the consumer groups by how evenly the load is shared between their members.", balanceStates...),
			"limit":        prop("integer", "How many machines at most (20 by default, 100 at most)."),
			"at":           argAt,
		}),
		run: consumerTopology,
	}}
}

func consumerTopology(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if err := x.at(a, q); err != nil {
		return nil, err
	}
	side := a.str("side")
	if side == "" {
		side = "machines"
	}
	q.Set("side", side)
	if v := a.str("group_by"); v != "" {
		q.Set("group_by", v)
	}
	if v := a.str("sort"); v != "" {
		q.Set("tsort", v)
	}
	for _, f := range []string{"state", "health", "trend", "nature", "topic", "family", "topic_family", "team", "host", "net", "broker", "balance"} {
		if v := strings.TrimSpace(a.str(f)); v != "" {
			q.Set(f, v)
		}
	}
	if n, ok := a.num("min_lag"); ok {
		q.Set("min_lag", fmt.Sprint(int64(n)))
	}
	if n, ok := a.num("coordinator"); ok {
		q.Set("coordinator", fmt.Sprint(int64(n)))
	}
	by := "host"
	if side == "brokers" {
		by = "broker"
	}
	link := url.Values{"tab": {"groups"}, "by": {by}}
	if v := q.Get("at"); v != "" {
		link.Set("at", v)
	}
	if side == "machines" {
		return topologyMachines(x, id, q, a.limit(20, 100), link)
	}
	return topologyBrokers(x, id, q, a.limit(20, 100), link)
}

func topologyMachines(x *exec, id string, q url.Values, limit int, link url.Values) (any, error) {
	type rootIn struct {
		Root    string `json:"root"`
		Members int    `json:"members"`
	}
	var t struct {
		At     int64 `json:"at"`
		Live   bool  `json:"live"`
		Groups int   `json:"groups"`
		Nets   []struct {
			Net     string         `json:"net"`
			Hosts   int            `json:"hosts"`
			Members int            `json:"members"`
			Groups  int            `json:"groups"`
			Classes map[string]int `json:"classes"`
			Late    *bool          `json:"late,omitempty"`
		} `json:"nets"`
		Hosts []struct {
			Host         string         `json:"host"`
			Net          string         `json:"net"`
			Members      int            `json:"members"`
			Groups       int            `json:"groups"`
			Topics       int            `json:"topics"`
			Lag          int64          `json:"lag"`
			LagKnown     bool           `json:"lag_known"`
			DelayHiMs    int64          `json:"delay_hi_ms"`
			Late         *bool          `json:"late"`
			ReadRate     float64        `json:"read_rate"`
			ProducedRate float64        `json:"produced_rate"`
			Leaders      int            `json:"leaders"`
			IdleMembers  int            `json:"idle_members"`
			States       map[string]int `json:"states"`
			Classes      map[string]int `json:"classes"`
			ClientRoots  []rootIn       `json:"client_roots"`
			Seen         *struct {
				NewSince int64 `json:"new_since"`
			} `json:"seen"`
		} `json:"hosts"`
		HostsTotal     int `json:"hosts_total"`
		NoMemberGroups int `json:"no_member_groups"`
		Undescribed    int `json:"undescribed"`
		SharedHosts    int `json:"shared_hosts"`
		hostsFollowIn
	}
	if err := x.get("/clusters/"+esc(id)+"/consumers/topology", q, &t); err != nil {
		return nil, err
	}
	type host struct {
		Host          string         `json:"host"`
		Net           string         `json:"net,omitempty"`
		Members       int            `json:"members"`
		Groups        int            `json:"groups"`
		Topics        int            `json:"topics"`
		Lag           *int64         `json:"lag,omitempty"`
		LongestDelayS float64        `json:"longest_delay_s,omitempty"`
		Late          *bool          `json:"late,omitempty"`
		ReadMsgS      float64        `json:"read_msg_s"`
		ProducedMsgS  float64        `json:"produced_msg_s"`
		Leaders       int            `json:"groups_it_leads"`
		IdleMembers   int            `json:"idle_members,omitempty"`
		States        map[string]int `json:"states"`
		Classes       map[string]int `json:"classes,omitempty"`
		ClientRoots   []string       `json:"client_roots"`
		Shared        bool           `json:"shared_address,omitempty"`
		NewSince      string         `json:"new_since,omitempty"`
		Link          string         `json:"link"`
	}
	hs := []host{}
	for _, h := range t.Hosts {
		if len(hs) == limit {
			break
		}
		o := host{Host: h.Host, Net: h.Net, Members: h.Members, Groups: h.Groups, Topics: h.Topics, ReadMsgS: round(h.ReadRate), ProducedMsgS: round(h.ProducedRate), Leaders: h.Leaders, IdleMembers: h.IdleMembers,
			States: h.States, Classes: h.Classes, Shared: h.Members >= 20, LongestDelayS: round(float64(h.DelayHiMs) / 1000), Late: h.Late}
		if h.Seen != nil && h.Seen.NewSince > 0 && !t.Unread && !t.Churning {
			o.NewSince = x.date(h.Seen.NewSince)
		}
		if h.LagKnown {
			lag := h.Lag
			o.Lag = &lag
		}
		for _, r := range h.ClientRoots {
			o.ClientRoots = append(o.ClientRoots, fmt.Sprintf("%s (%d)", r.Root, r.Members))
		}
		hl := url.Values{}
		for k, v := range link {
			hl[k] = v
		}
		hl.Set("host", h.Host)
		o.Link = x.link("/c/"+esc(id)+"/org", hl)
		hs = append(hs, o)
	}
	ans := map[string]any{"cluster": id, "side": "machines", "at": x.date(t.At), "groups": t.Groups, "subnets": t.Nets, "machines_total": t.HostsTotal,
		"groups_without_member": t.NoMemberGroups, "link": x.link("/c/"+esc(id)+"/org", link),
		"note": "A machine is the address of a client, as the coordinator saw it; Koncierge resolves no name. A subnet with net empty gathers the addresses that are not IP addresses. Lag counts the partitions the members of the machine hold."}
	if t.Undescribed > 0 {
		ans["groups_not_described"] = t.Undescribed
	}
	if t.SharedHosts > 0 {
		ans["shared_addresses"] = t.SharedHosts
	}
	x.followOut(ans, t.hostsFollowIn)
	return fit(ans, "machines", hs), nil
}

// hostsFollowIn is what the route of the topology says of the follow of the addresses (live only; the rights are already applied by it).
type hostsFollowIn struct {
	SinceMs    int64 `json:"since_ms"`
	ReadyMs    int64 `json:"ready_ms"`
	GoneFromMs int64 `json:"gone_from_ms"`
	Churning   bool  `json:"churning"`
	Unread     bool  `json:"unread"`
	GoneHosts  []struct {
		Host   string `json:"host"`
		Net    string `json:"net"`
		LastMs int64  `json:"last_ms"`
		SpanMs int64  `json:"span_ms"`
	} `json:"gone_hosts"`
	GoneHostsTotal int   `json:"gone_hosts_total"`
	New24h         int   `json:"new_24h"`
	ReadMs         int64 `json:"read_ms"`
	StartedMs      int64 `json:"started_ms"`
	GoneMinMs      int64 `json:"gone_min_ms"`
	GoneMaxMs      int64 `json:"gone_max_ms"`
}

// followOut adds to the answer what the follow of the addresses says: when it began, from when new and gone are told, the addresses
// gone (new ones are the new_since of a machine). A reading that failed or addresses that change too fast tell none, which is not
// "nothing changed". Nothing is added when no address is followed yet (live only).
func (x *exec) followOut(ans map[string]any, f hostsFollowIn) {
	if f.SinceMs == 0 {
		return
	}
	ans["followed_since"] = x.date(f.SinceMs)
	ans["follow_note"] = "addresses new (new_since on a machine) or no longer seen in the last 24 hours, as the coordinator showed them; a change can coincide with a deployment, which is a coincidence and never a cause; nothing is told new before the follow has watched for 24 hours"
	switch {
	case f.Unread:
		ans["unread"] = true
		ans["unread_note"] = "the consumer groups were not read at the last reading: no address is told new or gone, which is not the same as nothing changed"
	case f.Churning:
		ans["churning"] = true
		ans["churning_note"] = "the addresses change too often to be followed one by one: none is told new or gone"
	default:
		gone := []map[string]any{}
		for _, g := range f.GoneHosts {
			o := map[string]any{"host": g.Host, "last_seen": x.date(g.LastMs), "seen_for_s": g.SpanMs / 1000}
			if g.Net != "" {
				o["net"] = g.Net
			}
			gone = append(gone, o)
		}
		ans["gone_hosts"], ans["gone_hosts_total"] = gone, f.GoneHostsTotal
	}
	if f.ReadyMs > 0 {
		ans["new_told_from"] = x.date(f.ReadyMs)
	}
	if f.GoneFromMs > 0 {
		ans["gone_told_from"] = x.date(f.GoneFromMs)
	}
	x.followFacts(ans, f.New24h, f.ReadMs, f.StartedMs, f.GoneMinMs, f.GoneMaxMs)
}

// exposedTopMax is how many exposed groups a broker names to the assistant (the answer has a size to keep; the group's link is its name).
const exposedTopMax = 5

func topologyBrokers(x *exec, id string, q url.Values, limit int, link url.Values) (any, error) {
	var t struct {
		At      int64 `json:"at"`
		Live    bool  `json:"live"`
		Groups  int   `json:"groups"`
		Brokers []struct {
			ID                 int32          `json:"id"`
			Rack               string         `json:"rack"`
			Unreachable        bool           `json:"unreachable"`
			Coordinated        int            `json:"coordinated"`
			OffsetsPartitions  int            `json:"offsets_partitions"`
			CommitsRate        *float64       `json:"commits_rate"`
			CommitsShare       *float64       `json:"commits_share"`
			CoordinatedStates  map[string]int `json:"coordinated_states"`
			CoordinatedClasses map[string]int `json:"coordinated_classes"`
			Exposed            struct {
				Groups   int            `json:"groups"`
				Lag      int64          `json:"lag"`
				LagKnown bool           `json:"lag_known"`
				Classes  map[string]int `json:"classes"`
			} `json:"exposed"`
			ExposedTop []struct {
				Group      string `json:"group"`
				Partitions int    `json:"partitions"`
				Of         int    `json:"of"`
				Lag        int64  `json:"lag"`
				LagKnown   bool   `json:"lag_known"`
				Class      string `json:"class"`
				State      string `json:"state"`
			} `json:"exposed_top"`
			TopCommitters []struct {
				Group    string   `json:"group"`
				Rate     float64  `json:"rate"`
				Share    float64  `json:"share"`
				ReadRate *float64 `json:"read_rate"`
			} `json:"top_committers"`
		} `json:"brokers"`
		OffsetsPartitionsTotal int      `json:"offsets_partitions_total"`
		NoCoordinator          int      `json:"no_coordinator"`
		CommitsRateTotal       *float64 `json:"commits_rate_total"`
		Stream                 string   `json:"stream"`
	}
	if err := x.get("/clusters/"+esc(id)+"/consumers/topology", q, &t); err != nil {
		return nil, err
	}
	type committer struct {
		Group            string   `json:"group"`
		ValidationsPerS  float64  `json:"validations_per_s"`
		ShareOfTheBroker float64  `json:"share_of_the_broker_pct"`
		ReadMsgS         *float64 `json:"read_msg_s,omitempty"`
		Link             string   `json:"link"`
	}
	type exposed struct {
		Group             string `json:"group"`
		PartitionsItLeads int    `json:"partitions_it_leads"`
		PartitionsOfGroup int    `json:"partitions_of_the_group,omitempty"`
		LagOnThem         *int64 `json:"lag_on_them,omitempty"`
		Class             string `json:"class,omitempty"`
		State             string `json:"state,omitempty"`
		Link              string `json:"link"`
	}
	type broker struct {
		Broker            int32          `json:"broker"`
		Rack              string         `json:"rack,omitempty"`
		Unreachable       bool           `json:"unreachable,omitempty"`
		Coordinates       int            `json:"groups_it_coordinates"`
		OffsetsPartitions int            `json:"offsets_partitions_it_leads"`
		ValidationsPerS   *float64       `json:"validations_per_s,omitempty"`
		ShareOfValidation *float64       `json:"share_of_all_validations_pct,omitempty"`
		States            map[string]int `json:"coordinated_states,omitempty"`
		Classes           map[string]int `json:"coordinated_classes,omitempty"`
		GroupsReading     int            `json:"groups_reading_through_it"`
		LagReadingThrough *int64         `json:"lag_reading_through_it,omitempty"`
		Top               []committer    `json:"top_validators,omitempty"`
		// The groups that read the partitions it leads, the most behind first (ten at most): their lag counts those partitions only.
		ExposedTop []exposed `json:"top_groups_reading_through_it,omitempty"`
		Link       string    `json:"link"`
	}
	bs := []broker{}
	for _, b := range t.Brokers {
		if len(bs) == limit {
			break
		}
		o := broker{Broker: b.ID, Rack: b.Rack, Unreachable: b.Unreachable, Coordinates: b.Coordinated, OffsetsPartitions: b.OffsetsPartitions,
			States: b.CoordinatedStates, Classes: b.CoordinatedClasses, GroupsReading: b.Exposed.Groups,
			Link: x.link("/c/"+esc(id)+"/b/"+fmt.Sprint(b.ID), nil)}
		if b.Exposed.LagKnown {
			lag := b.Exposed.Lag
			o.LagReadingThrough = &lag
		}
		if b.CommitsRate != nil {
			r := round(*b.CommitsRate)
			o.ValidationsPerS = &r
		}
		if b.CommitsShare != nil {
			s := round(*b.CommitsShare * 100)
			o.ShareOfValidation = &s
		}
		for _, e := range b.ExposedTop[:min(len(b.ExposedTop), exposedTopMax)] {
			ex := exposed{Group: e.Group, PartitionsItLeads: e.Partitions, PartitionsOfGroup: e.Of, Class: e.Class, State: e.State}
			if e.LagKnown {
				lag := e.Lag
				ex.LagOnThem = &lag
			}
			o.ExposedTop = append(o.ExposedTop, ex)
		}
		for _, c := range b.TopCommitters {
			cm := committer{Group: c.Group, ValidationsPerS: round(c.Rate), ShareOfTheBroker: round(c.Share * 100), Link: x.link("/c/"+esc(id)+"/g/"+esc(c.Group), nil)}
			if c.ReadRate != nil {
				r := round(*c.ReadRate)
				cm.ReadMsgS = &r
			}
			o.Top = append(o.Top, cm)
		}
		bs = append(bs, o)
	}
	ans := map[string]any{"cluster": id, "side": "brokers", "at": x.date(t.At), "groups": t.Groups, "offsets_partitions_total": t.OffsetsPartitionsTotal,
		"stream": t.Stream, "link": x.link("/c/"+esc(id)+"/org", link),
		"note": "A coordinator is a broker, the leader of the partition of __consumer_offsets that its consumer group name designates: the validations (offset commits) of the consumer group arrive there. validations_per_s counts the commit records read in the stream of __consumer_offsets, live only; without it the figure is absent and stream says why."}
	if t.CommitsRateTotal != nil {
		ans["validations_per_s_total"] = round(*t.CommitsRateTotal)
	}
	if t.NoCoordinator > 0 {
		ans["groups_whose_coordinator_is_no_broker_of_the_reading"] = t.NoCoordinator
	}
	return fit(ans, "brokers", bs), nil
}
