package assistant

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"koncierge/internal/connect"
)

// The tools that read the ecosystem of a cluster: its Schema Registry (the subjects
// of a topic, a schema, the compatibility level, the test of a candidate schema) and
// its Kafka Connect (the connectors, their tasks and their failures). They ask the
// routes of the registry and of Connect with the identity of the person, so that a
// cluster the person does not see answers as one that does not exist.
//
// They give no message and no configuration of a connector. The route of a connector
// carries its configuration, the secrets masked; the tool decodes it into a structure
// that has no field for it, so that it cannot reach the model, and gives the traces by
// their start only (connect.TraceStart).
//
// ecosystemTools are not offered to the comments on the alerts (see New).
func ecosystemTools() []*Tool {
	return []*Tool{
		{
			Name: "schemas",
			Description: "The Schema Registry of a cluster. With topic: its subjects <topic>-key and <topic>-value (type, last version, " +
				"compatibility level), the answer to \"which schema does orders use?\". With subject: its versions, type, references and " +
				"compatibility level, and the schema of one version (the last by default; cut at about 6000 characters, the answer says so). " +
				"Without either: the subjects, filtered by q, type, level (a family: its _TRANSITIVE variant is kept too) and only (own: a level set on the subject; " +
				"no_topic; topic_absent: named after a topic that the cluster does not have; deleted; changed: in the last 7 days; broken: changed in the last 7 days into a version that no longer reads the one before as the level asks), sorted by name, versions or changed, with the global level and a summary of the whole registry " +
				"(versions, subjects that follow the global level, subjects without control, changed, unsigned, broken and unjudged in the last 7 days; unjudged counts the changed subjects that could not be compared, broken is then a lower bound, and is absent rather than 0). Type JSON is JSON Schema. What is told is what the collection read " +
				"(once a minute), with its date; the text of a version is read from the registry when it was never read. With subject and view: " +
				"history (when each version came, was deleted, when a level was set, who did it by a gesture of Koncierge, and how well each date is " +
				"known; the topic of the registry dates them when Koncierge may read it), usage (the topics that the name of the subject ties it to, " +
				"what is produced into them, how long they keep it and the consumer groups that read them, the schemas that refer to it), diff (what changed in the content between " +
				"two versions, from and to; a verdict by level for Avro only, and which side to update first). Says so when the cluster declares no registry or it does not answer. " +
				"To try a new schema, use compatibility.",
			Params: object(nil, map[string]any{
				"cluster": argCluster,
				"topic":   prop("string", "A topic: its subjects <topic>-key and <topic>-value, the usual names."),
				"subject": prop("string", "A subject: its versions, level, references and the schema of one version."),
				"version": prop("integer", "With subject: the version whose schema is given; the last one when left out."),
				"q":       prop("string", "Without topic or subject: only the subjects whose name contains this."),
				"limit":   prop("integer", "Without topic or subject: how many subjects at most; 30 by default."),
				"type":    enum("Without topic or subject: only the subjects of this type.", "AVRO", "PROTOBUF", "JSON"),
				"level":   enum("Without topic or subject: only the subjects at this level family (the _TRANSITIVE variant counts).", "BACKWARD", "FORWARD", "FULL", "NONE"),
				"only":    enum("Without topic or subject: only the subjects with this particularity.", "own", "no_topic", "topic_absent", "deleted", "changed", "broken"),
				"sort":    enum("Without topic or subject: the order of the subjects; name by default.", "name", "versions", "changed"),
				"view":    enum("With subject: history, usage or diff in place of the schema of one version.", "history", "usage", "diff"),
				"from":    prop("integer", "With view diff: the older version; the one before to when left out."),
				"to":      prop("integer", "With view diff: the newer version; the last one when left out."),
			}),
			run: schemas,
		},
		{
			Name: "compatibility",
			Description: "Tests a candidate schema against a subject of the Schema Registry, at the compatibility level that applies to the subject: " +
				"compatible or not, with the reasons the registry gives, and the fields that the schema changes against that version (a verdict for Avro). Nothing is registered and no level is changed. Give the subject and the " +
				"text of the schema; type is AVRO (by default), PROTOBUF or JSON (JSON Schema); version tests against that version instead of the " +
				"last. A subject that does not exist yet has nothing to be compatible with: the answer is yes and the schema is not looked at. " +
				"Says so when the cluster declares no registry or it does not answer.",
			Params: object([]string{"subject", "schema"}, map[string]any{
				"cluster": argCluster,
				"subject": prop("string", "The subject to test against (schemas lists them)."),
				"schema":  prop("string", "The text of the candidate schema."),
				"type":    enum("The language of the schema.", "AVRO", "PROTOBUF", "JSON"),
				"version": prop("integer", "Test against this version of the subject; the last one when left out."),
				"references": map[string]any{"type": "array", "description": "The schemas it refers to, when it does.", "items": object(
					[]string{"name", "subject", "version"}, map[string]any{
						"name":    prop("string", "The name the schema uses for it (an import path, a reference name)."),
						"subject": prop("string", "The subject that holds it."),
						"version": prop("integer", "Its version."),
					})},
			}),
			run: compatibility,
		},
		{
			Name: "connectors",
			Description: "The Kafka Connect connectors of a cluster. Without connector: the list, what failed first, with their type, class, state, " +
				"tasks by state, topics and the consumer group of a sink, and for a sink its dead letter queue (dlq: topic, in_24h the entries of the last 24 hours, " +
				"stale when the queue was not counted lately: then in_24h is not to be trusted); filter by state, topic, group or q (a part of the name or class). " +
				"With connector: its state, worker, each task with its state, worker and the start of the trace of its failure (the first line " +
				"and the last cause), its topics and its consumer group. Answers \"why does connector X fail?\"; since when is in events (connector.failed, " +
				"connector.recovered). State STOPPED (a connector that was stopped, its tasks freed: distinct from PAUSED) is a state like the others. With connector it also gives: causes (the probable causes that the trace of each failure shows, by code, task and exception class; a lead to check, never the line of the trace), managed (repository: its configuration may be overwritten at the next synchronisation; none; unknown), offsets (a source: the positions Connect keeps, read in the background) and sink_group (a sink: lag and positions of its consumer group by partition, with the task that holds it). Each of its flows names who reads the topic (readers: five at most, what is wrong first, the group of the sink marked own; readers_total) and, for a source, no_reader when nobody does (absent does not mean somebody does); others counts the other consumer groups and those late; first_loss says when a sink starts losing what it has not read (ms left, or lost, or the reason there is no date); producers counts those of the topics of a sink, absent when not known (a second call may have it). What the external system received is not known to Kafka. Never gives the configuration of a connector (its screen shows it, the secrets masked), nor any message. " +
				"Failures_7d counts the failures of a connector in the last 7 days; connector_history tells them one by one, and who restarted it. Read within 30 seconds. failed_since says since when it (or a task) has been failed; with failed_since_at_least it was failed already at the first reading, so since at least then; absent: not failed, or never kept. outside is the kind of system at the other end, never its address. behind_ms is the age of the oldest message a sink has not read, 0 nothing waits, absent not dated or a source. setting is the key of the configuration a cause is about, never its value. Without connector, totals counts every connector whatever the filters. Says so when the cluster declares no Kafka Connect or it does not answer.",
			Params: object(nil, map[string]any{
				"cluster":   argCluster,
				"connector": prop("string", "A connector, by its exact name: its detail."),
				"connect":   prop("string", "The Kafka Connect cluster, when the cluster has several: to narrow the list, or when two have a connector of that name."),
				"state":     enum("Without connector: only the connectors in this state (FAILED: the connector or one of its tasks).", "FAILED", "PAUSED", "RUNNING", "OTHER"),
				"topic":     prop("string", "Without connector: only the connectors that work on this topic."),
				"group":     prop("string", "Without connector: only the sink that reads with this consumer group."),
				"q":         prop("string", "Without connector: only the connectors whose name or class contains this."),
				"type":      enum("Without connector: only the sources, or only the sinks.", "source", "sink"),
				"class":     prop("string", "Without connector: only the connectors of this class (connector.class)."),
				"sort":      enum("Without connector: the order; health (what is wrong first) by default. lag is the lag of the consumer group of a sink.", "health", "failed_tasks", "failures", "lag", "name"),
				"limit":     prop("integer", "Without connector: how many connectors at most; 30 by default."),
			}),
			run: connectors,
		},
	}
}

