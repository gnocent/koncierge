package assistant

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// connectHistoryTools are the tools on the history of a connector of Kafka Connect: not offered to the comments on the alerts either (see New).
func connectHistoryTools() []*Tool {
	return []*Tool{{
		Name: "connector_history",
		Description: "The history of one connector of Kafka Connect, as Koncierge made it by reading Connect every 30 seconds (Connect keeps none): each failure " +
			"with the start of its trace, each restart with who did it (by: koncierge, with the person in actor; outside: nothing of Koncierge explains it; " +
			"none_seen: it ran again with no gesture of Koncierge, nobody is named; koncierge_unsure: a write of Koncierge whose answer was lost, which " +
			"Connect may have applied; unknown: the audit trail could not be read) and how it ended " +
			"(held: nothing failed in the 30 minutes after; relapse: the first failure after it; observing; gesture_failed: Connect refused it; gesture_lost: no answer), the changes of its configuration (the names " +
			"of the keys, a masked key said as such, never a value), of its state (pause, stop, worker moved) and its creation or removal. " +
			"failures_in_window counts the failures between from and to, the window asked (7 days by default), and not 7 days whatever the window. " +
			"observed_since is when Koncierge first read the connector, journal_from and complete_since say from when the history is complete: before, nothing " +
			"is known, and after journal_from only failures were written. A correlation is not a cause: a failure after a change of configuration is told " +
			"as what it is, one after the other. Never gives a value of the configuration, a whole trace or a message. audit_id (the entry of the audit trail) " +
			"is given to an operator only. With recurrence: the habits of its failures over 13 weeks (day of the week and hour in the server's zone, how many failures and in how many different weeks, the newest dates), said to be a habit from 3 different weeks; a cause is not given.",
		Params: object([]string{"connector"}, map[string]any{
			"cluster":   argCluster,
			"connector": prop("string", "The connector, by its exact name."),
			"connect":   prop("string", "The Kafka Connect cluster, when the cluster has several."),
			"since":     prop("string", "Start, RFC 3339 with its offset or a duration before now such as -72h; 7 days before by default, 15 at most."),
			"kinds": map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": []string{"failures", "restarts", "configuration", "state", "lifecycle", "gaps"}},
				"description": "Only these lines: failures, restarts (gestures and returns to running), configuration, state, lifecycle (creation, removal), gaps (Connect did not answer)."},
			"recurrence": prop("boolean", "Also give the recurrence of its failures over the last 13 weeks (whatever since says): the most recurrent hours by day of the week, from the journal, with the weeks they come back in."),
			"limit":      argLimit,
		}),
		run: connectorHistory,
	}}
}

// kindOfType says which kind a type of line of the history is of.
func kindOfType(typ string) string {
	switch typ {
	case "connector.failed":
		return "failures"
	case "connector.recovered", "connector.restart", "task.restart":
		return "restarts"
	case "connector.config_changed", "connector.config":
		return "configuration"
	case "connector.state_changed", "connector.pause", "connector.resume", "connector.stop":
		return "state"
	case "connector.created", "connector.deleted", "connector.create", "connector.delete":
		return "lifecycle"
	}
	return typ
}

