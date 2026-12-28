package assistant

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"time"
)

// alertTools are the tools on the alerts: those going on and the history of those that ended.
func alertTools() []*Tool {
	return []*Tool{
		{
			Name: "alerts",
			Description: "The alerts of a cluster, or of all those the person sees: each one an opening of a problem that lasted the minimal duration, with its status " +
				"(not_seen, seen, taken, closed), who opened its detail and when, who took charge of it and their word, whether it closed by itself (resolved_alone: nobody took it), " +
				"the channels that were told (the time of the first message, the reminders sent, the class of a failure) and the address that opens it. " +
				"state open (the default) lists those going on, closed those that ended in the period, all both, the most severe first. " +
				"Each says its object, the root alert it follows (how: established, or time: only raised at the same moment; a coincidence, never proven), the silence that covers it and what it measures, the worst first. " +
				"With a cluster, summary counts them as the screen does; in the past, it and every status are judged at until. " +
				"Answers \"what is on fire\", \"who is on it\", \"what cleared since this morning\". Reading does not note a view, and taking charge of an alert is a click of a person.",
			Params: object(nil, map[string]any{
				"cluster":   prop("string", "Id of the cluster (list_clusters); every cluster the person sees when left out."),
				"state":     enum("Which alerts: going on (default), ended, or both.", "open", "closed", "all"),
				"since":     prop("string", "For closed and all: the alerts that were going on after this date, RFC 3339 with its offset or a duration before now such as -24h; 24 hours before until when left out."),
				"until":     prop("string", "For closed and all: the end of the period, RFC 3339 with its offset or a duration before now; now when left out. The next of a cut history reads the rest."),
				"judged_at": prop("string", "With the next of a cut history: its judged_at, so that the rest is judged where the first page was."),
				"limit":     argLimit,
			}),
			run: alertList,
		},
		{
			Name: "alert_channels",
			Description: "The channels that carry the notifications of the alerts, as the Alerts page shows them: where each goes (a host or the addresses, never a secret), its least severity " +
				"(it receives the alerts of that severity or more; the requests of approval always arrive), its reminder interval while an alert is not taken, its type, its cap per hour and what the cap kept, the names of its headers (never a value), whether it fails now (since when, " +
				"the class of the reason, how many alerts it did not receive), the sends that failed of alerts since closed (failing_closed) and the next reminder it will send. Also the public address of Koncierge that the links of the messages start from, " +
				"and the time a problem lasts before it is an alert. Each channel also has days: the 7 sliding days, the oldest first and today last, each with sent (the alerts sent that day, without the reminders) and failing (the day is covered by a failure going on). A cluster restricts the failures and the reminders to its alerts. Reading only: trying a channel sends a message outside, " +
				"and is a click of a person on the page.",
			Params: object(nil, map[string]any{
				"cluster": prop("string", "Id of the cluster (list_clusters); every cluster the person sees when left out."),
			}),
			run: alertChannels,
		},
		{
			Name: "rules",
			Description: "What watches a cluster: the rules that the operators created (alerts.rules) with their condition, their severity, whether each is crossed now and what it would have done over the " +
				"history kept (how many times, never computed in the request: \"pending\" says it is being made, ask again), and the problems that Koncierge recognises by itself (the shipped ones: " +
				"retention_risk, group_stuck, disk_full...) with, for each, where it is cut by environment, whether it is followed on this cluster, its state now and how many alerts it opened in 15 days. " +
				"A state is crossed, past (over, not long enough: rings_at is when it would ring, absent when a silence or an operation holds it back), calm, covered (covered_by explains it), idle (nothing to watch), unmeasured or unknown; only calm means all is well. " +
				"tells are the channels that an alert would reach now; the answer also dates the alerts of the last 7 days and says the objects and the figures. In a large answer, the details of what is quiet are left out (details_left_out). " +
				"With group, only what concerns that consumer group: the rules that would follow it, the shipped problems about groups and whether the consumer group is in them, and the silences that hold its alerts back. A problem that names it says since when and in which alert (since, episode), absent when the start is not known. " +
				"excluded means that alerts.exclude leaves a shipped problem out of every alert (not a cut by environment); state \"unknown\" means that no pass of the alerts has looked yet, not that all is calm. " +
				"Answers \"is this consumer group watched\", \"which rules are on this cluster\", \"is group_emptied on\". Reading only: a rule is written by a super administrator on the Alerts screen, and no tool writes it.",
			Params: object(nil, map[string]any{
				"cluster": prop("string", "Id of the cluster (list_clusters)."),
				"group":   prop("string", "A consumer group: what watches it on this cluster."),
				"limits":  prop("boolean", "Instead, without cluster: the thresholds in force (disks, certificates, silent producers, partitioning, abandoned consumer groups), with what is past each on every cluster the person sees."),
			}),
			run: ruleList,
		},
		{
			Name: "rule_trial",
			Description: "What a rule that is not saved would have done over the history kept of a cluster (the series of 5 minutes of the last 15 days by default): how many times it would have sounded, " +
				"the latest episodes (when, how long, how many objects, the object that went furthest) and whether it is too sensitive. The rule is written as in alerts.rules: metric (<scope>.<metric>, " +
				"see the list of the metrics in the guide), op, value, for (a duration such as 10m), and optionally vs (1h or 1d: a variation in % from the same measure earlier; peers, for a metric of brokers: " +
				"a variation in % from the median of the other brokers measured in the rack of the broker) with floor, match and except " +
				"(regular expressions on the name of the consumer group, topic or host), brokers. With types (the types of event of the journal, such as topic_deleted) it is a rule on events instead " +
				"(name, types, match, except, clusters, off_in, severity): the answer is the batches that it would have told over the journal kept, one notification each. The computation is made in the background: \"pending\" says it is under way, ask again in a few seconds. " +
				"Nothing is saved and nothing is sent: it is a reading. Never an assertion of cause: a count of crossings is what it is.",
			Params: object(nil, map[string]any{
				"cluster":  prop("string", "Id of the cluster (list_clusters)."),
				"name":     prop("string", "A rule on events: its name."),
				"metric":   prop("string", "<scope>.<metric>, such as group.lag_seconds, topic.produced or broker.process_cpu."),
				"op":       enum("The comparison.", "<", "<=", ">", ">="),
				"value":    prop("number", "The threshold, in the unit of the metric (or a variation in % with vs)."),
				"for":      prop("string", "How long the rule must hold, a duration such as 10m; at once when left out."),
				"vs":       enum("Compare with the same measure an hour or a day earlier, or (a metric of brokers) with the median of the other brokers of the rack.", "1h", "1d", "peers"),
				"types":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "A rule on events: the types of event it watches (topic_created, broker_left...); then metric, op and value are not needed."},
				"clusters": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "A rule on events: the clusters it is limited to."},
				"off_in":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "A rule on events: the environments where it is not followed."},
				"floor":    prop("number", "With vs: the reference under which the rule says nothing."),
				"match":    prop("string", "A regular expression: only the objects whose name it finds."),
				"except":   prop("string", "A regular expression: the objects whose name it finds are set aside."),
				"brokers":  map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "description": "The brokers (or the hosts that run them) the rule is limited to."},
				"and": map[string]any{"type": "array", "maxItems": 2, "description": "Conditions added to the main one, 2 at most: all must hold at once on the same object, so a metric of the same kind of object (a broker for a broker, a host for a host...). Each an absolute value of its own metric, without vs or floor. The answer then also says what the main condition alone would have done (alone), to compare. A metric that keeps no series leaves the rule without an answer over the history, and is named.",
					"items": object([]string{"metric", "op", "value"}, map[string]any{
						"metric": prop("string", "<scope>.<metric>."),
						"op":     enum("The comparison.", "<", "<=", ">", ">="),
						"value":  prop("number", "The threshold, in the unit of the metric."),
					})},
				"severity": enum("The severity of the rule; it does not change the count.", "info", "warn", "severe"),
			}),
			run: ruleReplay,
		},
	}
}

