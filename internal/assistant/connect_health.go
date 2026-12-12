package assistant

import (
	"fmt"
	"math"
	"strings"
)

// connectHealthTools is the tool on the health of a Kafka Connect cluster: read in the background, never from Connect at the call.
func connectHealthTools() []*Tool {
	return []*Tool{{
		Name: "connect_health",
		Description: "The health of the Kafka Connect clusters of a cluster, from Koncierge's last readings (the call asks Connect for nothing): the workers " +
			"(connectors and tasks they hold by state, the leader of their group, what /health said, and why a worker seems unusable when it does: all_failed, " +
			"unhealthy, config_behind, a reason observed and never a cause), the tasks that no worker runs and since when, with the wait that is normal after " +
			"a worker leaves (blocked: that wait is over), the rebalances of the group of the last 24 hours, the temporary log levels not yet put back " +
			"(logger, level, the level before, when it is due, who asked, and what holds the return), the internal topics of Connect (config, offsets, status) with their " +
			"defects, and the risks of the configurations of the connectors (code and numbers, never a setting nor a secret). Something not read (topology, " +
			"stream of the group) is said as not read, never as none. Read-only: the log level is changed from the Connect screen by an operator.",
		Params: object(nil, map[string]any{
			"cluster": argCluster,
			"connect": prop("string", "The Kafka Connect cluster, when the cluster has several."),
		}),
		run: connectHealth,
	}}
}

