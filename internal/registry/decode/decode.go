// Package decode reads the keys and the values that the serializers of the
// Confluent Schema Registry write, and says what they hold in JSON.
//
// The wire format is a magic byte 0, the identifier of the schema on four bytes
// (big-endian) and the data. Protobuf puts between them the path of the message
// in the schema: a count of varints (zigzag), then the index of the message in
// the file, then the index in it of the nested message, and so on; a single 0
// stands for the first message of the file. Avro is its binary encoding, JSON
// Schema is the JSON itself.
//
// The JSON that comes out, indented by two spaces:
//   - Avro: the fields of a record in the order of the schema, a union as the
//     value alone (the branch is not named), bytes and fixed in base64, a decimal
//     as a string, dates and times as RFC 3339 strings, a float that is not a
//     number as the string "NaN", "Infinity" or "-Infinity";
//   - Protobuf: the field names of the .proto file, the 64-bit integers as
//     strings (the JSON mapping of Protobuf), the fields at their default left out;
//   - JSON Schema: the value as it was written; it is not validated.
//
// Schemas never change under their identifier: a Decoder keeps them, compiled,
// up to a bound. A schema that cannot be had is kept as a failure for a short
// moment, so that a registry that does not answer is not asked again for each
// message.
package decode

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/iskorotkov/avro/v2"

	"koncierge/internal/jsonindent"
	"koncierge/internal/registry"
)

const (
	magic     = 0
	headerLen = 5
	// fetchTimeout bounds what one schema costs in calls to the registry,
	// references included: a page of messages must fit in its budget, and a tail
	// must not wait on a registry for long.
	fetchTimeout = 3 * time.Second
	// failureFor is how long a failure is kept before the registry is asked again.
	failureFor = 30 * time.Second
	// maxSchemas bounds the schemas kept, failures included.
	maxSchemas = 1000
	// maxFiles bounds the schemas that one schema refers to, directly or not.
	maxFiles = 64
)

// Info says which schema a message was read with.
type Info struct {
	// Type is registry.Avro, registry.Protobuf or registry.JSONSchema.
	Type string
	ID   int
	// Subject and Version are empty when the registry does not say where the
	// schema is registered, or says several places and none is the one preferred.
	Subject string
	Version int
}

// Result is what a message says.
type Result struct {
	// Text is JSON, indented.
	Text string
	Info Info
}

// HasHeader says whether bytes begin like a message of the wire format: the
// magic byte and room for an identifier. Anything else is not read.
func HasHeader(b []byte) bool { return len(b) >= headerLen && b[0] == magic }

// Decoder reads messages with the schemas of one registry. It is safe for
// concurrent use.
type Decoder struct {
	reg *registry.Client
	now func() time.Time

	mu      sync.Mutex
	entries map[schemaKey]*entry
}

// schemaKey is a schema as the cache has it: an identifier means one schema only within a context of the registry.
type schemaKey struct {
	context string
	id      int
}

type contextKey struct{}

// WithContext says in which context of the registry the schemas of the identifiers are looked for ("" or ".": the default one). It
// travels with ctx so that Decode and the others keep their signature.
func WithContext(ctx context.Context, schemaContext string) context.Context {
	if schemaContext == registry.DefaultContext {
		schemaContext = ""
	}
	return context.WithValue(ctx, contextKey{}, schemaContext)
}

// qualified names a subject of a reference in the context of the reading (":.ctx:subject"), the way the registry names it there;
// a subject that is already qualified, or a reading in the default context, keeps its name.
func qualified(ctx context.Context, subject string) string {
	c := contextOf(ctx)
	if c == "" || strings.HasPrefix(subject, ":") {
		return subject
	}
	return ":" + c + ":" + subject
}

func contextOf(ctx context.Context) string {
	s, _ := ctx.Value(contextKey{}).(string)
	return s
}

// New builds the decoder of a registry; now gives the time that failures are
// kept by (nil: the clock of the machine).
func New(reg *registry.Client, now func() time.Time) *Decoder {
	if now == nil {
		now = time.Now
	}
	return &Decoder{reg: reg, now: now, entries: map[schemaKey]*entry{}}
}