// replayView is the replay of a rule as the API gives it.
type replayView struct {
	State   string `json:"state"`
	Reason  string `json:"reason"`
	Count   int    `json:"count"`
	TotalMs int64  `json:"total_ms"`
	From    int64  `json:"from"`
	To      int64  `json:"to"`
	Coarse  bool   `json:"coarse"`
	// FineFrom is the date from which a rule on a measure of the agents was played by the minute.
	FineFrom int64 `json:"fine_from"`
	Capped   bool  `json:"capped"`
	// Metric is the added condition that keeps no series, for an unreplayable rule.
	Metric string `json:"metric"`
	// Alone is what the main condition alone would have done, for a rule that has added conditions.
	Alone *struct {
		Count   int   `json:"count"`
		TotalMs int64 `json:"total_ms"`
	} `json:"alone"`
	Episodes []struct {
		Start      int64    `json:"start"`
		End        *int64   `json:"end"`
		DurationMs int64    `json:"duration_ms"`
		Objects    int      `json:"objects"`
		Top        string   `json:"top"`
		Worst      *float64 `json:"worst"`
	} `json:"episodes"`
}

// answer words a replay for the model.
func (r replayView) answer(x *exec) map[string]any {
	out := map[string]any{"state": r.State}
	switch r.State {
	case "pending":
		out["note"] = "being computed in the background (never in the request): ask again in a few seconds"
	case "unreplayable":
		out["reason"] = r.Reason
		out["note"] = "this metric keeps no series: the rule cannot be replayed over the history"
		if r.Metric != "" {
			out["metric_without_series"] = r.Metric
			out["note"] = "the metric of an added condition keeps no series (" + r.Metric + "): the rule cannot be replayed over the history"
		}
	case "failed":
		out["reason"] = r.Reason
	case "ok":
		eps := make([]map[string]any, 0, len(r.Episodes))
		for i, e := range r.Episodes {
			if i == 10 {
				break
			}
			m := map[string]any{"start": x.date(e.Start), "duration": (time.Duration(e.DurationMs) * time.Millisecond).Round(time.Second).String(), "objects": e.Objects, "object_most_over": e.Top}
			if e.End == nil {
				m["going_on"] = true
			}
			if e.Worst != nil {
				m["worst"] = *e.Worst
			}
			eps = append(eps, m)
		}
		out["would_have_sounded"] = r.Count
		out["episodes_latest_first"] = eps
		out["window"] = map[string]any{"from": x.date(r.From), "to": x.date(r.To)}
		if r.Alone != nil {
			out["main_condition_alone_would_have_sounded"] = r.Alone.Count
		}
		if r.FineFrom > 0 {
			out["played_by_the_minute_since"] = x.date(r.FineFrom)
		}
		if r.Coarse {
			out["note"] = "the rule asks for less than the 5 minutes of a slice: it was played at 5 minutes (before played_by_the_minute_since, when given)"
		}
		if r.Capped {
			out["capped"] = "the rule is about more than 500 objects: only the 500 closest to the threshold were replayed"
		}
	}
	return out
}

// ruleLimits is what /rules/limits says of the thresholds on every cluster.
func ruleLimits(x *exec, a args) (any, error) {
	if a.str("cluster") != "" || a.str("group") != "" {
		return nil, fmt.Errorf("limits is about every cluster: leave cluster and group out")
	}
	var out map[string]any
	if err := x.get("/rules/limits", nil, &out); err != nil {
		return nil, err
	}
	out["link"] = x.link("/settings", url.Values{"section": {"alerts"}})
	out["note"] = "values are in unit; only calm means that nothing is past; unknown says nothing. split_under and split_over come from the last list of the topics asked: unknown once it is older than 5 minutes, or when some topic has no verdict (unjudged) and none is past. The link is for super administrators."
	boundLimits(out)
	return out, nil
}

// boundLimits keeps the answer within its bound: the calm clusters go first, then those that nothing is known of.
func boundLimits(out map[string]any) {
	lines, _ := out["limits"].([]any)
	for _, state := range []string{"calm", "unknown"} {
		if b, err := json.Marshal(out); err != nil || len(b) <= MaxResult-512 {
			return
		}
		for _, l := range lines {
			line, ok := l.(map[string]any)
			if !ok {
				continue
			}
			clusters, _ := line["clusters"].([]any)
			kept := []any{}
			for _, c := range clusters {
				if m, ok := c.(map[string]any); ok && m["state"] != state {
					kept = append(kept, c)
				}
			}
			line["clusters"], line[state+"_left_out"] = kept, len(clusters)-len(kept)
		}
	}
	// Past on very many clusters: each threshold says how many.
	if b, err := json.Marshal(out); err == nil && len(b) > MaxResult-512 {
		for _, l := range lines {
			if line, ok := l.(map[string]any); ok {
				clusters, _ := line["clusters"].([]any)
				line["clusters"], line["past_left_out"] = []any{}, len(clusters)
			}
		}
	}
}

// ruleReplay asks for the replay of a rule that is written and not saved.
func ruleReplay(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	body := map[string]any{}
	for _, k := range []string{"metric", "op", "for", "vs", "match", "except", "severity", "name"} {
		if v := a.str(k); v != "" {
			body[k] = v
		}
	}
	for _, k := range []string{"value", "floor"} {
		if v, ok := a.num(k); ok {
			body[k] = v
		}
	}
	for _, k := range []string{"brokers", "types", "clusters", "off_in", "and"} {
		if b, ok := a[k]; ok {
			body[k] = b
		}
	}
	if _, events := a["types"]; !events {
		for _, k := range []string{"metric", "op", "value"} {
			if _, ok := body[k]; !ok {
				return nil, fmt.Errorf("%s is required for a threshold (or types for a rule on events)", k)
			}
		}
	}
	var rep replayView
	if err := x.call("POST", "/clusters/"+esc(id)+"/rules/replay", nil, body, &rep); err != nil {
		return nil, err
	}
	out := rep.answer(x)
	out["cluster"] = id
	out["link"] = x.link("/alerts", url.Values{"view": {"rules"}, "cluster": {id}})
	return out, nil
}

