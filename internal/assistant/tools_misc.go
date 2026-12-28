package assistant

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"sort"

	"koncierge/internal/diag"
	kmoves "koncierge/internal/moves"
)

// miscTools are the other reads: the metrics of a broker, the search and the reassignments.
func miscTools() []*Tool {
	return []*Tool{
		{
			Name: "broker_metrics",
			Description: "The internal metrics of a broker, or the metrics of a host, as their agents give them (the jmx_exporter or Jolokia, the node_exporter): " +
				"for a broker the bytes in, out and rejected and the messages per second, the idle time of the request handler threads and of the network, " +
				"the requests in the queue, the p99 latencies of produce and fetch, the ISR shrinks and expands, the partitions under-replicated or offline, " +
				"the CPU and the heap of its JVM; for a host its CPU, memory, file systems (share used by mount point), disks and network. Each metric comes " +
				"with its latest value, its mean over the last 15 minutes and its trend (rising, falling, steady); also whether the agent answers, since " +
				"when it does not, and the metrics it lacks. Says so when the cluster declares no agents. Answers \"is this broker saturated?\" and \"is " +
				"this host short of disk?\"; for a host, live, disk_pace says for each file system what it takes in a day (negative when it empties), " +
				"the day it is full at that pace and since when it is at 85 % or more; a field absent is not measured or does not apply. The values at a date in the past come from the series kept (a minute apart for three days, five minutes beyond).",
			Params: object(nil, map[string]any{
				"cluster": argCluster,
				"broker":  prop("integer", "Id of the broker: its metrics. Give this or host."),
				"host":    prop("string", "Name of a host as the map shows it: its metrics. Give this or broker."),
				"at":      argAt,
				"open":    argOpen,
			}),
			run: brokerMetrics,
		},
		{
			Name:        "search",
			Description: "Find topics, groups, brokers and machines by a part of their name, across every cluster. A number (or \"id 1042\") also finds the subjects of the Schema Registry whose last version carries that schema identifier (kind schema, from the collection).",
			Params:      object([]string{"q"}, map[string]any{"q": prop("string", "Part of the name."), "cluster": prop("string", "Only this cluster.")}),
			run:         search,
		},
		{
			Name: "moves",
			Description: "The reassignments of a cluster, the running ones first: what moves, its state, its progress and its throttle. A job that is not over " +
				"says its speed and its estimated end (estimated_end: an estimate, not a promise, with its state: measuring, running, paused, stalled, " +
				"bytes_unknown, interrupted: no reading of the sizes for a while, partial: a receiving broker is silent, its sizes kept), what it was asked (request: the part of the cluster, the brokers set aside, the criteria), whether its plan was partial " +
				"(more is left to do), the duration its preview estimated and, for the latest jobs that are done, summary: how long it took and ran, " +
				"its speed for each broker that received, the part of the throttle it held and, for a rebalance, the spread left on each criterion face to its tolerance " +
				"(measured at the end of the job, or today's when it kept none; what it covered may be gone). The job that is not over also says per_broker_moves " +
				"(how many moves a broker takes at once, in each direction), brokers (what each still has to receive and to send as leader, and the places it holds now: " +
				"read from the last capture, nothing is asked of the cluster) and, in pause for the health of the cluster, pause: the partitions that caused it and what " +
				"the last capture says of each, what they have in common (no cause is claimed) and health_back_since once nothing has held the job for 10 minutes. " +
				"The job that is not over says for each broker that receives (receivers, the worst first) what arrives on it, its speed, its pace against the throttle and its estimated end; a broker that waits its turn, is silent or lost, or is not yet measured has no speed and no end. " +
				"slow_host is the machine that holds the job back, faster what a higher throttle would gain. A job of leaders that is not over says leaders: what each broker leads before and after it (before is absent once it cannot be told). Every end_ms and estimated end is an estimate; end_is_at_least true says the job ends no earlier than that, not when. " +
				"A job that ended with failures says failures: the errors grouped, each with the code and the text of Kafka and how many partitions (plan_retry runs them again). " +
				"outside says what the last capture shows that no job of Koncierge started: partitions moving, what they do to each broker (receivers, givers), since when and what has arrived, and throttles of other tools (plan_cancel_outside, plan_unthrottle). " +
				"Nothing resumes by itself: only a click in the interface does. " +
				"With job (the number of a job) and pairs true, the answer is instead the pairs of that job: from which broker each replica leaves and on which it arrives " +
				"(from the partitions of the job, nothing is asked of the cluster), with for each pair the partitions, the bytes, what is copied and what is left; " +
				"the copy is served by the leader of the partition, not necessarily by the broker the replica leaves. A replica added by a raised factor comes from " +
				"new_copy; dropped counts the replicas given up with none arriving in their place. pairs without job is refused.",
			Params: object(nil, map[string]any{"cluster": argCluster, "limit": argLimit,
				"job":   prop("integer", "With pairs: the job whose pairs are wanted."),
				"pairs": prop("boolean", "With job: the pairs (from broker, to broker) of that job instead of the list of jobs.")}),
			run: moves,
		},
	}
}