// schemaChars bounds the schema of a version, in characters; a longer one is cut at a line.
const schemaChars = 6000

// versionsListed bounds the versions of a subject that the answer names (the last ones).
const versionsListed = 50

// reasonsListed bounds the reasons of an incompatibility, and reasonChars each of them.
const (
	reasonsListed = 10
	reasonChars   = 300
)

// connectorTopics bounds the topics named for a connector in a list.
const connectorTopics = 5

// ecosystem is a part of the ecosystem a cluster may declare, and the codes the API
// answers with when it does not, or when it does not answer.
type ecosystem struct {
	name                      string
	none, unreachable, failed string
}

var (
	registryOf = ecosystem{"Schema Registry", "no_schema_registry", "schema_registry_unreachable", "schema_registry_error"}
	connectOf  = ecosystem{"Kafka Connect", "no_connect", "connect_unreachable", "connect_error"}
)

// gap turns what the API says of a cluster that has none of it, or whose does not
// answer, into an answer the model can tell: an empty list would say that there is
// nothing, where there is nothing to read. Any other failure is not its.
func (e ecosystem) gap(cluster string, err error) (map[string]any, bool) {
	var f *apiFailure
	if err == nil || !errors.As(err, &f) {
		return nil, false
	}
	ans := map[string]any{"cluster": cluster}
	switch f.code {
	case e.none:
		ans["state"] = "none"
		ans["problem"] = "This cluster declares no " + e.name + " in the configuration of Koncierge: there is nothing to read."
	case e.unreachable:
		ans["state"] = "unreachable"
		ans["problem"] = e.name + " does not answer: " + clip(f.msg, 300) + " Nothing can be told of it now."
	case e.failed:
		ans["state"] = "error"
		ans["problem"] = e.name + " could not be read: " + clip(f.msg, 300)
	default:
		return nil, false
	}
	return ans, true
}

// subjectLink is the Schemas screen on a subject, and on one of its versions; view is one of its views, "" the default one.
func (x *exec) subjectLink(cluster, subject string, version int, view ...string) string {
	q := url.Values{"subject": {subject}}
	if len(view) > 0 {
		q.Set("view", view[0])
	}
	if version > 0 {
		q.Set("v", strconv.Itoa(version))
	}
	return x.link("/c/"+esc(cluster)+"/schemas", q)
}

// connectorLink is the page of a connector, at its own address.
func (x *exec) connectorLink(cluster, connectName, connector string) string {
	return x.link("/c/"+esc(cluster)+"/connect/"+esc(connectName)+"/"+esc(connector), nil)
}

// refs are the references of a schema, as the API gives them.
type refs []struct {
	Name    string `json:"name"`
	Subject string `json:"subject"`
	Version int    `json:"version"`
}

