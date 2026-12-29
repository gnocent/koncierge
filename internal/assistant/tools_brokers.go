package assistant

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// brokerTools are the tools on the brokers.
func brokerTools() []*Tool {
	return []*Tool{
		{
			Name: "list_brokers",
			Description: "The brokers of a cluster with their rack and machine, leaders, replicas, replicas out of the ISR, and disk used and free; " +
				"rack or q narrow a large cluster. chart (leaders, replicas or disk) compares the brokers on that measure as a chart. " +
				"group_by rack totals them by rack (\"the throughput rack by rack\", \"which rack holds the most replicas?\") in one call, " +
				"never add up the brokers yourself. measure and sort=deviation say which broker, rack or machine (by) stands out over its neighbours on a figure (\"which broker produces the most compared with the others?\"). " +
				"racks and their machines carry state (the pill of their page) and advice (what to do about it, two at most): advice absent means not judged, [] means nothing to do." + chartHint,
			Params: object(nil, map[string]any{
				"cluster": argCluster,
				"rack":    prop("string", "Only the brokers of this rack."),
				"q":       prop("string", "Only the brokers whose machine or host contains this."),
				"limit":   argLimit,
				"at":      argAt,
				"chart":   enum("Compare the brokers on one measure as a chart: leaders, replicas, or disk (share used).", "leaders", "replicas", "disk"),
				"measure": enum("One measure of the brokers against their neighbours: each one's value, times (how many times the median it is) and out (over: twice the median or more, "+
					"or a part over its threshold; under: half the median or less), with the median of those that count. disk, cpu and ram are percentages; produced and read are the bytes per "+
					"second taken in and sent out (estimated: true without agent). Nothing is said of a broker that is not measured.",
					"replicas", "leaders", "disk", "produced", "read", "cpu", "ram"),
				"by":   enum("With measure: compare brokers (default), racks or machines.", "broker", "rack", "machine"),
				"sort": enum("deviation: those that stand out first, the worst of them first, then by times the median (needs measure).", "deviation"),
				"group_by": enum("rack: one line per rack instead of one per broker, with its brokers, leaders, replicas, disk and what it is produced "+
					"(messages and bytes per second, estimated when no agent measures it), and a chart of the rate by rack; the brokers with no rack are one more line.", "rack"),
			}),
			run: listBrokers,
		},
		{
			Name: "broker_detail",
			Description: "One broker: rack, machine, quorum role, leaders and followers, disk, its main configuration, the topics it " +
				"holds the most partitions or bytes of, its replicas out of the ISR, its identity on the network (announced addresses, what sets it apart from its " +
				"peers), live the lag of the consumer groups on the partitions it leads (led_lag) and the messages per second that retention removes from them, " +
				"and the problems that name it. config_gaps says on which of the configuration keys that are followed it differs from the other brokers (the majority value, " +
				"its own, none when the brokers split evenly; keys of each broker such as rack and directories are left out). It also gives the departures and returns of the broker over 90 days (runs: how it left, restarts_24h, at_least when the " +
				"log of the metadata has a gap, started_at; the state says when they are not read), what each log directory holds (log_dirs: replicas, led, bytes, " +
				"same_disk), live the bytes it takes in and sends out against their usual of the hour (usual) and, over 6 hours, the lowest, median and highest of " +
				"the 99th percentile of its produce and fetch requests with the mean of each interval, not weighted by its requests (mean_of_intervals_ms; latency, from its agent). " +
				"leaders_by_topic gives the 5 topics it leads the most partitions of, the others counted and the total, and a flow from the topics to the broker is a chart. " +
				"neighbours says where it stands in the last column of the last 24 hours, in bytes per second written and read (its own, the lowest, median and highest of " +
				"its rack or of the cluster, the median and sum of the cluster; null is not measured; no median under 3 brokers that count) and uneven_since, from when " +
				"it writes twice the median of the cluster or more. disk_pace, of now only, says what its fullest directory takes in a day (negative when it empties), " +
				"the day it is full at that pace and since when it is over the objective; a field absent is not measured or does not apply. " +
				"With changes=true, changes lists what touched it over from..to (the last 24 hours by default): stops with the leaders that left, returns, configuration changes, " +
				"replicas moved, ISR left, log directories and disk limits, newest first; partial and reach_from say the counts are a minimum. " +
				"state (the pill of its page) and advice (what to do about it, two at most, the most serious first): advice absent means not judged, [] means nothing to do. " +
				"broker_inside and broker_impact go deeper; through says what goes through it over a period." + chartHint,
			Params: object([]string{"broker"}, map[string]any{"cluster": argCluster, "broker": prop("integer", "Id of the broker."), "at": argAt, "open": argOpen,
				"changes": prop("boolean", "Also list what touched the broker over a period (from, to)."),
				"from":    prop("string", "With changes: start of the period (RFC 3339, or a duration before now such as -72h); 24 hours before its end by default."),
				"to":      prop("string", "With changes: end of the period; now, or the date of at, by default."),
			}),
			run: brokerDetail,
		},
		{
			Name: "broker_configuration",
			Description: "The configuration of one broker, key by key, beside its peers: those on which it holds another value than the others come first " +
				"(state apart, or waiting when a restart is needed to take the value of the others; held says who has which value), then what was set on it, " +
				"then the defaults. state: apart, waiting, same, own (each broker's own), default, uncompared. hot says whether a key changes without restart, " +
				"default the value of the release, set_at when the broker took its value (absent when the history does not prove it). counts counts the keys by state; " +
				"compared are the brokers read, unsure the keys that could not be compared, failed why the last reading did not succeed, complete false when only some " +
				"keys are known (a past date, or no reading). q narrows by key. Secrets and paths of key stores are left out. " +
				"From the last capture, never from the cluster. Reading only.",
			Params: object([]string{"broker"}, map[string]any{
				"cluster": argCluster,
				"broker":  prop("integer", "Id of the broker."),
				"q":       prop("string", "Only the keys that contain this."),
				"at":      argAt,
			}),
			run: brokerConfiguration,
		},
		{
			Name: "broker_inside",
			Description: "What a broker holds and receives, topic by topic (the 20 largest, the others counted): its disk by topic, the growth of the day, " +
				"the messages or bytes per second it receives as a leader, with the share of each and, with cmp, what changed since an hour, a day or a week " +
				"(arrived, gone, grew, shrank). Live, the sizes are those of its directories; at another date or with cmp they are estimated from the size " +
				"of the partitions (\"estimated\"), and the write is kept for 72 hours only (traffic_then not_kept beyond). Live it also gives, under out_of_isr, " +
				"what its replicas outside the ISR lack in bytes and whether they gain on their leader, and, under moves, the reassignments that bring replicas " +
				"to it or take them away, their rate and the job of Koncierge that leads them. A size not read is unknown, never 0. " +
				"With dir (live, measure disk, no comparison) only the replicas of that log directory of the broker, with their roles and disk; a directory can hold the " +
				"replicas of another on the same disk (same_disk in broker_detail). Live, dirs_change says when the broker came back with other directories and what " +
				"its replicas still out of the ISR lack (an estimate, never attributed replica by replica to a directory). " +
				"\"What takes the disk of broker 3?\", \"what grew on it today?\", \"is the replica catching up?\". " +
				"measure=flow gives what it carries instead: the messages written to the partitions it leads and copied to and from the other racks, by topic " +
				"(by family above 40 topics), the bytes it takes in and gives out, its log directories with the day the fullest is full, and the consumer groups " +
				"that read from it, with their delay. The bytes of a topic, a rack or a group are estimated (messages times the mean size of a message of the topic); " +
				"a value not measured is absent, never 0, and \"partial\" makes a sum a floor. It takes at and no other argument of one broker; " +
				"left_out says what was cut to fit the answer. " +
				"With rack or machine in place of broker, the first topics of each of its brokers (the partitions it leads, its other replicas and their " +
				"size in bytes, -1 when not known), ranked by measure disk (default), leaders or copies, with none of the other arguments.",
			Params: object(nil, map[string]any{
				"cluster": argCluster,
				"broker":  prop("integer", "Id of the broker; one of broker, rack and machine is required."),
				"rack":    prop("string", "Name of a rack: every broker of it."),
				"machine": prop("string", "Name of a machine: every broker of it."),
				"measure": enum("What to rank the topics on: disk (default), growth (24 hours), msgs (messages per second received as a leader) or bytes (bytes per second, estimated); "+
					"flow (what it carries: topics, copies by rack, disks and consumer groups); with rack or machine: disk, leaders or copies.", "disk", "growth", "msgs", "bytes", "flow", "leaders", "copies"),
				"cmp":   enum("Compare with an hour, a day or a week before.", "hour", "day", "week"),
				"then":  prop("string", "With cmp: the date to compare with (RFC 3339, or a duration before now such as -3h), in place of the one cmp names."),
				"topic": prop("string", "List the partitions of this topic on the broker (the first 50)."),
				"dir":   prop("string", "Only the replicas of this log directory of the broker (a path of log_dirs of broker_detail); live, with measure disk."),
				"at":    argAt, "open": argOpen,
			}),
			run: brokerInside,
		},
		{
			Name: "through",
			Description: "What goes through a broker, a machine or a rack over a period (the last 24 hours by default, or from since; ending at at), in 24 columns from from to to, " +
				"in bytes per second: flow (written to the partitions it leads, read, copied as a follower, usual of the same hour, the median of the days of the same kind (working or weekend) of the 14 days before or of the last 7 days when they are too few, ratio of the last hour to it), " +
				"the brokers of a machine or a rack, the topics it leads (the 5 first, by family above 24 topics; family opens one; share, ratio, odd_since), " +
				"the consumer groups that read them (late, stopped; rows for a broker only) and, for a rack, the part of each rack (racks) and the copies across racks (crossing). " +
				"Rates of topics and groups are estimated. A value not collected is null and a field not measured is absent, never 0; partial makes a sum a minimum (partial_cols: in these columns). " +
				"left_out says what was cut to fit the answer: a series cut is given as its last value (name_last). \"What goes through broker 3 since this morning?\", " +
				"\"which rack writes more than usual?\".",
			Params: object([]string{"scope", "name"}, map[string]any{
				"cluster": argCluster,
				"scope":   enum("What name is.", "broker", "machine", "rack"),
				"name":    prop("string", "Id of the broker, or name of the machine or of the rack."),
				"since":   prop("string", "Start of the period (RFC 3339, or a duration before now such as -72h); 24 hours before its end by default."),
				"family":  prop("string", "Give the topics of this family instead of one line per family."),
				"at":      argAt,
			}),
			run: through,
		},
		{
			Name: "broker_replicas",
			Description: "The replicas a broker holds and what stopping it would cost: summary (replicas by role, late = out of the ISR, those of partitions " +
				"then read only = closed or without a leader = offline, size, growth, what is produced, the heaviest partitions), brokers (what it copies from and to each), " +
				"and the topics, those at fault first then the largest by by (20 at most, topics_left_out counts the others; replicas_left_out counts those cut " +
				"in a topic). as=time gives instead a row by topic (by family past 24 topics) over the last 24 hours, in 24 columns. \"Which replicas of broker 11 are late?\", " +
				"\"what closes if I stop it?\". A field that is absent is not measured, never 0.",
			Params: object([]string{"broker"}, map[string]any{
				"cluster": argCluster,
				"broker":  prop("integer", "Id of the broker."),
				"by":      enum("The measure that ranks the topics: size (default), growth (since cmp, a day by default) or produced (messages per second, partitions led).", "size", "growth", "produced"),
				"as":      enum("time: the measure by over time.", "time"),
				"cmp":     enum("Compare with an hour, a day or a week before.", "hour", "day", "week"),
				"dir":     prop("string", "Only the replicas of this log directory of the broker (a path of log_dirs of broker_detail); live only."),
				"q":       prop("string", "Only the topics or partitions that this names (orders, orders/3, p3) or that this broker shares (9, br 9); summary stays that of the whole broker."),
				"at":      argAt,
			}),
			run: brokerReplicas,
		},
		{
			Name: "brokers_writes",
			Description: "Is Kafka slowing the writes? \"Is it Kafka that slows the writes?\", \"why do the producers wait?\", \"is the broker slow or the network?\". " +
				"How long a write takes on each broker (mean_ms, the last minute) against its usual at this hour (usual_ms, none under 7 days of history), the step that takes the most time " +
				"(queue, leader, copies, response; step), the broker waited for when it is a follower's copy (waits_for), the advice (advice: code, broker, a setting key and its value when the current one is known, times " +
				"= how many times the broker carries more than the others, machine = it is the machine whose processor is to lighten (relieve) or to look at first (check_cpu, which Koncierge does not read, with the key of the threads to try if it is free), with machine_cpu on the broker; check_cpu alone = the processor of the broker is not read; check_gc = threads and processor are free, look at the pauses; leader_ms and others_ms = why a follower is named: its own time as a leader, and the median of the others) and since when a slow broker is slow (since, ms). state is slow (three times its usual and over limit_ms for 5 minutes), " +
				"high (over limit_ms with no verdict: its usual is unknown or it was always so), ok, quiet (under one batch written a second or ten Produce requests a minute, unless a request is under way half the time, the requests a second times the mean reaching 0.5), unknown, silent (its agent does not answer) or empty. " +
				"cause names, for the cluster, what makes most of the slow brokers wait. Each broker also says the partitions it leads (led) and which brokers hold a copy of them in the ISR (followers). " +
				"Kafka counts batches written (lots), not requests. A field that is absent is not measured, never 0. at gives the state at a date; beyond 72 hours the steps are those of the last slice of 5 minutes.",
			Params: object(nil, map[string]any{
				"cluster": argCluster,
				"at":      argAt,
			}),
			run: brokersWrites,
		},
		{
			Name: "broker_impact",
			Description: "What depends on a broker: potential = what its loss would do now (partitions without a leader or under their minimum ISR, leaders " +
				"elected again, the consumer groups that read partitions it leads and the consumer groups it coordinates); real = what its absence did, the cluster now against " +
				"the cluster just before it left (lost, mute or isolated: chosen by default; a broker that came back less than 24 hours ago is offered both " +
				"and says what is not back in the ISR). \"What did the loss of broker 7 cost?\", \"what is left of broker 3 that restarted?\".",
			Params: object([]string{"broker"}, map[string]any{
				"cluster": argCluster,
				"broker":  prop("integer", "Id of the broker."),
				"mode":    enum("potential or real; by default the state of the broker decides.", "potential", "real"),
				"at":      argAt, "open": argOpen,
			}),
			run: brokerImpact,
		},
	}
}

