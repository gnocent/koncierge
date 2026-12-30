package assistant

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// auditTools is the tool on the journal of audit: who did what, on what, when.
func auditTools() []*Tool {
	return []*Tool{{
		Name: "audit",
		Description: "The journal of audit, newest first: who did what, on which object, when, on the clusters the person operates. " +
			"Each line has a nature (gesture: what Koncierge did, by a person; read: a reading of messages or a call of an assistant tool; denied: refused by Koncierge or by Kafka; " +
			"change: what the collection saw change on a cluster, whose author Kafka does not say), a family (topics, groups, acl, connect, schemas, messages, moves, approvals, platform), " +
			"the date, the cluster, the author, who asked and who approved when there was an approval, the way in (interface, assistant, platform access, personal token), the code of the action, " +
			"the object and a link, the values before and after for a gesture and, for a change that Koncierge made, the gesture that explains it (a correlation of object, kind and dates, " +
			"never a proof; a change with none is by an author unknown). A change of replicas (a reassignment of a partition) says explained_by_job: the job of moves of Koncierge that sent that partition while it ran, with its kind, target and author, tied by correlation; with none, it is outside Koncierge (Kafka does not say who). The content of messages is never given: a reading says the topic, the partitions, how many messages and the offsets, nothing of the messages nor of the filters typed. " +
			"With actor \"me\", the actions of the person who asks (and the decisions taken on their requests), whatever their role. " +
			"With by (actor or object, one cluster, operators): instead of lines, the rows of the gestures of the period, each with its counts (failed and unsure apart: unsure is a failed gesture that Kafka did not answer, to check on the cluster before it is done again) and first gestures, under the same filters. " +
			"With entry (the number of a line, one cluster, operators): that gesture, its result, the values before and after, the events that answer it (effects absent: not read yet) and the alerts it closed. " +
			"With normal: true, what the screen Audit says instead of lines: the rows by account (or object, or cluster with by), each with its usual hours of the weekdays and weekends when known, what lies outside them (off), the connections, the rights given and the unusual moment; over every cluster the person operates, 30 days at the most, without addresses; with actor \"me\", those of the person alone. " +
			"In the rows and an entry, an entry of leaders says in leaders whether it was a balance or away (a removal from brokers); absent: the preferred ones. " +
			"A search of a text that used its budget says so (stopped, with the date reached and the cursor to go on).",
		Params: object(nil, map[string]any{
			"cluster": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Only these clusters (list_clusters); all the clusters the person operates when left out."},
			"nature":  enum("Only this nature; all when left out.", "all", "actions", "reads", "changes", "denied"),
			"family":  map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": []string{"topics", "groups", "acl", "connect", "schemas", "messages", "moves", "approvals", "platform"}}, "description": "Only these families."},
			"actor":   prop("string", "An account name; \"me\" for the person who asks; \"unknown\" for the changes that no gesture of Koncierge explains."),
			"object":  prop("string", "Only this object: a topic (with its partitions), a consumer group, a connector, a subject."),
			"text":    prop("string", "Only the lines that contain this (author, action, object, details), whatever the case."),
			"since":   prop("string", "Start, RFC 3339 with its offset or a duration before now such as -24h; 24 hours before to when left out."),
			"until":   prop("string", "End; now when left out."),
			"by":      enum("Rows of gestures by account or by object instead of lines; give one cluster. With normal, the axis of the rows, cluster included, over every cluster.", "actor", "object", "cluster"),
			"normal":  prop("boolean", "What the screen Audit says: who usually does what and when, and what is unusual."),
			"entry":   prop("integer", "The number of one gesture of the journal, to read what it changed; give one cluster."),
			"limit":   argLimit,
			"cursor":  prop("string", "To go on: the cursor of the previous answer."),
			"summary": prop("boolean", "Counts instead of lines: by nature, family, author and cluster, the retention of the journal and of the changes of each cluster. At most the last 30 days (a longer period is cut and the answer says so); a text counts nothing."),
		}),
		run: auditTool,
	}}
}

