package assistant

import (
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strings"

	"koncierge/internal/collector"
	connecthistory "koncierge/internal/connect/history"
	"koncierge/internal/dashboard"
)

// historyTools are the tools on the activity, the history and the events.
func historyTools() []*Tool {
	return []*Tool{
		{
			Name: "activity",
			Description: "Messages produced into each topic, or read by each consumer group, between two dates, most active first " +
				"(\"the consumer groups that read more than a million messages since 10:00\"). Kept at a 5-minute step for 15 days; " +
				"a consumer group counts what it committed to Kafka, a reset of its offsets forwards included. The ranking is a chart." + chartHint,
			Params: object([]string{"of"}, map[string]any{
				"cluster": argCluster,
				"of":      enum("What to count.", "topics", "groups"),
				"from":    prop("string", "Start, RFC 3339 with its offset or a duration before now such as -3h; one hour before to when left out."),
				"to":      prop("string", "End; now when left out."),
				"min":     prop("number", "Only the objects with at least that many messages."),
				"q":       prop("string", "Only the names that contain this."),
				"topic":   prop("string", "Only this topic; with of consumer groups, what each consumer group read of it (\"which consumer groups read orders since 10:00?\")."),
				"limit":   argLimit,
			}),
			run: activity,
		},
		{
			Name: "history",
			Description: "How a measure moved over time, on up to 24 points: the lag of a consumer group (group_lag; on one of its topics, " +
				"group_topic_lag), its delay in seconds, the estimated age of its oldest unread message (group_delay, each point the highest of its 5 minutes), what it read per second of one topic (group_read), its commits in " +
				"__consumer_offsets, as a count per 30 s averaged over each 5 minutes (group_commits; only on a cluster that reads that topic, a missing point is not a zero), the size of " +
				"a topic (topic_size), its produced rate (topic_rate), the bytes per second produced into it, estimated (topic_bytes_in), the disk used by a broker (broker_disk), its leaders " +
				"(broker_leaders), its replicas out of the ISR (broker_out_of_isr), what it takes in and what it gives out in bytes per second, " +
				"estimated (broker_in, broker_out, broker_replicated: what it takes in as a follower; broker_served: what it sends to the followers of the partitions it leads; broker_out is not told for a broker whose consumers read the copy of their rack). On a rack or a machine, a point with partial does not add up all its brokers: measured of them have a value, of is their number and stopped those that are stopped (a stopped broker takes in and gives out nothing, so a total of traffic that only lacks them is not marked). Answers \"since when\" and \"is it growing\": the curve is a chart." + chartHint,
			Params: object([]string{"measure"}, map[string]any{
				"cluster": argCluster,
				"measure": enum("The measure.", "group_lag", "group_topic_lag", "group_delay", "group_read", "group_commits", "topic_size", "topic_rate", "topic_bytes_in", "broker_disk", "broker_leaders", "broker_out_of_isr", "broker_in", "broker_out", "broker_replicated", "broker_served"),
				"object":  prop("string", "The consumer group, the topic or the id of the broker; or give rack or machine."),
				"rack":    prop("string", "With a measure of a broker (broker_*) instead of object: the brokers of this rack added up."),
				"machine": prop("string", "With a measure of a broker (broker_*) instead of object: the brokers of this machine added up."),
				"topic":   prop("string", "With group_topic_lag and group_read: the topic of the consumer group; its only one when left out."),
				"from":    prop("string", "Start, RFC 3339 with its offset or a duration before now such as -24h; 6 hours before to when left out."),
				"to":      prop("string", "End; now when left out."),
			}),
			run: history,
		},
		{
			Name: "events",
			Description: "The journal of what changed in a cluster, newest first: brokers lost or back, leaders elected, ISR shrunk, " +
				"topics created or changed, rebalances, reassignments. lines sums them up by capture and type, each with its level (severe, warn, expected, info), its count, its distinct objects and its author (by, absent: unknown or several).",
			Params: object(nil, map[string]any{
				"cluster": argCluster,
				"q":       prop("string", "Only the events whose subject contains this."),
				"sev":     map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": eventLevels}, "description": "Only the lines of these levels (the level counts the alert that an event opened; expected: by an operation). The answer then holds lines only. Not with severities."},
				"subject": prop("string", "Only the events of this object: a topic (with those of its partitions), a consumer group, or a broker id."),
				"types": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Only these types: " +
					"broker_joined, broker_left (the details say how it left: how is clean, abrupt or unknown, and how_by shutdown when the log recorded a controlled shutdown, fetch when it is deduced from its last fetch, nothing when unknown: never read it as proven when it is deduced), broker_restarted (a broker came back with a new incarnation; dated at the return, the details give down_ms and how it left), broker_release_changed (the version of a broker changed, dated at its return: the line and the patch before and now in the details; the patch is only known through the agent), broker_log_dirs_changed (the log directories of a broker between two incarnations: how many before and now, and the UUIDs added and removed; one fewer may be a directory removed from the configuration or one that cannot be read), broker_config_changed, quorum_leader_changed, quorum_voters_changed, topic_created, " +
					"topic_deleted, topic_config_changed, partitions_added, leader_changed, isr_shrunk, isr_expanded, partition_offline, " +
					"partition_online, replicas_changed, reassignment_started, reassignment_finished, group_created, group_deleted, " +
					"group_state_changed, group_members_changed, group_rebalanced (a rebalance read in __consumer_offsets, with its generation, who joined and left, its duration; a cluster that reads it has these in place of the two before), offsets_rewound (the positions of a consumer group went back: a commit below the one before, on one or more partitions, which means messages to read again; the subject is the consumer group, the details list the partitions with their old and new offset, the messages to read again, and by: \"koncierge\" when an action of the audit trail set those offsets (audit_id is its entry), \"outside\" when someone else did, which is the one to look at), offsets_removed (the committed positions of a consumer group were erased, so it will read again from its reset policy: the details give the cause, always deduced because Kafka writes the same value each time (topic_deleted, koncierge, expired, outside, unknown), by when it is proved (\"kafka\", \"koncierge\" with audit_id, \"outside\"), the topics with their partitions and the totals; at_least when the count may be short, whole when the consumer group lost every position), offset_beyond_end (a consumer group committed an offset past the end of the log, which Kafka accepts: its lag then says 0 as if it had read everything, though no message is waiting and the offsets to come are skipped or an error; told once, when confirmed by the sample that follows, so a consumer group up to date on a busy topic is never one; the subject is the consumer group, the details list the partitions with their commit, end and offsets beyond the end), group_clients_changed (clients of a consumer group appeared or left: the details list at most 20 new and 20 gone client names, with their totals; a name is a client.id without its UUID and its Streams suffix; it coincides with a deployment, it does not prove one; the date is a range, ts_lo to ts_hi, when Koncierge was stopped or did not read the consumer group in between), capture_failed, capture_partial, metadata_log_gap (a stretch of the log of the metadata, __cluster_metadata, that Koncierge could not read and lost: ts_lo to ts_hi is the stretch, from_offset and to_offset the records lost; the events of that stretch are dated by the captures only), collection_gap (Koncierge was stopped, or paused, for more than three capture intervals and read nothing: ts_lo is its last capture before, ts_hi its first after, duration_ms the stretch; what happened in between is known only by those two captures), connector.failed (with the start of its trace), connector.recovered, connector.created, connector.deleted, connector.config_changed (the names of the keys changed, a masked one said as such, never a value), connector.state_changed (a pause, a restart, a worker that changed; by says who: a person through Koncierge, \"outside\" or \"unknown\"), connect.gap (a Connect cluster that did not answer), schema.registered (a version of a subject of the Schema Registry appeared: the details give the version, its id and what changed in its content; the date is that of the observation, or the date of the topic of the registry when it is read), schema.deleted (a version was deleted, softly or for good), schema.level_changed and schema.mode_changed (the compatibility level of a subject, or the global one, and the mode of the registry; the subject is * for the global ones), acl_added and acl_removed (an ACL appeared or was removed: the details give the principal, the operation, the resource and the permission, and by: \"koncierge\" when an action of the audit trail made it, \"outside\" when someone else did, which is the one to look at), log_dir_offline and log_dir_online (a log directory of a broker was reported failed by the broker, which stays up, and is back; the subject is the broker id, the details give the broker and the directory; the replicas of a failed directory are offline and keep the last size known)."},
				"severities": map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": []string{"severe", "warn", "info"}}, "description": "Only these severities."},
				"from":       prop("string", "Start, RFC 3339 with its offset or a duration before now; 24 hours before to when left out."),
				"to":         prop("string", "End; now when left out."),
				"limit":      argLimit,
			}),
			run: events,
		},
	}
}

