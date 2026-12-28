package assistant

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// operationTools reads the operations that a person declared on a cluster (a rolling restart, patches of the systems, an
// upgrade): which are going on, what the follow-up says unit by unit, the advice, what the operation expects of the alerts.
func operationTools() []*Tool {
	return []*Tool{{
		Name: "operations",
		Description: "The operations declared on a cluster (a rolling restart, patches of the systems, an upgrade of the version): Koncierge does not run them, it follows them. " +
			"Without operation: the operations of the period (programmed, active, ended) with their units counted by state. With operation: its units " +
			"(pending, down, catching_up, checked, worse, marked), the advice at the last capture (over: more units than the parallelism; wait_isr with the time estimated; wait_leaders; " +
			"go with the units that can go on; blocked; done; stale), the check of each unit that came back face to its state before (isr, leaders, config, peers, agents, cluster), " +
			"the alerts the operation expects (nothing is sent for them, only those that hide no risk) and, once it ended, its report. Answers \"can I restart the next one\", " +
			"\"what is in progress\", \"what went wrong in last night's patches\". " +
			"With current: everything that is in progress, as the screen In progress reads it: the operation (else the next programmed one), its forecast, what is under replicated now and its course, " +
			"the restarts seen that nobody declared (seen_open), the works (work: the job of Koncierge, paused ones included with what holds them in blocked, the reassignments started elsewhere, the leaders taken off) and the next operations. It holds when the cluster is out of reach (stale says the captures are old: no time is forecast then). " +
			"The times of a forecast are estimates, earliest says they are the soonest possible, no end_ms means the end is not known. The alert of a unit down for three times its usual stop, ten minutes at least, is no longer held back: forecast.late says what became of it: notified_at (ms) when it was sent (only then say it went out), else alert_at (ms) when it goes out, else released_at (ms) since when it is no longer held back with no sending known; none of the three, say nothing of its sending. held are the alerts held back that lasted long enough to be sent, the count the screen gives. " +
			"A field that is absent is not known, never zero. An answer too large is cut and says so: *_total is the length of a cut list, left_out the fields dropped; the course is summed up (most, latest). " +
			"With job (a job of moves that finished) or seen (the date of the first departure of a consumer group of restarts that nobody declared, from the list): what happened near it, worked out from the history; " +
			"state pending (not worked out yet, due_at says when) or not_computed (not worked out in time: ask again later) are said as they are, never read as \"nothing happened\". Reading only: declaring, ending and marking are clicks of a person.",
		Params: object(nil, map[string]any{
			"cluster":   argCluster,
			"operation": prop("integer", "The number of an operation (from the list); the operations of the period when left out."),
			"current":   prop("boolean", "True: only the operation in progress, or none."),
			"job":       prop("integer", "A job of moves of Koncierge that finished: what happened near it."),
			"seen":      prop("integer", "The date (ms) of the first departure of a consumer group of restarts nobody declared, as the list gives it in seen[].from: what happened near it."),
			"from":      prop("string", "For the list: the period start, RFC 3339 with its offset or a duration before now such as -7d; 7 days before when left out."),
		}),
		run: operationsRead,
	}}
}

// operationPlanTools prepares a declaration, without declaring it: it is added to the plan tools.
func operationPlanTools() []*Tool {
	return []*Tool{{
		Name: "plan_operation",
		Description: "Prepares the declaration of an operation on a cluster (a rolling restart, patches, an upgrade), without declaring it: gives, unit by unit, whether the alert of its loss " +
			"will be expected (nothing sent) or will go out (it puts partitions under their minimum; an expected one goes out too if the unit stays down three times its usual stop, ten minutes at least), the topics whose minimum equals their factor, the state of the cluster and " +
			"the operation whose period it meets, the forecast of the times (an estimate, absent when no usual duration of a stop is known), and the link of the form, filled. Koncierge gives no order and writes nothing to the cluster. Operators only.",
		Params: object([]string{"unit", "brokers", "hours"}, map[string]any{
			"cluster":  argCluster,
			"genre":    enum("What is done: rolling_restart (default), system_patches, version_upgrade.", "rolling_restart", "system_patches", "version_upgrade"),
			"unit":     enum("What is stopped at once.", "broker", "machine", "rack"),
			"brokers":  map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "description": "The brokers of the operation (list_brokers): those of the machines or racks to restart."},
			"parallel": prop("integer", "Units stopped at once: 1 (default), or 2 in the same rack (not for a rack)."),
			"hours":    prop("integer", "Duration of the window, 1 to 12 hours."),
			"start":    prop("string", "When it starts: RFC 3339 with its offset, or a duration after now such as 2h; now when left out."),
			"note":     prop("string", "A note for the team."),
			"version":  prop("string", "For a version_upgrade: the version it goes to, such as 4.0 or 4.0.1."),
		}),
		run: planOperation,
	}}
}