// subjectItem is a subject as the API gives it: in the list of the subjects, or in
// those of a topic with its role (key or value).
type subjectItem struct {
	Role    string `json:"role"`
	Subject string `json:"subject"`
	Type    string `json:"type"`
	Version int    `json:"version"`
	ID      int    `json:"id"`
	Level   string `json:"level"`
	Err     string `json:"err"`
	Deleted bool   `json:"deleted"`
	// Unread: the subject is listed and the collection has not read its detail yet (its type, version and level are then absent).
	Unread bool `json:"unread"`
	// What the list alone gives: the last change, what no longer reads (backward, forward, both), why there is no topic and how many
	// schemas refer to this one.
	Change        string `json:"change"`
	ChangeVersion int    `json:"change_version"`
	Broken        string `json:"broken"`
	NoTopic       string `json:"no_topic"`
	ReferencedBy  int    `json:"referenced_by"`
}

// subjectRow is a subject as the tool says it.
type subjectRow struct {
	Role    string `json:"role,omitempty"`
	Subject string `json:"subject"`
	Type    string `json:"type,omitempty"`
	Version int    `json:"version,omitempty"`
	ID      int    `json:"id,omitempty"`
	Level   string `json:"compatibility_level,omitempty"`
	// Problem is why its details are missing: it left the registry since the list was made.
	Problem string `json:"problem,omitempty"`
	// Deleted says that the subject was deleted without being removed: the registry still holds its versions.
	Deleted bool `json:"deleted,omitempty"`
	// NotRead says that the collection has not read the detail of the subject yet: no type, no version, no level is given.
	NotRead       string `json:"detail,omitempty"`
	Change        string `json:"last_change,omitempty"`
	ChangeVersion int    `json:"change_version,omitempty"`
	Broken        string `json:"no_longer_reads,omitempty"`
	NoTopic       string `json:"no_topic,omitempty"`
	ReferencedBy  int    `json:"referenced_by,omitempty"`
	Link          string `json:"link"`
}

// notReadYet is what is said of a subject whose detail the collection has not read.
const notReadYet = "not read yet: the collection reads the detail of a few hundred subjects a minute, this one comes soon"

// firstReading is what is said while the collection has not read the registry once.
const firstReading = "the first reading of the registry is under way: its subjects are not known yet, so nothing can be said of them (try again in a minute)"

// subjectRows says the subjects as the tool does, each with the link of its screen.
func (x *exec) subjectRows(cluster string, items []subjectItem) []subjectRow {
	out := make([]subjectRow, len(items))
	for i, it := range items {
		out[i] = subjectRow{Role: it.Role, Subject: it.Subject, Type: it.Type, Version: it.Version, ID: it.ID, Level: it.Level, Problem: clip(it.Err, 200),
			Deleted: it.Deleted, Change: it.Change, ChangeVersion: it.ChangeVersion, Broken: it.Broken, NoTopic: it.NoTopic, ReferencedBy: it.ReferencedBy, Link: x.subjectLink(cluster, it.Subject, 0)}
		if it.Unread {
			out[i].NotRead = notReadYet
		}
	}
	return out
}