func activity(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	of := a.str("of")
	if of != "topics" && of != "groups" {
		return nil, fmt.Errorf("of must be topics or groups")
	}
	q := url.Values{"of": {of}, "limit": {fmt.Sprint(a.limit(20, 50))}}
	for _, name := range []string{"from", "to"} {
		ms, err := x.when(a, name)
		if err != nil {
			return nil, err
		}
		if ms > 0 {
			q.Set(name, fmt.Sprint(ms))
		}
	}
	if n, ok := a.num("min"); ok && n > 0 {
		q.Set("min", fmt.Sprint(int64(n)))
	}
	if s := a.str("q"); s != "" {
		q.Set("q", s)
	}
	if s := a.str("topic"); s != "" {
		q.Set("topic", s)
	}
	var page struct {
		From  int64 `json:"from"`
		To    int64 `json:"to"`
		Total int   `json:"total"`
		Items []struct {
			Name     string `json:"name"`
			Messages int64  `json:"messages"`
			From     int64  `json:"from"`
			To       int64  `json:"to"`
			Topics   int    `json:"topics"`
		} `json:"items"`
	}
	if err := x.get("/clusters/"+esc(id)+"/activity", q, &page); err != nil {
		return nil, err
	}
	type out struct {
		Name     string `json:"name"`
		Messages int64  `json:"messages"`
		Topics   int    `json:"topics_read,omitempty"`
		Measured string `json:"measured_from"`
		Until    string `json:"measured_to"`
		Link     string `json:"link"`
	}
	res := []out{}
	screen := map[string]string{"topics": "/t/", "groups": "/g/"}[of]
	topic := a.str("topic")
	for _, it := range page.Items {
		path := "/c/" + esc(id) + screen + esc(it.Name)
		if of == "groups" && topic != "" {
			path += "/t/" + esc(topic) // what a consumer group read of one topic: their reading
		}
		res = append(res, out{it.Name, it.Messages, it.Topics, x.date(it.From), x.date(it.To), x.link(path, nil)})
	}
	verb := map[string]string{"topics": "produced into", "groups": "read (committed) by"}[of]
	ans := map[string]any{"cluster": id, "counted": "messages " + verb + " each", "from": x.date(page.From), "to": x.date(page.To),
		"items": res, "matched": page.Total,
		"note": "Measures are taken every 5 minutes: measured_from and measured_to say which ones were used."}
	bars := make([]ChartItem, len(res))
	for i, r := range res {
		bars[i] = ChartItem{Label: r.Name, Value: float64(r.Messages), Link: r.Link}
	}
	if cid := x.deposit(barsChart("activity_"+of, "messages", id, page.From, page.To, x.env.Now.UnixMilli(), bars, page.Total)); cid != "" {
		ans["chart_id"] = cid
	}
	return ans, nil
}