func operationsRead(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	if a.flag("current") {
		var out, live map[string]any
		if err := x.get("/clusters/"+esc(id)+"/operations/current", nil, &out); err != nil {
			return nil, err
		}
		if err := x.get("/clusters/"+esc(id)+"/operations/live", nil, &live); err != nil {
			return nil, err
		}
		maps.Copy(out, live)
		if out["current"] == nil {
			out["note"] = "No operation is in progress (operation, when given, is the next programmed one)."
		}
		sumCourse(out)
		out["link"] = x.link("/c/"+esc(id)+"/operations", nil)
		// The state before and the impact of each unit are the heaviest and the least asked.
		if op, ok := out["operation"].(map[string]any); ok {
			return bounded(out, func() []string { return drop(op, "operation.", "before") }, func() []string { return drop(out, "", "impact", "ahead") }), nil
		}
		return bounded(out, func() []string { return drop(out, "", "impact", "ahead") }), nil
	}
	for _, k := range []string{"job", "seen"} {
		if n, ok := a.num(k); ok {
			var out map[string]any
			if err := x.get("/clusters/"+esc(id)+"/operations/around", url.Values{k: {strconv.FormatInt(int64(n), 10)}}, &out); err != nil {
				return nil, err
			}
			switch out["state"] {
			case "pending":
				out["note"] = "Not worked out yet (due_at says when): nothing is said of what happened near it, which is not \"nothing happened\"."
			case "not_computed":
				out["note"] = "Not worked out in time, ask again later: nothing is said of what happened near it, which is not \"nothing happened\"."
			}
			if m, _ := out["missing"].(bool); m {
				out["note"] = "The history could not be read: what is listed may be incomplete."
			}
			out["link"] = x.link("/c/"+esc(id)+"/operations", nil)
			return out, nil
		}
	}
	if n, ok := a.num("operation"); ok {
		var out map[string]any
		if err := x.get("/clusters/"+esc(id)+"/operations/"+strconv.FormatInt(int64(n), 10), nil, &out); err != nil {
			return nil, err
		}
		out["link"] = x.link("/c/"+esc(id)+"/operations", url.Values{"op": {strconv.FormatInt(int64(n), 10)}})
		// held is the count of the screen; the raw list also holds the alerts too short to have been sent.
		delete(out, "expected")
		sumCourse(out)
		return bounded(out, func() []string { return drop(out, "", "before") }), nil
	}
	from, err := x.when(a, "from")
	if err != nil {
		return nil, err
	}
	if from == 0 {
		from = x.env.Now.Add(-7 * 24 * time.Hour).UnixMilli()
	}
	var out map[string]any
	if err := x.get("/clusters/"+esc(id)+"/operations", url.Values{"from": {strconv.FormatInt(from, 10)}}, &out); err != nil {
		return nil, err
	}
	out["link"] = x.link("/c/"+esc(id)+"/operations", nil)
	// The latest first: what is cut to fit the answer is the oldest.
	latestFirst(out["operations"], "start")
	latestFirst(out["outside"], "from")
	latestFirst(out["seen"], "from")
	return bounded(out), nil
}