// auditCursor is what "cursor" carries: the two cursors of the page, the gestures' (before) and the changes' (cbefore).
type auditCursor struct {
	Before  int64  `json:"b,omitempty"`
	CBefore string `json:"c,omitempty"`
}

// oneCluster is the cluster of a reading that takes one.
func oneCluster(x *exec, a args) (string, error) {
	list := strs(a, "cluster")
	if len(list) != 1 {
		return "", fmt.Errorf("with by or entry, give one cluster")
	}
	return x.cluster(args{"cluster": list[0]})
}

func auditTool(x *exec, a args) (any, error) {
	if n, ok := a.num("entry"); ok {
		id, err := oneCluster(x, a)
		if err != nil {
			return nil, err
		}
		return gestureRead(x, id, int64(n))
	}
	since, err := x.when(a, "since")
	if err != nil {
		return nil, err
	}
	until, err := x.when(a, "until")
	if err != nil {
		return nil, err
	}
	if until == 0 {
		until = x.env.Now.UnixMilli()
	}
	if since == 0 {
		since = until - 24*3600*1000
	}
	if a.flag("summary") {
		return auditSummaryTool(x, a, since, until)
	}
	limit := a.limit(20, 50)
	q := url.Values{"from": {fmt.Sprint(since)}, "to": {fmt.Sprint(until)}, "limit": {fmt.Sprint(limit)}}
	for _, c := range strs(a, "cluster") {
		q.Add("cluster", c)
	}
	for _, k := range strs(a, "family") {
		q.Add("kind", k)
	}
	if o := a.str("object"); o != "" {
		q.Set("object", o)
	}
	if s := a.str("text"); s != "" {
		q.Set("q", s)
	}
	nature := a.str("nature")
	if nature != "" {
		q.Set("show", nature)
	}
	var cur auditCursor
	if c := a.str("cursor"); c != "" {
		if json.Unmarshal([]byte(c), &cur) != nil {
			return nil, fmt.Errorf("cursor is not one of the cursors this tool gave")
		}
		if cur.Before > 0 {
			q.Set("before", fmt.Sprint(cur.Before))
		}
		if cur.CBefore != "" {
			q.Set("cbefore", cur.CBefore)
		}
	}
	if by := a.str("by"); by != "" && !a.flag("normal") {
		id, err := oneCluster(x, a)
		if err != nil {
			return nil, err
		}
		if actor := a.str("actor"); actor == "me" {
			q.Set("actor", x.env.User.Name)
		} else if actor != "" {
			q.Set("actor", actor)
		}
		return gestureRows(x, id, by, q)
	}
	path := "/audit"
	switch actor := a.str("actor"); actor {
	case "me":
		path = "/audit/mine"
	case "unknown":
		q.Set("actor", "unknown")
		q.Set("changes", "1")
	case "":
		if nature == "" || nature == "all" || nature == "changes" {
			q.Set("changes", "1")
		}
	default:
		q.Set("actor", actor)
	}
	if a.flag("normal") {
		if nature == "changes" || a.str("actor") == "unknown" {
			return nil, fmt.Errorf("normal reads no change: leave out normal to read the changes, those made outside Koncierge included")
		}
		return auditNormal(x, a, q, path == "/audit/mine")
	}
	var items []auditItem
	if err := x.get(path, q, &items); err != nil {
		return nil, err
	}
	res := make([]map[string]any, 0, len(items))
	var stopped map[string]any
	next := auditCursor{Before: cur.Before, CBefore: cur.CBefore}
	for _, it := range items {
		if it.Action == "scan.stopped" {
			var d struct {
				Before    int64  `json:"before"`
				CBefore   string `json:"cbefore"`
				ScannedTo int64  `json:"scanned_to"`
			}
			json.Unmarshal(it.Details, &d)
			next = auditCursor{Before: d.Before, CBefore: d.CBefore}
			stopped = map[string]any{"stopped": true, "searched_until": x.date(d.ScannedTo),
				"note": "The search used its budget before it found a whole page: go on with the cursor, or narrow the period."}
			continue
		}
		if it.ChangeID != "" {
			next.CBefore = it.Cursor
		} else {
			next.Before = it.ID
		}
		res = append(res, x.auditLine(it))
	}
	ans := map[string]any{"items": res, "from": x.date(since), "to": x.date(until)}
	for k, v := range stopped {
		ans[k] = v
	}
	if len(items) >= limit || stopped != nil {
		b, _ := json.Marshal(next)
		ans["cursor"] = string(b)
	}
	return ans, nil
}