// brokerRoute reads a route of a broker as it is (the JSON of the API), adds the cluster and the link of the page, and cuts the lists that
// a conversation does not need whole.
func brokerRoute(x *exec, a args, route string, params ...string) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	n, ok := a.num("broker")
	if !ok {
		return nil, fmt.Errorf("broker is required: the id of a broker")
	}
	q := url.Values{}
	if err := x.at(a, q); err != nil {
		return nil, err
	}
	link := x.link(fmt.Sprintf("/c/%s/b/%d", esc(id), int(n)), q)
	for _, k := range params {
		if k == "then" {
			// A date like at=: the date that cmp compares with, in place of the one it names.
			ms, err := x.when(a, k)
			if err != nil {
				return nil, err
			}
			if ms > 0 {
				q.Set(k, fmt.Sprint(ms))
			}
		} else if v := a.str(k); v != "" {
			q.Set(k, v)
		}
	}
	var ans map[string]any
	if err := x.get(fmt.Sprintf("/clusters/%s/brokers/%d/%s", esc(id), int(n), route), q, &ans); err != nil {
		return nil, err
	}
	if parts, ok := ans["partitions"].([]any); ok && len(parts) > 50 {
		ans["partitions"] = parts[:50]
	}
	ans["cluster"], ans["broker"], ans["link"] = id, int(n), link
	return opening(a, ans, link), nil
}

