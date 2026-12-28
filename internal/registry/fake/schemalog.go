package fake

import (
	"encoding/json"
	"sort"
	"strconv"
	"time"
)

// The simulated registry can keep its history in a topic, as Confluent's does in _schemas: a journal that it writes
// to at each change (SetJournal), and the history of what Demo holds, dated in the past (History). The records are the
// ones recorded from Confluent Schema Registry 7.9.1 (internal/schemalog/testdata): the key says the type, the value
// the content, a deletion for good is a key with no value.

// TopicName is the topic where the simulated registry keeps its history.
const TopicName = "_schemas"

// Record is one record of the topic of the registry. A nil Value is a deletion for good.
type Record struct {
	Key   []byte
	Value []byte
}

// Dated is a Record with the date of its writing.
type Dated struct {
	Record
	At time.Time
}

// SetJournal has every change of the registry written, as it is made, by f. It is called with the registry locked:
// f must not call the registry.
func (r *Registry) SetJournal(f func(Record)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.journal = f
}

func jsonBytes(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

func (r *Registry) emit(key any, value any) {
	if r.journal == nil {
		return
	}
	rec := Record{Key: jsonBytes(key)}
	if value != nil {
		rec.Value = jsonBytes(value)
	}
	r.journal(rec)
}

type schemaKey struct {
	Type    string `json:"keytype"`
	Subject string `json:"subject"`
	Version int    `json:"version"`
	Magic   int    `json:"magic"`
}

type schemaValue struct {
	Subject    string `json:"subject"`
	Version    int    `json:"version"`
	ID         int    `json:"id"`
	SchemaType string `json:"schemaType,omitempty"`
	References []Ref  `json:"references,omitempty"`
	Schema     string `json:"schema"`
	Deleted    bool   `json:"deleted"`
}

func (r *Registry) schemaRecord(subject string, v version) (any, any) {
	s := r.schemas[v.id-1]
	val := schemaValue{Subject: subject, Version: v.n, ID: v.id, References: s.refs, Schema: s.text, Deleted: v.deleted}
	if s.typ != Avro {
		val.SchemaType = s.typ
	}
	return schemaKey{"SCHEMA", subject, v.n, 1}, val
}

// emitSchema writes a version, registered or rewritten as deleted.
func (r *Registry) emitSchema(subject string, v version) {
	if r.journal != nil {
		r.emit(r.schemaRecord(subject, v))
	}
}

// emitGone writes the deletion for good of a version.
func (r *Registry) emitGone(subject string, n int) {
	r.emit(schemaKey{"SCHEMA", subject, n, 1}, nil)
}

type configKey struct {
	Type    string  `json:"keytype"`
	Subject *string `json:"subject,omitempty"`
	Magic   int     `json:"magic"`
}

func subjectPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (r *Registry) emitLevel(subject, level string) {
	if level == "" {
		r.emit(configKey{"CONFIG", subjectPtr(subject), 0}, nil)
		return
	}
	r.emit(configKey{"CONFIG", subjectPtr(subject), 0}, struct {
		Subject *string `json:"subject,omitempty"`
		Level   string  `json:"compatibilityLevel"`
	}{subjectPtr(subject), level})
}

func (r *Registry) emitMode(subject, mode string) {
	r.emit(configKey{"MODE", subjectPtr(subject), 0}, struct {
		Subject *string `json:"subject,omitempty"`
		Mode    string  `json:"mode"`
	}{subjectPtr(subject), mode})
}

func (r *Registry) emitSubjectDeleted(subject string, last int) {
	r.emit(configKey{"DELETE_SUBJECT", &subject, 0}, struct {
		Subject string `json:"subject"`
		Version int    `json:"version"`
	}{subject, last})
}

// The days before now that a version of the history of Demo was registered, a level or a mode set, or a version
// deleted softly (the record of a version deleted is rewritten: it carries the date of its deletion, not of its
// registration, as the real one does).
var demoDays = map[string]int{
	"orders-key/1": 600, "orders-value/1": 600, "orders-value/2": 180,
	"payments-key/1": 560, "common-money/1": 540, "payments-value/1": 520,
	"clickstream-value/1": 420, "audit-log-value/1": 360, "hot-events-value/1": 90,
	"legacy-events-value/1": 480, "legacy-events-value/2": 200, "legacy-events-value/3": 300,
	"level:audit-log-value": 330, "mode:": 600,
}

// DemoHistory is Demo with a subject that has had a past: legacy-events-value has three versions, the second of which
// was deleted softly.
func DemoHistory() *Registry {
	r := Demo()
	addLegacy(r)
	return r
}

// addLegacy registers legacy-events-value: three versions, the second one deleted softly.
func addLegacy(r *Registry) {
	const legacy = `{"type":"record","name":"LegacyEvent","namespace":"shop.legacy","fields":[{"name":"id","type":"string"}`
	r.Add("legacy-events-value", Avro, legacy+`]}`)
	r.Add("legacy-events-value", Avro, legacy+`,{"name":"origin","type":"string","default":"unknown"}]}`)
	r.Add("legacy-events-value", Avro, legacy+`,{"name":"origin","type":"string","default":"unknown"},{"name":"batch","type":["null","int"],"default":null}]}`)
	r.mu.Lock()
	for i := range r.subjects["legacy-events-value"] {
		if r.subjects["legacy-events-value"][i].n == 2 {
			r.subjects["legacy-events-value"][i].deleted = true
		}
	}
	r.mu.Unlock()
}

// History gives the records that a registry would have written to get where this one is, dated back from now, the
// oldest first: every version (a version deleted softly once, at the date of its deletion), the levels of the
// subjects, the mode. The registry is read, not changed.
func (r *Registry) History(now time.Time) []Dated {
	r.mu.Lock()
	defer r.mu.Unlock()
	at := func(name string, fallback int) time.Time {
		d, ok := r.days[name]
		if !ok {
			d, ok = demoDays[name]
		}
		if !ok {
			d = fallback
		}
		return now.Add(-time.Duration(d) * 24 * time.Hour)
	}
	var out []Dated
	add := func(when time.Time, key, value any) {
		d := Dated{At: when}
		d.Key = jsonBytes(key)
		if value != nil {
			d.Value = jsonBytes(value)
		}
		out = append(out, d)
	}
	add(at("mode:", 600), configKey{"MODE", nil, 0}, struct {
		Mode string `json:"mode"`
	}{r.mode})
	subjects := make([]string, 0, len(r.subjects))
	for s := range r.subjects {
		subjects = append(subjects, s)
	}
	sort.Strings(subjects)
	for _, s := range subjects {
		for _, v := range r.subjects[s] {
			k, val := r.schemaRecord(s, v)
			add(at(s+"/"+strconv.Itoa(v.n), 30), k, val)
		}
	}
	levels := make([]string, 0, len(r.own))
	for s := range r.own {
		levels = append(levels, s)
	}
	sort.Strings(levels)
	for _, s := range levels {
		add(at("level:"+s, 30), configKey{"CONFIG", &s, 0}, struct {
			Subject string `json:"subject"`
			Level   string `json:"compatibilityLevel"`
		}{s, r.own[s]})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out
}