type auditItem struct {
	ID       int64           `json:"id"`
	Ts       int64           `json:"ts"`
	Actor    string          `json:"actor"`
	Action   string          `json:"action"`
	Target   string          `json:"target"`
	Details  json.RawMessage `json:"details"`
	Nature   string          `json:"nature"`
	Family   string          `json:"family"`
	ChangeID string          `json:"change_id"`
	Cursor   string          `json:"cursor"`
	Gesture  int64           `json:"gesture"`
	// Job is the job of moves of Koncierge that moved the partition (a change of replicas), with its kind, its target and its author.
	Job       int64  `json:"job"`
	JobKind   string `json:"job_kind"`
	JobTarget string `json:"job_target"`
	JobActor  string `json:"job_actor"`
}

// auditLine is one line of the journal for the assistant: what the person is told, without the content of messages nor the filters
// typed to read them.
func (x *exec) auditLine(it auditItem) map[string]any {
	var d map[string]any
	json.Unmarshal(it.Details, &d)
	cluster, object, _ := strings.Cut(it.Target, "/")
	if !strings.Contains(it.Target, "/") {
		cluster, object = "", it.Target
	}
	out := map[string]any{"nature": it.Nature, "date": x.date(it.Ts), "action": it.Action}
	if it.Family != "" {
		out["family"] = it.Family
	}
	if cluster != "" {
		out["cluster"] = cluster
	}
	if object != "" {
		out["object"] = object
	}
	if it.Actor != "" {
		out["actor"] = it.Actor
	}
	for _, k := range []string{"requested_by", "approved_by", "reason"} {
		if v, ok := d[k].(string); ok && v != "" {
			out[k] = v
		}
	}
	switch {
	case d["platform"] != nil:
		out["way"], out["platform_access"] = "platform", d["platform"]
	case d["token"] != nil:
		out["way"], out["token"] = "assistant", d["token"]
	case d["via"] == "assistant" || d["via"] == "mcp" || d["via"] == "panel" || it.Action == "assistant.tool":
		out["way"] = "assistant"
	default:
		out["way"] = "interface"
	}
	if t, ok := d["tool"]; ok {
		out["tool"] = t
	}
	switch it.Nature {
	case "read":
		if strings.HasPrefix(it.Action, "messages.") {
			// How much was read, never what: the filters typed (key, value) and the messages stay out.
			for _, k := range []string{"read", "from", "next", "partition"} {
				if v, ok := d[k]; ok {
					out[k] = v
				}
			}
		}
	case "change":
		switch {
		case it.Gesture > 0:
			out["explained_by_gesture"] = it.Gesture
			out["note"] = "tied by object, kind and dates: a correlation to check"
		case it.Job > 0:
			out["explained_by_job"] = map[string]any{"job": it.Job, "kind": it.JobKind, "target": it.JobTarget, "by": it.JobActor,
				"link": x.link("/c/"+esc(cluster)+"/moves", url.Values{"job": {fmt.Sprint(it.Job)}})}
			out["note"] = "tied because the job sent this partition while it ran: a correlation to check, not a proof"
		case it.Action == "change.replicas_changed":
			out["author"] = "outside Koncierge"
			out["note"] = "no job of Koncierge was moving this partition; Kafka does not say who"
		default:
			out["author"] = "unknown"
		}
	default:
		for _, k := range []string{"before", "after", "state", "error"} {
			if v, ok := d[k]; ok {
				out[k] = v
			}
		}
	}
	if it.ChangeID != "" {
		out["change_id"] = it.ChangeID
		out["link"] = x.link("/audit", url.Values{"cluster": {cluster}, "object": {strings.SplitN(object, "/", 2)[0]}, "show": {"changes"}})
	} else if cluster != "" && it.ID > 0 {
		out["entry"] = it.ID
		out["link"] = x.link("/c/"+esc(cluster)+"/journal", url.Values{"entry": {fmt.Sprint(it.ID)}})
	}
	return out
}

