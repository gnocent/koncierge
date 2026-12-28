package clusters

import (
	"cmp"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"koncierge/internal/api"
)

// schemaPeriod is the period of the "changed" subjects when the request names none (ms): 7 days.
const schemaPeriod = 7 * 24 * 3_600_000

// schemaQuery is what the list of subjects is asked: filters (those of a name are repeatable; a subject passes when it
// has one of the values of each name, and every "only" holds), a period and an order.
type schemaQuery struct {
	Types, Levels []string
	Only          []string
	// SinceMs is the start of the period of the changes (ms).
	SinceMs int64
	Sort    string
}

// schemaQueryOf reads the parameters of the list; a value that is not known is a bad request.
func schemaQueryOf(r *http.Request, nowMs int64) (schemaQuery, error) {
	v := r.URL.Query()
	q := schemaQuery{Types: v["type"], Levels: v["level"], Only: v["only"], Sort: cmp.Or(v.Get("sort"), "name")}
	for name, c := range map[string]struct {
		got  []string
		have []string
	}{
		"type":  {q.Types, []string{"AVRO", "PROTOBUF", "JSON"}},
		"level": {q.Levels, []string{"BACKWARD", "FORWARD", "FULL", "NONE"}},
		"only":  {q.Only, []string{"own", "no_topic", "topic_absent", "deleted", "changed", "broken"}},
		"sort":  {[]string{q.Sort}, []string{"name", "versions", "changed"}},
	} {
		for _, g := range c.got {
			if !slices.Contains(c.have, g) {
				return q, api.BadRequest("invalid " + name + " " + g + " (expected " + strings.Join(c.have, ", ") + ")")
			}
		}
	}
	since, err := api.IntParam(r, "changed_since", int(nowMs-schemaPeriod), 0, 1<<62)
	if err != nil {
		return q, err
	}
	q.SinceMs = int64(since)
	return q, nil
}

// family is the level without its _TRANSITIVE variant.
func levelFamily(level string) string { return strings.TrimSuffix(level, "_TRANSITIVE") }

// changedSince says that the last change of the subject is of the period; a date that is not known is never in it.
func (q schemaQuery) changed(it schemaItem) bool {
	return it.ChangedAt > 0 && it.ChangedAt >= q.SinceMs
}

// keeps says whether a subject passes the filters. topics gives how many topics the name ties it to (-1: not known). A
// subject whose detail is not read passes no filter of type or level.
func (q schemaQuery) keeps(it schemaItem, topics func(string) int) bool {
	read := it.Err == "" && !it.Unread
	if len(q.Types) > 0 && (!read || !slices.Contains(q.Types, it.Type)) {
		return false
	}
	if len(q.Levels) > 0 && (!read || !slices.Contains(q.Levels, levelFamily(it.Level))) {
		return false
	}
	for _, o := range q.Only {
		ok := false
		switch o {
		case "own":
			ok = it.Own != ""
		case "deleted":
			ok = it.Deleted
		case "changed":
			ok = q.changed(it)
		case "no_topic":
			ok = topics != nil && topics(it.Subject) == 0
		case "topic_absent":
			ok = it.NoTopic == noTopicAbsent
		case "broken":
			ok = q.changed(it) && it.Broken != "" // the ones the summary counts
		}
		if !ok {
			return false
		}
	}
	return true
}

// sortSchemas orders the list: "name" keeps its order; "versions" puts the most versions first, "changed" the latest change
// first and the date that is not known last. A tie goes by name.
func sortSchemas(items []schemaItem, by string) {
	var key func(schemaItem) int64
	switch by {
	case "versions":
		key = func(it schemaItem) int64 { return int64(it.Versions) }
	case "changed":
		key = func(it schemaItem) int64 { return it.ChangedAt }
	default:
		return
	}
	slices.SortStableFunc(items, func(a, b schemaItem) int {
		return cmp.Or(cmp.Compare(key(b), key(a)), strings.Compare(a.Subject, b.Subject))
	})
}

// schemaSummary counts the whole registry, whatever the filters. Changed, Unsigned, Registered and New are of the period.
type schemaSummary struct {
	// Versions is the sum of the versions the registry holds; Inherited the subjects that follow the global level, NoControl
	// those whose level is NONE.
	Versions  int `json:"versions"`
	Inherited int `json:"inherited"`
	NoControl int `json:"no_control"`
	// Changed are the subjects changed in the period, Unsigned those among them whose change has no author.
	Changed  int `json:"changed"`
	Unsigned int `json:"unsigned"`
	// Registered is how many versions were registered in the period; New how many subjects were first seen in it, after the
	// start of the following.
	Registered int `json:"registered"`
	New        int `json:"new"`
	// TopicAbsent are the subjects named after a topic that the cluster does not have; absent while it was not read.
	TopicAbsent *int `json:"topic_absent,omitempty"`
	// Broken are those among the changed subjects whose last version does not hold what their level asks, Unjudged those for
	// which this could not be told. A Broken of 0 is not said while one is not judged.
	Broken   int `json:"broken"`
	Unjudged int `json:"unjudged"`
	// changesUnread: the history was not read, so Changed, Unsigned, Registered, Broken and Unjudged are not known.
	changesUnread bool
}

// MarshalJSON leaves out the counts that are not known: 0 would say that nothing changed.
func (s schemaSummary) MarshalJSON() ([]byte, error) {
	type plain schemaSummary
	raw, err := json.Marshal(plain(s))
	unsaid := s.Broken == 0 && s.Unjudged > 0
	if err != nil || !s.changesUnread && !unsaid {
		return raw, err
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	unknown := []string{"broken"}
	if s.changesUnread {
		unknown = []string{"changed", "unsigned", "registered", "broken", "unjudged"}
	}
	for _, k := range unknown {
		delete(m, k)
	}
	return json.Marshal(m)
}

// summarize counts the registry. registered is the versions registered in the period (from the history), first gives when
// the collection first saw a subject, follow when the following began (0: not begun, no subject is new).
func summarize(items []schemaItem, q schemaQuery, registered int, first func(string) int64, follow int64) schemaSummary {
	s := schemaSummary{Registered: registered, TopicAbsent: new(int)}
	for _, it := range items {
		s.Versions += it.Versions
		if it.Err == "" && !it.Unread {
			if it.Own == "" {
				s.Inherited++
			}
			if levelFamily(it.Level) == "NONE" {
				s.NoControl++
			}
		}
		if it.NoTopic == noTopicAbsent {
			*s.TopicAbsent++
		}
		if q.changed(it) {
			if it.Broken != "" {
				s.Broken++
			} else if it.unjudged {
				s.Unjudged++
			}
			s.Changed++
			if it.Unsigned {
				s.Unsigned++
			}
		}
		if f := first(it.Subject); follow > 0 && f > follow && f >= q.SinceMs {
			s.New++
		}
	}
	return s
}

// schemaLevels counts the subjects of a list by family of level; the ones whose detail is not read are not counted.
func schemaLevels(items []schemaItem) map[string]int {
	out := map[string]int{}
	for _, it := range items {
		if it.Err == "" && !it.Unread && it.Level != "" {
			out[levelFamily(it.Level)]++
		}
	}
	return out
}
