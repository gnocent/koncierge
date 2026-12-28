package assistant

import (
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
)

// The views of the tool schemas that tell the history of a subject, who uses it, and what changed in its content between two versions.
// They read the routes of the screens, so the rules of the screens hold here: the author of a gesture is told to a reader as to an
// operator, the entry of the journal to nobody (the answer has no field for it), the text of a schema stays under its bound, and no
// message is read. What the collection holds is what is told, with its date.

// staleness is what an answer of the registry routes holds while the registry does not answer.
type staleness struct {
	StaleSince  int64    `json:"stale_since"`
	StaleReason string   `json:"stale_reason"`
	FailedTries int      `json:"failed_tries"`
	NextTryAt   int64    `json:"next_try_at"`
	Addresses   []string `json:"addresses"`
}

// staleNote says that the registry stopped answering, when the answer holds the last thing that was read.
func (x *exec) staleNote(ans map[string]any, s staleness) {
	if s.StaleSince == 0 {
		return
	}
	ans["stale_since"] = x.date(s.StaleSince)
	ans["stale_note"] = "the registry stopped answering (" + s.StaleReason + "): this is what was read before"
	if s.FailedTries > 0 {
		ans["failed_tries"] = s.FailedTries
	}
	if s.NextTryAt > 0 {
		ans["next_try_at"] = x.date(s.NextTryAt)
	}
	if len(s.Addresses) > 0 {
		ans["addresses"] = s.Addresses
	}
}

// contextsNote tells the contexts of the registry when it has several: the same identifier of schema can be another schema in each one,
// and a reading of messages follows one of them (the screen, in Lire comme). A registry without contexts, or with the default one only,
// says nothing.
func (x *exec) contextsNote(ans map[string]any, contexts []string) {
	if len(contexts) < 2 {
		return
	}
	ans["contexts"] = contexts
	ans["contexts_note"] = "the registry has several contexts: an identifier of schema means one schema in each; a message is read with the default context unless the reading says another (screen messages, Lire comme)"
}

type changeLine struct {
	Kind     string `json:"kind"`
	Version  int    `json:"version,omitempty"`
	ID       int    `json:"schema_id,omitempty"`
	Value    string `json:"value,omitempty"`
	AtMs     int64  `json:"at_ms"`
	LoMs     int64  `json:"lo_ms"`
	Prec     string `json:"precision"`
	Source   string `json:"source"`
	Actor    string `json:"actor"`
	Approver string `json:"approver"`
	Summary  *struct {
		Fields  int `json:"fields"`
		Added   int `json:"added"`
		Removed int `json:"removed"`
		Changed int `json:"changed"`
	} `json:"summary"`
}

// when words the date of a change with how well it is known.
func (x *exec) whenOf(c changeLine) string {
	switch {
	case c.Prec == "exact":
		return x.date(c.AtMs)
	case c.Prec == "unknown":
		return "before Koncierge began to follow the registry"
	case c.LoMs > 0:
		return "between " + x.date(c.LoMs) + " and " + x.date(c.AtMs)
	}
	return "before " + x.date(c.AtMs)
}