// placeInside is broker_inside for a rack or a machine: the first topics of each of its brokers.
func placeInside(x *exec, a args, scope, name string) (any, error) {
	for _, k := range []string{"cmp", "then", "topic", "dir"} {
		if a.str(k) != "" {
			return nil, fmt.Errorf("%s is of one broker: give broker", k)
		}
	}
	by := map[string]string{"": "bytes", "disk": "bytes", "leaders": "led", "copies": "copies"}[a.str("measure")]
	if by == "" {
		return nil, fmt.Errorf("measure of a %s must be disk, leaders or copies", scope)
	}
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	q := url.Values{"scope": {scope}, "name": {name}, "by": {by}, "top": {"10"}}
	if err := x.at(a, q); err != nil {
		return nil, err
	}
	var ans map[string]any
	if err := x.get("/clusters/"+esc(id)+"/place/topics", q, &ans); err != nil {
		return nil, err
	}
	link := url.Values{}
	if v := q.Get("at"); v != "" {
		link.Set("at", v)
	}
	ans["cluster"], ans[scope] = id, name
	ans["link"] = x.link("/c/"+esc(id)+map[string]string{"rack": "/rack/", "machine": "/m/"}[scope]+esc(name), link)
	// A large rack does not fit with ten topics by broker: every broker stays, with fewer of them.
	brokers, _ := ans["brokers"].([]any)
	for n := 10; n > 0; n-- {
		if b, err := json.Marshal(ans); err != nil || len(b) <= MaxResult-256 {
			return opening(a, ans, ans["link"].(string)), nil
		}
		for _, b := range brokers {
			if m, ok := b.(map[string]any); ok {
				if topics, ok := m["topics"].([]any); ok {
					m["topics"] = top(topics, n-1)
				}
			}
		}
		ans["cut"] = fmt.Sprintf("%d topics by broker at most, to fit the answer: ask for one broker to see more", n-1)
	}
	return opening(a, fit(ans, "brokers", brokers), ans["link"].(string)), nil
}

func brokerInside(x *exec, a args) (any, error) {
	rack, machine := a.str("rack"), a.str("machine")
	_, one := a.num("broker")
	switch {
	case rack != "" && (machine != "" || one) || machine != "" && one:
		return nil, fmt.Errorf("give one of broker, rack and machine")
	case rack != "":
		return placeInside(x, a, "rack", rack)
	case machine != "":
		return placeInside(x, a, "machine", machine)
	}
	if m := a.str("measure"); m == "leaders" || m == "copies" {
		return nil, fmt.Errorf("measure %s is of a rack or a machine", m)
	}
	if a.str("measure") == "flow" {
		return brokerFlow(x, a)
	}
	for _, k := range []string{"measure", "cmp"} {
		v := a.str(k)
		ok := v == "" || (k == "measure" && slices.Contains([]string{"disk", "growth", "msgs", "bytes"}, v)) || (k == "cmp" && slices.Contains([]string{"hour", "day", "week"}, v))
		if !ok {
			return nil, fmt.Errorf("%s: %q is not one of the values the tool takes", k, v)
		}
	}
	return brokerRoute(x, a, "inside", "measure", "cmp", "topic", "then", "dir")
}

// brokerFlow is broker_inside with measure flow: what the broker carries, of one date and nothing else.
func brokerFlow(x *exec, a args) (any, error) {
	for _, k := range []string{"cmp", "then", "topic", "dir"} {
		if a.str(k) != "" {
			return nil, fmt.Errorf("measure flow takes at only, not %s", k)
		}
	}
	ans, err := brokerRoute(x, a, "flow")
	if m, ok := ans.(map[string]any); ok {
		fitFlow(m)
	}
	return ans, err
}

// fitFlow keeps the answer of the flow of a broker within its bound: the partitions of the rows are left out first, then the rows
// that each group reads from.
func fitFlow(ans map[string]any) {
	var left []string
	for _, cut := range []struct{ list, key string }{{"rows", "parts"}, {"groups", "from"}} {
		if b, err := json.Marshal(ans); err != nil || len(b) <= MaxResult-256 {
			return
		}
		items, _ := ans[cut.list].([]any)
		for _, it := range items {
			if m, ok := it.(map[string]any); ok {
				delete(m, cut.key)
			}
		}
		left = append(left, cut.list+"[]."+cut.key)
		ans["left_out"] = strings.Join(left, ", ") + ", to fit the answer"
	}
}

func through(x *exec, a args) (any, error) {
	scope, name := a.str("scope"), a.str("name")
	if n, ok := a.num("name"); name == "" && ok {
		name = fmt.Sprint(int(n))
	}
	page := map[string]string{"broker": "/b/", "machine": "/m/", "rack": "/rack/"}[scope]
	if page == "" || name == "" {
		return nil, fmt.Errorf("scope (broker, machine or rack) and name are required")
	}
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	link := url.Values{}
	if err := x.at(a, link); err != nil {
		return nil, err
	}
	q := url.Values{"scope": {scope}, "name": {name}, "cols": {"24"}}
	for k, v := range link {
		q[k] = v
	}
	since, err := x.when(a, "since")
	if err != nil {
		return nil, err
	}
	if since > 0 {
		q.Set("from", fmt.Sprint(since))
	}
	if v := a.str("family"); v != "" {
		q.Set("family", v)
	}
	var ans map[string]any
	if err := x.get("/clusters/"+esc(id)+"/through", q, &ans); err != nil {
		return nil, err
	}
	ans["cluster"], ans["scope"], ans["name"] = id, scope, name
	ans["link"] = x.link("/c/"+esc(id)+page+esc(name), link)
	roundSeries(ans)
	fitThrough(ans)
	return ans, nil
}

// roundSeries drops the decimals that a series does not need: three are kept for the shares of the racks.
func roundSeries(v any) {
	switch v := v.(type) {
	case map[string]any:
		for _, e := range v {
			roundSeries(e)
		}
	case []any:
		for i, e := range v {
			if f, ok := e.(float64); ok {
				if math.Abs(f) >= 100 {
					v[i] = math.Round(f)
				} else {
					v[i] = math.Round(f*1000) / 1000
				}
			} else {
				roundSeries(e)
			}
		}
	}
}

// throughCuts are the series of through in the order they give way: the usual first, then by line, those of the whole scope last.
var throughCuts = []struct{ at, key string }{
	{"brokers", "usual"}, {"topics.rows", "usual"}, {"topics.others", "usual"}, {"racks.rows", "usual"},
	{"brokers", "read"}, {"brokers", "written"}, {"topics.rows", "read"}, {"topics.rows", "written"},
	{"topics.others", "read"}, {"topics.others", "written"}, {"groups.rows", "wanted"}, {"groups.rows", "read"},
	{"groups.others", "wanted"}, {"groups.others", "read"}, {"racks.rows", "share"}, {"crossing", "sent"}, {"crossing", "received"},
	{"flow.usual", "read"}, {"flow.usual", "written"}, {"flow", "copied"}, {"flow", "read"}, {"flow", "written"},
}