func connectHealth(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	var r struct {
		Clusters []struct {
			Name       string `json:"name"`
			Reachable  bool   `json:"reachable"`
			State      string `json:"state"`
			At         int64  `json:"at"`
			Unassigned int    `json:"unassigned_tasks"`
			Workers    []struct {
				ID         string         `json:"id"`
				Tasks      map[string]int `json:"tasks"`
				Connectors int            `json:"connectors"`
				Leader     bool           `json:"leader"`
				Health     string         `json:"health"`
				Held       []struct {
					Name     string         `json:"name"`
					Tasks    map[string]int `json:"tasks"`
					Instance bool           `json:"instance"`
				} `json:"held"`
				HeldMore int `json:"held_more"`
				Suspect  *struct {
					Reason string `json:"reason"`
					Cause  string `json:"cause"`
					Tasks  int    `json:"tasks"`
					Since  int64  `json:"since"`
				} `json:"suspect"`
			} `json:"workers"`
			Addresses []struct {
				URL   string `json:"url"`
				State string `json:"state"`
				At    int64  `json:"at"`
			} `json:"addresses"`
			Group *struct {
				Name        string `json:"name"`
				Leader      string `json:"leader"`
				AssignError int    `json:"assign_error"`
				DelayMs     int64  `json:"delay_ms"`
			} `json:"group"`
			GroupAmbiguous  bool  `json:"group_ambiguous"`
			UnassignedSince int64 `json:"unassigned_since"`
			AtLeast         bool  `json:"at_least"`
			DelayMs         int64 `json:"delay_ms"`
			Blocked         bool  `json:"blocked"`
			Rebalances      *struct {
				Read    bool  `json:"read"`
				Last    int64 `json:"last"`
				N24h    int   `json:"n_24h"`
				AtLeast bool  `json:"at_least"`
			} `json:"rebalances"`
			Levels []struct {
				Logger string `json:"logger"`
				Level  string `json:"level"`
				Before string `json:"before"`
				DueMs  int64  `json:"due_ms"`
				Author string `json:"author"`
				State  string `json:"state"`
				Wait   string `json:"wait"`
				Error  string `json:"error"`
				Code   string `json:"failure_code"`
				// Rendered of Total levels are put back (the logger and its descendants).
				Rendered int `json:"rendered"`
				Total    int `json:"total"`
			} `json:"levels"`
			LevelsRead     bool `json:"levels_read"`
			InternalTopics *struct {
				Found    bool   `json:"found"`
				Declared bool   `json:"declared"`
				Reason   string `json:"reason"`
				Items    []any  `json:"items"`
			} `json:"internal_topics"`
		} `json:"clusters"`
		RisksJudged bool `json:"risks_judged"`
		Risks       []struct {
			Connect   string         `json:"connect"`
			Connector string         `json:"connector"`
			Code      string         `json:"code"`
			Values    map[string]any `json:"values"`
		} `json:"risks"`
	}
	if err := x.get("/clusters/"+esc(id)+"/connect-health", nil, &r); err != nil {
		if gap, ok := connectOf.gap(id, err); ok {
			return gap, nil
		}
		return nil, err
	}
	want := strings.TrimSpace(a.str("connect"))
	var out []map[string]any
	for _, c := range r.Clusters {
		if want != "" && c.Name != want {
			continue
		}
		workers := make([]map[string]any, 0, len(c.Workers))
		for _, w := range c.Workers {
			m := map[string]any{"id": w.ID, "connectors": w.Connectors, "tasks": w.Tasks, "leader": w.Leader}
			if w.Health != "" {
				m["health"] = w.Health
			}
			if len(w.Held) > 0 {
				held := make([]map[string]any, 0, len(w.Held))
				for _, h := range w.Held {
					e := map[string]any{"connector": h.Name, "tasks": h.Tasks, "holds_instance": h.Instance}
					held = append(held, e)
				}
				m["connectors_on_it"] = held
				if w.HeldMore > 0 {
					m["connectors_on_it_more"] = w.HeldMore
				}
			}
			if w.Suspect != nil {
				u := map[string]any{"reason": w.Suspect.Reason, "since": x.date(w.Suspect.Since)}
				if w.Suspect.Cause != "" {
					u["cause"] = w.Suspect.Cause // the code every failure of its tasks gives, a lead
				}
				u["tasks"] = w.Suspect.Tasks
				m["seems_unusable"] = u
			}
			workers = append(workers, m)
		}
		o := map[string]any{"connect": c.Name, "reachable": c.Reachable, "reading": c.State, "workers": top(workers, 40), "workers_total": len(workers),
			"unassigned_tasks": c.Unassigned, "normal_wait_minutes": math.Round(float64(c.DelayMs)/6000) / 10, "wait_over": c.Blocked}
		if c.At > 0 {
			o["last_successful_reading"] = x.date(c.At)
		}
		if c.State == "never_read" {
			o["note"] = "Connect has never answered since Koncierge started: the workers and connectors below are not known, not absent."
		}
		if c.UnassignedSince > 0 {
			o["unassigned_since"] = x.date(c.UnassignedSince)
			o["unassigned_since_is_a_lower_bound"] = c.AtLeast
		}
		addrs := make([]map[string]any, 0, len(c.Addresses))
		for _, a := range c.Addresses {
			addrs = append(addrs, map[string]any{"url": a.URL, "health": a.State, "at": x.date(a.At)})
		}
		o["addresses"] = addrs
		switch {
		case c.GroupAmbiguous:
			o["group"] = "two groups could be the one of these workers: none chosen"
		case c.Group != nil:
			o["group"] = map[string]any{"name": c.Group.Name, "leader": c.Group.Leader, "assignment_error": c.Group.AssignError}
		default:
			o["group"] = "not tied to a group of the collection"
		}
		if c.Rebalances != nil {
			if c.Rebalances.Read {
				o["rebalances_24h"] = c.Rebalances.N24h
				o["rebalances_24h_at_least"] = c.Rebalances.AtLeast
				if c.Rebalances.Last > 0 {
					o["last_rebalance"] = x.date(c.Rebalances.Last)
				}
			} else {
				o["rebalances_24h"] = "not read"
			}
		}
		levels := make([]map[string]any, 0, len(c.Levels))
		for _, l := range c.Levels {
			m := map[string]any{"logger": l.Logger, "level": l.Level, "level_before": l.Before, "put_back_at": x.date(l.DueMs), "state": l.State, "put_back": l.Rendered, "to_put_back": l.Total}
			if l.Author != "" { // the route says it to an operator only
				m["by"] = l.Author
			}
			if l.Wait != "" {
				m["held_by"] = l.Wait
			}
			if l.Error != "" {
				m["error"] = l.Error
			}
			if l.Code != "" {
				m["failure_code"] = l.Code
			}
			levels = append(levels, m)
		}
		if c.LevelsRead {
			o["log_levels_not_put_back"] = levels
		} else {
			o["log_levels_not_put_back"] = "not read"
		}
		switch it := c.InternalTopics; {
		case it == nil:
			o["internal_topics"] = "not read yet"
		case !it.Found:
			o["internal_topics"] = map[string]any{"found": false, "reason": it.Reason}
		default:
			o["internal_topics"] = map[string]any{"found": true, "declared": it.Declared, "items": it.Items}
		}
		out = append(out, o)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no Kafka Connect cluster of %s answers to that name: connectors without connector lists them", id)
	}
	type risk struct {
		Connect   string         `json:"connect"`
		Connector string         `json:"connector"`
		Code      string         `json:"code"`
		Values    map[string]any `json:"values,omitempty"`
	}
	var risks []risk
	for _, k := range r.Risks {
		if want == "" || k.Connect == want {
			risks = append(risks, risk{k.Connect, k.Connector, k.Code, k.Values})
		}
	}
	ans := map[string]any{"cluster": id, "connect_clusters": out, "risks_judged": r.RisksJudged, "link": x.link("/c/"+esc(id)+"/connect", nil),
		"note": "From the last readings: nothing is asked of Connect now. Risks only cover what the configurations of the connectors say; a connector not read is not judged. risks_judged false: the topology is not read, so the risks are not judged (an empty list is not none)."}
	return fit(ans, "risks", risks), nil
}