func (x *exec) schemaHistory(id, subject string) (map[string]any, error) {
	var h struct {
		staleness
		SinceMs int64        `json:"since_ms"`
		ReadAt  int64        `json:"read_at"`
		Reading bool         `json:"reading"`
		Changes []changeLine `json:"changes"`
		Global  []changeLine `json:"global"`
		Topic   struct {
			State   string   `json:"state"`
			Topic   string   `json:"topic"`
			ReadTo  int64    `json:"read_to"`
			Error   string   `json:"error"`
			Copy    []string `json:"copy"`
			Foreign int      `json:"foreign"`
			// FailingSince is when the cluster that holds the topic stopped answering.
			FailingSince int64 `json:"failing_since"`
		} `json:"topic"`
	}
	if err := x.get("/clusters/"+esc(id)+"/schemas/"+esc(subject)+"/history", nil, &h); err != nil {
		return nil, hint(err, "schemas without a subject lists the subjects (q filters them)")
	}
	line := func(c changeLine) map[string]any {
		m := map[string]any{"what": c.Kind, "when": x.whenOf(c), "date_known": c.Prec, "date_from": c.Source}
		if c.Version > 0 {
			m["version"] = c.Version
		}
		if c.ID > 0 {
			m["schema_id"] = c.ID
		}
		if c.Value != "" {
			m["value"] = c.Value
		} else if c.Kind == "level" {
			m["value"] = "the subject follows the global level"
		}
		if c.Actor != "" {
			m["by"] = c.Actor
			if c.Approver != "" {
				m["approved_by"] = c.Approver
			}
		}
		if s := c.Summary; s != nil {
			m["content"] = fmt.Sprintf("+%d fields, -%d fields, %d changed, %d fields in all", s.Added, s.Removed, s.Changed, s.Fields)
		}
		return m
	}
	lines := make([]map[string]any, 0, len(h.Changes))
	for _, c := range h.Changes {
		lines = append(lines, line(c))
	}
	ans := map[string]any{"cluster": id, "subject": subject, "followed_since": x.date(h.SinceMs), "read_at": x.date(h.ReadAt),
		"link": x.subjectLink(id, subject, 0, "history"), "dates": "exact: the topic of the registry or a gesture of Koncierge; between two dates: seen by Koncierge between two readings; " +
			"before: a version that was there before Koncierge began, or whose registration is lost because it was deleted (its deletion is dated)"}
	if h.Reading {
		ans["note"] = "the registry has not been read yet: the first reading is under way"
	}
	topic := map[string]any{"state": h.Topic.State}
	if h.Topic.Topic != "" {
		topic["topic"] = h.Topic.Topic
	}
	if h.Topic.ReadTo > 0 {
		topic["read_up_to"] = x.date(h.Topic.ReadTo)
	}
	switch h.Topic.State {
	case "off":
		topic["note"] = "no topic of the registry is read: the dates come from what Koncierge saw between two readings"
	case "denied":
		topic["note"] = "the cluster refuses Koncierge the topic (it does not say whether the topic exists): the rights to give are Describe and Read on it"
		topic["acl_lines"] = h.Topic.Copy
	case "absent":
		topic["note"] = "the cluster says the topic does not exist (the account may describe it): the dates come from what Koncierge saw between two readings, until the setting names a topic that exists"
	case "failing":
		topic["error"] = clip(h.Topic.Error, 200)
		if h.Topic.FailingSince > 0 {
			topic["failing_since"] = x.date(h.Topic.FailingSince)
		}
	}
	if h.Topic.Foreign > 0 {
		topic["foreign_records"] = h.Topic.Foreign
		topic["foreign_note"] = "records of the topic that match no version of this registry were left: another registry, or a wrong setting"
	}
	topic["verified_on"] = "Confluent 7.9.1 and Karapace 6.2.4; Apicurio and Redpanda: not verified"
	ans["topic"] = topic
	if len(h.Global) > 0 {
		g := make([]map[string]any, 0, len(h.Global))
		for _, c := range h.Global {
			g = append(g, line(c))
		}
		ans["global_changes"] = top(g, 10)
	}
	x.staleNote(ans, h.staleness)
	return fit(ans, "changes", lines), nil
}