// measureInfo is how a measure of history is stored.
type measureInfo struct {
	kind, unit string
	rate       bool   // the derivative of a total, per second
	perTopic   bool   // kept per consumer group and topic: group|topic
	suffix     string // the name after the object in the key: <broker>|bytes_in
}

// measures maps a measure of history to its stored series and key.
var measures = map[string]measureInfo{
	"group_lag":       {"group_total", "messages", false, false, ""},
	"group_topic_lag": {"group_lag", "messages", false, true, ""},
	"group_delay":     {"group_behind", "seconds", false, false, ""},
	"group_read":      {"group_commit", "messages per second (committed)", true, true, ""},
	"group_commits":   {collector.KindGroupCommits, "commits per 30 s", false, false, ""},
	"topic_size":      {"topic_bytes", "bytes (all replicas)", false, false, ""},
	"topic_rate":      {"topic_end", "messages per second", true, false, ""},
	// The bytes produced into a topic: a counter of topic_est, estimated from the partitions it leads like broker_in.
	"topic_bytes_in": {"topic_est", "bytes per second (estimated)", true, false, ""},
	"broker_disk":    {"broker_disk", "bytes", false, false, ""},
	"broker_leaders": {"broker_leaders", "partitions led", false, false, ""},
	// What a broker takes in and gives out is broker_rate: the agent where it measured, the estimate of broker_est elsewhere.
	"broker_out_of_isr": {"broker_out_of_isr", "replicas out of the ISR", false, false, ""},
	"broker_in":         {"broker_rate", "bytes per second", false, false, "bytes_in"},
	"broker_out":        {"broker_rate", "bytes per second", false, false, "bytes_out"},
	// What it takes in as a follower: the same rise, counted at each broker that copies the partition (not offline, in the ISR or not).
	"broker_replicated": {"broker_est", "bytes per second (estimated)", true, false, "bytes_replicated"},
	// What it sends to the followers of the partitions it leads: the same rise, once a follower.
	"broker_served": {"broker_est", "bytes per second (estimated)", true, false, "bytes_served"},
}