// entry is a schema, or why it could not be had, or a fetch in progress.
type entry struct {
	done      chan struct{} // closed once the entry says what it says
	abandoned bool          // the one who fetched left: nothing was learned
	codec     *codec
	err       error
	until     time.Time // a failure is kept until then
}

// codec is a schema ready to read the messages written with it.
type codec struct {
	typ    string
	places []registry.SubjectVersion
	avro   avro.Schema
	file   protoreflect.FileDescriptor
	json   *jsonSchema // JSON Schema: compiled when a message is written with it
}

// unavailable is a failure that may pass: the registry did not answer, or the time
// allowed ran out before it did. The message may well be readable; the registry, or the
// moment, was not there. A caller that must not lose a message tries again later.
type unavailable struct{ error }

func (e unavailable) Unwrap() error { return e.error }

// Unavailable says whether the error of Decode is one that may pass: the Schema
// Registry cannot be reached, answers an error, or the time ran out. It is not when
// the message or the schema are to blame (an identifier the registry does not know,
// a schema that does not compile, bytes that do not fit it): trying again will not
// change that.
func Unavailable(err error) bool {
	var u unavailable
	return errors.As(err, &u)
}

// errBudget is what a caller is told when its time ran out before the registry
// answered. It says nothing of the registry and is not kept.
var errBudget = unavailable{errors.New("the time allowed ran out before the Schema Registry answered")}

// Decode reads a message that has the header of the wire format. prefer is the
// subject to name when the schema is registered under several: the topic name
// strategy gives <topic>-key and <topic>-value. The error says in a sentence
// why the message cannot be read; it can be shown as it is.
func (d *Decoder) Decode(ctx context.Context, b []byte, prefer string) (Result, error) {
	if !HasHeader(b) {
		return Result{}, errors.New("the bytes do not begin with the header of the Schema Registry")
	}
	id := int(binary.BigEndian.Uint32(b[1:headerLen]))
	c, err := d.lookup(ctx, id)
	if err != nil {
		return Result{}, err
	}
	text, err := c.read(b[headerLen:])
	if err != nil {
		return Result{}, fmt.Errorf("the bytes do not fit schema %d (%s): %w", id, typeName(c.typ), err)
	}
	info := Info{Type: c.typ, ID: id}
	for _, p := range c.places {
		if p.Subject == prefer {
			info.Subject, info.Version = p.Subject, p.Version
			break
		}
	}
	if info.Subject == "" && len(c.places) == 1 {
		info.Subject, info.Version = c.places[0].Subject, c.places[0].Version
	}
	return Result{Text: text, Info: info}, nil
}

func typeName(t string) string {
	switch t {
	case registry.Avro:
		return "Avro"
	case registry.Protobuf:
		return "Protobuf"
	case registry.JSONSchema:
		return "JSON Schema"
	}
	return t
}

// read gives the JSON of data written with the schema. The bytes come from any
// producer: whatever they make the libraries do, it is an error and not a crash.
func (c *codec) read(data []byte) (text string, err error) {
	defer func() {
		if p := recover(); p != nil {
			text, err = "", fmt.Errorf("reading them failed (%v)", p)
		}
	}()
	switch c.typ {
	case registry.Avro:
		return readAvro(c.avro, data)
	case registry.Protobuf:
		return readProtobuf(c.file, data)
	default:
		return readJSON(data)
	}
}

func readJSON(data []byte) (string, error) {
	if !json.Valid(data) {
		return "", errors.New("the data is not JSON")
	}
	return indent(data)
}

// indent lays JSON out; whatever its spaces were, they are replaced. Nested deeper than
// jsonindent.MaxDepth it is left compact (what a message holds comes from any producer).
func indent(raw []byte) (string, error) {
	text, _, ok := jsonindent.Indent(raw)
	if !ok {
		return "", errors.New("the data is not JSON")
	}
	return text, nil
}

// lookup gives the codec of an identifier: kept, or fetched. Callers that want
// the same one wait for the first to have it.
func (d *Decoder) lookup(ctx context.Context, id int) (*codec, error) {
	key := schemaKey{contextOf(ctx), id}
	for {
		d.mu.Lock()
		e, ok := d.entries[key]
		if ok && e.failedFor(d.now()) {
			delete(d.entries, key)
			ok = false
		}
		if !ok {
			e = &entry{done: make(chan struct{})}
			d.makeRoom()
			d.entries[key] = e
			d.mu.Unlock()
			d.resolve(ctx, key, e)
			return e.codec, e.err
		}
		d.mu.Unlock()
		select {
		case <-e.done:
		case <-ctx.Done():
			return nil, errBudget
		}
		if !e.abandoned {
			return e.codec, e.err
		}
	}
}