// fitThrough keeps what goes through within its bound: a series gives way to its last value, then the brokers of a large rack are cut.
func fitThrough(ans map[string]any) {
	fits := func() bool {
		b, err := json.Marshal(ans)
		return err != nil || len(b) <= MaxResult-256
	}
	var left []string
	for _, c := range throughCuts {
		if fits() {
			return
		}
		var v any = ans
		for _, k := range strings.Split(c.at, ".") {
			m, _ := v.(map[string]any)
			v = m[k]
		}
		lines, ok := v.([]any)
		if !ok {
			lines = []any{v}
		}
		cut := false
		for _, l := range lines {
			m, _ := l.(map[string]any)
			s, ok := m[c.key].([]any)
			if !ok {
				continue
			}
			delete(m, c.key)
			cut = true
			for i := len(s) - 1; i >= 0; i-- {
				if s[i] != nil {
					m[c.key+"_last"] = s[i]
					break
				}
			}
		}
		if cut {
			name := c.at
			if ok {
				name += "[]"
			}
			left = append(left, name+"."+c.key)
			ans["left_out"] = strings.Join(left, ", ") + ": only their last value is kept, to fit the answer"
		}
	}
	brokers, _ := ans["brokers"].([]any)
	for n := len(brokers); n > 0 && !fits(); {
		n = n * 3 / 4
		ans["brokers"], ans["brokers_left_out"] = brokers[:n], len(brokers)-n
	}
}

func brokerImpact(x *exec, a args) (any, error) {
	if m := a.str("mode"); m != "" && m != "potential" && m != "real" {
		return nil, fmt.Errorf("mode must be potential or real")
	}
	return brokerRoute(x, a, "impact", "mode")
}

// brokersWrites gives the writes of a cluster as the route says them, at the date asked.
func brokersWrites(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if err := x.at(a, q); err != nil {
		return nil, err
	}
	var ans map[string]any
	if err := x.get("/clusters/"+esc(id)+"/writes", q, &ans); err != nil {
		return nil, err
	}
	ans["cluster"] = id
	return ans, nil
}

// brokerProblems are the kinds of problem about brokers themselves.
// A threshold (rule_crossed) is one of them: it is kept when its focus names the broker.
var brokerProblems = []string{"rack_lost", "machine_lost", "broker_lost", "broker_fenced", "broker_mute", "replicas_out_of_isr", "log_dir_offline", "disk_full", "disk_imbalance",
	"agent_silent", "host_agent_silent", "request_threads_saturated", "network_threads_saturated", "host_disk_full", "disk_saturation", "host_disk_saturation", "rule_crossed"}

// logDirOut is a log directory of a broker as the API gives it; offline is a directory that the broker reports as failed
// (the broker is alive, the replicas of the directory are offline, their sizes are the last known).
type logDirOut struct {
	Dir     string `json:"dir"`
	Total   int64  `json:"total"`
	Usable  int64  `json:"usable"`
	Err     string `json:"err,omitempty"`
	Offline bool   `json:"offline"`
	// Replicas, Led and Bytes are what the directory holds (absent at a date in the past: never 0 for that); SameDisk says another directory
	// of the broker is on the same disk (same total, free space within 0.1 %).
	Replicas *int   `json:"replicas,omitempty"`
	Led      *int   `json:"led,omitempty"`
	Bytes    *int64 `json:"bytes,omitempty"`
	SameDisk bool   `json:"same_disk,omitempty"`
}

// logDirs gives the directories of the broker, never null; total and usable are -1 when the broker does not report them.
func logDirs(in []logDirOut) []logDirOut {
	if in == nil {
		return []logDirOut{}
	}
	return in
}

// mapBroker is a broker on the map.
type mapBroker struct {
	Level      *diag.Level `json:"level"`
	ID         int32       `json:"id"`
	Host       string      `json:"host"`
	Lost       bool        `json:"lost"`
	Voter      bool        `json:"voter"`
	Leader     bool        `json:"quorum_leader"`
	Leaders    int         `json:"leaders"`
	Followers  int         `json:"followers"`
	OutOfISR   int         `json:"out_of_isr"`
	Adding     int         `json:"adding"`
	Replicas   int         `json:"replicas"`
	Bytes      int64       `json:"bytes"`
	DiskTotal  int64       `json:"disk_total"`
	DiskUsable int64       `json:"disk_usable"`
	// DiskSize and DiskUsed are those of all its log directories; absent while one is not read.
	DiskSize int64 `json:"disk_size"`
	DiskUsed int64 `json:"disk_used"`
}

// mapRack and mapMachine are the racks of the map and their machines.
// judged is the pill of a broker, a machine or a rack and what to do about it, passed as the API serves them.
type judged struct {
	State  json.RawMessage `json:"state,omitempty"`
	Advice json.RawMessage `json:"advice,omitempty"`
}

// putAdvice adds the pill and the advice when the API serves them.
func putAdvice(ans map[string]any, key string, state, advice json.RawMessage) {
	if len(state) > 0 {
		ans[key] = state
	}
	if len(advice) > 0 {
		ans["advice"] = advice
	}
}

type mapRack struct {
	judged
	Level    *diag.Level  `json:"level"`
	Name     string       `json:"name"`
	Lost     bool         `json:"lost"`
	Machines []mapMachine `json:"machines"`
}

type mapMachine struct {
	judged
	Level   *diag.Level `json:"level"`
	Name    string      `json:"name"`
	Brokers []mapBroker `json:"brokers"`
}

func diskUsed(total, usable int64) any {
	if total <= 0 || usable < 0 {
		return nil
	}
	return float64(diag.Percent(float64(total-usable)/float64(total), diag.DiskFullWarn, diag.DiskFullSevere))
}

// machineSum is the pill and the advice of a machine in list_brokers.
type machineSum struct {
	Name string `json:"name"`
	judged
}