// measureTarget is the stored series that a call of history or compare names: what to read, and the screen that
// draws it.
type measureTarget struct {
	measure, object, topic, key, screen string
	info                                measureInfo
}

// target resolves the measure, the object and, for a measure of a group on a topic, the topic of a call (the only
// one of the group when it is left out) in the cluster id. The screen is that of the reading of the topic by the
// group for a measure of the pair.
func (x *exec) target(id string, a args) (measureTarget, error) {
	measure := a.str("measure")
	m, ok := measures[measure]
	if !ok {
		return measureTarget{}, fmt.Errorf("measure must be one of %s", strings.Join(sortedKeys(measures), ", "))
	}
	object := a.str("object")
	if object == "" {
		return measureTarget{}, fmt.Errorf("object is required: the consumer group, topic or broker id")
	}
	key, topic := object, a.str("topic")
	if m.suffix != "" {
		key = object + "|" + m.suffix
	}
	if m.perTopic {
		if topic == "" {
			var g struct {
				Readings []struct {
					Topic string `json:"topic"`
				} `json:"readings"`
			}
			// Its readings only: one position of the page is enough.
			if err := x.get("/clusters/"+esc(id)+"/groups/"+esc(object), url.Values{"limit": {"1"}}, &g); err != nil {
				return measureTarget{}, err
			}
			if len(g.Readings) != 1 {
				return measureTarget{}, fmt.Errorf("topic is required with %s: the consumer group reads %d topics", measure, len(g.Readings))
			}
			topic = g.Readings[0].Topic
		}
		key = object + "|" + topic
	}
	var screen string
	switch {
	case m.perTopic:
		screen = x.link("/c/"+esc(id)+"/g/"+esc(object)+"/t/"+esc(topic), nil)
	case strings.HasPrefix(measure, "group_"):
		screen = x.link("/c/"+esc(id)+"/g/"+esc(object), url.Values{"view": {"history"}})
	case strings.HasPrefix(measure, "topic_"):
		screen = x.link("/c/"+esc(id)+"/t/"+esc(object), url.Values{"tab": {"curves"}})
	default:
		screen = x.link("/c/"+esc(id)+"/b/"+esc(object), nil)
	}
	return measureTarget{measure: measure, object: object, topic: topic, key: key, screen: screen, info: m}, nil
}