func (x *exec) schemaUsage(id, subject string) (map[string]any, error) {
	var u struct {
		At     int64 `json:"at"`
		ReadAt int64 `json:"read_at"`
		Topics []struct {
			Name      string   `json:"name"`
			Match     string   `json:"match"`
			Role      string   `json:"role"`
			Rate      *float64 `json:"rate"`
			MeanSize  float64  `json:"mean_size"`
			LastWrite int64    `json:"last_write"`
			Never     bool     `json:"never"`
			Retention *int64   `json:"retention_ms"`
			Compacted bool     `json:"compacted"`
			Readers   []struct {
				Group  string `json:"group"`
				Health string `json:"health"`
				State  string `json:"state"`
				Lag    *int64 `json:"lag"`
			} `json:"readers"`
		} `json:"topics"`
		NoTopic    string `json:"no_topic"`
		References []struct {
			Subject string `json:"subject"`
			Version int    `json:"version"`
		} `json:"references"`
		ReferencedBy []struct {
			Subject string `json:"subject"`
			Version int    `json:"version"`
		} `json:"referenced_by"`
		staleness
	}
	if err := x.get("/clusters/"+esc(id)+"/schemas/"+esc(subject)+"/usage", nil, &u); err != nil {
		return nil, hint(err, "schemas without a subject lists the subjects (q filters them)")
	}
	ans := map[string]any{"cluster": id, "subject": subject, "link": x.subjectLink(id, subject, 0, "full"), "cluster_read_at": x.date(u.At),
		"scope": "from the collection: the topics are tied to the subject by its name (<topic>-key, <topic>-value, <topic>-<record>); a subject named by its record alone can only be tied to a topic by the messages, which are not read"}
	topics := make([]map[string]any, 0, len(u.Topics))
	for _, t := range u.Topics {
		m := map[string]any{"topic": t.Name, "match": t.Match}
		if t.Role != "" {
			m["role"] = t.Role
		}
		if t.Rate != nil {
			m["produced_msg_per_s"] = *t.Rate
			if t.MeanSize > 0 {
				m["produced_bytes_per_s"] = math.Round(*t.Rate * t.MeanSize)
			}
		}
		if t.Never {
			m["last_message"] = "none was ever written"
		} else if t.LastWrite > 0 {
			m["last_message"] = x.date(t.LastWrite)
		}
		switch {
		case t.Compacted:
			m["compacted"] = "the topic is compacted and nothing is deleted by age: its old messages, written with old schemas, stay"
		case t.Retention != nil && *t.Retention < 0:
			m["retention"] = "no limit: the messages written with old schemas stay"
		case t.Retention != nil:
			m["retention_ms"] = *t.Retention
		}
		var readers []map[string]any
		for _, r := range top(t.Readers, 15) {
			row := map[string]any{"group": r.Group, "state": r.State, "health": r.Health}
			if r.Lag != nil {
				row["lag"] = *r.Lag
			}
			readers = append(readers, row)
		}
		m["readers"], m["readers_total"] = readers, len(t.Readers)
		topics = append(topics, m)
	}
	ans["topics"] = topics
	var sub struct {
		Level struct {
			Effective string `json:"effective"`
		} `json:"level"`
	}
	if x.get("/clusters/"+esc(id)+"/schemas/"+esc(subject), nil, &sub) == nil && sub.Level.Effective != "" {
		ans["compatibility_level"] = sub.Level.Effective
		ans["update_order"] = updateOrder(sub.Level.Effective)
	}
	if u.NoTopic != "" {
		ans["no_topic"] = u.NoTopic
	}
	var refs, by []string
	for _, r := range u.References {
		refs = append(refs, r.Subject+" v"+strconv.Itoa(r.Version))
	}
	for _, r := range u.ReferencedBy {
		by = append(by, r.Subject+" v"+strconv.Itoa(r.Version))
	}
	ans["refers_to"], ans["referenced_by"] = refs, top(by, 30)
	ans["references_note"] = "only the last version of each subject is looked at"
	x.staleNote(ans, u.staleness)
	return ans, nil
}

func (x *exec) schemaDiff(id, subject string, a args) (map[string]any, error) {
	q := url.Values{}
	for _, k := range []string{"from", "to"} {
		if v := strings.TrimSpace(a.str(k)); v != "" {
			if n, err := strconv.Atoi(v); err != nil || n < 1 {
				return nil, fmt.Errorf("%s is a version number, from 1", k)
			}
			q.Set(k, strings.TrimSpace(a.str(k)))
		}
	}
	var d struct {
		From       int    `json:"from"`
		To         int    `json:"to"`
		Type       string `json:"type"`
		Comparable bool   `json:"comparable"`
		Reason     string `json:"reason"`
		Judged     bool   `json:"judged"`
		Unjudged   string `json:"unjudged"`
		FieldsOld  int    `json:"fields_old"`
		FieldsNew  int    `json:"fields_new"`
		Order      string `json:"order"`
		diffBody
	}
	if err := x.get("/clusters/"+esc(id)+"/schemas/"+esc(subject)+"/diff", q, &d); err != nil {
		return nil, hint(err, "the versions of the subject are in its answer without view")
	}
	ans := map[string]any{"cluster": id, "subject": subject, "from": d.From, "to": d.To, "type": d.Type, "link": x.subjectLink(id, subject, d.To)}
	if d.Unjudged != "" {
		ans["unjudged"] = "a schema taken by reference could not be read: the change is not concluded on"
	}
	if !d.Comparable {
		ans["comparable"], ans["reason"] = false, notCompared(d.Reason)
		return ans, nil
	}
	ans["fields"] = fmt.Sprintf("%d -> %d", d.FieldsOld, d.FieldsNew)
	if v := d.verdict(); v != nil {
		ans["verdict"] = v
	} else {
		ans["verdict"] = "not judged: only Avro is judged by level; for " + d.Type + " the registry decides (the tool compatibility asks it)"
	}
	var level string
	if d.Order == "" {
		var sub struct {
			Level struct {
				Effective string `json:"effective"`
			} `json:"level"`
		}
		if x.get("/clusters/"+esc(id)+"/schemas/"+esc(subject), nil, &sub) == nil {
			level = sub.Level.Effective
		}
	}
	orderOfDiff(ans, d.Order, level)
	return fit(ans, "changes", d.rows()), nil
}