func listBrokers(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	group := a.str("group_by")
	if group != "" && group != "rack" {
		return nil, fmt.Errorf("group_by must be rack")
	}
	if group != "" && a.str("chart") != "" {
		return nil, fmt.Errorf("group_by draws its own chart: leave chart out")
	}
	by := a.str("chart")
	if by != "" && by != "leaders" && by != "replicas" && by != "disk" {
		return nil, fmt.Errorf("chart must be leaders, replicas or disk")
	}
	measure, sortBy := a.str("measure"), a.str("sort")
	if measure != "" && lotID[measure] == "" {
		return nil, fmt.Errorf("measure must be replicas, leaders, disk, produced, read, cpu or ram")
	}
	lotBy := a.str("by")
	if lotBy != "" && lotBy != "broker" && lotBy != "rack" && lotBy != "machine" {
		return nil, fmt.Errorf("by must be broker, rack or machine")
	}
	if lotBy != "" && measure == "" {
		return nil, fmt.Errorf("by needs a measure")
	}
	if sortBy != "" && sortBy != "deviation" {
		return nil, fmt.Errorf("sort must be deviation")
	}
	if sortBy != "" && measure == "" {
		return nil, fmt.Errorf("sort=deviation needs a measure")
	}
	if group != "" && (measure != "" || sortBy != "") {
		return nil, fmt.Errorf("group_by totals by rack: leave measure and sort out")
	}
	q := url.Values{}
	if err := x.at(a, q); err != nil {
		return nil, err
	}
	if lotBy == "rack" || lotBy == "machine" {
		return groupsAgainst(x, id, a, q, measure, lotBy)
	}
	var m struct {
		At    int64     `json:"at"`
		Racks []mapRack `json:"racks"`
	}
	if err := x.get("/clusters/"+esc(id)+"/map", q, &m); err != nil {
		return nil, err
	}
	if group != "" {
		return brokersByRack(x, id, a, q, m.At, m.Racks)
	}
	type out struct {
		ID          int32  `json:"id"`
		Rack        string `json:"rack"`
		Machine     string `json:"machine"`
		Level       string `json:"level,omitempty"`
		Cause       string `json:"cause,omitempty"`
		Lost        bool   `json:"lost,omitempty"`
		Leaders     int    `json:"leaders"`
		Replicas    int    `json:"replicas"`
		OutOfISR    int    `json:"out_of_isr,omitempty"`
		DiskUsedPct any    `json:"disk_used_pct,omitempty"`
		DiskFree    int64  `json:"disk_free_bytes,omitempty"`
		// Value is the figure of the measure asked for, Times and Out where it stands among the neighbours.
		lotCellOut
		Link string `json:"link"`
	}
	var lot *lotOut
	cells := map[int32]lotCellOut{}
	if measure != "" {
		var err error
		if lot, err = readLot(x, id, q, "broker"); err != nil {
			return nil, err
		}
		for _, b := range lot.Brokers {
			if c, ok := b.Cells[lotID[measure]]; ok {
				cells[b.ID] = lotCell(measure, c)
			}
		}
	}
	rack, sub := a.str("rack"), strings.ToLower(a.str("q"))
	res := []out{}
	total := 0
	// By rack, what a list cut to fit still says of a cluster of hundreds.
	type rackSum struct {
		Rack     string `json:"rack"`
		Brokers  int    `json:"brokers"`
		Lost     int    `json:"lost,omitempty"`
		OutOfISR int    `json:"out_of_isr,omitempty"`
		judged
		Machines []machineSum `json:"machines,omitempty"`
	}
	var racks []rackSum
	for _, r := range m.Racks {
		rs := rackSum{Rack: r.Name, judged: r.judged}
		for _, mc := range r.Machines {
			rs.Machines = append(rs.Machines, machineSum{mc.Name, mc.judged})
			for _, b := range mc.Brokers {
				rs.Brokers++
				if b.Lost {
					rs.Lost++
				}
				rs.OutOfISR += b.OutOfISR
			}
		}
		racks = append(racks, rs)
		for _, mc := range r.Machines {
			for _, b := range mc.Brokers {
				total++
				if (rack != "" && !strings.EqualFold(r.Name, rack)) ||
					(sub != "" && !strings.Contains(strings.ToLower(mc.Name), sub) && !strings.Contains(strings.ToLower(b.Host), sub)) {
					continue
				}
				lvl, cause := levelOfRow(b.Level)
				res = append(res, out{ID: b.ID, Rack: r.Name, Machine: mc.Name, Level: lvl, Cause: cause, Lost: b.Lost, Leaders: b.Leaders, Replicas: b.Replicas,
					OutOfISR: b.OutOfISR, DiskUsedPct: diskUsed(b.DiskTotal, b.DiskUsable), DiskFree: max(b.DiskUsable, 0),
					lotCellOut: cells[b.ID],
					Link:       x.link(fmt.Sprintf("/c/%s/b/%d", esc(id), b.ID), q)})
			}
		}
	}
	// What is wrong first, then by id: a list cut to fit keeps the brokers
	// that matter.
	sort.Slice(res, func(i, j int) bool {
		a, b := res[i], res[j]
		if a.Lost != b.Lost {
			return a.Lost
		}
		if a.OutOfISR != b.OutOfISR {
			return a.OutOfISR > b.OutOfISR
		}
		return a.ID < b.ID
	})
	if sortBy == "deviation" {
		sort.SliceStable(res, func(i, j int) bool { return standsOutMore(res[i].lotCellOut, res[j].lotCellOut) })
	}
	ans := map[string]any{"cluster": id, "at": x.date(m.At), "total": total, "matched": len(res), "racks": racks}
	// Hundreds of machines would leave no room for the brokers: the pills stay on the racks.
	if b, err := json.Marshal(racks); err == nil && len(b) > MaxResult/2 {
		for i := range racks {
			racks[i].Machines = nil
		}
		ans["machines_left_out"] = "their state and advice, to fit the answer: broker_detail or a rack gives them"
	}
	if lot != nil {
		ans["measure"] = lot.said(measure)
	}
	matched := len(res)
	// The brokers drawn as a ranking, when the question asks to compare one measure of them: from the whole list,
	// before the cut that fits the answer (a chart of the brokers that the answer lists would leave out the ones
	// that the limit and the size dropped, which may be the biggest).
	var bars []ChartItem
	if by != "" {
		bars = make([]ChartItem, 0, len(res))
		for _, b := range res {
			v := float64(b.Leaders)
			switch by {
			case "replicas":
				v = float64(b.Replicas)
			case "disk":
				pct, ok := b.DiskUsedPct.(float64)
				if !ok {
					continue // a disk not read is no bar of zero
				}
				v = pct
			}
			bars = append(bars, ChartItem{Label: fmt.Sprint(b.ID), Value: v, Link: b.Link})
		}
	}
	if limit := a.limit(200, 300); len(res) > limit {
		res = res[:limit]
	}
	ans = fit(ans, "brokers", res)
	// The counts really listed, once the answer fits: by the limit and by the
	// size of the answer together.
	delete(ans, "cut")
	if listed := len(ans["brokers"].([]out)); listed < matched {
		ans["cut"] = fmt.Sprintf("%d more brokers left out", matched-listed)
		ans["note"] = fmt.Sprintf("%d brokers of %d listed, the lost and those with replicas out of the ISR first, then by id: racks sums up every rack; rack or q narrow the list", listed, matched)
	}
	if by != "" {
		at := m.At
		if at == 0 {
			at = x.env.Now.UnixMilli()
		}
		if cid := x.deposit(barsChart("brokers_"+by, map[string]string{"leaders": "partitions", "replicas": "replicas", "disk": "percent"}[by], id, 0, at, at, bars, matched)); cid != "" {
			ans["chart_id"] = cid
		}
	}
	return ans, nil
}