// versionArg reads a version argument: a number from 1, "latest" or nothing.
func versionArg(a args) (int, error) {
	s := strings.TrimSpace(a.str("version"))
	if s == "" || s == "latest" {
		return 0, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 {
		return 0, fmt.Errorf("version is a number from 1, or absent for the last one")
	}
	return n, nil
}

func schemas(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	var ans map[string]any
	if a.str("view") != "" && strings.TrimSpace(a.str("subject")) == "" {
		return nil, fmt.Errorf("view needs a subject")
	}
	switch subject, topic := strings.TrimSpace(a.str("subject")), strings.TrimSpace(a.str("topic")); {
	case subject != "" && a.str("view") != "":
		switch a.str("view") {
		case "history":
			ans, err = x.schemaHistory(id, subject)
		case "usage":
			ans, err = x.schemaUsage(id, subject)
		case "diff":
			ans, err = x.schemaDiff(id, subject, a)
		default:
			return nil, fmt.Errorf("view is history, usage or diff")
		}
	case subject != "":
		ans, err = x.schemaOfSubject(id, subject, a)
	case topic != "":
		ans, err = x.schemasOfTopic(id, topic)
	default:
		ans, err = x.schemaSubjects(id, a)
	}
	if gap, ok := registryOf.gap(id, err); ok {
		return gap, nil
	}
	if err != nil {
		return nil, err
	}
	return ans, nil
}

// schemaSubjects lists the subjects of the registry, filtered.
func (x *exec) schemaSubjects(id string, a args) (map[string]any, error) {
	q := url.Values{"limit": {strconv.Itoa(a.limit(30, 100))}}
	view := url.Values{}
	if v := strings.TrimSpace(a.str("q")); v != "" {
		q.Set("q", v)
		view.Set("q", v)
	}
	for _, k := range []string{"type", "level", "only", "sort"} {
		if v := a.str(k); v != "" {
			q.Set(k, v)
		}
	}
	var r struct {
		Total       int            `json:"total"`
		Reading     bool           `json:"reading"`
		GlobalLevel string         `json:"global_level"`
		Mode        string         `json:"mode"`
		Contexts    []string       `json:"contexts"`
		Summary     map[string]int `json:"summary"`
		Items       []subjectItem  `json:"items"`
		Since       int64          `json:"changed_since"`
		staleness
	}
	if err := x.get("/clusters/"+esc(id)+"/schemas", q, &r); err != nil {
		return nil, err
	}
	ans := map[string]any{"cluster": id, "subjects_matched": r.Total, "global_level": r.GlobalLevel, "link": x.link("/c/"+esc(id)+"/schemas", view)}
	if r.Mode != "" {
		ans["mode"] = r.Mode
	}
	x.contextsNote(ans, r.Contexts)
	x.staleNote(ans, r.staleness)
	if r.Since > 0 {
		ans["changed_since"] = x.date(r.Since)
	}
	if r.Summary != nil {
		ans["summary"] = r.Summary
		if _, read := r.Summary["changed"]; !read {
			ans["changes_not_read"] = "the history of changes could not be read: how many subjects changed or broke is not known"
		}
	}
	if r.Reading {
		delete(ans, "global_level")
		delete(ans, "summary")
		ans["state"], ans["note"] = "reading", firstReading
		return ans, nil
	}
	if r.Total > len(r.Items) {
		ans["note"] = fmt.Sprintf("%d subjects match, the first %d are listed: narrow q for the rest", r.Total, len(r.Items))
	}
	return fit(ans, "subjects", x.subjectRows(id, r.Items)), nil
}

// schemasOfTopic gives the subjects of a topic: the two names the usual strategy of the
// serializers gives.
func (x *exec) schemasOfTopic(id, topic string) (map[string]any, error) {
	var r struct {
		Reading bool          `json:"reading"`
		Items   []subjectItem `json:"items"`
	}
	if err := x.get("/clusters/"+esc(id)+"/topics/"+esc(topic)+"/schemas", nil, &r); err != nil {
		return nil, err
	}
	ans := map[string]any{"cluster": id, "topic": topic, "subjects": x.subjectRows(id, r.Items),
		"link": x.link("/c/"+esc(id)+"/t/"+esc(topic), url.Values{"tab": {"schemas"}})}
	if r.Reading {
		delete(ans, "subjects")
		ans["state"], ans["note"] = "reading", firstReading
		return ans, nil
	}
	if len(r.Items) == 0 {
		ans["note"] = "The registry has no subject " + topic + "-key nor " + topic + "-value, the names the serializers give by default: the topic may be written " +
			"without a schema, or under a subject of another name (schemas with q looks for one)."
	}
	return ans, nil
}

// schemaOfSubject gives a subject and the schema of one of its versions.
func (x *exec) schemaOfSubject(id, subject string, a args) (map[string]any, error) {
	version, err := versionArg(a)
	if err != nil {
		return nil, err
	}
	base := "/clusters/" + esc(id) + "/schemas/" + esc(subject)
	var s struct {
		Type     string `json:"type"`
		Versions []int  `json:"versions"`
		Version  int    `json:"version"`
		// Reading: the registry was never read; Unread: this subject is listed and its detail was not read yet.
		Reading bool `json:"reading"`
		Unread  bool `json:"unread"`
		// Deleted: every version was deleted without being removed.
		Deleted bool `json:"deleted"`
		Level   struct {
			Subject   string `json:"subject"`
			Global    string `json:"global"`
			Effective string `json:"effective"`
		} `json:"level"`
	}
	if err := x.get(base, nil, &s); err != nil {
		return nil, hint(err, "schemas without a subject lists the subjects (q filters them)")
	}
	if s.Reading {
		return map[string]any{"cluster": id, "subject": subject, "state": "reading", "note": firstReading}, nil
	}
	which := "latest"
	if version > 0 {
		which = strconv.Itoa(version)
	}
	var v struct {
		Type       string `json:"type"`
		Version    int    `json:"version"`
		ID         int    `json:"id"`
		References refs   `json:"references"`
		Formatted  string `json:"formatted"`
		Deleted    bool   `json:"deleted"`
	}
	if err := x.get(base+"/versions/"+which, nil, &v); err != nil {
		return nil, hint(err, "the versions of the subject are in its answer without version")
	}
	// Only the last versions are named, a subject having hundreds.
	versions := s.Versions
	if len(versions) > versionsListed {
		versions = versions[len(versions)-versionsListed:]
	}
	ans := map[string]any{
		"cluster": id, "subject": subject, "type": v.Type, "versions": versions, "versions_total": len(s.Versions), "latest_version": s.Version,
		"compatibility_level": s.Level.Effective, "level_set_on_subject": s.Level.Subject != "", "global_level": s.Level.Global,
		"version": v.Version, "schema_id": v.ID, "link": x.subjectLink(id, subject, v.Version),
	}
	if len(v.References) > 0 {
		ans["references"] = v.References
	}
	if s.Unread {
		// the text of the version is read at the registry, the list of the versions and the level are not read yet: none is given as nothing
		for _, k := range []string{"versions", "versions_total", "latest_version", "compatibility_level", "level_set_on_subject", "global_level"} {
			delete(ans, k)
		}
		ans["detail"] = notReadYet
		withSchemaText(ans, v.Formatted)
		return ans, nil
	}
	if s.Deleted || v.Deleted {
		ans["deleted"] = true
		ans["deleted_note"] = "the subject, or this version, was deleted without being removed: the registry still holds it"
	}
	if len(versions) < len(s.Versions) {
		ans["versions_note"] = fmt.Sprintf("only the last %d of %d versions are named", len(versions), len(s.Versions))
	}
	if s.Level.Subject == "" {
		ans["level_note"] = "the subject follows the global level"
	}
	withSchemaText(ans, v.Formatted)
	return ans, nil
}

// withSchemaText puts the text of a schema in an answer, cut at a line when it is long
// (schemaChars characters, fewer if the answer would not fit), and says so.
func withSchemaText(ans map[string]any, text string) {
	runes := []rune(text)
	ans["schema_chars"] = len(runes)
	n := min(len(runes), schemaChars)
	for {
		shown := string(runes[:n])
		if n < len(runes) {
			// At the end of a line, so that no word is cut.
			if i := strings.LastIndex(shown, "\n"); i > n/2 {
				shown = shown[:i]
			}
		}
		ans["schema"] = shown
		b, err := json.Marshal(ans)
		if (err == nil && len(b) <= MaxResult-256) || n <= 200 {
			if got := len([]rune(shown)); got < len(runes) {
				ans["schema_cut"] = fmt.Sprintf("the schema has %d characters, the first %d are given: the link shows the whole", len(runes), got)
			}
			return
		}
		n = n * 3 / 4
	}
}

// hint adds to an error of the API, when it is a not_found, how to find what exists.
func hint(err error, how string) error {
	var f *apiFailure
	if errors.As(err, &f) && f.code == "not_found" {
		return fmt.Errorf("%w: %s", err, how)
	}
	return err
}

func compatibility(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	subject, schema := strings.TrimSpace(a.str("subject")), a.str("schema")
	switch {
	case subject == "":
		return nil, fmt.Errorf("subject is required (schemas lists the subjects)")
	case strings.TrimSpace(schema) == "":
		return nil, fmt.Errorf("schema is required: the text of the candidate schema")
	}
	version, err := versionArg(a)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"schema": schema}
	typ := strings.ToUpper(strings.TrimSpace(a.str("type")))
	if typ != "" {
		body["type"] = typ
	}
	if version > 0 {
		body["version"] = version
	}
	if list, ok := a["references"].([]any); ok && len(list) > 0 {
		body["references"] = list
	}
	var r struct {
		Compatible bool     `json:"compatible"`
		Messages   []string `json:"messages"`
		Level      string   `json:"level"`
		Note       string   `json:"note"`
		// Diff is the schema tested against the version it was tested against, absent when there is nothing to compare.
		Diff *struct {
			From int `json:"from"`
			diffBody
		} `json:"diff"`
	}
	err = x.call("POST", "/clusters/"+esc(id)+"/schemas/"+esc(subject)+"/compatibility", nil, body, &r)
	if gap, ok := registryOf.gap(id, err); ok {
		return gap, nil
	}
	ans := map[string]any{"cluster": id, "subject": subject, "nothing_registered": true, "link": x.subjectLink(id, subject, 0)}
	var f *apiFailure
	switch {
	case errors.As(err, &f) && f.code == "invalid_schema":
		// The registry did not take the text for a schema: that is its answer, and no test was made.
		ans["tested"] = false
		ans["problem"] = "The registry does not take this text for a schema" + typeWords(typ) + ": " + clip(f.msg, 600)
		return ans, nil
	case err != nil:
		return nil, hint(err, "schemas without a subject lists the subjects")
	}
	ans["tested"] = true
	ans["compatible"] = r.Compatible
	ans["compatibility_level"] = r.Level
	if r.Note == "new_subject" {
		ans["note"] = "The registry has no subject " + subject + ": there is nothing to be compatible with, so the answer is yes and the schema was not even looked at."
	}
	reasons := make([]string, 0, reasonsListed)
	for _, m := range top(r.Messages, reasonsListed) {
		reasons = append(reasons, clip(m, reasonChars))
	}
	if len(reasons) > 0 {
		ans["reasons"] = reasons
	}
	if len(r.Messages) > len(reasons) {
		ans["reasons_total"] = len(r.Messages)
	}
	if d := r.Diff; d != nil {
		ans["compared_with_version"] = d.From
		if v := d.verdict(); v != nil {
			v["rules"] = "the rules of the Avro specification (Schema Resolution), against this version only; compatible above is the answer of the registry"
			ans["verdict"] = v
		}
		return fit(ans, "changes", d.rows()), nil
	}
	return ans, nil
}