func search(x *exec, a args) (any, error) {
	s := a.str("q")
	if s == "" {
		return nil, fmt.Errorf("q is required")
	}
	q := url.Values{"q": {s}}
	if c := a.str("cluster"); c != "" {
		q.Set("cluster", c)
	}
	var list struct {
		Items []struct {
			Cluster string `json:"cluster"`
			Kind    string `json:"kind"`
			Value   string `json:"value"`
			Label   string `json:"label"`
			Version int    `json:"version"`
		} `json:"items"`
	}
	if err := x.get("/search", q, &list); err != nil {
		return nil, err
	}
	type out struct {
		Cluster string `json:"cluster"`
		Kind    string `json:"kind"`
		Name    string `json:"name"`
		Link    string `json:"link,omitempty"`
		Version int    `json:"version,omitempty"`
	}
	res := []out{}
	for _, it := range top(list.Items, 40) {
		path := map[string]string{"topic": "/t/", "group": "/g/", "broker": "/b/", "machine": "/m/", "rack": "/rack/"}[it.Kind]
		o := out{Cluster: it.Cluster, Kind: it.Kind, Name: it.Label}
		if path != "" {
			o.Link = x.link("/c/"+esc(it.Cluster)+path+esc(it.Value), nil)
		}
		if it.Kind == "schema" {
			// A schema found by its identifier: the subject, with the version that carries it (the collection alone; nothing is asked of the registry).
			o.Link, o.Version = x.link("/c/"+esc(it.Cluster)+"/schemas", url.Values{"subject": {it.Value}}), it.Version
		}
		res = append(res, o)
	}
	return map[string]any{"q": s, "found": res, "total": len(list.Items)}, nil
}

