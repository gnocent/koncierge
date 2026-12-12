// Package schemalog reads the topic where a Schema Registry keeps its schemas (_schemas by default) to date what the
// registry's API does not date: when a version was registered, when a level or a mode was set, when something was
// deleted. It decodes the records of the topic; it never rebuilds the state of the registry from them (the API says
// what is current), and it keeps no text beyond what a record carries.
//
// The forms below were recorded from Confluent Schema Registry 7.9.1 and Karapace 6.2.4 (testdata/): Apicurio and
// Redpanda write other things, which are counted and left.
package schemalog

import (
	"bytes"
	"encoding/json"
	"strings"
)

// The kinds of change a record tells.
const (
	TypeSchema        = "schema"         // a version registered, or rewritten (Deleted: a soft deletion)
	TypeLevel         = "level"          // the level of a subject, or the global one (Subject ""); Gone: removed
	TypeMode          = "mode"           // the mode of a subject, or the global one; Gone: removed
	TypeDeleteSubject = "delete_subject" // every version up to UpTo, softly
	TypeClearSubject  = "clear_subject"  // every version, for good
)

// What a record that tells no change is, and why it is counted.
const (
	SkipNoop       = "noop"       // written by the registry to check that it leads
	SkipContext    = "context"    // the creation of a context
	SkipAssoc      = "assoc"      // an association of a subject with a resource
	SkipUnknown    = "unknown"    // a type of key this version does not know
	SkipUnreadable = "unreadable" // a key or a value that is not what the type says
)

// Record is what the topic holds, as read.
type Record struct {
	Offset int64
	TimeMs int64 // the timestamp of the record
	Key    []byte
	Value  []byte // nil or empty: a deletion
}

// Reference is a schema that another refers to.
type Reference struct {
	Name    string `json:"name"`
	Subject string `json:"subject"`
	Version int    `json:"version"`
}

// Change is what one record tells.
type Change struct {
	Type    string
	Subject string // "": global; a subject of a context is written :.context:name
	Version int
	ID      int
	Deleted bool   // schema: the value is a rewrite with deleted: true
	Gone    bool   // the record is a deletion (null or empty value): a version for good, or a level or a mode removed
	Value   string // level or mode set
	UpTo    int    // delete_subject: the last version it reaches
	// Schema, when the record carries one: its type (AVRO when it says nothing), its text and its references.
	SchemaType string
	Schema     string
	References []Reference
	// TimeMs is the date of the record: the createTs of a version registered when the value has one (Exact), else the
	// timestamp of the record, which is the date the registry wrote it. The record of a soft deletion is the version
	// rewritten with deleted: true: its timestamp is the date of the deletion, never the createTs, which is when the
	// version was registered (CreatedMs).
	TimeMs int64
	Exact  bool // TimeMs is a createTs: the date the version was registered
	// CreatedMs is the createTs the value carries, whatever the record is; 0 when it has none.
	CreatedMs int64
	Offset    int64
	// Prev is the version of the same subject that this one follows, as the reader last saw it: what the summary
	// of this version is made against. Nil when the reader has not seen one (see Reader).
	Prev *Prev
}

// Prev is the schema of the version before.
type Prev struct {
	Version    int
	SchemaType string
	Schema     string
	References []Reference
}

type key struct {
	Type    string  `json:"keytype"`
	Subject *string `json:"subject"`
	Version int     `json:"version"`
}

type value struct {
	Subject    string      `json:"subject"`
	Version    int         `json:"version"`
	ID         int         `json:"id"`
	SchemaType string      `json:"schemaType"`
	Schema     string      `json:"schema"`
	References []Reference `json:"references"`
	Deleted    bool        `json:"deleted"`
	CreateTs   int64       `json:"createTs"`
	Level      string      `json:"compatibilityLevel"`
	Mode       string      `json:"mode"`
}

// Decode reads a record. A record that tells no change gives a Skip and no Change. A tombstone (a value null for
// Confluent, empty for Karapace) is a deletion.
func Decode(r Record) (Change, string) {
	var k key
	if err := json.Unmarshal(r.Key, &k); err != nil {
		return Change{}, SkipUnreadable
	}
	c := Change{TimeMs: r.TimeMs, Offset: r.Offset}
	subject := ""
	if k.Subject != nil {
		subject = *k.Subject
	}
	gone := len(bytes.TrimSpace(r.Value)) == 0
	var v value
	if !gone {
		if err := json.Unmarshal(r.Value, &v); err != nil {
			return Change{}, SkipUnreadable
		}
	}
	switch strings.ToUpper(k.Type) {
	case "NOOP":
		return Change{}, SkipNoop
	case "CONTEXT":
		return Change{}, SkipContext
	case "ASSOC":
		return Change{}, SkipAssoc
	case "SCHEMA":
		if subject == "" || k.Version <= 0 {
			return Change{}, SkipUnreadable
		}
		c.Type, c.Subject, c.Version, c.Gone = TypeSchema, subject, k.Version, gone
		if !gone {
			c.ID, c.Deleted = v.ID, v.Deleted
			c.SchemaType, c.Schema, c.References = v.SchemaType, v.Schema, v.References
			if c.SchemaType == "" {
				c.SchemaType = "AVRO"
			}
			if c.CreatedMs = max(v.CreateTs, 0); c.CreatedMs > 0 && !c.Deleted {
				c.TimeMs, c.Exact = c.CreatedMs, true
			}
		}
	case "CONFIG":
		c.Type, c.Subject, c.Gone, c.Value = TypeLevel, subject, gone, v.Level
	case "MODE":
		c.Type, c.Subject, c.Gone, c.Value = TypeMode, subject, gone, v.Mode
	case "DELETE_SUBJECT", "CLEAR_SUBJECT":
		// CLEAR_SUBJECT is read as the code of the registry writes it, and was not checked on a bench: not verified.
		if subject == "" {
			return Change{}, SkipUnreadable
		}
		c.Type, c.Subject, c.UpTo = TypeDeleteSubject, subject, v.Version
		if strings.EqualFold(k.Type, "CLEAR_SUBJECT") {
			c.Type = TypeClearSubject
		}
	default:
		return Change{}, SkipUnknown
	}
	return c, ""
}

// SplitContext gives the context and the name of a subject written :.context:name; a subject of the default context
// is given with an empty context.
func SplitContext(subject string) (context, name string) {
	if strings.HasPrefix(subject, ":") {
		if i := strings.Index(subject[1:], ":"); i >= 0 {
			return subject[1 : i+1], subject[i+2:]
		}
	}
	return "", subject
}