// typeWords says the language of a schema in a sentence, when it was named.
func typeWords(typ string) string {
	if typ == "" {
		return " (Avro, as no type was given)"
	}
	return " of type " + typ
}

// connectorRow is a connector in a list, as the API gives it.
type connectorRow struct {
	Connect     string         `json:"connect"`
	Name        string         `json:"name"`
	Type        string         `json:"type"`
	Class       string         `json:"class"`
	State       string         `json:"state"`
	Health      string         `json:"health"`
	TaskStates  map[string]int `json:"task_states"`
	Topics      []string       `json:"topics"`
	TopicsTotal int            `json:"topics_total"`
	Group       string         `json:"group,omitempty"`
	Failures7d  int            `json:"failures_7d"`
	Lag         *int64         `json:"lag,omitempty"`
	Cause       string         `json:"cause,omitempty"`
	// Setting is the key of the configuration that the cause is about, never its value.
	Setting string `json:"setting,omitempty"`
	// FailedSince is read in Unix ms and told as a date; absent when nothing is failed or it was never kept.
	FailedSince        any               `json:"failed_since,omitempty"`
	FailedSinceAtLeast bool              `json:"failed_since_at_least,omitempty"`
	Outside            *connectorOutside `json:"outside,omitempty"`
	// BehindMs is nil when not dated, which is not 0 (nothing waits).
	BehindMs *int64 `json:"behind_ms,omitempty"`
	// DLQ is the queue of a sink as the API gives it in the list: the entries of the last 24 hours (in_24h) count only when the
	// queue is read and not stale.
	DLQ  *connectorRowDLQ `json:"dlq,omitempty"`
	Link string           `json:"link"`
}

// connectorOutside is the system at the other end of a connector. Its place, which the route also gives, is a value of the
// configuration: it does not go to the model.
type connectorOutside struct {
	System string `json:"system"`
}

// connectorTotals counts every connector of the cluster, whatever the filters.
type connectorTotals struct {
	Connectors   int `json:"connectors"`
	Tasks        int `json:"tasks"`
	TasksRunning int `json:"tasks_running"`
	Paused       int `json:"paused"`
	Running      int `json:"running"`
	// Those that wait for a worker or restart, neither failed, paused nor stopped.
	Unassigned      int    `json:"unassigned"`
	Restarting      int    `json:"restarting"`
	TasksUnassigned int    `json:"tasks_unassigned"`
	TasksRestarting int    `json:"tasks_restarting"`
	BehindMs        *int64 `json:"behind_ms,omitempty"`
	Workers         int    `json:"workers"`
	WorkersFailed   int    `json:"workers_failed"`
	Lag             *int64 `json:"lag,omitempty"`
	LagUnread       int    `json:"lag_unread"`
	Worst           *struct {
		Connect  string `json:"connect"`
		Name     string `json:"name"`
		Lag      int64  `json:"lag"`
		BehindMs *int64 `json:"behind_ms,omitempty"`
	} `json:"worst,omitempty"`
	Failed *struct {
		N            int    `json:"n"`
		Connect      string `json:"connect"`
		Name         string `json:"name"`
		Since        any    `json:"since,omitempty"`
		SinceAtLeast bool   `json:"since_at_least,omitempty"`
	} `json:"failed,omitempty"`
}