// auditSummaryTool is the summary of the journal (summary: true): the counts that the same filters would list, and the retention.
func auditSummaryTool(x *exec, a args, since, until int64) (any, error) {
	q := url.Values{"from": {fmt.Sprint(since)}, "to": {fmt.Sprint(until)}}
	for _, c := range strs(a, "cluster") {
		q.Add("cluster", c)
	}
	for _, k := range strs(a, "family") {
		q.Add("kind", k)
	}
	if o := a.str("object"); o != "" {
		q.Set("object", o)
	}
	if s := a.str("text"); s != "" {
		q.Set("q", s)
	}
	nature := a.str("nature")
	if nature != "" {
		q.Set("show", nature)
	}
	switch actor := a.str("actor"); actor {
	case "me":
		q.Set("mine", "1")
	case "unknown":
		q.Set("actor", "unknown")
		q.Set("changes", "1")
	case "":
		if nature == "" || nature == "all" || nature == "changes" {
			q.Set("changes", "1")
		}
	default:
		q.Set("actor", actor)
	}
	var sum struct {
		From, To int64
		Days     int
		Clamped  bool
		Counts   bool
		NoCounts string `json:"no_counts"`
		Total    int
		Natures  map[string]int
		Families map[string]int
		Actors   []struct {
			Name  string
			Count int
		}
		Clusters []struct {
			Name  string
			Count int
		}
		Retention struct {
			Gestures struct {
				Days   int
				Oldest int64
			}
			Changes []struct {
				Cluster     string
				Days        int
				Oldest      int64
				LastCapture int64 `json:"last_capture"`
				Reachable   bool
			}
		}
		Missing []string
	}
	if err := x.get("/audit/summary", q, &sum); err != nil {
		return nil, err
	}
	ans := map[string]any{"from": x.date(sum.From), "to": x.date(sum.To)}
	if sum.Clamped {
		ans["note"] = fmt.Sprintf("The summary counts %d days at the most: the period was cut to its last %d days.", sum.Days, sum.Days)
	}
	if !sum.Counts {
		ans["counts"] = false
		ans["why_no_counts"] = map[string]string{"text": "a search of a text counts nothing", "unknown": "the changes that no gesture explains are not counted"}[sum.NoCounts]
	} else {
		pairs := func(in []struct {
			Name  string
			Count int
		}) []map[string]any {
			out := make([]map[string]any, 0, len(in))
			for _, p := range in {
				out = append(out, map[string]any{"name": p.Name, "count": p.Count})
			}
			return out
		}
		ans["total"], ans["by_nature"], ans["by_family"] = sum.Total, sum.Natures, sum.Families
		ans["by_author"], ans["by_cluster"] = pairs(sum.Actors), pairs(sum.Clusters)
	}
	changes := make([]map[string]any, 0, len(sum.Retention.Changes))
	for _, c := range sum.Retention.Changes {
		line := map[string]any{"cluster": c.Cluster, "days": c.Days, "oldest": x.date(c.Oldest), "reachable": c.Reachable}
		if c.LastCapture > 0 {
			line["last_capture"] = x.date(c.LastCapture)
		}
		changes = append(changes, line)
	}
	ans["retention"] = map[string]any{"gestures_days": sum.Retention.Gestures.Days, "gestures_oldest": x.date(sum.Retention.Gestures.Oldest), "changes": changes}
	if len(sum.Missing) > 0 {
		ans["changes_not_counted"] = sum.Missing
	}
	return ans, nil
}