// failedFor says whether the entry is a failure that has been kept long enough.
func (e *entry) failedFor(now time.Time) bool {
	select {
	case <-e.done:
		return e.err != nil && !e.abandoned && !now.Before(e.until)
	default:
		return false
	}
}

// resolve fetches the codec of an entry and tells those who wait for it.
func (d *Decoder) resolve(ctx context.Context, key schemaKey, e *entry) {
	c, err := d.fetch(ctx, key.id)
	d.mu.Lock()
	if err != nil && ctx.Err() != nil {
		// The caller left or ran out of time: that is not the registry's doing.
		delete(d.entries, key)
		e.abandoned, e.err = true, errBudget
	} else {
		e.codec, e.err = c, err
		if err != nil {
			e.until = d.now().Add(failureFor)
		}
	}
	d.mu.Unlock()
	close(e.done)
}

// makeRoom frees the cache when it is full: the failures go first, being what a
// stream of unknown identifiers fills it with, then whatever is resolved. The
// fetches in progress stay. Called with the lock held.
func (d *Decoder) makeRoom() {
	if len(d.entries) < maxSchemas {
		return
	}
	for _, failures := range []bool{true, false} {
		for k, e := range d.entries {
			select {
			case <-e.done:
				if !failures || e.err != nil {
					delete(d.entries, k)
				}
			default:
			}
		}
		if len(d.entries) < maxSchemas {
			return
		}
	}
}

// invalid is a schema that the registry gave and that cannot be compiled.
type invalid struct{ err error }

func (e *invalid) Error() string { return e.err.Error() }
func (e *invalid) Unwrap() error { return e.err }

// fetch asks the registry for a schema and what it refers to, and compiles it.
func (d *Decoder) fetch(ctx context.Context, id int) (c *codec, err error) {
	// The schemas are written by third parties too, and whoever waits for this one must be told.
	defer func() {
		if p := recover(); p != nil {
			c, err = nil, fmt.Errorf("schema %d cannot be read (%v)", id, p)
		}
	}()
	fctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	s, err := d.reg.SchemaByIDIn(fctx, id, contextOf(ctx))
	if err != nil {
		if registry.NotFound(err) {
			return nil, fmt.Errorf("schema %d is not in the Schema Registry", id)
		}
		return nil, unavailable{fmt.Errorf("schema %d cannot be had: %s", id, viaRegistry(fctx, err))}
	}
	c = &codec{typ: s.Type}
	switch s.Type {
	case registry.Avro:
		c.avro, err = d.parseAvro(fctx, s)
	case registry.Protobuf:
		c.file, err = d.compileProtobuf(fctx, s)
	case registry.JSONSchema:
		c.json = &jsonSchema{src: s}
	default:
		err = &invalid{fmt.Errorf("the type %s is not supported", s.Type)}
	}
	if err != nil {
		var inv *invalid
		if errors.As(err, &inv) {
			return nil, fmt.Errorf("schema %d (%s) is not valid: %w", id, typeName(s.Type), err)
		}
		reason := fmt.Errorf("schema %d refers to a schema that cannot be had: %s", id, viaRegistry(fctx, err))
		if registry.NotFound(err) {
			return nil, reason // the registry answered: it does not have it
		}
		return nil, unavailable{reason}
	}
	// Where it is registered is a help, not a need: older registries lack the route.
	c.places, _ = d.reg.SubjectsOfIDIn(fctx, id, contextOf(ctx))
	return c, nil
}

// viaRegistry says in a few words why a call to the registry failed.
func viaRegistry(ctx context.Context, err error) string {
	if ctx.Err() != nil {
		return fmt.Sprintf("the Schema Registry did not answer within %s", fetchTimeout)
	}
	if registry.NotFound(err) {
		return "the Schema Registry does not have it"
	}
	return err.Error()
}

// ref names a version of a subject, to load it once.
type ref = registry.SubjectVersion