func brokerDetail(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	n, ok := a.num("broker")
	if !ok {
		return nil, fmt.Errorf("broker is required: the id of a broker")
	}
	q := url.Values{}
	if err := x.at(a, q); err != nil {
		return nil, err
	}
	changes := a.flag("changes")
	period := url.Values{}
	for _, k := range []string{"from", "to"} {
		ms, err := x.when(a, k)
		if err != nil {
			return nil, err
		}
		if ms > 0 {
			if !changes {
				return nil, fmt.Errorf("%s is the period of the changes: give changes=true", k)
			}
			period.Set(k, fmt.Sprint(ms))
		}
	}
	var b struct {
		mapBroker
		judged
		At      int64             `json:"at"`
		Rack    string            `json:"rack"`
		Machine string            `json:"machine"`
		Config  map[string]string `json:"config"`
		LogDirs []logDirOut       `json:"log_dirs"`
		// Identity is who the broker is on the network; LedLag and DeletedRate are live only (see the route of the broker).
		Identity    any      `json:"identity"`
		LedLag      *int64   `json:"led_lag"`
		DeletedRate *float64 `json:"deleted_rate"`
		// Largest is served by the route of the broker (diag.LargestTopics): the same ranking as the page.
		Largest []diag.TopicShare `json:"largest_topics"`
		Items   []struct {
			Topic     string `json:"topic"`
			Partition int32  `json:"partition"`
			Role      string `json:"role"`
			Size      int64  `json:"size"`
		} `json:"items"`
	}
	if err := x.get(fmt.Sprintf("/clusters/%s/brokers/%d", esc(id), int(n)), q, &b); err != nil {
		return nil, err
	}
	type held struct {
		Topic      string `json:"topic"`
		Partitions int    `json:"partitions"`
		Bytes      int64  `json:"bytes"`
		Link       string `json:"link"`
	}
	per := map[string]*held{}
	leaders := map[string]int{} // the partitions this broker leads, by topic
	type replica struct {
		Topic     string `json:"topic"`
		Partition int32  `json:"partition"`
		Link      string `json:"link"`
	}
	late := []replica{}
	topicLink := func(t string) string { return x.link("/c/"+esc(id)+"/t/"+esc(t), q) }
	for _, it := range b.Items {
		h := per[it.Topic]
		if h == nil {
			h = &held{Topic: it.Topic, Link: topicLink(it.Topic)}
			per[it.Topic] = h
		}
		h.Partitions++
		h.Bytes += it.Size
		if it.Role == diag.RoleLeader {
			leaders[it.Topic]++
		}
		if it.Role == "out_of_isr" && len(late) < 20 {
			late = append(late, replica{it.Topic, it.Partition, topicLink(it.Topic)})
		}
	}
	topics := []held{}
	for _, t := range sortedKeys(per) {
		topics = append(topics, *per[t])
	}
	bySize := make([]held, 0, len(b.Largest))
	for _, l := range b.Largest {
		bySize = append(bySize, held{Topic: l.Topic, Partitions: l.Replicas, Bytes: l.Bytes, Link: topicLink(l.Topic)})
	}
	sort.SliceStable(topics, func(i, j int) bool { return topics[i].Partitions > topics[j].Partitions })
	// The problems that name it: its loss, its disk, its replicas out of sync.
	var is issues
	if err := x.get("/clusters/"+esc(id)+"/issues", q, &is); err != nil {
		return nil, err
	}
	var named []issue
	for _, it := range is.Items {
		// Only the problems of brokers: the others locate their topics on
		// every broker that holds a replica of them.
		if slices.Contains(brokerProblems, it.Kind) && slices.Contains(it.Focus.Brokers, b.ID) {
			named = append(named, it)
		}
	}
	link := x.link(fmt.Sprintf("/c/%s/b/%d", esc(id), b.ID), q)
	// What the other routes add: nothing here is read without its own right, and a route that refuses leaves the others standing.
	var runs any
	var runsNote string
	{
		var r map[string]any
		if err := x.get(fmt.Sprintf("/clusters/%s/brokers/%d/runs", esc(id), int(n)), q, &r); err != nil {
			runsNote = err.Error()
		} else {
			runs = r
		}
	}
	// Where its configuration differs from its peers' (config_gaps: the comparison of the page, only the gaps that name this broker).
	var gaps any
	var gapsNote string
	{
		var all diag.ConfigPeers
		if err := x.get("/clusters/"+esc(id)+"/brokers/config-gaps", q, &all); err != nil {
			gapsNote = err.Error()
		} else if !slices.Contains(all.Compared, b.ID) {
			// Its own configuration is not read: the others are compared among themselves, and « no gap » would be said of a broker that was never compared.
			gapsNote = "the configuration of this broker has not been read: it was not compared to its peers"
		} else {
			gaps = all.For(b.ID)
		}
	}
	var usual, latency any
	if a.str("at") == "" {
		usual = brokerUsual(x, id, b.ID)
		latency = brokerLatency(x, id, b.ID)
	}
	// The leaders by topic: the 5 topics it leads the most partitions of (then by name), the rest counted.
	type ledBy struct {
		Topic   string `json:"topic"`
		Leaders int    `json:"leaders"`
		Link    string `json:"link"`
	}
	led := make([]ledBy, 0, len(leaders))
	ledTotal := 0
	for t, n := range leaders {
		led = append(led, ledBy{t, n, topicLink(t)})
		ledTotal += n
	}
	sort.Slice(led, func(i, j int) bool {
		return led[i].Leaders > led[j].Leaders || led[i].Leaders == led[j].Leaders && led[i].Topic < led[j].Topic
	})
	ledTop := led[:min(len(led), maxFlowBands)]
	bands := make([]ChartItem, len(ledTop))
	for i, l := range ledTop {
		bands[i] = ChartItem{Label: l.Topic, Value: float64(l.Leaders), Link: l.Link}
	}
	flowID := x.deposit(flowChart("leaders_by_topic", fmt.Sprint(b.ID), id, x.env.Now.UnixMilli(), bands, len(led)-len(ledTop), float64(ledTotal)))
	ans := map[string]any{
		"leaders_by_topic": map[string]any{"topics": ledTop, "others": len(led) - len(ledTop), "total": ledTotal},
		"runs":             runs, "runs_unavailable": runsNote, "config_gaps": gaps, "config_gaps_unavailable": gapsNote, "usual": usual, "latency": latency,
		"cluster": id, "at": x.date(b.At), "broker": b.ID, "host": b.Host, "rack": b.Rack, "machine": b.Machine, "lost": b.Lost,
		"quorum_voter": b.Voter, "quorum_leader": b.Leader, "leaders": b.Leaders, "followers": b.Followers, "out_of_isr": b.OutOfISR,
		"adding": b.Adding, "replicas": b.Replicas, "data_bytes": b.Bytes, "disk_total_bytes": b.DiskTotal,
		"disk_free_bytes": max(b.DiskUsable, 0), "disk_used_pct": diskUsed(b.DiskTotal, b.DiskUsable),
		"log_dirs": logDirs(b.LogDirs), "config": b.Config, "identity": b.Identity, "led_lag": b.LedLag, "deleted_rate_per_s": b.DeletedRate, "topics_held_most": top(topics, 10), "topics_largest_here": top(bySize, 10), "topics_held": len(topics),
		"replicas_out_of_isr": late, "problems": x.problems(id, named, q),
		"link": link,
	}
	putLevel(ans, b.Level)
	putAdvice(ans, "state", b.State, b.Advice)
	if flowID != "" {
		ans["chart_id"] = flowID
	}
	if around, err := x.neighbours(id, b.ID, q); err != nil {
		ans["neighbours_unavailable"] = err.Error()
	} else {
		ans["neighbours"] = around
	}
	if a.str("at") != "" {
		ans["disk_pace_unavailable"] = "the pace of a disk is told of now only"
	} else if pace, err := x.diskPace(id, "broker", strconv.Itoa(int(b.ID))); err != nil {
		ans["disk_pace_unavailable"] = err.Error()
	} else if len(pace) == 0 {
		ans["disk_pace_unavailable"] = "no reading of its disk is kept"
	} else {
		ans["disk_pace"] = pace[0]
	}
	ans = opening(a, ans, link)
	if changes {
		if at := q.Get("at"); at != "" {
			period.Set("at", at)
		}
		if err := x.brokerChanges(ans, id, b.ID, period); err != nil {
			ans["changes_unavailable"] = err.Error()
		}
	}
	return ans, nil
}

// pct1 is a fraction as a percentage rounded to a tenth; nil stays nil.
func pct1(f *float64) *float64 {
	if f == nil {
		return nil
	}
	v := math.Round(*f*1000) / 10
	return &v
}

// lotID names, for each measure of the tool, the one of the route of the lot.
var lotID = map[string]string{"replicas": "replicas", "leaders": "leaders", "disk": "disk", "produced": "bytes_in", "read": "bytes_out", "cpu": "cpu", "ram": "ram"}

type lotRead struct {
	Value     float64  `json:"value"`
	Estimated bool     `json:"estimated"`
	Times     *float64 `json:"times"`
	Out       string   `json:"out"`
	Level     string   `json:"level"`
}

// lotCellOut is what a row says of the measure asked for; absent for what is not measured.
type lotCellOut struct {
	Value     *float64 `json:"value,omitempty"`
	Estimated bool     `json:"estimated,omitempty"`
	Times     *float64 `json:"times,omitempty"`
	Out       string   `json:"out,omitempty"`
	// MeasureLevel is the level of the figure, Level of a row being that of the object.
	MeasureLevel string `json:"measure_level,omitempty"`
}