// ruleEpisodes is how many of the latest alerts of a shipped problem the rules tool dates.
const ruleEpisodes = 3

// ruleNowView is the state of a threshold as the view of the rules gives it, without the spread.
type ruleNowView struct {
	State       string          `json:"state"`
	Why         string          `json:"why"`
	At          int64           `json:"at"`
	Measured    int             `json:"measured"`
	MeasuredAt  int64           `json:"measured_at"`
	Objects     int             `json:"objects"`
	Since       int64           `json:"since"`
	SinceBefore bool            `json:"since_before"`
	Began       int64           `json:"began"`
	Waiting     int             `json:"waiting"`
	RingsAt     int64           `json:"rings_at"`
	Over        json.RawMessage `json:"over"`
	Calm        json.RawMessage `json:"calm"`
}

func (s ruleNowView) add(x *exec, m map[string]any) {
	m["state"] = s.State
	for k, v := range map[string]string{"why": s.Why, "read_at": x.date(s.At), "measured_at": x.date(s.MeasuredAt), "since": x.date(s.Since), "began": x.date(s.Began), "rings_at": x.date(s.RingsAt)} {
		if v != "" {
			m[k] = v
		}
	}
	if s.At > 0 {
		m["measured"] = s.Measured
	}
	if s.Waiting > 0 {
		m["waiting"] = s.Waiting
	}
	if s.SinceBefore {
		m["since_before"] = true
	}
	putRaw(m, "over", s.Over)
	putRaw(m, "calm", s.Calm)
}

// putRaw passes on a part of an answer as it came, when it came.
func putRaw(m map[string]any, key string, v json.RawMessage) {
	if len(v) > 0 && string(v) != "null" {
		m[key] = v
	}
}

// fitRules keeps the answer about a whole cluster within its bound: the details go first from what is quiet,
// then from all, and at last the entries at the end of the lists, the quiet ones.
func fitRules(out map[string]any, rules, thresholds, shipped []map[string]any) {
	fits := func() bool {
		b, err := json.Marshal(out)
		return err != nil || len(b) <= MaxResult-512
	}
	quiet := func(m map[string]any) bool { return m["state"] != "crossed" && m["state"] != "past" }
	details := []string{"tells", "over", "calm", "items", "latest_episodes", "worst", "limit", "read_at", "measured_at"}
	all := slices.Concat(rules, thresholds, shipped)
	for _, everywhere := range []bool{false, true} {
		if fits() {
			return
		}
		for _, m := range all {
			if !everywhere && !quiet(m) {
				continue
			}
			for _, k := range details {
				delete(m, k)
			}
			if rep, ok := m["replay"].(map[string]any); ok {
				delete(rep, "latest_episodes")
				delete(rep, "episodes")
			}
		}
		if everywhere {
			out["details_left_out"] = "objects, channels, dates and episodes are left out to fit the answer"
		} else {
			out["details_left_out"] = "objects, channels, dates and episodes of what is neither crossed nor past are left out to fit the answer"
		}
	}
	for _, l := range []struct {
		key  string
		list []map[string]any
	}{{"rules", rules}, {"shipped", shipped}} {
		if fits() {
			return
		}
		slices.SortStableFunc(l.list, func(a, b map[string]any) int {
			switch {
			case quiet(a) == quiet(b):
				return 0
			case quiet(a):
				return 1
			}
			return -1
		})
		fit(out, l.key, l.list)
	}
}