// values reads the stored series of t in the cluster id over from..to (epoch milliseconds) at the step of five
// minutes: its values, or for a rate the per-second derivative of the total between two readings. Instants are
// in epoch milliseconds.
func (x *exec) values(id string, t measureTarget, from, to int64) ([]ChartPoint, error) {
	q := url.Values{"kind": {t.info.kind}, "key": {t.key}, "step": {"300"}, "from": {fmt.Sprint(from)}, "to": {fmt.Sprint(to)}}
	if t.info.kind == "broker_rate" {
		// Not a stored series: the curve of the screens, the agent where it measured, the estimate elsewhere, in columns of 5 minutes.
		var c struct {
			Points []struct {
				T int64   `json:"t"`
				V float64 `json:"v"`
			} `json:"points"`
			Partial []int64 `json:"partial"`
		}
		if err := x.get("/clusters/"+esc(id)+"/curve", url.Values{"kind": {t.info.kind}, "key": {t.key}, "from": {fmt.Sprint(from)}, "to": {fmt.Sprint(to)}}, &c); err != nil {
			return nil, err
		}
		out := make([]ChartPoint, 0, len(c.Points))
		for _, p := range c.Points {
			out = append(out, ChartPoint{T: p.T * 1000, V: p.V, Partial: slices.Contains(c.Partial, p.T)})
		}
		return out, nil
	}
	var s struct {
		Points []seriesPoint `json:"points"`
	}
	if err := x.get("/clusters/"+esc(id)+"/series", q, &s); err != nil {
		return nil, err
	}
	// The slices where messages of unknown size were counted: their bytes are not measured when nothing else was.
	unsized := map[int64]bool{}
	if key := collector.UnsizedKey(t.key); t.info.kind == collector.KindBrokerEst && key != "" {
		var u struct {
			Points []struct{ T, V int64 } `json:"points"`
		}
		q.Set("key", key)
		if err := x.get("/clusters/"+esc(id)+"/series", q, &u); err != nil {
			return nil, err
		}
		for i := 1; i < len(u.Points); i++ {
			unsized[u.Points[i].T] = u.Points[i].V > u.Points[i-1].V
		}
	}
	out := make([]ChartPoint, 0, len(s.Points))
	rates := map[int64]float64{}
	if t.info.rate {
		for _, r := range counterRates(s.Points, x.env.Now.Unix(), int64(collector.StepAgg)) {
			rates[r.T] = r.V
		}
	}
	for _, p := range s.Points {
		v := float64(p.V)
		if t.info.rate {
			r, ok := rates[p.T]
			if !ok {
				continue
			}
			v = r
		}
		if t.info.kind == collector.KindGroupCommits {
			v /= collector.MetricScale // kept in thousandths
		}
		if unsized[p.T] && v == 0 {
			continue
		}
		out = append(out, ChartPoint{T: p.T * 1000, V: v, Partial: unsized[p.T]})
	}
	return out, nil
}

// seriesPoint is one point of a stored series: its slice start in epoch seconds and its value.
type seriesPoint struct{ T, V int64 }

// counterRates is the per-second rise of a counter between two readings. The slice that is not over (it ends after
// now) holds the last reading taken in it, so dividing its rise by the whole step says less than the real speed: it is
// left out, as the curve of the screen draws it from the dates of the captures. A counter that went back gives no
// point, never a zero.
func counterRates(points []seriesPoint, now int64, step int64) []struct {
	T int64
	V float64
} {
	var out []struct {
		T int64
		V float64
	}
	for i := 1; i < len(points); i++ {
		p, prev := points[i], points[i-1]
		dt := p.T - prev.T
		if dt <= 0 || p.V < prev.V || p.T+step > now {
			continue
		}
		out = append(out, struct {
			T int64
			V float64
		}{p.T, round(float64(p.V-prev.V) / float64(dt))})
	}
	return out
}