// auditNormal is what the screen Audit says (normal: true): its rows without the columns of the drawing, its dates and usual
// hours written in the zone of the person, and no address. The route holds back what the account may not read.
func auditNormal(x *exec, a args, q url.Values, mine bool) (any, error) {
	path := "/audit/gestures"
	if mine {
		path += "/mine"
	}
	q.Del("limit")
	q.Set("rows", fmt.Sprint(a.limit(12, 40)))
	if by := a.str("by"); by != "" {
		q.Set("by", by)
	}
	_, offset := x.env.Now.In(x.env.Loc).Zone()
	q.Set("tz", fmt.Sprint(offset/60))
	if name := x.env.Loc.String(); name != "Local" {
		if _, err := time.LoadLocation(name); err == nil {
			q.Set("zone", name)
		}
	}
	var out map[string]any
	if err := x.get(path, q, &out); err != nil {
		return nil, err
	}
	for _, k := range []string{"step_ms", "focus"} {
		delete(out, k)
	}
	x.dates(out, "from", "to")
	if rest, ok := out["rest"].(map[string]any); ok {
		delete(rest, "cells")
	}
	rows, _ := out["rows"].([]any)
	for _, r := range rows {
		row, ok := r.(map[string]any)
		if !ok {
			continue
		}
		delete(row, "cells")
		if spans, ok := row["usual"].([]any); ok {
			row["usual_hours"] = x.usualHours(spans)
			delete(row, "usual")
		}
		items, _ := row["items"].([]any)
		items = top(items, gestureToolItems)
		for _, it := range items {
			if m, ok := it.(map[string]any); ok {
				x.dates(m, "ts")
				// The target of a connection is the address of the client.
				if action, _ := m["action"].(string); strings.HasPrefix(action, "login") {
					delete(m, "target")
				}
			}
		}
		row["items"] = items
	}
	if m, ok := out["moment"].(map[string]any); ok {
		x.dates(m, "from", "to", "refused_from")
		for _, step := range []string{"entered", "gives", "then"} {
			if s, ok := m[step].(map[string]any); ok {
				delete(s, "ip")
				x.dates(s, "at")
			}
		}
	}
	if r, ok := out["rights"].(map[string]any); ok {
		entries, _ := r["entries"].([]any)
		r["entries"] = top(entries, gestureToolEffects)
	}
	out["link"] = x.link("/audit", nil)
	return fit(out, "rows", rows), nil
}

// dates writes in full the dates in ms that m holds under keys.
func (x *exec) dates(m map[string]any, keys ...string) {
	for _, k := range keys {
		if ms, ok := m[k].(float64); ok {
			m[k] = x.date(int64(ms))
		}
	}
}

// usualHours tells spans of dates as hours of the day, those of the weekdays apart from those of the weekends.
func (x *exec) usualHours(spans []any) map[string][]string {
	var seen [2][24]bool
	for _, s := range spans {
		span, ok := s.([]any)
		if !ok || len(span) != 2 {
			continue
		}
		from, _ := span[0].(float64)
		to, _ := span[1].(float64)
		for at := int64(from); at < int64(to); at += time.Hour.Milliseconds() {
			t := time.UnixMilli(at).In(x.env.Loc)
			day := 0
			if wd := t.Weekday(); wd == time.Saturday || wd == time.Sunday {
				day = 1
			}
			seen[day][t.Hour()] = true
		}
	}
	out := map[string][]string{}
	for day, name := range []string{"weekdays", "weekends"} {
		for h := 0; h < 24; h++ {
			if !seen[day][h] {
				continue
			}
			first := h
			for h+1 < 24 && seen[day][h+1] {
				h++
			}
			out[name] = append(out[name], fmt.Sprintf("%02d:00-%02d:00", first, h+1))
		}
	}
	return out
}
