package decode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
	"golang.org/x/text/language"
	textmsg "golang.org/x/text/message"

	"koncierge/internal/registry"
)

// jsonRoot is the address that the schema being checked is given: the library wants one, and
// the relative $ref of the schema are resolved from it. It is never fetched.
const jsonRoot = "koncierge-schema:///root.json"

// jsonSchema is the JSON Schema of a codec, compiled when a message is first written with it: a
// message is read without it, and a schema that does not compile must not stop the reading.
type jsonSchema struct {
	src registry.Schema
	mu  sync.Mutex
	sch *jsonschema.Schema
}

// jsonRefs are the schemas that a JSON Schema refers to, by the name that the registry gives them
// (the $ref of the schema). It is the only source of a $ref: the library calls Load for an address
// that it does not know, and Load never goes to the network or the disk.
type jsonRefs map[string]any

func (r jsonRefs) Load(addr string) (any, error) {
	for name, doc := range r {
		if addr == name {
			return doc, nil
		}
		// A relative name is read from the address of the schema, or from the $id that it declares.
		if u, err := url.Parse(name); err == nil && !u.IsAbs() && strings.HasSuffix(addr, "/"+strings.TrimPrefix(name, "./")) {
			return doc, nil
		}
	}
	return nil, errors.New("it is not one of the references that the Schema Registry gives for the schema, and a reference is not fetched")
}

// loadJSONRefs reads the schemas that a schema refers to, and theirs, as documents.
func (d *Decoder) loadJSONRefs(ctx context.Context, docs jsonRefs, refs []registry.Reference, seen map[ref]bool) error {
	for _, r := range refs {
		key := ref{Subject: r.Subject, Version: r.Version}
		if seen[key] {
			continue
		}
		if seen[key] = true; len(seen) > maxFiles {
			return &invalid{fmt.Errorf("more than %d referenced schemas", maxFiles)}
		}
		rs, err := d.reg.Version(ctx, qualified(ctx, r.Subject), r.Version)
		if err != nil {
			return err
		}
		doc, err := jsonschema.UnmarshalJSON(strings.NewReader(rs.Schema))
		if err != nil {
			return &invalid{fmt.Errorf("reference %s: %w", r.Name, err)}
		}
		docs[r.Name] = doc
		if err := d.loadJSONRefs(ctx, docs, rs.References, seen); err != nil {
			return err
		}
	}
	return nil
}

// jsonSchemaOf compiles the JSON Schema of a codec, once. A schema without $schema is draft-07, as
// the serializers of Confluent have it; the others are the drafts that the library knows (4 to 2020-12).
// A failure that may pass (the registry does not answer) is not kept.
func (d *Decoder) jsonSchemaOf(ctx context.Context, id int, c *codec) (*jsonschema.Schema, error) {
	j := c.json
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.sch != nil {
		return j.sch, nil
	}
	fctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	refs := jsonRefs{}
	err := d.loadJSONRefs(fctx, refs, j.src.References, map[ref]bool{})
	var inv *invalid
	switch {
	case errors.As(err, &inv):
		return nil, fmt.Errorf("schema %d (JSON Schema) is not valid: %w", id, err)
	case err != nil && registry.NotFound(err):
		return nil, fmt.Errorf("schema %d refers to a schema that cannot be had: %s", id, viaRegistry(fctx, err))
	case err != nil:
		return nil, unavailable{fmt.Errorf("schema %d refers to a schema that cannot be had: %s", id, viaRegistry(fctx, err))}
	}
	doc, err := jsonschema.UnmarshalJSON(strings.NewReader(j.src.Schema))
	if err != nil {
		return nil, fmt.Errorf("schema %d (JSON Schema) is not valid: it is not JSON", id)
	}
	comp := jsonschema.NewCompiler()
	comp.DefaultDraft(jsonschema.Draft7)
	comp.UseLoader(refs)
	var sch *jsonschema.Schema
	if err = comp.AddResource(jsonRoot, doc); err == nil {
		sch, err = comp.Compile(jsonRoot)
	}
	if err != nil {
		return nil, fmt.Errorf("schema %d (JSON Schema) is not valid: %v", id, err)
	}
	j.sch = sch
	return sch, nil
}