func moves(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	if a.flag("pairs") {
		return movePairs(x, id, a)
	}
	var list struct {
		Items []struct {
			ID        int64            `json:"id"`
			Kind      string           `json:"kind"`
			Target    string           `json:"target"`
			Actor     string           `json:"actor"`
			State     string           `json:"state"`
			Reason    string           `json:"reason"`
			Rate      int64            `json:"rate"`
			Created   int64            `json:"created"`
			Ended     int64            `json:"ended"`
			Counts    map[string]int   `json:"counts"`
			Elections map[string]int   `json:"elections"`
			Bytes     map[string]int64 `json:"bytes"`
			Request   json.RawMessage  `json:"request"`
			Partial   bool             `json:"partial"`
			PerBroker int              `json:"per_broker"`
			EstLow    int64            `json:"estimate_low_s"`
			EstHigh   int64            `json:"estimate_high_s"`
			ETA       *struct {
				State           string  `json:"state"`
				Rate            float64 `json:"rate"`
				RatePerReceiver float64 `json:"rate_per_receiver"`
				Receivers       int     `json:"receivers"`
				EndMs           int64   `json:"end_ms"`
				EndLowMs        int64   `json:"end_low_ms"`
				EndHighMs       int64   `json:"end_high_ms"`
				SizesAt         int64   `json:"sizes_at"`
				Muted           []int32 `json:"muted"`
				AtLeast         bool    `json:"at_least"`
			} `json:"eta"`
		} `json:"items"`
	}
	if err := x.get("/clusters/"+esc(id)+"/moves", nil, &list); err != nil {
		return nil, err
	}
	sort.SliceStable(list.Items, func(i, j int) bool {
		return (list.Items[i].Ended == 0) && (list.Items[j].Ended != 0)
	})
	type out struct {
		ID         int64          `json:"id"`
		Kind       string         `json:"kind"`
		Target     string         `json:"target"`
		By         string         `json:"by"`
		State      string         `json:"state"`
		Reason     string         `json:"reason,omitempty"`
		Throttle   int64          `json:"throttle_bytes_s"`
		Started    string         `json:"started"`
		Ended      string         `json:"ended,omitempty"`
		Partitions map[string]int `json:"partitions"`
		// The elections alone by state (done, failed...): "partitions" counts the failed ones only, read the shares here.
		Elections map[string]int   `json:"elections,omitempty"`
		Bytes     map[string]int64 `json:"bytes"`
		Link      string           `json:"link"`
		// What a job of Koncierge says of its pace and its end: an estimate, never a promise.
		EstimatedEnd     map[string]any  `json:"estimated_end,omitempty"`
		Request          json.RawMessage `json:"request,omitempty"`
		PartialPlan      bool            `json:"partial_plan,omitempty"`
		EstimateAtLaunch map[string]any  `json:"estimate_at_launch_s,omitempty"`
		Summary          map[string]any  `json:"summary,omitempty"`
		// What a job that is not over still asks of each broker, and what caused its pause.
		// What a job that ended with failures says of them: the error and how many partitions (the code of Kafka and its text, as the broker gave them).
		Failures       []map[string]any `json:"failures,omitempty"`
		PerBrokerMoves int              `json:"per_broker_moves,omitempty"`
		Brokers        []map[string]any `json:"brokers,omitempty"`
		Pause          map[string]any   `json:"pause,omitempty"`
		Receivers      []map[string]any `json:"receivers,omitempty"`
		SlowHost       map[string]any   `json:"slow_host,omitempty"`
		Faster         map[string]any   `json:"faster,omitempty"`
		// Of a job of leaders, what each broker leads before and after it.
		Leaders []kmoves.BrokerLeads `json:"leaders,omitempty"`
	}
	res := []out{}
	for _, m := range top(list.Items, a.limit(10, 30)) {
		o := out{ID: m.ID, Kind: m.Kind, Target: m.Target, By: m.Actor, State: m.State, Reason: m.Reason, Throttle: m.Rate, Started: x.date(m.Created),
			Ended: x.date(m.Ended), Partitions: m.Counts, Elections: m.Elections, Bytes: m.Bytes, Link: x.link("/c/"+esc(id)+"/moves", url.Values{"job": {fmt.Sprint(m.ID)}}),
			Request: m.Request, PartialPlan: m.Partial}
		if m.ETA != nil {
			e := map[string]any{"estimated": true, "state": m.ETA.State, "note": "estimate, not a promise",
				"speed_bytes_s": int64(m.ETA.Rate), "speed_bytes_s_per_receiving_broker": int64(m.ETA.RatePerReceiver), "receiving_brokers": m.ETA.Receivers}
			if m.ETA.EndMs > 0 {
				e["end"], e["end_earliest"], e["end_latest"] = x.date(m.ETA.EndMs), x.date(m.ETA.EndLowMs), x.date(m.ETA.EndHighMs)
				if m.ETA.AtLeast { // no range: only the floor is known
					e["end_is_at_least"] = true
					delete(e, "end_earliest")
					delete(e, "end_latest")
				}
			}
			switch m.ETA.State {
			case "interrupted":
				e["last_sizes_reading"] = x.date(m.ETA.SizesAt)
			case "partial":
				e["silent_receiving_brokers"] = m.ETA.Muted
			}
			o.EstimatedEnd = e
		}
		if m.EstLow > 0 {
			o.EstimateAtLaunch = map[string]any{"low": m.EstLow, "high": m.EstHigh}
		}
		if m.State == "done" && len(res) < 3 {
			o.Summary = x.moveSummary(id, m.ID)
		}
		if m.Ended != 0 && m.Counts["failed"] > 0 && len(res) < 5 {
			o.Failures = x.moveFailures(id, m.ID)
		}
		if m.Ended == 0 {
			o.PerBrokerMoves = m.PerBroker
			live := x.moveLive(id, m.ID)
			o.Brokers, o.Pause, o.Receivers, o.SlowHost, o.Faster = live.brokers, live.pause, live.receivers, live.slowHost, live.faster
			o.Leaders = live.leaders
		}
		res = append(res, o)
	}
	answer := map[string]any{"cluster": id, "moves": res, "total": len(list.Items)}
	if o := x.moveOutside(id); o != nil {
		answer["outside"] = o
	}
	return fitLists(answer), nil
}