// ruleList reads what watches a cluster, or a group of it.
func ruleList(x *exec, a args) (any, error) {
	if a.flag("limits") {
		return ruleLimits(x, a)
	}
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	group := a.str("group")
	q := url.Values{}
	if group != "" {
		q.Set("group", group)
	}
	var list struct {
		Items []struct {
			Name     string       `json:"name"`
			Kind     string       `json:"kind"`
			Metric   string       `json:"metric"`
			Op       string       `json:"op"`
			Value    float64      `json:"value"`
			Unit     string       `json:"unit"`
			For      int64        `json:"for"`
			Severity string       `json:"severity"`
			Match    string       `json:"match"`
			Except   string       `json:"except"`
			Vs       string       `json:"vs"`
			And      []ruleAnd    `json:"and"`
			StateNow *ruleNowView `json:"state_now"`
			Active   *bool        `json:"active"`
			Tells    []string     `json:"tells"`
			Replay   *replayView  `json:"replay"`
			Types    []string     `json:"types"`
			OffIn    []string     `json:"off_in"`
			Floor    float64      `json:"floor"`
		} `json:"items"`
		Environment string `json:"environment"`
		MinDuration int64  `json:"min_duration_ms"`
		SilentSince int64  `json:"silent_since"`
		Channels    []struct {
			Channel     string `json:"channel"`
			MinSeverity string `json:"min_severity"`
			Failing     bool   `json:"failing"`
		} `json:"channels"`
		Shipped []struct {
			Kind         string   `json:"kind"`
			Name         string   `json:"name"`
			Metric       string   `json:"metric"`
			Op           string   `json:"op"`
			Unit         string   `json:"unit"`
			Value        float64  `json:"value"`
			For          int64    `json:"for"`
			DefaultValue float64  `json:"default_value"`
			DefaultFor   int64    `json:"default_for"`
			Measured     int      `json:"measured"`
			Brokers      int      `json:"brokers"`
			Family       string   `json:"family"`
			Cuttable     bool     `json:"cuttable"`
			OffIn        []string `json:"off_in"`
			Active       bool     `json:"active"`
			Excluded     bool     `json:"excluded"`
			State        string   `json:"state"`
			Objects      int      `json:"objects"`
			Days         []int    `json:"days"`

			Why       string          `json:"why"`
			CoveredBy string          `json:"covered_by"`
			Watched   int             `json:"watched"`
			Since     int64           `json:"since"`
			RingsAt   int64           `json:"rings_at"`
			Severity  string          `json:"severity"`
			Limit     json.RawMessage `json:"limit"`
			Worst     json.RawMessage `json:"worst"`
			Items     json.RawMessage `json:"items"`
			Episodes  []struct {
				Start int64 `json:"start"`
				End   int64 `json:"end"`
			} `json:"episodes"`
			EpisodesTruncated bool         `json:"episodes_truncated"`
			Tells             []string     `json:"tells"`
			StateNow          *ruleNowView `json:"state_now"`
		} `json:"shipped"`
		Coverage *struct {
			Rules []struct {
				Name    string `json:"name"`
				Crossed bool   `json:"crossed"`
			} `json:"rules"`
			Shipped []struct {
				Kind     string `json:"kind"`
				Active   bool   `json:"active"`
				Excluded bool   `json:"excluded"`
				Crossed  bool   `json:"crossed"`
				State    string `json:"state"`
				Since    int64  `json:"since"`
				Episode  int64  `json:"episode"`
			} `json:"shipped"`
			Silences []struct {
				Until  int64  `json:"until"`
				Scope  string `json:"scope"`
				Object string `json:"object"`
				Reason string `json:"reason"`
			} `json:"silences"`
		} `json:"coverage"`
	}
	if err := x.get("/clusters/"+esc(id)+"/rules", q, &list); err != nil {
		return nil, err
	}
	rules := []map[string]any{}
	for _, it := range list.Items {
		m := map[string]any{"name": it.Name, "severity": it.Severity}
		if it.Active != nil && !*it.Active {
			m["followed_here"] = false
		}
		if it.Tells != nil {
			m["tells"] = it.Tells
		}
		if it.Kind == "event" {
			m["on_events"] = it.Types
			if it.Match != "" {
				m["match"] = it.Match
			}
			if it.Except != "" {
				m["except"] = it.Except
			}
			if len(it.OffIn) > 0 {
				m["cut_in"] = it.OffIn
			}
			if it.Replay != nil {
				m["replay"] = it.Replay.answer(x)
			}
			rules = append(rules, m)
			continue
		}
		cond := fmt.Sprintf("%s %s %v %s", it.Metric, it.Op, it.Value, it.Unit)
		if it.Vs != "" {
			ref := it.Vs
			if ref == "peers" {
				ref = vsWords(ref, false)
			}
			cond = fmt.Sprintf("%s vs %s %s %v%%", it.Metric, ref, it.Op, it.Value)
			if it.Floor > 0 {
				cond += fmt.Sprintf(" (ignored when the reference is under %v %s)", it.Floor, it.Unit)
			}
		}
		cond += andWords(it.And, false)
		m["condition"] = cond
		if it.For > 0 {
			m["for"] = (time.Duration(it.For) * time.Millisecond).String()
		}
		if it.Match != "" {
			m["match"] = it.Match
		}
		if it.Except != "" {
			m["except"] = it.Except
		}
		if it.StateNow != nil {
			m["objects_in"] = it.StateNow.Objects
			it.StateNow.add(x, m)
		}
		if it.Replay != nil {
			m["replay"] = it.Replay.answer(x)
		}
		rules = append(rules, m)
	}
	shipped := []map[string]any{}
	thresholds := []map[string]any{}
	for _, s := range list.Shipped {
		if s.Kind == "threshold" {
			// A threshold that Koncierge brings: the one in force and the one without settings, and on how many brokers it is measured.
			t := map[string]any{"name": s.Name, "condition": fmt.Sprintf("%s %s %s for %s", s.Metric, s.Op, ruleValue(s.Value, s.Unit, false), shortDuration(time.Duration(s.For)*time.Millisecond, false)),
				"default":       fmt.Sprintf("%s %s for %s", s.Op, ruleValue(s.DefaultValue, s.Unit, false), shortDuration(time.Duration(s.DefaultFor)*time.Millisecond, false)),
				"followed_here": s.Active, "state": s.State, "measured_on_brokers": fmt.Sprintf("%d of %d", s.Measured, s.Brokers)}
			if s.Objects > 0 {
				t["objects"] = s.Objects
			}
			if len(s.OffIn) > 0 {
				t["cut_in"] = s.OffIn
			}
			if s.StateNow != nil {
				s.StateNow.add(x, t)
			}
			if s.Tells != nil {
				t["tells"] = s.Tells
			}
			putRaw(t, "worst", s.Worst)
			thresholds = append(thresholds, t)
			continue
		}
		opened := 0
		for _, n := range s.Days {
			opened += n
		}
		m := map[string]any{"kind": s.Kind, "family": s.Family, "followed_here": s.Active, "excluded": s.Excluded, "state": s.State, "opened_in_15_days": opened}
		if s.Objects > 0 {
			m["objects"] = s.Objects
		}
		if len(s.OffIn) > 0 {
			m["cut_in"] = s.OffIn
		}
		if s.Excluded {
			m["left_out_by"] = "alerts.exclude (changed in the settings, at a restart)"
		}
		if !s.Cuttable {
			m["cannot_be_cut"] = true
		}
		for k, v := range map[string]string{"why": s.Why, "covered_by": s.CoveredBy, "severity": s.Severity, "since": x.date(s.Since), "rings_at": x.date(s.RingsAt)} {
			if v != "" {
				m[k] = v
			}
		}
		if s.Watched > 0 {
			m["watched"] = s.Watched
		}
		putRaw(m, "limit", s.Limit)
		putRaw(m, "worst", s.Worst)
		putRaw(m, "items", s.Items)
		if s.Tells != nil {
			m["tells"] = s.Tells
		}
		if n := len(s.Episodes); n > 0 {
			latest := []map[string]any{}
			for _, e := range s.Episodes[:min(n, ruleEpisodes)] {
				span := map[string]any{"start": x.date(e.Start)}
				if e.End > 0 {
					span["end"] = x.date(e.End)
				}
				latest = append(latest, span)
			}
			m["open_in_7_days"], m["latest_episodes"] = n, latest
		}
		if s.EpisodesTruncated {
			m["episodes_truncated"] = true
		}
		shipped = append(shipped, m)
	}
	out := map[string]any{"cluster": id, "environment": list.Environment, "rules": rules,
		"link": x.link("/alerts", url.Values{"view": {"rules"}, "cluster": {id}})}
	if list.MinDuration > 0 {
		out["problem_lasts_before_alert"] = (time.Duration(list.MinDuration) * time.Millisecond).String()
	}
	if list.SilentSince > 0 {
		out["silent_since"] = x.date(list.SilentSince)
	}
	if list.Channels != nil {
		out["channels"] = list.Channels
	}
	if group == "" {
		out["shipped"] = shipped
		out["shipped_thresholds"] = thresholds
		out["note"] = "shipped: the problems that Koncierge recognises by itself; cut_in lists the environments where one opens no alert (it stays on the home screen). shipped_thresholds: the three thresholds that Koncierge brings (value and duration are set in alerts.shipped); measured_on_brokers says how many brokers give what they are worked out from. Rules are written by a super administrator in the settings."
		fitRules(out, rules, thresholds, shipped)
		return out, nil
	}
	cov := list.Coverage
	if cov == nil {
		return out, nil
	}
	mine := []map[string]any{}
	for _, r := range cov.Rules {
		mine = append(mine, map[string]any{"name": r.Name, "crossed": r.Crossed})
	}
	kinds := []map[string]any{}
	for _, s := range cov.Shipped {
		m := map[string]any{"kind": s.Kind, "followed_here": s.Active, "excluded": s.Excluded, "state": s.State, "names_the_group_now": s.Crossed}
		if s.Since > 0 {
			m["since"] = x.date(s.Since)
		}
		if s.Episode > 0 {
			m["episode"] = fmt.Sprintf("a-%d", s.Episode)
		}
		kinds = append(kinds, m)
	}
	silences := []map[string]any{}
	for _, s := range cov.Silences {
		m := map[string]any{"holds_back": s.Scope, "until": x.date(s.Until)}
		if s.Object != "" {
			m["object"] = s.Object
		}
		if s.Reason != "" {
			m["reason"] = s.Reason
		}
		silences = append(silences, m)
	}
	out["group"] = group
	out["rules_that_follow_it"] = mine
	out["shipped_about_groups"] = kinds
	out["silences"] = silences
	delete(out, "rules")
	return out, nil
}

