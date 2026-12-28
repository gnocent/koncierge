// Package semdiff says what changed in the content of a schema between two versions: the fields added, removed or
// changed, and, for Avro only, what the change means for the levels of compatibility (BACKWARD, FORWARD, FULL).
// It reads the text of the schemas and nothing else: no registry, no cluster.
package semdiff

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// The kinds of change.
const (
	FieldAdded     = "field_added"
	FieldRemoved   = "field_removed"
	TypeChanged    = "type_changed"
	DefaultAdded   = "default_added"
	DefaultRemoved = "default_removed"
	DefaultChanged = "default_changed"
	SymbolsAdded   = "symbols_added"
	SymbolsRemoved = "symbols_removed"
	RequiredAdded  = "required_added"   // JSON Schema: a property became required
	RequiredLifted = "required_removed" // JSON Schema: a property is no longer required
	NameChanged    = "name_changed"     // Protobuf: the same number under another name
	NumberReused   = "number_reused"    // Protobuf: a number that held a field now holds another
)

// Change is one difference: Path is the field, with its parents (orders.items.sku), Old and New what it was and is.
type Change struct {
	Path string `json:"path"`
	Kind string `json:"kind"`
	Old  string `json:"old,omitempty"`
	New  string `json:"new,omitempty"`
}

// Summary is what a version is told by in a line: "+1 field, -1 field, 7 fields". The names are the first five.
type Summary struct {
	Fields   int      `json:"fields"` // the fields of the newer version
	Added    int      `json:"added"`
	Removed  int      `json:"removed"`
	Changed  int      `json:"changed"` // type, default, symbols or requirement changed
	AddedN   []string `json:"added_names,omitempty"`
	RemovedN []string `json:"removed_names,omitempty"`
	ChangedN []string `json:"changed_names,omitempty"`
}

// Problem is one reason why a direction of compatibility does not hold.
type Problem struct {
	Path string `json:"path"`
	Why  string `json:"why"` // a stable code: see the constants of impact.go
}

// Verdict is the judgement of a change by the rules of the Avro specification (Schema Resolution): Backward is "the
// newer schema reads the data written with the older" (consumers upgrade first), Forward "the older reads the newer".
type Verdict struct {
	Backward bool      `json:"backward"`
	Forward  bool      `json:"forward"`
	Full     bool      `json:"full"`
	Breaks   []Problem `json:"breaks,omitempty"` // what breaks, each with the direction in Why's prefix: backward: or forward:
	// Risks: what is read but misread, in neither direction's judgement: its Why has the prefix "read:".
	Risks []Problem `json:"risks,omitempty"`
	// Partial: a named type that the schemas share with others could not be followed here: the verdict is not to be told.
	Partial bool `json:"partial,omitempty"`
}

// MarshalJSON leaves the directions and their causes out of a partial verdict: they are not known.
func (v Verdict) MarshalJSON() ([]byte, error) {
	if v.Partial {
		return []byte(`{"partial":true}`), nil
	}
	type plain Verdict
	return json.Marshal(plain(v))
}

// Result is the difference of two versions. Verdict is nil when the format has none (only Avro is judged).
type Result struct {
	Format    string   `json:"format"`
	Changes   []Change `json:"changes"`
	FieldsOld int      `json:"fields_old"`
	FieldsNew int      `json:"fields_new"`
	Summary   Summary  `json:"summary"`
	Verdict   *Verdict `json:"verdict,omitempty"`
	// Fields are both versions laid side by side; General are the causes of the verdict that no field holds.
	Fields  []Row    `json:"fields,omitempty"`
	General []string `json:"general,omitempty"`
	// Unfollowed: a reference of a JSON Schema could not be followed: what it says was not compared.
	Unfollowed bool `json:"-"`
}

// ErrUnreadable says that a text is not a schema of its format.
var ErrUnreadable = errors.New("the text is not a schema that can be compared")

// ErrFormat says that the format is not one the package knows.
var ErrFormat = errors.New("format not compared")

// Refs are the texts of the schemas that a schema refers to, by the name the registry gives them (the $ref of a JSON
// Schema, the import of a Protobuf).
type Refs map[string]string

// Diff compares two versions of a schema of the given format (AVRO, JSON, PROTOBUF). Texts are the schema texts of
// the registry.
func Diff(format, older, newer string) (*Result, error) {
	return DiffRefs(format, older, newer, nil, nil)
}

// DiffRefs is Diff with the schemas that each version refers to. A reference that is not given is not followed.
func DiffRefs(format, older, newer string, oldRefs, newRefs Refs) (*Result, error) {
	switch strings.ToUpper(format) {
	case "AVRO", "":
		return diffAvro(older, newer, oldRefs, newRefs)
	case "JSON":
		return diffJSON(older, newer, oldRefs, newRefs)
	case "PROTOBUF":
		return diffProtobuf(older, newer, oldRefs, newRefs)
	}
	return nil, fmt.Errorf("%w: %s", ErrFormat, format)
}

const maxNames = 5

// count tells a version by its lines, the one rule for every reader: the fields of each version, and those added,
// removed or changed.
func (r *Result) count() {
	r.FieldsOld, r.FieldsNew = 0, 0
	s := Summary{}
	add := func(n *int, names *[]string, name string) {
		*n++
		if len(*names) < maxNames {
			*names = append(*names, name)
		}
	}
	for _, row := range r.Fields {
		if row.Old != nil {
			r.FieldsOld++
		}
		if row.New != nil {
			r.FieldsNew++
		}
		switch row.State {
		case Added:
			add(&s.Added, &s.AddedN, row.New.Path)
		case Removed:
			add(&s.Removed, &s.RemovedN, row.Old.Path)
		case Changed:
			add(&s.Changed, &s.ChangedN, row.New.Path)
		}
	}
	if s.Added+s.Removed+s.Changed == 0 && len(r.Changes) > 0 {
		add(&s.Changed, &s.ChangedN, r.Changes[0].Path) // a change that no line holds: not "nothing changed"
	}
	s.Fields = r.FieldsNew
	r.Summary = s
}