func connectorHistory(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(a.str("connector"))
	if name == "" {
		return nil, fmt.Errorf("connector is required")
	}
	connectName := strings.TrimSpace(a.str("connect"))
	if connectName == "" {
		var r connectList
		if err := x.get("/clusters/"+esc(id)+"/connect", url.Values{"q": {name}, "limit": {"1000"}}, &r); err != nil {
			if gap, ok := connectOf.gap(id, err); ok {
				return gap, nil
			}
			return nil, err
		}
		var within []string
		for _, it := range r.Items {
			if it.Name == name {
				within = append(within, it.Connect)
			}
		}
		if len(within) != 1 {
			if len(within) == 0 && len(r.Clusters) == 1 {
				connectName = r.Clusters[0].Name // a connector that is gone has a history: the only Connect cluster is meant
			} else {
				return nil, fmt.Errorf("give connect: the connector is not in exactly one Kafka Connect cluster of %s", id)
			}
		} else {
			connectName = within[0]
		}
	}
	to := x.env.Now.UnixMilli()
	from, err := x.when(a, "since")
	if err != nil {
		return nil, err
	}
	if from == 0 {
		from = to - 7*24*3600*1000
	}
	var h struct {
		From          int64 `json:"from"`
		To            int64 `json:"to"`
		AuditReadable bool  `json:"audit_readable"`
		Items         []struct {
			Kind    string         `json:"kind"`
			Type    string         `json:"type"`
			At      int64          `json:"at"`
			ReadLo  int64          `json:"read_lo"`
			Task    *int           `json:"task"`
			By      string         `json:"by"`
			Actor   string         `json:"actor"`
			AuditID int64          `json:"audit_id"`
			Action  string         `json:"action"`
			Failed  bool           `json:"failed"`
			Result  map[string]any `json:"result"`
			Details map[string]any `json:"details"`
		} `json:"items"`
		Gaps []struct {
			From, To   int64
			DurationMs int64  `json:"duration_ms"`
			Reason     string `json:"reason"`
		} `json:"gaps"`
		JournalFrom   int64 `json:"journal_from"`
		CompleteFrom  int64 `json:"complete_from"`
		ObservedSince int64 `json:"observed_since"`
		Truncated     bool  `json:"truncated"`
	}
	q := url.Values{"from": {strconv.FormatInt(from, 10)}, "to": {strconv.FormatInt(to, 10)}}
	if err := x.get("/clusters/"+esc(id)+"/connect/"+esc(connectName)+"/"+esc(name)+"/history", q, &h); err != nil {
		if gap, ok := connectOf.gap(id, err); ok {
			return gap, nil
		}
		return nil, hint(err, "connectors without connector lists the connectors")
	}
	kinds := strs(a, "kinds")
	wanted := func(kind string) bool { return len(kinds) == 0 || slices.Contains(kinds, kind) }
	type line struct {
		At      string   `json:"at"`
		Type    string   `json:"type"`
		Task    *int     `json:"task,omitempty"`
		By      string   `json:"by,omitempty"`
		Actor   string   `json:"actor,omitempty"`
		AuditID int64    `json:"audit_id,omitempty"`
		Result  string   `json:"result,omitempty"`
		State   string   `json:"state_after,omitempty"`
		Moved   any      `json:"moved,omitempty"`
		Keys    []string `json:"keys_changed,omitempty"`
		Masked  []string `json:"keys_masked,omitempty"`
		Added   any      `json:"keys_added,omitempty"`
		Removed any      `json:"keys_removed,omitempty"`
		Trace   string   `json:"trace_start,omitempty"`
		Failed  bool     `json:"gesture_failed,omitempty"`
		Since   string   `json:"after_previous_reading,omitempty"`
	}
	failures := 0 // all the failures of the window, whatever kinds are asked
	var lines []line
	for _, it := range h.Items {
		if it.Type == "connector.failed" && it.At >= h.From && it.At <= h.To {
			failures++
		}
		if !wanted(kindOfType(it.Type)) {
			continue
		}
		l := line{At: x.date(it.At), Type: it.Type, Task: it.Task, By: it.By, Actor: it.Actor, AuditID: it.AuditID, Failed: it.Failed}
		if it.Kind == "gesture" {
			l.Type = "gesture " + it.Action
		}
		if it.Result != nil {
			l.Result, _ = it.Result["kind"].(string)
			if ms, ok := it.Result["after_ms"].(float64); ok && ms > 0 {
				l.Result += " after " + (time.Duration(ms) * time.Millisecond).Round(time.Second).String()
			}
		}
		d := it.Details
		if after, ok := d["after"].(map[string]any); ok {
			l.State, _ = after["state"].(string)
		}
		l.Moved = d["moved"]
		if tr, ok := d["trace"].(string); ok {
			l.Trace = clip(tr, 300)
		}
		if ch, ok := d["changed"].([]any); ok {
			for _, c := range ch {
				m, _ := c.(map[string]any)
				key, _ := m["key"].(string)
				if masked, _ := m["masked"].(bool); masked {
					l.Masked = append(l.Masked, key)
				} else {
					l.Keys = append(l.Keys, key)
				}
			}
		}
		l.Added, l.Removed = d["added"], d["removed"]
		lines = append(lines, l)
	}
	max := a.limit(30, 60)
	total := len(lines)
	if len(lines) > max {
		lines = lines[:max]
	}
	ans := map[string]any{
		"cluster": id, "connect": connectName, "connector": name, "from": x.date(h.From), "to": x.date(h.To), "failures_in_window": failures,
		"events": lines, "events_total": total, "audit_trail_readable": h.AuditReadable,
		"link": x.link("/c/"+esc(id)+"/connect/"+esc(connectName)+"/"+esc(name), url.Values{"view": {"history"}}),
	}
	if h.ObservedSince > 0 {
		ans["observed_since"] = x.date(h.ObservedSince)
	}
	if h.JournalFrom > 0 {
		ans["journal_from"] = x.date(h.JournalFrom)
	}
	if h.CompleteFrom > 0 {
		ans["complete_since"] = x.date(h.CompleteFrom)
	}
	if len(h.Gaps) > 0 && wanted("gaps") {
		type gap struct {
			From, To string
			Duration string `json:"duration"`
			Reason   string `json:"reason"`
		}
		var gs []gap
		for _, g := range h.Gaps {
			gs = append(gs, gap{x.date(g.From), x.date(g.To), (time.Duration(g.DurationMs) * time.Millisecond).Round(time.Second).String(), g.Reason})
		}
		ans["gaps"] = gs
	}
	notes := []string{"Connect keeps no history: this one is made from Koncierge's readings. Before journal_from nothing is known; between journal_from and complete_since only failures and their end were written."}
	if h.Truncated {
		notes = append(notes, "The window holds more than 5,000 events: the oldest are not here.")
	}
	if !h.AuditReadable {
		notes = append(notes, "The audit trail could not be read: a change said outside may be a gesture of Koncierge.")
	}
	ans["note"] = strings.Join(notes, " ")
	if a.flag("recurrence") {
		ans["recurrence"] = x.recurrenceOf(id, connectName, name)
	}
	return fit(ans, "events", lines), nil
}