// alertChannels reads the settings of the channels, their failures and their next reminder.
func alertChannels(x *exec, a args) (any, error) {
	q := url.Values{}
	if c := a.str("cluster"); c != "" {
		q.Set("cluster", c)
	}
	var list struct {
		Items []struct {
			Episode *alertEpisode `json:"episode"`
		} `json:"items"`
		MinDurationMs   int64           `json:"min_duration_ms"`
		Delay           json.RawMessage `json:"delay"`
		PublicURL       string          `json:"public_url"`
		ChannelSettings []struct {
			Channel     string `json:"channel"`
			Kind        string `json:"kind"`
			Team        string `json:"team"`
			Destination string `json:"destination"`
			MinSeverity string `json:"min_severity"`
			ReminderMs  int64  `json:"reminder_ms"`
			Type        string `json:"type"`
			MaxPerHour  int    `json:"max_per_hour"`
			// Only the names of the headers are read: neither the paths of their files nor the template, which the
			// API gives to a super administrator, go to the model.
			HeaderNames []string `json:"header_names"`
			Capped      *struct {
				N     int   `json:"n"`
				Until int64 `json:"until"`
			} `json:"capped"`
			Failing *struct {
				Since      int64  `json:"since"`
				Reason     string `json:"reason"`
				NotReached int    `json:"not_reached"`
			} `json:"failing"`
			FailingClosed *struct {
				N      int    `json:"n"`
				Since  int64  `json:"since"`
				Reason string `json:"reason"`
			} `json:"failing_closed"`
			Days []channelDay `json:"days"`
		} `json:"channel_settings"`
	}
	if err := x.get("/alerts", q, &list); err != nil {
		return nil, err
	}
	// The next reminder of a channel is the soonest of the alerts going on that it will repeat.
	next := map[string]int64{}
	for _, it := range list.Items {
		if it.Episode == nil {
			continue
		}
		for _, d := range it.Episode.Deliveries {
			if d.NextReminder > 0 && (next[d.Channel] == 0 || d.NextReminder < next[d.Channel]) {
				next[d.Channel] = d.NextReminder
			}
		}
	}
	res := make([]alertChannel, 0, len(list.ChannelSettings))
	for _, c := range list.ChannelSettings {
		o := alertChannel{Channel: c.Channel, Kind: c.Kind, Team: c.Team, Destination: c.Destination, MinSeverity: c.MinSeverity,
			ReminderEvery: "none", NextReminder: x.date(next[c.Channel]), Type: c.Type, MaxPerHour: c.MaxPerHour, HeaderNames: c.HeaderNames, Days: c.Days}
		if c.Capped != nil {
			o.Capped = &channelCapped{c.Capped.N, x.date(c.Capped.Until)}
		}
		if c.ReminderMs > 0 {
			o.ReminderEvery = (time.Duration(c.ReminderMs) * time.Millisecond).String()
		}
		if c.Failing != nil {
			o.Failing = &channelFailing{x.date(c.Failing.Since), c.Failing.Reason, c.Failing.NotReached}
		}
		if f := c.FailingClosed; f != nil {
			o.FailingClosed = &channelClosedFailure{f.N, x.date(f.Since), f.Reason}
		}
		res = append(res, o)
	}
	ans := map[string]any{"now": x.date(x.env.Now.UnixMilli()), "public_url": list.PublicURL, "min_duration": (time.Duration(list.MinDurationMs) * time.Millisecond).String(),
		"note": "failing: counts the alerts of the cluster asked for only (message_sends counts those of every cluster operated). delay: the worst a notification takes, hold, watch and send added; rule, when there, names the rule whose duration is that hold. A channel with max_per_hour: what passes it waits for the end of the hour, severe alerts apart, which delay does not count. failing_closed: the alerts closed in the last 24 hours whose last send on the channel failed. min_severity: info (all), warn or severe; it holds back the alerts and the rules of events, never a request of approval. reminder_every: one message per channel and cluster " +
			"that lists the alerts nobody took, until they are taken; none sends no reminder. public_url empty: the messages carry no link.", "channels": res}
	if list.Delay != nil {
		ans["delay"] = list.Delay
	}
	if b, err := json.Marshal(ans); err == nil && len(b) > MaxResult-256 {
		// Those that lose messages go first: they are the last to be cut.
		slices.SortStableFunc(res, func(a, b alertChannel) int { return cmp.Compare(a.trouble(), b.trouble()) })
		return fit(ans, "channels", res), nil
	}
	return ans, nil
}

type channelFailing struct {
	Since      string `json:"since"`
	Reason     string `json:"reason"`
	NotReached int    `json:"alerts_not_received"`
}

type channelClosedFailure struct {
	Alerts int    `json:"alerts"`
	Since  string `json:"since"`
	Reason string `json:"reason"`
}

type channelCapped struct {
	Alerts int    `json:"alerts"`
	Until  string `json:"until"`
}

type alertChannel struct {
	FailingClosed *channelClosedFailure `json:"failing_closed,omitempty"`
	Channel       string                `json:"channel"`
	Kind          string                `json:"kind"`
	Team          string                `json:"team,omitempty"`
	Destination   string                `json:"destination"`
	MinSeverity   string                `json:"min_severity"`
	ReminderEvery string                `json:"reminder_every"`
	NextReminder  string                `json:"next_reminder,omitempty"`
	Type          string                `json:"type,omitempty"`
	MaxPerHour    int                   `json:"max_per_hour"`
	HeaderNames   []string              `json:"header_names,omitempty"`
	Capped        *channelCapped        `json:"capped,omitempty"`
	Failing       *channelFailing       `json:"failing,omitempty"`
	Days          []channelDay          `json:"days"`
}