func history(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	if a.str("rack") != "" || a.str("machine") != "" {
		return historyOfPlace(x, a, id)
	}
	if a.str("object") == "" {
		return nil, fmt.Errorf("object is required: the consumer group, topic or broker id (or a rack or a machine for a measure of a broker)")
	}
	t, err := x.target(id, a)
	if err != nil {
		return nil, err
	}
	to, err := x.when(a, "to")
	if err != nil {
		return nil, err
	}
	if to == 0 {
		to = x.env.Now.UnixMilli()
	}
	from, err := x.when(a, "from")
	if err != nil {
		return nil, err
	}
	if from == 0 {
		from = to - 6*3600*1000
	}
	drawn, err := x.values(id, t, from, to) // the values, in epoch milliseconds, for the chart too
	if err != nil {
		return nil, err
	}
	type point struct {
		At    string  `json:"at"`
		Value float64 `json:"value"`
		// SomeMessagesUnsized says that the bytes leave out messages of unknown size.
		SomeMessagesUnsized bool `json:"some_messages_unsized,omitempty"`
	}
	vals := make([]point, 0, len(drawn))
	for _, p := range drawn {
		vals = append(vals, point{x.date(p.T), p.V, p.Partial})
	}
	measure, object, screen, m := t.measure, t.object, t.screen, t.info
	if len(vals) == 0 {
		note := "nothing stored over this window: check the name, or the window (15 days are kept)"
		if measure == "group_commits" {
			note = "no commit count over this window: check the name, or the window (15 days are kept); the commits are only counted on a cluster that reads __consumer_offsets, so this is not zero"
		}
		if m.kind == collector.KindBrokerEst {
			note += "; bytes are not told either while all the messages counted have no known size (compacted topics, or not sized yet), which is not zero"
		}
		if measure == "broker_out" {
			// Not written while the consumers of the broker may read the copy of their rack: say it rather than draw zeros.
			in := t
			in.key = object + "|bytes_in"
			if got, err := x.values(id, in, from, to); err == nil && len(got) > 0 {
				note = "what this broker gives out is not told: its consumers may read the copy of their rack (replica.selector.class) or its configuration is not read yet, so the leader does not serve them; it is not zero. What it takes in is told by broker_in."
			}
		}
		return map[string]any{"cluster": id, "measure": measure, "object": object, "points": []point{},
			"note": note, "link": screen}, nil
	}
	lo, hi := vals[0].Value, vals[0].Value
	for _, p := range vals {
		lo, hi = min(lo, p.Value), max(hi, p.Value)
	}
	// At most 24 points, evenly picked, the last one kept.
	picked := vals
	if len(vals) > 24 {
		picked = make([]point, 0, 24)
		for i := 0; i < 23; i++ {
			picked = append(picked, vals[i*(len(vals)-1)/23])
		}
		picked = append(picked, vals[len(vals)-1])
	}
	ans := map[string]any{"cluster": id, "measure": measure, "unit": m.unit, "object": object,
		"first": vals[0], "last": vals[len(vals)-1], "min": lo, "max": hi, "points": picked, "step_s": 300, "link": screen}
	chart := lineChart(measure, object, id, screen, from, to, x.env.Now.UnixMilli(), drawn)
	// Without a topic, group_read only got here because the group reads one: the figure is the one of the catalogue.
	chart.Pin = pinOf(measure, object, id, from, to, a.str("to") == "", a.str("topic") == "")
	if cid := x.deposit(chart); cid != "" {
		ans["chart_id"] = cid
	}
	return ans, nil
}