// checkJSON refuses a message that the JSON Schema of the codec does not take, as the Avro
// encoder does: by its path in the JSON, and the reason.
func (d *Decoder) checkJSON(ctx context.Context, id int, c *codec, js []byte) (err error) {
	// The schema comes from any writer of the registry, as for the other types.
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("checking it failed (%v)", p)
		}
	}()
	dec := json.NewDecoder(bytes.NewReader(js))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		// A syntax error says the character that it found, which is the data.
		return &valueError{fmt.Errorf("the data is not JSON: %w", err), "the data is not JSON"}
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errors.New("the data is not JSON: there is text after the value")
	}
	sch, err := d.jsonSchemaOf(ctx, id, c)
	if err != nil {
		return err
	}
	err = sch.Validate(v)
	var ve *jsonschema.ValidationError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &ve):
		var faults []*fieldError
		collectFaults(ve, v, &faults)
		if len(faults) == 0 {
			return &fieldError{"", "the data does not conform to the JSON Schema"}
		}
		first := faults[0]
		if n := len(faults) - 1; n > 0 {
			return &fieldError{first.path, fmt.Sprintf("%s (and %d more faults)", first.msg, n)}
		}
		return first
	}
	return fmt.Errorf("the data cannot be checked against the JSON Schema: %v", err)
}

var english = textmsg.NewPrinter(language.English)

// collectFaults lists the leaves of the errors of the library: the keyword that failed, where, and
// why. The groups that only hold others (allOf, $ref, the schema itself) say nothing of their own;
// anyOf, oneOf and not do, since their branches are alternatives and none is the fault.
func collectFaults(ve *jsonschema.ValidationError, v any, out *[]*fieldError) {
	switch ve.ErrorKind.(type) {
	case *kind.AnyOf, *kind.OneOf, *kind.Not:
		*out = append(*out, faultOf(ve, v))
		return
	}
	if len(ve.Causes) == 0 {
		*out = append(*out, faultOf(ve, v))
		return
	}
	for _, c := range ve.Causes {
		collectFaults(c, v, out)
	}
}

// faultOf words a leaf. A missing property and a property that is too many are named by their
// own path, as the field at fault. What cites the value that was written is marked as such (see
// shown), as the Avro encoder does, for Redacted.
func faultOf(ve *jsonschema.ValidationError, root any) *fieldError {
	at := pathIn(root, ve.InstanceLocation)
	switch k := ve.ErrorKind.(type) {
	case *kind.Required:
		return &fieldError{sub(at, k.Missing[0]), "missing, and the schema requires it"}
	case *kind.AdditionalProperties:
		return &fieldError{sub(at, k.Properties[0]), "additional property, which the schema does not allow"}
	case *kind.Pattern:
		return &fieldError{at, fmt.Sprintf("%s does not match pattern '%s'", shown(k.Got), k.Want)}
	case *kind.Format:
		return &fieldError{at, fmt.Sprintf("%s is not valid %s", shown(k.Got), k.Want)}
	case *kind.Minimum:
		return &fieldError{at, fmt.Sprintf("minimum: got %s, want %s", valueOpen+ratText(k.Got)+valueClose, ratText(k.Want))}
	case *kind.Maximum:
		return &fieldError{at, fmt.Sprintf("maximum: got %s, want %s", valueOpen+ratText(k.Got)+valueClose, ratText(k.Want))}
	case *kind.ExclusiveMinimum:
		return &fieldError{at, fmt.Sprintf("exclusiveMinimum: got %s, want %s", valueOpen+ratText(k.Got)+valueClose, ratText(k.Want))}
	case *kind.ExclusiveMaximum:
		return &fieldError{at, fmt.Sprintf("exclusiveMaximum: got %s, want %s", valueOpen+ratText(k.Got)+valueClose, ratText(k.Want))}
	case *kind.MultipleOf:
		return &fieldError{at, fmt.Sprintf("multipleOf: got %s, want %s", valueOpen+ratText(k.Got)+valueClose, ratText(k.Want))}
	case *kind.PropertyNames:
		return &fieldError{at, fmt.Sprintf("the property name %s is refused by the schema", shown(k.Property))}
	}
	return &fieldError{at, ve.ErrorKind.LocalizedString(english)}
}

// pathIn writes where a location is in the JSON, as the Avro encoder does (a.b[2].c): the
// library gives the steps, and the value says which are the members of an array.
func pathIn(v any, steps []string) string {
	var b strings.Builder
	for _, s := range steps {
		if arr, ok := v.([]any); ok {
			b.WriteString("[" + s + "]")
			if i := atoi(s); i >= 0 && i < len(arr) {
				v = arr[i]
			} else {
				v = nil
			}
			continue
		}
		if b.Len() > 0 {
			b.WriteByte('.')
		}
		b.WriteString(s)
		m, _ := v.(map[string]any)
		v = m[s]
	}
	return b.String()
}

func atoi(s string) int {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' || n > 1<<30 {
			return -1
		}
		n = n*10 + int(r-'0')
	}
	if s == "" {
		return -1
	}
	return n
}

// ratText writes a number of a refusal the way the library does.
func ratText(r *big.Rat) string {
	f, _ := r.Float64()
	return strconv.FormatFloat(f, 'g', -1, 64)
}