// dateOfMs tells as a date what a route gave in Unix ms; nil when it gave nothing.
func (x *exec) dateOfMs(v any) any {
	if ms, ok := v.(float64); ok && ms > 0 {
		return x.date(int64(ms))
	}
	return nil
}

// connectorRowDLQ is the part of the queue of a sink that the list gives.
type connectorRowDLQ struct {
	Topic string `json:"topic"`
	Read  bool   `json:"read"`
	In24h int64  `json:"in_24h"`
	Stale bool   `json:"stale"`
}

// connectList is the answer of the list of the connectors.
type connectList struct {
	Clusters []struct {
		Name       string `json:"name"`
		Version    string `json:"version"`
		Reachable  bool   `json:"reachable"`
		Err        string `json:"err"`
		Connectors int    `json:"connectors"`
		Failed     int    `json:"failed"`
		At         int64  `json:"at"`
		Reason     string `json:"reason"`
	} `json:"clusters"`
	// Reading: none of the Connect clusters was ever read, the first reading is under way.
	Reading bool             `json:"reading"`
	Counts  map[string]int   `json:"counts"`
	Total   int              `json:"total"`
	Items   []connectorRow   `json:"items"`
	Totals  *connectorTotals `json:"totals"`
}

func connectors(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	var ans map[string]any
	if name := strings.TrimSpace(a.str("connector")); name != "" {
		ans, err = x.connectorDetail(id, strings.TrimSpace(a.str("connect")), name)
	} else {
		ans, err = x.connectorList(id, a)
	}
	if gap, ok := connectOf.gap(id, err); ok {
		return gap, nil
	}
	if err != nil {
		return nil, err
	}
	return ans, nil
}

// connectorList lists the connectors, what failed first.
func (x *exec) connectorList(id string, a args) (map[string]any, error) {
	q := url.Values{"limit": {strconv.Itoa(a.limit(30, 100))}}
	view := url.Values{}
	for _, f := range []struct{ arg, param, screen string }{
		{"q", "q", "q"}, {"connect", "connect", "in"}, {"topic", "topic", ""}, {"group", "group", ""},
	} {
		if v := strings.TrimSpace(a.str(f.arg)); v != "" {
			q.Set(f.param, v)
			if f.screen != "" {
				view.Set(f.screen, v)
			}
		}
	}
	for _, f := range []string{"type", "class", "sort"} {
		if v := strings.TrimSpace(a.str(f)); v != "" {
			q.Set(f, v)
		}
	}
	if v := strings.ToUpper(strings.TrimSpace(a.str("state"))); v != "" {
		q.Set("state", v)
		view.Set("state", v)
	}
	var r connectList
	if err := x.get("/clusters/"+esc(id)+"/connect", q, &r); err != nil {
		return nil, err
	}
	// Nothing to tell yet: the first reading is under way, or none of them ever answered. The answer says so, with the reason
	// that the list gives, as it says that a cluster declares none: an empty list would say that there is no connector.
	if r.Reading {
		return map[string]any{"cluster": id, "state": "reading", "problem": "Koncierge has not read this Kafka Connect yet: the first reading is under way, ask again in a minute."}, nil
	}
	answered := false
	for _, c := range r.Clusters {
		answered = answered || c.At > 0
	}
	if !answered && len(r.Clusters) > 0 {
		c := r.Clusters[0]
		if c.Reason == "unreachable" || c.Reason == "rebalancing" {
			return map[string]any{"cluster": id, "state": "unreachable", "problem": "Kafka Connect does not answer: " + clip(c.Err, 300) + " Nothing can be told of it now."}, nil
		}
		return map[string]any{"cluster": id, "state": "error", "problem": "Kafka Connect could not be read: " + clip(c.Err, 300)}, nil
	}
	type clusterOut struct {
		Name       string `json:"name"`
		Version    string `json:"version,omitempty"`
		Reachable  bool   `json:"reachable"`
		Connectors int    `json:"connectors"`
		Failed     int    `json:"failed"`
		ReadAt     string `json:"read_at,omitempty"`
		Problem    string `json:"problem,omitempty"`
	}
	var clusters []clusterOut
	down := false
	for _, c := range r.Clusters {
		o := clusterOut{c.Name, c.Version, c.Reachable, c.Connectors, c.Failed, x.date(c.At), ""}
		if !c.Reachable {
			down = true
			o.Problem = "Kafka Connect " + c.Name + " does not answer (" + clip(c.Err, 200) + "): its connectors are shown as they were last read."
		}
		clusters = append(clusters, o)
	}
	rows := make([]connectorRow, len(r.Items))
	for i, it := range r.Items {
		it.Topics = top(it.Topics, connectorTopics)
		it.Link = x.connectorLink(id, it.Connect, it.Name)
		it.FailedSince = x.dateOfMs(it.FailedSince)
		rows[i] = it
	}
	ans := map[string]any{"cluster": id, "connect_clusters": clusters, "counts_by_health": r.Counts, "connectors_matched": r.Total,
		"link": x.link("/c/"+esc(id)+"/connect", view)}
	if t := r.Totals; t != nil {
		if t.Failed != nil {
			t.Failed.Since = x.dateOfMs(t.Failed.Since)
		}
		ans["totals"] = t
	}
	notes := []string{"health is FAILED when the connector or one of its tasks failed. The topics are the first names only; topic_detail gives a topic."}
	if down {
		notes = append(notes, "A Connect cluster that does not answer: what is listed of it dates from its last reading.")
	}
	if r.Total > len(rows) {
		notes = append(notes, fmt.Sprintf("%d connectors match, the first %d are listed: narrow state, topic, group or q for the rest.", r.Total, len(rows)))
	}
	ans["note"] = strings.Join(notes, " ")
	return fit(ans, "connectors", rows), nil
}