func events(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	to, err := x.when(a, "to")
	if err != nil {
		return nil, err
	}
	if to == 0 {
		to = x.env.Now.UnixMilli()
	}
	from, err := x.when(a, "from")
	if err != nil {
		return nil, err
	}
	if from == 0 {
		from = to - 24*3600*1000
	}
	// The whole window is summed up by type, so that an old event among many
	// recent ones is not lost; the newest come in detail.
	q := url.Values{"from": {fmt.Sprint(from)}, "to": {fmt.Sprint(to)}, "limit": {"2000"}}
	if s := a.str("q"); s != "" {
		q.Set("q", s)
	}
	if s := a.str("subject"); s != "" {
		q.Set("subject", s)
	}
	// Without sev the lines come on top of the events: the answer stands without them.
	lines, more, linesErr := eventLines(x, a, id, q)
	// A level is that of a line: the events and their counts by type are those of the severity written, not read here.
	if len(strs(a, "sev")) > 0 {
		if linesErr != nil {
			return nil, linesErr
		}
		return fit(map[string]any{"cluster": id, "from": x.date(from), "to": x.date(to), "more_than_shown": more,
			"link": x.link("/c/"+esc(id)+"/events", nil),
			"note": "One line per capture and type, the latest first. level: the worst of the severity of its events and of that of the alert they opened; expected: how many an operation expected."},
			"lines", lines), nil
	}
	for _, name := range []string{"types", "severities"} {
		if list := strs(a, name); len(list) > 0 {
			q.Set(name, strings.Join(list, ","))
		}
	}
	var list struct {
		Items []struct {
			TsLo     int64           `json:"ts_lo"`
			TsHi     int64           `json:"ts_hi"`
			Type     string          `json:"type"`
			Severity string          `json:"severity"`
			Subject  string          `json:"subject"`
			Details  json.RawMessage `json:"details"`
		} `json:"items"`
		Next string `json:"next"`
	}
	if err := x.get("/clusters/"+esc(id)+"/events", q, &list); err != nil {
		return nil, err
	}
	type out struct {
		Between []string        `json:"between"`
		Type    string          `json:"type"`
		Sev     string          `json:"severity"`
		Subject string          `json:"subject,omitempty"`
		Details json.RawMessage `json:"details,omitempty"`
	}
	type kind struct {
		Count    int             `json:"count"`
		First    string          `json:"first"`
		Last     string          `json:"last"`
		Subjects []string        `json:"subjects"`
		Example  json.RawMessage `json:"example_details,omitempty"`
		first    int64
	}
	byType := map[string]*kind{}
	res := []out{}
	limit := a.limit(20, 40)
	for _, e := range list.Items {
		d := connecthistory.Public(e.Type, e.Details)
		if len(d) > 300 {
			d = nil
		}
		k := byType[e.Type]
		if k == nil {
			k = &kind{Last: x.date(e.TsHi), Subjects: []string{}}
			byType[e.Type] = k
		}
		k.Count++
		k.First, k.first = x.date(e.TsLo), e.TsLo // newest first: the last seen is the oldest
		// Four subjects and a short example a type: a busy window of many
		// types must fit.
		if e.Subject != "" && len(k.Subjects) < 4 && !slices.Contains(k.Subjects, e.Subject) {
			k.Subjects = append(k.Subjects, e.Subject)
		}
		if len(d) > 0 && len(d) <= 120 {
			k.Example = d
		}
		if len(res) < limit {
			res = append(res, out{[]string{x.date(e.TsLo), x.date(e.TsHi)}, e.Type, e.Severity, e.Subject, d})
		}
	}
	note := "by_type sums up the whole window (four subjects a type); newest details the latest events. An event happened between the two dates of between: the captures that saw it change."
	ans := map[string]any{"cluster": id, "from": x.date(from), "to": x.date(to), "total": len(list.Items), "by_type": byType, "lines": lines,
		"more_than_shown": list.Next != "", "link": x.link("/c/"+esc(id)+"/events", nil), "note": note}
	if list.Next != "" { // the count stops at the limit asked: it is a floor, and the oldest types may be missing
		ans["total_at_least"] = true
		ans["note"] = "The window holds more than the " + fmt.Sprint(len(list.Items)) + " events counted: total and by_type are at least, the oldest events are missing from them; narrow the dates, the types or the subject. " + note
	}
	return fit(ans,
		"newest", res), nil
}