func (c alertChannel) trouble() int {
	if c.Failing != nil || c.FailingClosed != nil || c.Capped != nil {
		return 0
	}
	return 1
}

// channelDay is one day of the sends of a channel as the API gives it (the field names are the API's).
type channelDay struct {
	Sent    int  `json:"sent"`
	Failing bool `json:"failing"`
}

// alertEpisode is an episode as the API gives it.
type alertEpisode struct {
	ID       int64        `json:"id"`
	Ref      string       `json:"ref"`
	Cluster  string       `json:"cluster"`
	Alert    string       `json:"alert"`
	Kind     string       `json:"kind"`
	Severity string       `json:"severity"`
	Subject  string       `json:"subject"`
	Items    []string     `json:"items"`
	Lag      []alertLagIn `json:"-"`
	// Link and Linked come with the list of the open alerts (what the alert coincides with, what coincides with it); Root, RootTouch and
	// RootOf with the history (the episode of the root and how many objects touch it).
	Link          *alertLinkIn     `json:"-"`
	Linked        []alertLinkedIn  `json:"-"`
	RootInfo      *alertRootInfoIn `json:"-"`
	Root          int64            `json:"root"`
	RootTouch     int              `json:"root_touch"`
	RootOf        int              `json:"root_of"`
	Total         int              `json:"total"`
	TotalPeak     int              `json:"total_peak"`
	Opened        int64            `json:"opened"`
	Notified      int64            `json:"notified"`
	Closed        int64            `json:"closed"`
	ClosedBy      string           `json:"closed_by"`
	Gone          int64            `json:"-"` // the list of the open alerts
	Status        string           `json:"status"`
	ResolvedAlone bool             `json:"resolved_alone"`
	AtWorst       bool             `json:"at_worst"`
	Taken         *struct {
		By   string `json:"by"`
		At   int64  `json:"at"`
		Note string `json:"note"`
	} `json:"taken"`
	Seen       []alertSeen      `json:"seen"`
	Object     *alertObjectIn   `json:"object"`
	Follows    *alertFollowsIn  `json:"follows"`
	Silence    map[string]any   `json:"-"` // the list of the open alerts
	Silences   []map[string]any `json:"silences"`
	Measures   []map[string]any `json:"measures"`
	Deliveries []struct {
		Channel   string `json:"channel"`
		First     int64  `json:"first"`
		Reminders int    `json:"reminders"`
		Error     string `json:"error"`
		// NextReminder is when the channel next repeats the alert; NextTry the next try of a message it did not take.
		NextReminder int64 `json:"next_reminder"`
		NextTry      int64 `json:"next_try"`
	} `json:"deliveries"`
}

type alertSeen struct {
	User string `json:"user"`
	At   int64  `json:"at"`
}

type alertLinkIn struct {
	Root        string   `json:"root"`
	RootEpisode int64    `json:"root_episode"`
	RootKind    string   `json:"root_kind"`
	RootSubject string   `json:"root_subject"`
	Touch       int      `json:"touch"`
	Of          int      `json:"of"`
	Held        []string `json:"held"`
	HeldMore    []string `json:"held_more"`
	Ended       bool     `json:"ended"`
	RootEnded   int64    `json:"root_ended"`
}

type alertRootInfoIn struct {
	Brokers  []int32  `json:"brokers"`
	From     int64    `json:"from"`
	To       int64    `json:"to"`
	Channels []string `json:"channels"`
}

type alertLinkedIn struct {
	Episode int64    `json:"episode"`
	Kind    string   `json:"kind"`
	Subject string   `json:"subject"`
	Touch   int      `json:"touch"`
	Of      int      `json:"of"`
	Held    []string `json:"held"`
	Taken   bool     `json:"taken"`
}

// linkedTo and linkedAlert are what the answer says of the alerts that coincide: never that one causes the other.
type linkedTo struct {
	Root        string   `json:"root"`
	RootKind    string   `json:"root_kind,omitempty"`
	RootSubject string   `json:"root_subject,omitempty"`
	Touching    string   `json:"objects_touching_the_root"`
	NotSentTo   []string `json:"start_not_sent_to,omitempty"`
	// GrowthNotSentTo: the channels that had its start, where only its growth is held back.
	GrowthNotSentTo []string `json:"growth_not_sent_to,omitempty"`
	RootHasEnded    bool     `json:"root_has_ended,omitempty"`
	RootEndedAt     string   `json:"root_ended_at,omitempty"`
}

// rootWindow is what a root says of its window: the brokers it concerns, the interval in which an alert that opens or grows is
// linked to it, and the channels where its start was queued.
type rootWindow struct {
	Brokers  []int32  `json:"brokers"`
	From     string   `json:"from"`
	To       string   `json:"to"`
	Channels []string `json:"channels"`
}

type linkedAlert struct {
	ID        string   `json:"id,omitempty"`
	Kind      string   `json:"kind"`
	Subject   string   `json:"subject,omitempty"`
	Touching  string   `json:"objects_touching_the_root"`
	NotSentTo []string `json:"start_not_sent_to,omitempty"`
	Taken     bool     `json:"taken,omitempty"`
}