// latestFirst sorts a list of the API by one of its dates, the latest first.
func latestFirst(v any, date string) {
	l, _ := v.([]any)
	at := func(e any) float64 {
		m, _ := e.(map[string]any)
		n, _ := m[date].(float64)
		return n
	}
	slices.SortStableFunc(l, func(a, b any) int { return cmp.Compare(at(b), at(a)) })
}

// sumCourse replaces the points of a course, hundreds of them, by the worst of each count and the latest point.
func sumCourse(out map[string]any) {
	c, ok := out["course"].(map[string]any)
	if !ok {
		return
	}
	points, _ := c["points"].([]any)
	delete(c, "points")
	delete(c, "leaders")
	var most [3]float64
	for _, p := range points {
		if v, ok := p.([]any); ok && len(v) == 4 {
			for i := range most {
				n, _ := v[i+1].(float64)
				most[i] = max(most[i], n)
			}
			c["latest"] = v
		}
	}
	if c["latest"] != nil {
		c["most"] = map[string]any{"under_replicated": most[0], "under_min_isr": most[1], "offline": most[2]}
	}
}

// drop deletes the keys present and names them.
func drop(m map[string]any, prefix string, keys ...string) []string {
	var out []string
	for _, k := range keys {
		if _, ok := m[k]; ok {
			delete(m, k)
			out = append(out, prefix+k)
		}
	}
	return out
}

// bounded keeps an answer within the bound of a tool: the spare fields go first, one step at a time and named in left_out, then
// the longest lists are cut.
func bounded(out map[string]any, spare ...func() []string) map[string]any {
	var left []string
	for _, step := range spare {
		if b, err := json.Marshal(out); err != nil || len(b) <= MaxResult-256 {
			break
		}
		if l := step(); len(l) > 0 {
			left = append(left, l...)
			out["left_out"] = left
		}
	}
	return fitLists(out)
}

func planOperation(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	kind := a.str("genre")
	if kind == "" {
		kind = "rolling_restart"
	}
	parallel := 1
	if n, ok := a.num("parallel"); ok {
		parallel = int(n)
	}
	hours, _ := a.num("hours")
	var brokers []int
	if raw, ok := a["brokers"].([]any); ok {
		for _, v := range raw {
			if f, ok := v.(float64); ok {
				brokers = append(brokers, int(f))
			}
		}
	}
	if len(brokers) == 0 {
		return nil, fmt.Errorf("brokers is required: the brokers of the operation")
	}
	body := map[string]any{"kind": kind, "brokers": brokers, "unit": a.str("unit"), "parallel": parallel, "hours": int(hours), "note": a.str("note")}
	if v := a.str("version"); v != "" {
		body["version"] = v
	}
	var start int64
	if s := strings.TrimPrefix(strings.TrimSpace(a.str("start")), "+"); s != "" {
		if d, derr := time.ParseDuration(s); derr == nil && d > 0 {
			start = x.env.Now.Add(d).UnixMilli() // a duration after now
		} else if start, err = x.when(args{"start": s}, "start"); err != nil {
			return nil, err
		}
		body["start"] = start
	}
	var preview json.RawMessage
	if err := x.call("POST", "/clusters/"+esc(id)+"/operations/preview", nil, body, &preview); err != nil {
		return nil, err
	}
	var out map[string]any
	_ = json.Unmarshal(preview, &out)
	q := url.Values{"declare": {"1"}, "kind": {kind}, "unit": {a.str("unit")}, "parallel": {strconv.Itoa(parallel)}, "hours": {strconv.Itoa(int(hours))}}
	ids := make([]string, len(brokers))
	for i, b := range brokers {
		ids[i] = strconv.Itoa(b)
	}
	q.Set("brokers", strings.Join(ids, ","))
	if start > 0 {
		q.Set("start", strconv.FormatInt(start, 10))
	}
	out["link"] = x.link("/c/"+esc(id)+"/operations", q)
	out = bounded(out)
	out["note"] = "Nothing was declared. The link opens the form filled with this declaration and its preview: the person checks and declares it there. Koncierge gives no order and writes nothing to the cluster."
	return out, nil
}