// eventLines reads the summed-up journal: each line with its level, its objects and its author.
func eventLines(x *exec, a args, id string, events url.Values) ([]map[string]any, bool, error) {
	q := url.Values{}
	for _, k := range []string{"from", "to", "q", "subject"} {
		if v := events.Get(k); v != "" {
			q.Set(k, v)
		}
	}
	for _, name := range []string{"types", "severities", "sev"} {
		if list := strs(a, name); len(list) > 0 {
			q.Set(name, strings.Join(list, ","))
		}
	}
	var page struct {
		Items []struct {
			TsHi     int64  `json:"ts_hi"`
			Type     string `json:"type"`
			Level    string `json:"level"`
			Count    int    `json:"count"`
			Objects  int    `json:"objects"`
			Subject  string `json:"subject"`
			By       string `json:"by"`
			Expected int    `json:"expected"`
		} `json:"items"`
		Next    int64 `json:"next"`
		Partial bool  `json:"partial"`
	}
	if err := x.get("/clusters/"+esc(id)+"/events/groups", q, &page); err != nil {
		return nil, false, err
	}
	limit := a.limit(20, 40)
	lines := []map[string]any{}
	for _, g := range top(page.Items, limit) {
		line := map[string]any{"at": x.date(g.TsHi), "type": g.Type, "level": g.Level, "count": g.Count, "objects": g.Objects, "subject": g.Subject}
		if g.By != "" {
			line["by"] = g.By
		}
		if g.Expected > 0 {
			line["expected"] = g.Expected
		}
		if page.Partial {
			line["level_partial"] = true
		}
		lines = append(lines, line)
	}
	return lines, page.Next != 0 || len(page.Items) > limit, nil
}

// pinWindows are the windows of a block that a curve of history can be: its length, and the name of the window.
var pinWindows = []struct {
	ms   int64
	name string
}{{3600e3, "1h"}, {6 * 3600e3, "6h"}, {24 * 3600e3, "24h"}, {72 * 3600e3, "72h"}, {7 * 24 * 3600e3, "7d"}, {15 * 24 * 3600e3, "15d"}}

// pinOf is the block of a dashboard that draws a curve of history as it is, or nil: the end of the window is now
// (toNow), its length is one of the windows of a block within 10 %, the measure is one of the catalogue for that
// object and window, and group_read has no topic given (noTopic). group_topic_lag is never drawn by a block.
func pinOf(measure, object, cluster string, from, to int64, toNow, noTopic bool) *dashboard.Block {
	if !toNow || measure == "group_topic_lag" || (measure == "group_read" && !noTopic) {
		return nil
	}
	m, ok := dashboard.MeasureByName(measure)
	if !ok || (m.Object != dashboard.ObjGroup && m.Object != dashboard.ObjTopic && m.Object != dashboard.ObjBroker) {
		return nil
	}
	window := ""
	for _, w := range pinWindows {
		if d := to - from; math.Abs(float64(d-w.ms)) <= float64(w.ms)/10 {
			window = w.name
			break
		}
	}
	if window == "" || dashboard.Allowed("line", m.Object, measure, window) != nil {
		return nil
	}
	return &dashboard.Block{Form: "line", Clusters: []string{cluster}, Object: m.Object,
		Select: dashboard.Selection{Mode: "names", Names: []string{object}}, Measure: measure, Reduce: "each", Window: window}
}