func alertList(x *exec, a args) (any, error) {
	state := a.str("state")
	if state == "" {
		state = "open"
	}
	if state != "open" && state != "closed" && state != "all" {
		return nil, fmt.Errorf("state must be open, closed or all")
	}
	cluster := a.str("cluster")
	var episodes []alertEpisode
	var from, to, judged, next int64
	var truncated bool
	var summary map[string]any
	if state == "open" {
		q := url.Values{}
		if cluster != "" {
			q.Set("cluster", cluster)
		}
		var list struct {
			Summary map[string]any `json:"summary"`
			Items   []struct {
				Kind     string           `json:"kind"`
				Subject  string           `json:"subject"`
				Items    []string         `json:"items"`
				Total    int              `json:"total"`
				Episode  *alertEpisode    `json:"episode"`
				Object   *alertObjectIn   `json:"object"`
				Follows  *alertFollowsIn  `json:"follows"`
				Silence  map[string]any   `json:"silence"`
				Measures []map[string]any `json:"measures"`
				// Lag: what the live problem says of each group of an alert of the lag.
				Lag      []alertLagIn     `json:"lag"`
				Link     *alertLinkIn     `json:"link"`
				Linked   []alertLinkedIn  `json:"linked"`
				RootInfo *alertRootInfoIn `json:"root_info"`
				Gone     int64            `json:"gone"`
			} `json:"items"`
		}
		if err := x.get("/alerts", q, &list); err != nil {
			return nil, err
		}
		for _, it := range list.Items {
			if it.Episode == nil { // it has not lasted the minimal duration: not an alert yet
				continue
			}
			e := *it.Episode
			e.Items, e.Total, e.Lag, e.Link, e.Linked, e.RootInfo = it.Items, it.Total, it.Lag, it.Link, it.Linked, it.RootInfo
			e.Object, e.Follows, e.Silence, e.Measures, e.Gone = it.Object, it.Follows, it.Silence, it.Measures, it.Gone
			episodes = append(episodes, e)
		}
		summary = list.Summary
	} else {
		to = x.env.Now.UnixMilli()
		if ms, err := x.when(a, "until"); err != nil {
			return nil, err
		} else if ms > 0 {
			to = ms
		}
		judged = to
		if ms, err := x.when(a, "judged_at"); err != nil {
			return nil, err
		} else if ms > 0 {
			judged = ms
		}
		from = judged - 24*3600*1000
		if ms, err := x.when(a, "since"); err != nil {
			return nil, err
		} else if ms > 0 {
			from = ms
		}
		q := url.Values{"from": {fmt.Sprint(from)}, "to": {fmt.Sprint(to)}}
		if judged != to {
			q.Set("judged_at", fmt.Sprint(judged))
		}
		if cluster != "" {
			q.Set("cluster", cluster)
		}
		var page struct {
			Episodes  []alertEpisode `json:"episodes"`
			Truncated bool           `json:"truncated"`
			Next      int64          `json:"next"`
			Summary   map[string]any `json:"summary"`
		}
		if err := x.get("/alerts/history", q, &page); err != nil {
			return nil, err
		}
		summary, truncated, next = page.Summary, page.Truncated, page.Next
		for _, e := range page.Episodes {
			e.judgeAt(judged)
			if state == "all" || e.Closed != 0 {
				episodes = append(episodes, e)
			}
		}
	}
	slices.SortStableFunc(episodes, func(a, b alertEpisode) int { return cmp.Compare(severityOrder(a.Severity), severityOrder(b.Severity)) })
	matched := len(episodes)
	limit := a.limit(20, 50)
	if len(episodes) > limit {
		episodes = episodes[:limit]
	}
	type taken struct {
		By   string `json:"by"`
		At   string `json:"at"`
		Note string `json:"note,omitempty"`
	}
	type seen struct {
		User string `json:"user"`
		At   string `json:"at"`
	}
	type channel struct {
		Channel string `json:"channel"`
		First   string `json:"first_message,omitempty"`
		// Reminders counts the reminders of this channel that named the alert.
		Reminders    int    `json:"reminders"`
		Failure      string `json:"failure,omitempty"`
		NextReminder string `json:"next_reminder,omitempty"`
		NextTry      string `json:"next_try,omitempty"`
	}
	type out struct {
		ID       string `json:"id"`
		Cluster  string `json:"cluster"`
		Kind     string `json:"kind"`
		Severity string `json:"severity"`
		Subject  string `json:"subject,omitempty"`
		Objects  []ref  `json:"objects,omitempty"`
		// LagNow, for an alert of the lag going on: for each group it names that the problem still holds, its slope, the time to
		// empty with the hour, and what coincides with its rise (live, not kept).
		LagNow        []map[string]any `json:"lag_now,omitempty"`
		ObjectsTotal  int              `json:"objects_total"`
		Opened        string           `json:"opened"`
		Closed        string           `json:"closed,omitempty"`
		Gone          string           `json:"gone,omitempty"`
		Status        string           `json:"status"`
		ResolvedAlone bool             `json:"resolved_alone,omitempty"`
		AtWorst       bool             `json:"at_worst,omitempty"`
		ClosedBy      string           `json:"closed_by,omitempty"`
		Taken         *taken           `json:"taken,omitempty"`
		Seen          []seen           `json:"seen,omitempty"`
		Channels      []channel        `json:"channels,omitempty"`
		Object        *alertObjectIn   `json:"object,omitempty"`
		Follows       map[string]any   `json:"follows,omitempty"`
		Silence       map[string]any   `json:"silence,omitempty"`
		Silences      []map[string]any `json:"silences,omitempty"`
		Measures      []map[string]any `json:"measures,omitempty"`
		LinkedTo      *linkedTo        `json:"linked_to,omitempty"`
		LinkedAlerts  []linkedAlert    `json:"linked_alerts,omitempty"`
		RootWindow    *rootWindow      `json:"root_window,omitempty"`
		Link          string           `json:"link"`
	}
	res := make([]out, 0, len(episodes))
	for _, e := range episodes {
		o := out{ID: e.Ref, Cluster: e.Cluster, Kind: e.Kind, Severity: e.Severity, Subject: e.Subject, Opened: x.date(e.Opened), Closed: x.date(e.Closed),
			Status: e.Status, ResolvedAlone: e.ResolvedAlone, AtWorst: e.AtWorst, ClosedBy: e.ClosedBy, ObjectsTotal: e.Total,
			Link: x.link("/c/"+esc(e.Cluster)+"/alerts", url.Values{"a": {fmt.Sprint(e.ID)}})}
		o.Gone = x.date(e.Gone)
		o.Object, o.Silence = e.Object, x.alertDates(e.Silence)
		if e.Follows != nil {
			o.Follows = map[string]any{"root": fmt.Sprintf("a-%d", e.Follows.Episode), "how": e.Follows.How}
		}
		for _, s := range e.Silences {
			o.Silences = append(o.Silences, x.alertDates(s))
		}
		for _, m := range e.Measures {
			o.Measures = append(o.Measures, x.alertDates(m))
		}
		if e.Taken != nil {
			o.Taken = &taken{e.Taken.By, x.date(e.Taken.At), e.Taken.Note}
		}
		for _, s := range e.Seen {
			o.Seen = append(o.Seen, seen{s.User, x.date(s.At)})
		}
		for _, d := range e.Deliveries {
			o.Channels = append(o.Channels, channel{d.Channel, x.date(d.First), d.Reminders, d.Error, x.date(d.NextReminder), x.date(d.NextTry)})
		}
		items := e.Items
		if items == nil && e.Closed != 0 && len(res) < 10 { // the list of the history holds no objects: the detail of the first ones does
			var one alertEpisode
			if err := x.get("/alerts/episodes/"+fmt.Sprint(e.ID), url.Values{"cluster": {e.Cluster}}, &one); err == nil {
				items, o.ObjectsTotal = one.Items, one.Total
			}
		}
		raw := make([]json.RawMessage, 0, len(items))
		for _, name := range items {
			b, _ := json.Marshal(map[string]string{"name": name})
			raw = append(raw, b)
		}
		o.Objects = x.objects(e.Cluster, issue{Kind: e.Kind}, top(raw, 5))
		switch {
		case e.Link != nil:
			o.LinkedTo = &linkedTo{Root: fmt.Sprintf("a-%d", e.Link.RootEpisode), RootKind: e.Link.RootKind, RootSubject: e.Link.RootSubject,
				Touching: fmt.Sprintf("%d of %d", e.Link.Touch, e.Link.Of), NotSentTo: e.Link.Held, GrowthNotSentTo: e.Link.HeldMore, RootHasEnded: e.Link.Ended}
			if e.Link.RootEnded != 0 {
				o.LinkedTo.RootEndedAt = x.date(e.Link.RootEnded)
			}
			if e.Link.RootEpisode == 0 {
				o.LinkedTo.Root = e.Link.Root
			}
		case e.Root != 0:
			o.LinkedTo = &linkedTo{Root: fmt.Sprintf("a-%d", e.Root), Touching: fmt.Sprintf("%d of %d", e.RootTouch, e.RootOf)}
		}
		if ri := e.RootInfo; ri != nil {
			o.RootWindow = &rootWindow{Brokers: ri.Brokers, From: x.date(ri.From), To: x.date(ri.To), Channels: ri.Channels}
		}
		for _, l := range e.Linked {
			la := linkedAlert{Kind: l.Kind, Subject: l.Subject, Touching: fmt.Sprintf("%d of %d", l.Touch, l.Of), NotSentTo: l.Held, Taken: l.Taken}
			if l.Episode != 0 {
				la.ID = fmt.Sprintf("a-%d", l.Episode)
			}
			o.LinkedAlerts = append(o.LinkedAlerts, la)
		}
		for _, l := range e.Lag {
			o.LagNow = append(o.LagNow, l.out(x))
		}
		res = append(res, o)
	}
	ans := map[string]any{"state": state, "now": x.date(x.env.Now.UnixMilli()), "matched": matched,
		"note": "follows: the root alert it follows, a coincidence and not a proof (established: Koncierge linked them; time: opened in the window of a root). summary.causes and summary.cause: the roots that the most alerts follow, the same way. status: not_seen (nobody opened the detail), seen (someone did), taken (someone took charge: the reminders stop), closed. resolved_alone: it ended because its problem went away and nobody took it. closed_by rule_cut: its rule was cut or taken out while it rang (\"rule cut\"): nothing was sent, not even its end, and it was not resolved by itself. " +
			"at_worst: severity and objects_total are the worst of the whole episode, which went on after the date judged, and measures are left out. " +
			"gone: its problem is no longer there since that date and it is closing; matched counts it, summary.open does not. " +
			"linked_to: the root alert that this one coincides with (it does not say that the root causes it) and how many of its objects touch the root; start_not_sent_to: the channels that did not receive its start because the root's covers it. growth_not_sent_to: the channels that had its start, where only its growth is held; root_ended_at: when the root closed. linked_alerts, on a root: the alerts that coincide with it; root_window: the brokers the root concerns, the interval (from, to) in which an alert that opens or grows is linked to it, and the channels where its start was queued. These are coincidences, never causes. " +
			"A reminder repeats the alerts that nobody took until someone does. objects lists five at most (objects_total counts them)."}
	if state != "open" {
		ans["from"], ans["to"] = x.date(from), x.date(to)
		if judged != to {
			ans["judged_at"] = x.date(judged)
		}
	}
	if summary != nil {
		ans["summary"] = x.alertSummary(summary)
	}
	if truncated {
		// To the millisecond: a date cut to the second would skip the openings of that second.
		ans["truncated"] = "more episodes than the history gives at once: matched and the counts of summary (but open and open_severe) are at least"
		ans["next"] = time.UnixMilli(next).In(x.env.Loc).Format(time.RFC3339Nano)
		// To give back with next: the rest is judged where this page was.
		ans["judged_at"] = time.UnixMilli(judged).In(x.env.Loc).Format(time.RFC3339Nano)
	}
	return fit(ans, "items", res), nil
}