// recurrenceOf tells the map of recurrences of a connector, short: the cells with the most failures. A reading that fails is said, not hidden.
func (x *exec) recurrenceOf(id, connectName, name string) map[string]any {
	var r struct {
		Weeks int   `json:"weeks"`
		From  int64 `json:"from"`
		To    int64 `json:"to"`
		Cells []struct {
			Day   int     `json:"day"`
			Hour  int     `json:"hour"`
			N     int     `json:"n"`
			Weeks int     `json:"weeks"`
			At    []int64 `json:"at"`
			More  int     `json:"more"`
		} `json:"cells"`
		KeptDays    int   `json:"kept_days"`
		JournalFrom int64 `json:"journal_from"`
		Dates       []struct {
			N int `json:"n"`
		} `json:"dates"`
		Strongest *struct {
			Day  int `json:"day"`
			Hour int `json:"hour"`
		} `json:"strongest"`
		Zone      string `json:"zone"`
		Truncated bool   `json:"truncated"`
		Gaps      []struct {
			From, To int64
		} `json:"gaps"`
	}
	if err := x.get("/clusters/"+esc(id)+"/connect/"+esc(connectName)+"/"+esc(name)+"/recurrence", nil, &r); err != nil {
		return map[string]any{"problem": "The recurrence could not be read: " + clip(err.Error(), 200)}
	}
	days := []string{"", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"}
	type cell struct {
		Day      string   `json:"day"`
		Hour     int      `json:"hour"`
		Failures int      `json:"failures"`
		Weeks    int      `json:"different_weeks"`
		Newest   []string `json:"newest"`
		More     int      `json:"older_not_listed,omitempty"`
	}
	cs := make([]cell, 0, len(r.Cells))
	for _, c := range r.Cells {
		l := cell{Day: days[min(max(c.Day, 0), 7)], Hour: c.Hour, Failures: c.N, Weeks: c.Weeks, More: c.More}
		for _, at := range top(c.At, 3) {
			l.Newest = append(l.Newest, x.date(at))
		}
		cs = append(cs, l)
	}
	slices.SortStableFunc(cs, func(a, b cell) int { return b.Failures - a.Failures })
	out := map[string]any{"weeks": r.Weeks, "from": x.date(r.From), "to": x.date(r.To), "zone": r.Zone, "journal_kept_days": r.KeptDays,
		"cells_with_failures": len(cs), "top_cells": top(cs, 5), "periods_without_reading": len(r.Gaps)}
	out["dates_with_failures"] = len(r.Dates)
	if r.JournalFrom > 0 {
		out["journal_from"] = x.date(r.JournalFrom)
	}
	if r.Strongest != nil {
		out["habit"] = fmt.Sprintf("%s around %d h (the cell comes back in 3 different weeks or more)", days[min(max(r.Strongest.Day, 0), 7)], r.Strongest.Hour)
	}
	notes := "From the journal alone, never from Connect. A period without reading is not a period without failure, and the map says when, not why."
	if r.KeptDays < 91 {
		notes += fmt.Sprintf(" The journal covers %d days: not yet 13 weeks.", r.KeptDays)
	}
	if r.Truncated {
		notes += " More than 5,000 failures: the oldest are not counted."
	}
	out["note"] = notes
	return out
}