// fiveReaders keeps the first five readers of a topic, the one of the sink among them, and of each what an answer needs.
func fiveReaders(rows []any) []map[string]any {
	out := []map[string]any{}
	for _, row := range rows {
		m, _ := row.(map[string]any)
		if len(out) == 5 {
			if m["own"] != true {
				continue
			}
			out = out[:4]
		}
		kept := map[string]any{}
		for _, k := range []string{"group", "state", "health", "members", "lag", "delay", "own", "loss"} {
			if v, ok := m[k]; ok {
				kept[k] = v
			}
		}
		out = append(out, kept)
	}
	return out
}

// connectorDetail reads one connector from Connect, by its name; the Connect cluster is
// found from the list when it is not named.
func (x *exec) connectorDetail(id, connectName, name string) (map[string]any, error) {
	if connectName == "" {
		var r connectList
		if err := x.get("/clusters/"+esc(id)+"/connect", url.Values{"q": {name}, "limit": {"1000"}}, &r); err != nil {
			return nil, err
		}
		var within []string
		for _, it := range r.Items {
			if it.Name == name {
				within = append(within, it.Connect)
			}
		}
		switch len(within) {
		case 0:
			return nil, fmt.Errorf("no connector named %s in the Kafka Connect of %s: connectors without connector lists them (q filters them)", name, id)
		case 1:
			connectName = within[0]
		default:
			return nil, fmt.Errorf("a connector named %s exists in several Kafka Connect clusters (%s): give connect", name, strings.Join(within, ", "))
		}
	}
	// What the route says of a connector but its configuration: the structure has no field for it,
	// and a trace is kept to its start.
	var r struct {
		Connect    string         `json:"connect"`
		Name       string         `json:"name"`
		Type       string         `json:"type"`
		Class      string         `json:"class"`
		State      string         `json:"state"`
		Health     string         `json:"health"`
		TaskStates map[string]int `json:"task_states"`
		Group      string         `json:"group"`
		Worker     string         `json:"worker"`
		Trace      string         `json:"trace"`
		Tasks      []struct {
			ID                 int    `json:"id"`
			State              string `json:"state"`
			Worker             string `json:"worker"`
			Trace              string `json:"trace"`
			FailedSince        any    `json:"failed_since"`
			FailedSinceAtLeast bool   `json:"failed_since_at_least"`
		} `json:"tasks"`
		FailedSince        any               `json:"failed_since"`
		FailedSinceAtLeast bool              `json:"failed_since_at_least"`
		Outside            *connectorOutside `json:"outside"`
		BehindMs           *int64            `json:"behind_ms"`
		AllTopics          []string          `json:"all_topics"`
		At                 int64             `json:"at"`
		Managed            string            `json:"managed"`
		Causes             []struct {
			Task      int    `json:"task"`
			Code      string `json:"code"`
			Exception string `json:"exception"`
			Rank      int    `json:"rank"`
			Setting   string `json:"setting"`
		} `json:"causes"`
		Offsets *struct {
			At    int64 `json:"at"`
			Items []struct {
				Partition map[string]any `json:"partition"`
				Offset    map[string]any `json:"offset"`
			} `json:"items"`
			Unsupported bool   `json:"unsupported"`
			Error       string `json:"error"`
			ErrorAt     int64  `json:"error_at"`
		} `json:"offsets"`
		DLQ *struct {
			Topic       string   `json:"topic"`
			Read        bool     `json:"read"`
			Exists      *bool    `json:"exists"`
			RetentionMs int64    `json:"retention_ms"`
			In1h        int64    `json:"in_1h"`
			In24h       int64    `json:"in_24h"`
			Since       int64    `json:"since"`
			LastBy      int64    `json:"last_by"`
			Stale       bool     `json:"stale"`
			SharedWith  []string `json:"shared_with"`
		} `json:"dlq"`
		Sink *struct {
			Group      string `json:"group"`
			Read       bool   `json:"read"`
			At         int64  `json:"at"`
			Lag        *int64 `json:"lag"`
			Partitions []struct {
				Topic     string `json:"topic"`
				Partition int32  `json:"partition"`
				Position  int64  `json:"position"`
				End       int64  `json:"end"`
				Lag       int64  `json:"lag"`
				Task      *int   `json:"task"`
			} `json:"partitions"`
			Converter string `json:"converter"`
			Subjects  []struct {
				Topic   string `json:"topic"`
				Subject string `json:"subject"`
				Version int    `json:"version"`
				Type    string `json:"type"`
			} `json:"subjects"`
		} `json:"sink"`
		Flows      []map[string]any `json:"flows"`
		ReadersCut int              `json:"readers_cut"`
		Others     map[string]any   `json:"others"`
		FirstLoss  map[string]any   `json:"first_loss"`
		Producers  *int             `json:"producers"`
	}
	if err := x.get("/clusters/"+esc(id)+"/connect/"+esc(connectName)+"/"+esc(name), url.Values{"readers": {"1"}}, &r); err != nil {
		return nil, hint(err, "connectors without connector lists the connectors")
	}
	type task struct {
		ID                 int    `json:"id"`
		State              string `json:"state"`
		Worker             string `json:"worker,omitempty"`
		Failure            string `json:"failure,omitempty"`
		FailedSince        any    `json:"failed_since,omitempty"`
		FailedSinceAtLeast bool   `json:"failed_since_at_least,omitempty"`
	}
	tasks := make([]task, len(r.Tasks))
	failed := 0
	for i, t := range r.Tasks {
		tasks[i] = task{t.ID, t.State, t.Worker, connect.TraceStart(t.Trace), x.dateOfMs(t.FailedSince), t.FailedSinceAtLeast}
		if t.State == connect.Failed {
			failed++
		}
	}
	ans := map[string]any{
		"cluster": id, "connect": connectName, "connector": r.Name, "type": r.Type, "class": r.Class, "state": r.State, "health": r.Health,
		"tasks": tasks, "failed_tasks": failed, "task_states": r.TaskStates, "topics": top(r.AllTopics, 20), "topics_total": len(r.AllTopics),
		"read_at": x.date(r.At), "link": x.connectorLink(id, connectName, r.Name),
		"note": "The configuration of a connector is not given: its screen shows it, the secrets masked. A failure is the first line of the trace and its last cause.",
	}
	if since := x.dateOfMs(r.FailedSince); since != nil {
		ans["failed_since"] = since
		if r.FailedSinceAtLeast {
			ans["failed_since_at_least"] = true
		}
	}
	if r.Outside != nil {
		ans["outside"] = r.Outside
	}
	if r.BehindMs != nil {
		ans["behind_ms"] = *r.BehindMs
	}
	if r.Worker != "" {
		ans["worker"] = r.Worker
	}
	if f := connect.TraceStart(r.Trace); f != "" {
		ans["failure"] = f
	}
	if r.Group != "" {
		ans["group"] = r.Group
		ans["group_link"] = x.link("/c/"+esc(id)+"/g/"+esc(r.Group), nil)
	}
	// Who drives the connectors: "repository" (a change may be overwritten at the next synchronisation), "none", or "unknown".
	ans["managed"] = cmp.Or(r.Managed, "unknown")
	// The probable causes, by code and class of exception: a lead to check. Never the line of the trace that was recognised.
	causes := make([]map[string]any, 0, len(r.Causes))
	for _, c := range r.Causes {
		m := map[string]any{"code": c.Code, "task": c.Task, "exception": c.Exception, "rank": c.Rank}
		if c.Setting != "" {
			m["setting"] = c.Setting
		}
		causes = append(causes, m)
	}
	ans["causes"] = causes
	// What the collection saw of each topic: the rate in messages per second ("read": false is a topic without series, not a rate of
	// zero) and, for a sink, what its group reads and the lag. From the series, as the screen has it.
	ans["flows"] = append([]map[string]any{}, r.Flows...)
	for _, f := range r.Flows {
		if readers, ok := f["readers"].([]any); ok {
			f["readers"] = fiveReaders(readers)
		}
	}
	// Who else reads these topics, and when the sink starts losing: absent is not known or nothing waits, never 0.
	if r.Others != nil {
		ans["others"] = r.Others
	}
	if r.FirstLoss != nil {
		ans["first_loss"] = r.FirstLoss
	}
	if r.Producers != nil {
		ans["producers"] = *r.Producers
	}
	if r.ReadersCut > 0 {
		ans["readers_cut"] = r.ReadersCut
	}
	if d := r.DLQ; d != nil {
		// The dead letter queue of a sink, counted from the size of its topic: how many entries, never one of them.
		q := map[string]any{"topic": d.Topic, "read": d.Read, "shared_with": d.SharedWith}
		if d.Read && !d.Stale {
			q["entries_1h"], q["entries_24h"] = d.In1h, d.In24h
		} else {
			q["entries"] = "not read" // never 0: the queue was not counted
		}
		if d.Exists != nil {
			q["topic_exists"] = *d.Exists
		}
		if d.RetentionMs > 0 {
			q["retention_hours"] = d.RetentionMs / 3600000
		}
		if d.Since > 0 {
			q["counted_since"] = x.date(d.Since)
		}
		if d.LastBy > 0 {
			q["last_entry_by"] = x.date(d.LastBy)
		}
		q["note"] = "Entries are counted from the size of the queue topic in steps of 5 minutes; a queue shared by two sinks cannot be split. The rejected messages are never read."
		ans["dlq"] = q
	}
	if r.Offsets != nil {
		// Positions kept by Connect for a source (a file and a byte, a table and a key, a log position): never a message.
		// Thirty at most, as the partitions of the group of a sink, with the total.
		o := map[string]any{"read_at": x.date(r.Offsets.At), "items": r.Offsets.Items[:min(len(r.Offsets.Items), 30)], "items_total": len(r.Offsets.Items)}
		if r.Offsets.Unsupported {
			o["unsupported"] = true
		}
		if r.Offsets.Error != "" {
			o["last_reading_failed"], o["last_reading_failed_at"] = r.Offsets.Error, x.date(r.Offsets.ErrorAt)
		}
		ans["offsets"] = o
	}
	if s := r.Sink; s != nil && s.Read {
		type part struct {
			Topic     string `json:"topic"`
			Partition int32  `json:"partition"`
			Position  int64  `json:"position"`
			End       int64  `json:"end"`
			Lag       int64  `json:"lag"`
			Task      *int   `json:"task,omitempty"`
		}
		parts := make([]part, 0, len(s.Partitions))
		for _, p := range s.Partitions {
			parts = append(parts, part{p.Topic, p.Partition, p.Position, p.End, p.Lag, p.Task})
		}
		sort.SliceStable(parts, func(i, j int) bool { return parts[i].Lag > parts[j].Lag })
		g := map[string]any{"group": s.Group, "partitions_total": len(parts), "worst_partitions": parts[:min(len(parts), 30)]}
		if s.Lag != nil {
			g["lag"] = *s.Lag
		}
		if len(s.Subjects) > 0 {
			g["subjects"] = s.Subjects
		}
		ans["sink_group"] = g
	}
	return ans, nil
}
