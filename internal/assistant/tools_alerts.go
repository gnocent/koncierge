package assistant

import (
	"encoding/json"
	"fmt"
	"net/url"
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
				"state open (the default) lists those going on, closed those that ended since the date, all both. " +
				"Answers \"what is on fire\", \"who is on it\", \"what cleared since this morning\". Reading does not note a view, and taking charge of an alert is a click of a person.",
			Params: object(nil, map[string]any{
				"cluster": prop("string", "Id of the cluster (list_clusters); every cluster the person sees when left out."),
				"state":   enum("Which alerts: going on (default), ended, or both.", "open", "closed", "all"),
				"since":   prop("string", "For closed and all: the alerts that were going on after this date, RFC 3339 with its offset or a duration before now such as -24h; 24 hours before when left out."),
				"limit":   argLimit,
			}),
			run: alertList,
		},
		{
			Name: "alert_channels",
			Description: "The channels that carry the notifications of the alerts, as the Alerts page shows them: where each goes (a host or the addresses, never a secret), its least severity " +
				"(it receives the alerts of that severity or more; the requests of approval always arrive), its reminder interval while an alert is not taken, its type, its cap per hour and what the cap kept, the names of its headers (never a value), whether it fails now (since when, " +
				"the class of the reason, how many alerts it did not receive) and the next reminder it will send. Also the public address of Koncierge that the links of the messages start from, " +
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
				"With group, only what concerns that consumer group: the rules that would follow it, the shipped problems about groups and whether the consumer group is in them, and the silences that hold its alerts back. " +
				"Answers \"is this consumer group watched\", \"which rules are on this cluster\", \"is group_emptied on\". Reading only: a rule is written by a super administrator on the Alerts screen, and no tool writes it.",
			Params: object(nil, map[string]any{
				"cluster": prop("string", "Id of the cluster (list_clusters)."),
				"group":   prop("string", "A consumer group: what watches it on this cluster."),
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
	Capped  bool   `json:"capped"`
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
		if r.Coarse {
			out["note"] = "the rule asks for less than the 5 minutes of a slice: it was played at 5 minutes"
		}
		if r.Capped {
			out["capped"] = "the rule is about more than 500 objects: only the 500 closest to the threshold were replayed"
		}
	}
	return out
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

// ruleList reads what watches a cluster, or a group of it.
func ruleList(x *exec, a args) (any, error) {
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
			Name     string    `json:"name"`
			Kind     string    `json:"kind"`
			Metric   string    `json:"metric"`
			Op       string    `json:"op"`
			Value    float64   `json:"value"`
			Unit     string    `json:"unit"`
			For      int64     `json:"for"`
			Severity string    `json:"severity"`
			Match    string    `json:"match"`
			Except   string    `json:"except"`
			Vs       string    `json:"vs"`
			And      []ruleAnd `json:"and"`
			StateNow *struct {
				State   string `json:"state"`
				Objects int    `json:"objects"`
			} `json:"state_now"`
			Replay *replayView `json:"replay"`
			Types  []string    `json:"types"`
			OffIn  []string    `json:"off_in"`
			Floor  float64     `json:"floor"`
		} `json:"items"`
		Environment string `json:"environment"`
		Shipped     []struct {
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
		} `json:"shipped"`
		Coverage *struct {
			Rules []struct {
				Name    string `json:"name"`
				Crossed bool   `json:"crossed"`
			} `json:"rules"`
			Shipped []struct {
				Kind    string `json:"kind"`
				Active  bool   `json:"active"`
				Crossed bool   `json:"crossed"`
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
			m["state"] = it.StateNow.State
			m["objects_in"] = it.StateNow.Objects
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
			thresholds = append(thresholds, t)
			continue
		}
		opened := 0
		for _, n := range s.Days {
			opened += n
		}
		m := map[string]any{"kind": s.Kind, "family": s.Family, "followed_here": s.Active, "state": s.State, "opened_in_15_days": opened}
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
		shipped = append(shipped, m)
	}
	out := map[string]any{"cluster": id, "environment": list.Environment, "rules": rules,
		"link": x.link("/alerts", url.Values{"view": {"rules"}, "cluster": {id}})}
	if group == "" {
		out["shipped"] = shipped
		out["shipped_thresholds"] = thresholds
		out["note"] = "shipped: the problems that Koncierge recognises by itself; cut_in lists the environments where one opens no alert (it stays on the home screen). shipped_thresholds: the three thresholds that Koncierge brings (value and duration are set in alerts.shipped); measured_on_brokers says how many brokers give what they are worked out from. Rules are written by a super administrator in the settings."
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
		kinds = append(kinds, map[string]any{"kind": s.Kind, "followed_here": s.Active, "names_the_group_now": s.Crossed})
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
		MinDurationMs   int64  `json:"min_duration_ms"`
		PublicURL       string `json:"public_url"`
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
	type failing struct {
		Since      string `json:"since"`
		Reason     string `json:"reason"`
		NotReached int    `json:"alerts_not_received"`
	}
	type capped struct {
		Alerts int    `json:"alerts"`
		Until  string `json:"until"`
	}
	type channel struct {
		Channel       string       `json:"channel"`
		Kind          string       `json:"kind"`
		Team          string       `json:"team,omitempty"`
		Destination   string       `json:"destination"`
		MinSeverity   string       `json:"min_severity"`
		ReminderEvery string       `json:"reminder_every"`
		NextReminder  string       `json:"next_reminder,omitempty"`
		Type          string       `json:"type,omitempty"`
		MaxPerHour    int          `json:"max_per_hour"`
		HeaderNames   []string     `json:"header_names,omitempty"`
		Capped        *capped      `json:"capped,omitempty"`
		Failing       *failing     `json:"failing,omitempty"`
		Days          []channelDay `json:"days"`
	}
	res := make([]channel, 0, len(list.ChannelSettings))
	for _, c := range list.ChannelSettings {
		o := channel{Channel: c.Channel, Kind: c.Kind, Team: c.Team, Destination: c.Destination, MinSeverity: c.MinSeverity,
			ReminderEvery: "none", NextReminder: x.date(next[c.Channel]), Type: c.Type, MaxPerHour: c.MaxPerHour, HeaderNames: c.HeaderNames, Days: c.Days}
		if c.Capped != nil {
			o.Capped = &capped{c.Capped.N, x.date(c.Capped.Until)}
		}
		if c.ReminderMs > 0 {
			o.ReminderEvery = (time.Duration(c.ReminderMs) * time.Millisecond).String()
		}
		if c.Failing != nil {
			o.Failing = &failing{x.date(c.Failing.Since), c.Failing.Reason, c.Failing.NotReached}
		}
		res = append(res, o)
	}
	return map[string]any{"now": x.date(x.env.Now.UnixMilli()), "public_url": list.PublicURL, "min_duration": (time.Duration(list.MinDurationMs) * time.Millisecond).String(),
		"channels": res,
		"note": "min_severity: info (all), warn or severe; it holds back the alerts and the rules of events, never a request of approval. reminder_every: one message per channel and cluster " +
			"that lists the alerts nobody took, until they are taken; none sends no reminder. public_url empty: the messages carry no link."}, nil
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
	Status        string           `json:"status"`
	ResolvedAlone bool             `json:"resolved_alone"`
	Taken         *struct {
		By   string `json:"by"`
		At   int64  `json:"at"`
		Note string `json:"note"`
	} `json:"taken"`
	Seen []struct {
		User string `json:"user"`
		At   int64  `json:"at"`
	} `json:"seen"`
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
	var from, to int64
	if state == "open" {
		q := url.Values{}
		if cluster != "" {
			q.Set("cluster", cluster)
		}
		var list struct {
			Items []struct {
				Kind    string        `json:"kind"`
				Subject string        `json:"subject"`
				Items   []string      `json:"items"`
				Total   int           `json:"total"`
				Episode *alertEpisode `json:"episode"`
				// Lag: what the live problem says of each group of an alert of the lag.
				Lag      []alertLagIn     `json:"lag"`
				Link     *alertLinkIn     `json:"link"`
				Linked   []alertLinkedIn  `json:"linked"`
				RootInfo *alertRootInfoIn `json:"root_info"`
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
			episodes = append(episodes, e)
		}
	} else {
		to = x.env.Now.UnixMilli()
		from = to - 24*3600*1000
		if ms, err := x.when(a, "since"); err != nil {
			return nil, err
		} else if ms > 0 {
			from = ms
		}
		q := url.Values{"from": {fmt.Sprint(from)}, "to": {fmt.Sprint(to)}}
		if cluster != "" {
			q.Set("cluster", cluster)
		}
		var page struct {
			Episodes  []alertEpisode `json:"episodes"`
			Truncated bool           `json:"truncated"`
		}
		if err := x.get("/alerts/history", q, &page); err != nil {
			return nil, err
		}
		for _, e := range page.Episodes {
			if state == "all" || e.Closed != 0 {
				episodes = append(episodes, e)
			}
		}
	}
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
		Status        string           `json:"status"`
		ResolvedAlone bool             `json:"resolved_alone,omitempty"`
		ClosedBy      string           `json:"closed_by,omitempty"`
		Taken         *taken           `json:"taken,omitempty"`
		Seen          []seen           `json:"seen,omitempty"`
		Channels      []channel        `json:"channels,omitempty"`
		LinkedTo      *linkedTo        `json:"linked_to,omitempty"`
		LinkedAlerts  []linkedAlert    `json:"linked_alerts,omitempty"`
		RootWindow    *rootWindow      `json:"root_window,omitempty"`
		Link          string           `json:"link"`
	}
	res := make([]out, 0, len(episodes))
	for _, e := range episodes {
		o := out{ID: e.Ref, Cluster: e.Cluster, Kind: e.Kind, Severity: e.Severity, Subject: e.Subject, Opened: x.date(e.Opened), Closed: x.date(e.Closed),
			Status: e.Status, ResolvedAlone: e.ResolvedAlone, ClosedBy: e.ClosedBy, ObjectsTotal: e.Total,
			Link: x.link("/c/"+esc(e.Cluster)+"/alerts", url.Values{"a": {fmt.Sprint(e.ID)}})}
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
	ans := map[string]any{"state": state, "now": x.date(x.env.Now.UnixMilli()), "matched": matched, "items": res,
		"note": "status: not_seen (nobody opened the detail), seen (someone did), taken (someone took charge: the reminders stop), closed. resolved_alone: it ended because its problem went away and nobody took it. closed_by rule_cut: its rule was cut or taken out while it rang (\"rule cut\"): nothing was sent, not even its end, and it was not resolved by itself. " +
			"linked_to: the root alert that this one coincides with (it does not say that the root causes it) and how many of its objects touch the root; start_not_sent_to: the channels that did not receive its start because the root's covers it. growth_not_sent_to: the channels that had its start, where only its growth is held; root_ended_at: when the root closed. linked_alerts, on a root: the alerts that coincide with it; root_window: the brokers the root concerns, the interval (from, to) in which an alert that opens or grows is linked to it, and the channels where its start was queued. These are coincidences, never causes. " +
			"A reminder repeats the alerts that nobody took until someone does. objects lists five at most (objects_total counts them)."}
	if state != "open" {
		ans["from"], ans["to"] = x.date(from), x.date(to)
	}
	return ans, nil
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