// movePairs says where the replicas of a job leave from and arrive: the route of the pairs, as it is.
func movePairs(x *exec, cluster string, a args) (any, error) {
	n, ok := a.num("job")
	if !ok || n < 1 || n != float64(int64(n)) {
		return nil, fmt.Errorf("pairs needs job: the number of a job (see moves)")
	}
	job := int64(n)
	var page struct {
		Pairs []struct {
			From       int            `json:"from"`
			To         int            `json:"to"`
			Partitions int            `json:"partitions"`
			Counts     map[string]int `json:"counts"`
			Bytes      int64          `json:"bytes"`
			Copied     int64          `json:"copied"`
			Left       int64          `json:"left"`
			Done       bool           `json:"done"`
		} `json:"pairs"`
		Dropped int `json:"dropped"`
	}
	if err := x.get("/clusters/"+esc(cluster)+"/moves/"+fmt.Sprint(job)+"/pairs", nil, &page); err != nil {
		return nil, err
	}
	pairs := make([]map[string]any, 0, len(page.Pairs))
	for _, p := range top(page.Pairs, a.limit(200, 500)) {
		var from any = p.From
		if p.From < 0 {
			from = "new_copy"
		}
		pairs = append(pairs, map[string]any{"from": from, "to": p.To, "partitions": p.Partitions, "partitions_by_state": p.Counts,
			"bytes": p.Bytes, "copied_bytes": p.Copied, "left_bytes": p.Left, "done": p.Done})
	}
	return map[string]any{"cluster": cluster, "job": job, "pairs": pairs, "total": len(page.Pairs), "dropped_replicas": page.Dropped,
		"note": "The copy of a partition is served by its leader, whatever the broker the replica leaves.",
		"link": x.link("/c/"+esc(cluster)+"/moves", url.Values{"job": {fmt.Sprint(job)}})}, nil
}

// moveFailures reads the errors of the failed partitions of a job, grouped; nil when the page of the job does not say.
func (x *exec) moveFailures(cluster string, job int64) []map[string]any {
	var page struct {
		Failures []struct {
			Error string `json:"error"`
			N     int    `json:"n"`
		} `json:"failures"`
	}
	if err := x.get("/clusters/"+esc(cluster)+"/moves/"+fmt.Sprint(job), url.Values{"limit": {"1"}}, &page); err != nil {
		return nil
	}
	var out []map[string]any
	for _, f := range top(page.Failures, 10) {
		out = append(out, map[string]any{"error": f.Error, "partitions": f.N})
	}
	return out
}