// lotOut is what the tool reads of the route of the lot.
type lotOut struct {
	Measures []diag.LotMeasure `json:"measures"`
	Brokers  []struct {
		ID    int32              `json:"id"`
		Cells map[string]lotRead `json:"cells"`
	} `json:"brokers"`
	Groups []struct {
		Name    string             `json:"name"`
		Rack    string             `json:"rack"`
		Brokers []int32            `json:"brokers"`
		Cells   map[string]lotRead `json:"cells"`
		Partial map[string]int     `json:"partial"`
	} `json:"groups"`
}

func readLot(x *exec, id string, q url.Values, by string) (*lotOut, error) {
	lq := url.Values{"by": {by}}
	if at := q.Get("at"); at != "" {
		lq.Set("at", at)
	}
	var l lotOut
	return &l, x.get("/clusters/"+esc(id)+"/brokers/lot", lq, &l)
}

// isPart says that a measure is a part of a whole, served from 0 to 1 and said as a percentage.
func isPart(measure string) bool { return measure == "disk" || measure == "cpu" || measure == "ram" }

func inUnit(measure string, v *float64) *float64 {
	if isPart(measure) {
		return pct1(v)
	}
	return v
}

func lotCell(measure string, c lotRead) lotCellOut {
	return lotCellOut{Value: inUnit(measure, &c.Value), Estimated: c.Estimated, Times: c.Times, Out: c.Out, MeasureLevel: c.Level}
}

// said is the measure as the answer gives it: the median of those that count and why figures are missing.
func (l *lotOut) said(measure string) map[string]any {
	unit := map[string]string{"replicas": "replicas", "leaders": "partitions", "disk": "percent", "cpu": "percent", "ram": "percent"}[measure]
	if unit == "" {
		unit = "bytes_per_s"
	}
	out := map[string]any{"name": measure, "unit": unit,
		"note": "The times are to the median of those present, read now and holding a replica; under 3 of them nothing is judged. To stand out is a gap, not a fault."}
	for _, m := range l.Measures {
		if m.ID != lotID[measure] {
			continue
		}
		out["counted"] = m.Counted
		for name, v := range map[string]*float64{"median": m.Median, "max": m.Max} {
			if v != nil {
				out[name] = *inUnit(measure, v)
			}
		}
		if m.Why != "" {
			out["why"] = m.Why
		}
	}
	return out
}

// standsOutMore orders the figures as the lot picks the worst: the bad ones, those over, then by times the median; what
// is not measured last.
func standsOutMore(a, b lotCellOut) bool {
	rank := func(c lotCellOut) int {
		switch {
		case c.MeasureLevel == diag.LevelBad:
			return 0
		case c.Out == diag.LotOver:
			return 1
		case c.Value != nil:
			return 2
		}
		return 3
	}
	if x, y := rank(a), rank(b); x != y {
		return x < y
	}
	if (a.Times == nil) != (b.Times == nil) {
		return a.Times != nil
	}
	if a.Times != nil && *a.Times != *b.Times {
		return *a.Times > *b.Times
	}
	return a.Value != nil && b.Value != nil && *a.Value > *b.Value
}

// groupsAgainst answers one measure of the racks or of the machines against one another.
func groupsAgainst(x *exec, id string, a args, q url.Values, measure, by string) (any, error) {
	lot, err := readLot(x, id, q, by)
	if err != nil {
		return nil, err
	}
	type row struct {
		Name    string  `json:"name"`
		Rack    string  `json:"rack,omitempty"`
		Brokers []int32 `json:"brokers"`
		// Partial counts the brokers without a figure of now: the group is then not judged.
		Partial int `json:"partial,omitempty"`
		lotCellOut
	}
	rows := []row{}
	for _, g := range lot.Groups {
		if rack := a.str("rack"); rack != "" && !strings.EqualFold(g.Rack, rack) {
			continue
		}
		r := row{Name: g.Name, Brokers: g.Brokers, Partial: g.Partial[lotID[measure]]}
		if by == "machine" {
			r.Rack = g.Rack
		}
		if c, ok := g.Cells[lotID[measure]]; ok {
			r.lotCellOut = lotCell(measure, c)
		}
		rows = append(rows, r)
	}
	if a.str("sort") != "" {
		sort.SliceStable(rows, func(i, j int) bool { return standsOutMore(rows[i].lotCellOut, rows[j].lotCellOut) })
	}
	return fit(map[string]any{"cluster": id, "by": by, "measure": lot.said(measure)}, by+"s", rows), nil
}

// brokerUsual is the usual of the bytes in and out of a broker at this hour, as /brokers says it; nil without agent or before a week of series.
func brokerUsual(x *exec, id string, broker int32) any {
	var live struct {
		Volume []struct {
			ID    int32 `json:"id"`
			Usual any   `json:"usual"`
		} `json:"volume"`
	}
	if err := x.get("/clusters/"+esc(id)+"/brokers", url.Values{}, &live); err != nil {
		return nil
	}
	for _, v := range live.Volume {
		if v.ID == broker {
			return v.Usual
		}
	}
	return nil
}

// latencyWindow is how far back the band and the mean of the latencies go.
const latencyWindow = 6 * time.Hour

// brokerLatency gives, for each request, the lowest, the median and the highest of the 99th percentile over 6 hours (the band: from
// the columns that hold at least 3 measures, none otherwise) and the mean of the requests of each interval. A request the agent does not
// give is left out; nil when none is.
func brokerLatency(x *exec, id string, broker int32) any {
	to := x.env.Now.UnixMilli()
	from := to - latencyWindow.Milliseconds()
	read := func(metric string, spread bool) (pts []struct {
		T int64
		V float64
	}, band []struct{ Lo, Mid, Hi float64 }) {
		q := url.Values{"kind": {"broker_metric"}, "key": {fmt.Sprintf("%d|%s", broker, metric)}, "from": {fmt.Sprint(from)}, "to": {fmt.Sprint(to)}}
		if spread {
			q.Set("spread", "1")
		}
		var c struct {
			Points []struct {
				T int64   `json:"t"`
				V float64 `json:"v"`
			} `json:"points"`
			Spread []struct {
				Lo  float64 `json:"lo"`
				Mid float64 `json:"mid"`
				Hi  float64 `json:"hi"`
			} `json:"spread"`
		}
		if err := x.get("/clusters/"+esc(id)+"/curve", q, &c); err != nil {
			return nil, nil
		}
		for _, p := range c.Points {
			pts = append(pts, struct {
				T int64
				V float64
			}{p.T, p.V})
		}
		for _, s := range c.Spread {
			band = append(band, struct{ Lo, Mid, Hi float64 }{s.Lo, s.Mid, s.Hi})
		}
		return pts, band
	}
	round := func(v float64) float64 { return math.Round(v*100) / 100 }
	out := map[string]any{}
	for _, r := range []struct{ name, p99, mean string }{
		{"produce", "produce_p99_ms", "produce_mean_ms"},
		{"fetch_consumer", "fetch_consumer_p99_ms", "fetch_consumer_mean_ms"},
		{"fetch_follower", "fetch_follower_p99_ms", "fetch_follower_mean_ms"},
	} {
		e := map[string]any{}
		if pts, band := read(r.p99, true); len(pts) > 0 {
			if len(band) > 0 {
				lo, hi, mids := band[0].Lo, band[0].Hi, make([]float64, 0, len(band))
				for _, c := range band {
					lo, hi = min(lo, c.Lo), max(hi, c.Hi)
					mids = append(mids, c.Mid)
				}
				slices.Sort(mids)
				e["p99_band_ms"] = map[string]any{"min": round(lo), "median": round(mids[len(mids)/2]), "max": round(hi)}
			}
			e["p99_last_ms"] = round(pts[len(pts)-1].V)
		}
		if pts, _ := read(r.mean, false); len(pts) > 0 {
			var sum float64
			for _, p := range pts {
				sum += p.V
			}
			e["mean_of_intervals_ms"] = round(sum / float64(len(pts))) // not weighted by the requests of each interval
		}
		if len(e) > 0 {
			out[r.name] = e
		}
	}
	if len(out) == 0 {
		return nil
	}
	out["window"] = "6h"
	out["note"] = "min, median and max are those of the columns of the band of the 99th percentile (a column needs 3 measures); mean_ms is the mean of the interval means, the highest of each column of the curve."
	return out
}

