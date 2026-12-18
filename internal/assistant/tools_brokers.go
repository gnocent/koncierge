package assistant

import (
	"fmt"
	"math"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"

	"koncierge/internal/diag"
)

// brokerTools are the tools on the brokers.
func brokerTools() []*Tool {
	return []*Tool{
		{
			Name: "list_brokers",
			Description: "The brokers of a cluster with their rack and machine, leaders, replicas, replicas out of the ISR, and disk used and free; " +
				"rack or q narrow a large cluster. chart (leaders, replicas or disk) compares the brokers on that measure as a chart. " +
				"group_by rack totals them by rack (\"the throughput rack by rack\", \"which rack holds the most replicas?\") in one call, " +
				"never add up the brokers yourself. measure and sort=deviation say which broker stands out on a figure (\"which broker produces the most compared with the others?\")." + chartHint,
			Params: object(nil, map[string]any{
				"cluster": argCluster,
				"rack":    prop("string", "Only the brokers of this rack."),
				"q":       prop("string", "Only the brokers whose machine or host contains this."),
				"limit":   argLimit,
				"at":      argAt,
				"chart":   enum("Compare the brokers on one measure as a chart: leaders, replicas, or disk (share used).", "leaders", "replicas", "disk"),
				"measure": enum("One measure of the brokers, with each one's gap to the mean of the brokers online (deviation_pct: +80 means 80 % above it; "+
					"none for a lost broker, for a single broker online or when the mean is 0), and the mean, lowest and highest (spread). produced and read are the bytes per "+
					"second taken in and sent out, live only; produced is estimated (estimated: true) for a broker without agent, read is the agent's alone.",
					"replicas", "leaders", "disk", "produced", "read"),
				"sort": enum("deviation: from the broker furthest from the mean, above or below, to the nearest (needs measure).", "deviation"),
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
				"its own, none when the brokers split evenly; keys of each broker such as rack and directories are left out). It also gives the departures and returns of the broker over 15 days (runs: how it left, restarts_24h, at_least when the " +
				"log of the metadata has a gap, started_at; the state says when they are not read), what each log directory holds (log_dirs: replicas, led, bytes, " +
				"same_disk), live the bytes it takes in and sends out against their usual of the hour (usual) and, over 6 hours, the lowest, median and highest of " +
				"the 99th percentile of its produce and fetch requests with the mean of each interval, not weighted by its requests (mean_of_intervals_ms; latency, from its agent). " +
				"leaders_by_topic gives the 5 topics it leads the most partitions of, the others counted and the total, and a flow from the topics to the broker is a chart. " +
				"broker_inside and broker_impact go deeper." + chartHint,
			Params: object([]string{"broker"}, map[string]any{"cluster": argCluster, "broker": prop("integer", "Id of the broker."), "at": argAt, "open": argOpen}),
			run:    brokerDetail,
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
				"\"What takes the disk of broker 3?\", \"what grew on it today?\", \"is the replica catching up?\".",
			Params: object([]string{"broker"}, map[string]any{
				"cluster": argCluster,
				"broker":  prop("integer", "Id of the broker."),
				"measure": enum("What to rank the topics on: disk (default), growth (24 hours), msgs (messages per second received as a leader) or bytes (bytes per second, estimated).", "disk", "growth", "msgs", "bytes"),
				"cmp":     enum("Compare with an hour, a day or a week before.", "hour", "day", "week"),
				"then":    prop("string", "With cmp: the date to compare with (RFC 3339, or a duration before now such as -3h), in place of the one cmp names."),
				"topic":   prop("string", "List the partitions of this topic on the broker (the first 50)."),
				"dir":     prop("string", "Only the replicas of this log directory of the broker (a path of log_dirs of broker_detail); live, with measure disk."),
				"at":      argAt, "open": argOpen,
			}),
			run: brokerInside,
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

func brokerInside(x *exec, a args) (any, error) {
	for _, k := range []string{"measure", "cmp"} {
		v := a.str(k)
		ok := v == "" || (k == "measure" && slices.Contains([]string{"disk", "growth", "msgs", "bytes"}, v)) || (k == "cmp" && slices.Contains([]string{"hour", "day", "week"}, v))
		if !ok {
			return nil, fmt.Errorf("%s: %q is not one of the values the tool takes", k, v)
		}
	}
	return brokerRoute(x, a, "inside", "measure", "cmp", "topic", "then", "dir")
}

func brokerImpact(x *exec, a args) (any, error) {
	if m := a.str("mode"); m != "" && m != "potential" && m != "real" {
		return nil, fmt.Errorf("mode must be potential or real")
	}
	return brokerRoute(x, a, "impact", "mode")
}

// brokerProblems are the kinds of problem about brokers themselves.
// A threshold (rule_crossed) is one of them: it is kept when its focus names the broker.
var brokerProblems = []string{"rack_lost", "machine_lost", "broker_lost", "broker_fenced", "broker_mute", "replicas_out_of_isr", "log_dir_offline", "disk_full", "disk_imbalance",
	"agent_silent", "host_agent_silent", "request_threads_saturated", "host_disk_full", "disk_saturation", "host_disk_saturation", "rule_crossed"}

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
}

// mapRack and mapMachine are the racks of the map and their machines.
type mapRack struct {
	Level    *diag.Level  `json:"level"`
	Name     string       `json:"name"`
	Lost     bool         `json:"lost"`
	Machines []mapMachine `json:"machines"`
}

type mapMachine struct {
	Level   *diag.Level `json:"level"`
	Name    string      `json:"name"`
	Brokers []mapBroker `json:"brokers"`
}

func diskUsed(total, usable int64) any {
	if total <= 0 || usable < 0 {
		return nil
	}
	return float64(int(1000*float64(total-usable)/float64(total))) / 10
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
	if measure != "" && !slices.Contains([]string{"replicas", "leaders", "disk", "produced", "read"}, measure) {
		return nil, fmt.Errorf("measure must be replicas, leaders, disk, produced or read")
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
		// Value is the figure of the measure asked for (disk in percent), Estimated says it is an estimate, DeviationPct its gap to the mean.
		Value        *float64 `json:"value,omitempty"`
		Estimated    bool     `json:"estimated,omitempty"`
		DeviationPct *float64 `json:"deviation_pct,omitempty"`
		Link         string   `json:"link"`
	}
	var spread *diag.Spread
	gaps := map[int32]diag.BrokerGap{}
	estimated := map[int32]bool{}
	if measure != "" {
		var err error
		if spread, estimated, err = brokersSpread(x, id, a, q, measure, m.Racks); err != nil {
			return nil, err
		}
		for _, g := range spread.Brokers {
			gaps[g.ID] = g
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
	}
	var racks []rackSum
	for _, r := range m.Racks {
		rs := rackSum{Rack: r.Name}
		for _, mc := range r.Machines {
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
					Value: gaps[b.ID].Value, Estimated: estimated[b.ID], DeviationPct: pct1(gaps[b.ID].Gap),
					Link: x.link(fmt.Sprintf("/c/%s/b/%d", esc(id), b.ID), q)})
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
		// The widest gap first, whatever its side; a broker with none (lost, no figure) last.
		sort.SliceStable(res, func(i, j int) bool {
			gi, gj := gaps[res[i].ID].Gap, gaps[res[j].ID].Gap
			if (gi == nil) != (gj == nil) {
				return gi != nil
			}
			if gi != nil && math.Abs(*gi) != math.Abs(*gj) {
				return math.Abs(*gi) > math.Abs(*gj)
			}
			return res[i].ID < res[j].ID
		})
	}
	ans := map[string]any{"cluster": id, "at": x.date(m.At), "total": total, "matched": len(res), "racks": racks}
	if spread != nil {
		unit := map[string]string{"replicas": "replicas", "leaders": "partitions", "disk": "percent", "produced": "bytes_per_s", "read": "bytes_per_s"}[measure]
		ans["measure"] = map[string]any{"name": measure, "unit": unit, "online": spread.Online, "mean": spread.Mean, "min": spread.Min, "max": spread.Max,
			"note": "The gap is to the mean of the brokers online that have a figure; the deviation is a distance from that mean, not a fault: the aim of a placement rule stays the one of the rule."}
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
	var b struct {
		mapBroker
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
	if flowID != "" {
		ans["chart_id"] = flowID
	}
	return opening(a, ans, link), nil
}

// pct1 is a fraction as a percentage rounded to a tenth; nil stays nil.
func pct1(f *float64) *float64 {
	if f == nil {
		return nil
	}
	v := math.Round(*f*1000) / 10
	return &v
}

// brokersSpread reads one measure of every broker of the map and gives its spread (diag.Deviation). produced and read come from
// /brokers, live only: none at a date in the past, said as an error rather than as zeros. The second answer says which figures are estimates.
func brokersSpread(x *exec, id string, a args, q url.Values, measure string, racks []mapRack) (*diag.Spread, map[int32]bool, error) {
	type vol struct {
		ID               int32    `json:"id"`
		BytesIn          *float64 `json:"bytes_in"`
		BytesInEstimated bool     `json:"bytes_in_estimated"`
		BytesOut         *float64 `json:"bytes_out"`
	}
	vols := map[int32]vol{}
	if measure == "produced" || measure == "read" {
		if a.str("at") != "" {
			return nil, nil, fmt.Errorf("produced and read are live: the bytes per second of a date in the past are not read here")
		}
		var live struct {
			Volume []vol `json:"volume"`
		}
		if err := x.get("/clusters/"+esc(id)+"/brokers", url.Values{}, &live); err != nil {
			return nil, nil, err
		}
		for _, v := range live.Volume {
			vols[v.ID] = v
		}
	}
	var in []diag.BrokerReading
	est := map[int32]bool{}
	for _, r := range racks {
		for _, mc := range r.Machines {
			for _, b := range mc.Brokers {
				var v *float64
				switch measure {
				case "replicas":
					f := float64(b.Replicas)
					v = &f
				case "leaders":
					f := float64(b.Leaders)
					v = &f
				case "disk":
					if p, ok := diskUsed(b.DiskTotal, b.DiskUsable).(float64); ok {
						v = &p
					}
				case "produced":
					v, est[b.ID] = vols[b.ID].BytesIn, vols[b.ID].BytesInEstimated
				case "read":
					v = vols[b.ID].BytesOut
				}
				in = append(in, diag.BrokerReading{ID: b.ID, Online: !b.Lost, Value: v})
			}
		}
	}
	s := diag.Deviation(in)
	return &s, est, nil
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