// moveOutside says what the last capture shows that no job of Koncierge accounts for: reassignments and throttles of other tools (REA-2).
// nil when there is none; a failed reading is said (reading_failed), never read as "nothing outside". To act: plan_cancel_outside, plan_unthrottle.
func (x *exec) moveOutside(cluster string) map[string]any {
	var o struct {
		MovesAt     int64                 `json:"moves_at"`
		Receivers   []kmoves.Receiver     `json:"receivers"`
		Givers      []kmoves.Giver        `json:"givers"`
		ETA         *kmoves.ETA           `json:"eta"`
		SinceMs     int64                 `json:"since_ms"`
		Arrived     *int                  `json:"arrived"`
		Arrivals    []diag.OutsideArrival `json:"arrivals"`
		MovesUnread bool                  `json:"moves_unread"`
		MoveParts   int                   `json:"move_partitions"`
		MoveTopics  int                   `json:"move_topics"`
		Moves       []struct {
			Topic      string `json:"topic"`
			Partitions int    `json:"partitions"`
		} `json:"moves"`
		MovesTruncated  bool `json:"moves_truncated"`
		TopicsTruncated bool `json:"topics_truncated"`
		BrokersTotal    int  `json:"brokers_total"`
		ThrottleTopics  int  `json:"throttle_topics"`
		Topics          []struct {
			Topic string `json:"topic"`
		} `json:"topics"`
		Brokers []struct {
			ID       int   `json:"id"`
			Leader   int64 `json:"leader"`
			Follower int64 `json:"follower"`
		} `json:"brokers"`
	}
	if err := x.get("/clusters/"+esc(cluster)+"/moves/outside", nil, &o); err != nil {
		return map[string]any{"reading_failed": err.Error(), "note": "The reading of what others left on the cluster failed: this is NOT 'nothing outside'. Say so to the person and try again later."}
	}
	if o.MoveParts == 0 && !o.MovesUnread && o.ThrottleTopics == 0 && len(o.Brokers) == 0 {
		return nil
	}
	out := map[string]any{"read": x.date(o.MovesAt), "note": "From the last capture, not from the cluster: what no job of Koncierge accounts for. To act: plan_cancel_outside, plan_unthrottle."}
	if o.MovesUnread {
		out["reassignments_unread"] = true
	}
	if o.MoveParts > 0 {
		type moving struct {
			Topic      string `json:"topic"`
			Partitions int    `json:"partitions"`
		}
		var list []moving
		for _, m := range top(o.Moves, 20) {
			list = append(list, moving{m.Topic, m.Partitions})
		}
		out["moving_partitions"], out["moving_topics"], out["moving"] = o.MoveParts, o.MoveTopics, list
		if len(list) < o.MoveTopics {
			out["moving_listed"] = fmt.Sprintf("%d topics of %d (the %d partitions are all counted)", len(list), o.MoveTopics, o.MoveParts)
		}
	}
	if len(o.Receivers) > 0 {
		out["receivers"] = x.receiversView(o.Receivers)
	}
	if len(o.Givers) > 0 {
		out["givers"] = giversView(o.Givers)
	}
	if o.ETA != nil { // the estimate of a job, over all the moves: the same end as the page of the moves and the operations
		est := map[string]any{"state": o.ETA.State}
		if o.ETA.EndMs > 0 {
			est["end"] = x.date(o.ETA.EndMs)
			if o.ETA.AtLeast {
				est["end_at_least"] = true
			}
		}
		if o.ETA.EndLowMs > 0 && o.ETA.EndHighMs > 0 {
			est["end_between"] = []string{x.date(o.ETA.EndLowMs), x.date(o.ETA.EndHighMs)}
		}
		out["estimate"] = est
	}
	if o.SinceMs > 0 {
		out["since"] = x.date(o.SinceMs)
	}
	if o.Arrived != nil { // absent when the history does not go back far enough: not zero
		out["arrived"] = *o.Arrived
		if len(o.Arrivals) > 0 {
			out["arrivals"] = top(o.Arrivals, 20)
			if len(o.Arrivals) > 20 {
				out["arrivals_total"] = *o.Arrived
			}
		}
	}
	if o.ThrottleTopics > 0 {
		var names []string
		for _, t := range top(o.Topics, 20) {
			names = append(names, t.Topic)
		}
		out["throttled_topics"], out["throttled_topics_first"] = o.ThrottleTopics, names
		if len(names) < o.ThrottleTopics {
			out["throttled_topics_listed"] = fmt.Sprintf("%d topics of %d", len(names), o.ThrottleTopics)
		}
	}
	if len(o.Brokers) > 0 {
		type br struct {
			ID       int   `json:"broker"`
			Leader   int64 `json:"leader_bytes_s,omitempty"`
			Follower int64 `json:"follower_bytes_s,omitempty"`
		}
		var list []br
		for _, b := range o.Brokers {
			list = append(list, br{b.ID, b.Leader, b.Follower})
		}
		out["throttled_brokers"] = list
		if o.BrokersTotal > len(list) {
			out["throttled_brokers_listed"] = fmt.Sprintf("%d brokers of %d", len(list), o.BrokersTotal)
		}
	}
	return out
}

// moveSummary reads how a job that is done went, in the words of the tool; nil when the page of the job does not say.
func (x *exec) moveSummary(cluster string, job int64) map[string]any {
	var page struct {
		Summary *struct {
			DurationMs int64   `json:"duration_ms"`
			RunningMs  int64   `json:"running_ms"`
			Rate       float64 `json:"rate_per_receiver"`
			Held       float64 `json:"held_share"`
			At         int64   `json:"criteria_at"`
			Today      bool    `json:"criteria_today"`
			Gone       string  `json:"gone"`
			Criteria   []struct {
				Name      string   `json:"name"`
				Tolerance float64  `json:"tolerance"`
				Spread    float64  `json:"spread"`
				Before    *float64 `json:"before"`
			} `json:"criteria"`
		} `json:"summary"`
	}
	if err := x.get("/clusters/"+esc(cluster)+"/moves/"+fmt.Sprint(job), url.Values{"limit": {"1"}}, &page); err != nil || page.Summary == nil {
		return nil
	}
	s := page.Summary
	out := map[string]any{"duration_s": s.DurationMs / 1000, "running_s": s.RunningMs / 1000}
	if s.Rate > 0 {
		out["speed_bytes_s_per_receiving_broker"] = int64(s.Rate)
	}
	if s.Held > 0 {
		out["held_share_of_throttle"] = s.Held
	}
	if len(s.Criteria) > 0 {
		type left struct {
			Criterion    string   `json:"criterion"`
			SpreadPct    float64  `json:"spread_pct"`
			TolerancePct float64  `json:"tolerance_pct"`
			Above        bool     `json:"above_tolerance"`
			BeforePct    *float64 `json:"spread_before_pct,omitempty"`
		}
		var list []left
		for _, c := range s.Criteria {
			list = append(list, left{c.Name, c.Spread, c.Tolerance, c.Spread > c.Tolerance, c.Before})
		}
		out["spread_left"] = list
		out["spread_left_measured"] = x.date(s.At)
		if s.Today {
			out["spread_left_is_today"] = true
		}
	}
	if s.Gone != "" {
		out["scope_gone"] = s.Gone // family, team or topics: not measured on the cluster whole in its place
	}
	return out
}