// notCompared words why two versions were not compared.
func notCompared(reason string) string {
	if reason == "reference" {
		return "a schema taken by reference could not be read: nothing was compared"
	}
	return "a text could not be read as a schema of its format: " + reason
}

// diffBody is what a difference of two schemas holds of its fields: the changes, and the verdict when the format has one.
type diffBody struct {
	Changes []struct {
		Path string `json:"path"`
		Kind string `json:"kind"`
		Old  string `json:"old"`
		New  string `json:"new"`
	} `json:"changes"`
	Verdict *struct {
		Backward bool `json:"backward"`
		Forward  bool `json:"forward"`
		Full     bool `json:"full"`
		Partial  bool `json:"partial"`
		Risks    []struct {
			Path string `json:"path"`
			Why  string `json:"why"`
		} `json:"risks"`
		Breaks []struct {
			Path string `json:"path"`
			Why  string `json:"why"`
		} `json:"breaks"`
	} `json:"verdict"`
}

// rows says the changes, one a field.
func (d diffBody) rows() []map[string]string {
	rows := make([]map[string]string, 0, len(d.Changes))
	for _, c := range d.Changes {
		m := map[string]string{"field": c.Path, "change": c.Kind}
		if c.Old != "" {
			m["was"] = clip(c.Old, 120)
		}
		if c.New != "" {
			m["now"] = clip(c.New, 120)
		}
		rows = append(rows, m)
	}
	return rows
}

// verdict says who still reads whom; nil when the change is not judged.
func (d diffBody) verdict() map[string]any {
	if d.Verdict == nil {
		return nil
	}
	v := map[string]any{"backward": d.Verdict.Backward, "forward": d.Verdict.Forward, "full": d.Verdict.Full,
		"rules": "the rules of the Avro specification (Schema Resolution); the registry has the last word: the tool compatibility asks it"}
	if d.Verdict.Partial {
		return map[string]any{"partial": "a named type shared with other schemas could not be followed: the change is not judged; the tool compatibility asks the registry"}
	}
	var breaks []string
	for _, b := range d.Verdict.Breaks {
		breaks = append(breaks, b.Path+": "+b.Why)
	}
	v["breaks"] = top(breaks, 20)
	var risks []string
	for _, r := range d.Verdict.Risks {
		risks = append(risks, r.Path+": "+r.Why)
	}
	if len(risks) > 0 {
		v["risks"] = top(risks, 20)
	}
	return v
}

// orderOfDiff says which side to update first: what the verdict of the change asks for, else what the level asks for.
func orderOfDiff(ans map[string]any, order, level string) {
	words := map[string]string{"consumers_first": updateOrder("BACKWARD"), "producers_first": updateOrder("FORWARD"), "any": updateOrder("FULL"),
		"none": "no order holds: neither side understands the other with this change"}[order]
	switch {
	case words != "":
		ans["update_order"], ans["update_order_from"] = words, "this change"
	case level != "":
		ans["update_order"], ans["update_order_from"] = updateOrder(level), "the compatibility level of the subject, not checked against this change"
	}
}

// updateOrder words which side to update first under a level of compatibility (docs.confluent.io, schema-evolution).
func updateOrder(level string) string {
	switch level {
	case "BACKWARD", "BACKWARD_TRANSITIVE":
		return "consumers first: the readers move to the new schema, then the producers"
	case "FORWARD", "FORWARD_TRANSITIVE":
		return "producers first: they write with the new schema, then the consumers move"
	case "FULL", "FULL_TRANSITIVE":
		return "any order: both sides understand each other either way"
	}
	return "no order advised: the registry checks nothing"
}