const (
	replicaTopicsKept = 20
	replicaRowsKept   = 60 // shared by the topics kept, three each at least
	replicaTimeCols   = 24
)

func brokerReplicas(x *exec, a args) (any, error) {
	over := a.str("as") == "time"
	by := cmp.Or(a.str("by"), diag.ByDisk)
	if by != diag.ByDisk && by != diag.ByGrowth && by != diag.ByProduced {
		return nil, fmt.Errorf("by must be size, growth or produced")
	}
	route, params := "replicas", []string{"cmp", "dir"}
	if over {
		route, params = "replicas/time", []string{"by", "cmp", "dir", "q", "cols"}
		a["cols"] = float64(replicaTimeCols)
	}
	out, err := brokerRoute(x, a, route, params...)
	if err != nil {
		return nil, err
	}
	ans := out.(map[string]any)
	link := url.Values{"tab": {"replicas"}}
	if err := x.at(a, link); err != nil {
		return nil, err
	}
	ans["link"] = x.link(fmt.Sprintf("/c/%s/b/%v", esc(fmt.Sprint(ans["cluster"])), ans["broker"]), link)
	if over {
		return timeCut(ans), nil
	}
	return replicasCut(ans, by, a.str("q"), int32(ans["broker"].(int))), nil
}

// timeCut keeps the first rows of the view over time, already ordered with the late copies first, and rounds their cells.
func timeCut(ans map[string]any) map[string]any {
	rows, _ := ans["rows"].([]any)
	for _, r := range rows {
		m, _ := r.(map[string]any)
		for _, k := range []string{"values", "before"} {
			cells, _ := m[k].([]any)
			for i, v := range cells {
				if f, ok := v.(float64); ok {
					cells[i], _ = strconv.ParseFloat(strconv.FormatFloat(f, 'g', 4, 64), 64)
				}
			}
		}
	}
	ans = fit(ans, "rows", top(rows, replicaTopicsKept))
	left := 0
	for _, r := range rows[len(ans["rows"].([]any)):] {
		m, _ := r.(map[string]any)
		n, _ := m["topics"].(float64)
		left += int(n)
	}
	if left > 0 {
		ans["topics_left_out"] = left
	}
	return ans
}

var replicaBroker = regexp.MustCompile(`^(?:(?:broker|br\.?)\s*)?(\d+)$`)

// replicasCut keeps the topics of the tab that q names, those at fault first and then the largest by the measure by, and a few
// replicas of each.
func replicasCut(ans map[string]any, by, q string, broker int32) map[string]any {
	term := strings.ToLower(strings.TrimSpace(q))
	other := -1.0
	if m := replicaBroker.FindStringSubmatch(term); m != nil {
		n, _ := strconv.Atoi(m[1])
		other = float64(n)
	}
	named := func(topic string, r map[string]any) bool {
		id := fmt.Sprint(r["id"])
		others, _ := r["others"].([]any)
		return term == "" || strings.Contains(strings.ToLower(topic)+"/"+id, term) || term == "p"+id ||
			other >= 0 && (r["leader"] == other || other != float64(broker) && slices.Contains(others, any(other)))
	}
	fault := func(r map[string]any) int {
		switch {
		case r["role"] == diag.RoleOutOfISR:
			return 2
		case r["was"] != nil:
			return 1
		}
		return 0
	}
	measure := func(r map[string]any) float64 {
		if by == diag.ByProduced && r["role"] != diag.RoleLeader {
			return 0
		}
		v, _ := r[map[string]string{diag.ByDisk: "size", diag.ByGrowth: "growth", diag.ByProduced: "rate"}[by]].(float64)
		return math.Abs(v)
	}
	type entry struct {
		topic map[string]any
		rows  []map[string]any
		fault int
		sum   float64
	}
	var kept []entry
	topics, _ := ans["topics"].([]any)
	for _, t := range topics {
		e := entry{topic: t.(map[string]any)}
		name, _ := e.topic["topic"].(string)
		replicas, _ := e.topic["replicas"].([]any)
		for _, x := range replicas {
			r := x.(map[string]any)
			if !named(name, r) {
				continue
			}
			e.rows = append(e.rows, r)
			e.fault = max(e.fault, fault(r))
			e.sum += measure(r)
		}
		// A topic whose replicas all left has no row, and stays unless a search names something else.
		if len(e.rows) > 0 || term == "" {
			kept = append(kept, e)
		}
	}
	slices.SortStableFunc(kept, func(a, b entry) int { return cmp.Or(b.fault-a.fault, cmp.Compare(b.sum, a.sum)) })
	perTopic := max(3, replicaRowsKept/max(1, min(len(kept), replicaTopicsKept)))
	list := []any{}
	for _, e := range top(kept, replicaTopicsKept) {
		slices.SortStableFunc(e.rows, func(a, b map[string]any) int {
			return cmp.Or(fault(b)-fault(a), cmp.Compare(measure(b), measure(a)))
		})
		if n := len(e.rows) - perTopic; n > 0 {
			e.topic["replicas_left_out"] = n
		}
		e.topic["replicas"] = top(e.rows, perTopic)
		list = append(list, e.topic)
	}
	ans = fit(ans, "topics", list)
	if n := len(kept) - len(ans["topics"].([]any)); n > 0 {
		ans["topics_left_out"] = n
	}
	return ans
}

// brokerConfiguration tells what the tab of a broker shows of its configuration, without the keys it masks or gives a path of.
func brokerConfiguration(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	n, ok := a.num("broker")
	if !ok {
		return nil, fmt.Errorf("broker is required: the id of a broker")
	}
	q := url.Values{}
	if err := x.at(a, q); err != nil {
		return nil, err
	}
	var out map[string]any
	if err := x.get("/clusters/"+esc(id)+"/brokers/"+strconv.Itoa(int(n))+"/settings", q, &out); err != nil {
		return nil, err
	}
	all, _ := out["settings"].([]any)
	delete(out, "settings")
	like := strings.ToLower(a.str("q"))
	entries, counts, hidden := []map[string]any{}, map[string]int{}, map[string]bool{}
	for _, v := range all {
		e, _ := v.(map[string]any)
		key, _ := e["key"].(string)
		state, _ := e["state"].(string)
		if e["path"] == true || state == diag.ConfigMasked {
			hidden[key] = true
			continue
		}
		counts[state]++
		if strings.Contains(strings.ToLower(key), like) {
			entries = append(entries, e)
		}
	}
	// The gaps first, then what was set, then the defaults; by key within each, as the route gives them.
	rank := func(e map[string]any) int {
		switch e["state"] {
		case diag.ConfigApart, diag.ConfigWaiting:
			return 0
		case diag.ConfigAtStd:
			return 2
		}
		if e["source"] == source.ConfigDefault {
			return 2
		}
		return 1
	}
	slices.SortStableFunc(entries, func(a, b map[string]any) int { return cmp.Compare(rank(a), rank(b)) })
	out["counts"] = counts
	if unsure, ok := out["unsure"].([]any); ok {
		out["unsure"] = slices.DeleteFunc(unsure, func(k any) bool { s, _ := k.(string); return hidden[s] })
	}
	return fit(out, "entries", entries), nil
}