// moveLive reads what a job that is not over still asks of each broker and what caused its pause, from the page of the job (the
// last capture and the readings: nothing is asked of the cluster); nil when it says nothing.
func (x *exec) moveLive(cluster string, job int64) (out liveMove) {
	var page struct {
		Progress *struct {
			CaptureAt int64                `json:"capture_at"`
			Leaders   []kmoves.BrokerLeads `json:"leaders"`
			Receivers []kmoves.Receiver    `json:"receivers"`
			SlowHost  *kmoves.SlowHost     `json:"slow_host"`
			Faster    *kmoves.Faster       `json:"faster"`
			Brokers   []struct {
				Broker       int32 `json:"broker"`
				ReceiveBytes int64 `json:"receive_bytes"`
				SendBytes    int64 `json:"send_bytes"`
				Receiving    int   `json:"receiving"`
				Giving       int   `json:"giving"`
			} `json:"brokers"`
			SendUnknown int64 `json:"send_unknown_bytes"`
			Pause       *struct {
				Partitions []struct {
					Topic     string  `json:"topic"`
					Partition int32   `json:"partition"`
					Known     bool    `json:"known"`
					Replicas  []int32 `json:"replicas"`
					ISR       []int32 `json:"isr"`
					Min       int32   `json:"min"`
					Under     bool    `json:"under"`
				} `json:"partitions"`
				Total        int            `json:"total"`
				StillUnder   int            `json:"still_under"`
				Common       []int32        `json:"common"`
				Named        map[string]int `json:"named"`
				ReadAt       int64          `json:"read_at"`
				HealthySince int64          `json:"healthy_since"`
			} `json:"pause"`
		} `json:"progress"`
	}
	if err := x.get("/clusters/"+esc(cluster)+"/moves/"+fmt.Sprint(job), url.Values{"limit": {"1"}}, &page); err != nil || page.Progress == nil {
		return out
	}
	p := page.Progress
	var brokers []map[string]any
	var pause map[string]any
	out.receivers = x.receiversView(p.Receivers)
	out.leaders = p.Leaders
	if h := p.SlowHost; h != nil {
		out.slowHost = map[string]any{"host": h.Host, "brokers": h.Brokers, "speed_bytes_s": int64(h.Rate)}
	}
	if f := p.Faster; f != nil {
		out.faster = map[string]any{"throttle_bytes_s": f.Rate, "last_broker": f.Broker, "end": x.date(f.EndMs), "note": "estimate: ends at the earliest then"}
	}
	for _, b := range p.Brokers {
		brokers = append(brokers, map[string]any{"broker": b.Broker, "bytes_still_to_receive": b.ReceiveBytes, "bytes_still_to_send_as_leader": b.SendBytes,
			"moves_received_now": b.Receiving, "moves_given_now": b.Giving})
	}
	if len(brokers) > 0 && p.CaptureAt > 0 {
		brokers = append(brokers, map[string]any{"read_at": x.date(p.CaptureAt), "bytes_to_send_with_leader_unknown": p.SendUnknown})
	}
	if q := p.Pause; q != nil {
		pause = map[string]any{"note": "what the last capture reads; no cause is claimed, and nothing resumes without a click in the interface"}
		if q.Total > 0 {
			pause["total"] = q.Total
		}
		if q.ReadAt > 0 {
			pause["read_at"] = x.date(q.ReadAt)
		}
		if len(q.Named) > 0 {
			pause["partitions_of_the_job_naming_the_lost_broker_by_state"] = q.Named
		}
		var parts []map[string]any
		for _, pp := range q.Partitions {
			state := "back_above_minimum"
			switch {
			case pp.Known && !pp.Under && len(q.Named) > 0: // a lost broker: no minimum caused the pause
				state = "at_or_above_minimum"
			case !pp.Known:
				state = "gone_from_the_cluster"
			case pp.Under:
				state = "still_under_minimum"
			}
			parts = append(parts, map[string]any{"topic": pp.Topic, "partition": pp.Partition, "state": state, "in_sync": pp.ISR, "replicas": pp.Replicas, "min_insync": pp.Min})
		}
		if len(parts) > 0 {
			pause["partitions"] = top(parts, 50)
			pause["still_under_minimum"] = q.StillUnder
		}
		if len(q.Common) > 0 {
			pause["brokers_out_of_the_isr_of_every_partition_still_under"] = q.Common
		}
		if q.HealthySince > 0 {
			pause["health_back_since"] = x.date(q.HealthySince)
			pause["health_back_note"] = "nothing has held the job for at least 10 minutes: the operator may resume it from the interface"
		}
	}
	out.brokers, out.pause = brokers, pause
	return out
}