type alertObjectIn struct {
	Kind string `json:"kind"`
	Name string `json:"name,omitempty"`
	N    int    `json:"n"`
}

type alertFollowsIn struct {
	Episode int64  `json:"episode"`
	How     string `json:"how"`
}

// alertCauses bounds the roots that a summary names.
const alertCauses = 10

func severityOrder(s string) int {
	switch s {
	case "severe":
		return 0
	case "warn":
		return 1
	}
	return 2
}

// alertDates writes the dates of a silence or of a figure in the time zone of the person.
func (x *exec) alertDates(m map[string]any) map[string]any {
	for _, k := range []string{"from", "until", "at", "end"} {
		if ms, ok := m[k].(float64); ok {
			m[k] = x.date(int64(ms))
		}
	}
	// A certificate measures the date it ends.
	if ms, ok := m["value"].(float64); ok && m["unit"] == "ms" {
		m["value"] = x.date(int64(ms))
		delete(m, "unit")
	}
	return m
}

// alertSummary is the summary of the screen with its dates and its roots named as the items name them.
func (x *exec) alertSummary(s map[string]any) map[string]any {
	root := func(v any) {
		if c, ok := v.(map[string]any); ok {
			if id, ok := c["episode"].(float64); ok {
				c["episode"] = fmt.Sprintf("a-%d", int64(id))
			}
			x.alertDates(c)
		}
	}
	root(s["cause"])
	if causes, ok := s["causes"].([]any); ok {
		for _, c := range causes {
			root(c)
		}
		if len(causes) > alertCauses {
			s["causes"], s["causes_total"] = causes[:alertCauses], len(causes)
		}
	}
	if f, ok := s["frozen"].(map[string]any); ok {
		x.alertDates(f)
	}
	return s
}

// judgeAt leaves out what happened to an episode after to (ms): the API judges its status there.
func (e *alertEpisode) judgeAt(to int64) {
	if e.Closed > to {
		e.Closed, e.ClosedBy = 0, ""
	}
	if e.Taken != nil && e.Taken.At > to {
		e.Taken = nil
	}
	e.Seen = slices.DeleteFunc(e.Seen, func(s alertSeen) bool { return s.At > to })
}

// alertLagIn is what the list of the alerts says of a group of an alert of the lag (clusters/lag_context.go).
type alertLagIn struct {
	Name       string        `json:"name"`
	Trend      string        `json:"trend"`
	NetPct     *float64      `json:"net_pct"`
	Since      int64         `json:"since"`
	DrainMs    int64         `json:"drain_ms"`
	LagContext *lagContextIn `json:"lag_context"`
}

func (l alertLagIn) out(x *exec) map[string]any {
	o := map[string]any{"group": l.Name}
	if l.Trend != "" {
		o["trend"] = l.Trend
	}
	if l.NetPct != nil {
		o["net_pct"] = *l.NetPct
	}
	if l.Trend == "rising" && l.Since > 0 {
		o["rising_since"] = x.date(l.Since)
	}
	if l.DrainMs > 0 {
		o["drain_s"] = l.DrainMs / 1000
	}
	if c := l.LagContext.out(); c != nil {
		o["coincides_with"] = c
	}
	return o
}