// liveMove is what the page of a job that is not over says of it, in the words of the tool.
type liveMove struct {
	brokers, receivers []map[string]any
	leaders            []kmoves.BrokerLeads
	pause, slowHost    map[string]any
	faster             map[string]any
}

// receiversView gives what moves bring to each broker, the worst first: those lost, with failures or slow, then the last to end.
// A speed or an end that is not measured is absent, never zero.
func (x *exec) receiversView(list []kmoves.Receiver) []map[string]any {
	rank := func(r kmoves.Receiver) int {
		switch {
		case r.Lost || r.Failed > 0:
			return 0
		case r.State == kmoves.ETAStalled || r.State == kmoves.ETAPartial || r.Pace == kmoves.PaceSlow:
			return 1
		case r.Moving+r.Pending > 0:
			return 2
		}
		return 3
	}
	list = slices.Clone(list)
	slices.SortStableFunc(list, func(a, b kmoves.Receiver) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(b.EndMs, a.EndMs), cmp.Compare(b.TotalBytes-b.CopiedBytes, a.TotalBytes-a.CopiedBytes))
	})
	var out []map[string]any
	for _, r := range list {
		m := map[string]any{"broker": r.Broker, "host": r.Host, "partitions": r.Partitions, "done": r.Done, "total_bytes": r.TotalBytes, "copied_bytes": r.CopiedBytes}
		if r.CopiedAtLeast {
			m["copied_at_least"] = true
		}
		if r.Failed > 0 {
			m["failed"] = r.Failed
		}
		if r.Fresh {
			m["new_broker"] = true
		}
		if r.Lost {
			m["lost"] = true
		}
		if r.State != "" {
			m["state"] = r.State
		}
		if r.Rate > 0 {
			m["speed_bytes_s"] = int64(r.Rate)
		}
		if r.Pace != "" {
			m["pace"] = r.Pace
		}
		if r.EndMs > 0 {
			m["estimated_end"] = x.date(r.EndMs)
		}
		if r.EndedMs > 0 {
			m["ended"] = x.date(r.EndedMs)
		}
		if d := r.Disk; d != nil {
			m["disk_bytes"] = map[string]int64{"used": d.Used, "total": d.Total, "after": d.After}
		}
		out = append(out, m)
	}
	return out
}

// giversView gives what moves take away from each broker, the most bytes first.
func giversView(list []kmoves.Giver) []map[string]any {
	list = slices.Clone(list)
	slices.SortStableFunc(list, func(a, b kmoves.Giver) int { return cmp.Compare(b.Bytes, a.Bytes) })
	var out []map[string]any
	for _, g := range list {
		m := map[string]any{"broker": g.Broker, "host": g.Host, "partitions": g.Partitions, "done": g.Done, "bytes": g.Bytes, "bytes_to_serve_as_leader": g.ServeBytes}
		if d := g.Disk; d != nil {
			m["disk_bytes"] = map[string]int64{"used": d.Used, "total": d.Total, "after": d.After}
		}
		out = append(out, m)
	}
	return out
}
