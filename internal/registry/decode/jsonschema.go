package decode

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/big"
	"net/url"
	"slices"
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
	// names are the property names that the schema and its references declare, set with sch.
	names declaredNames
}

// declaredNames tells the names of a schema from those that the author of a message wrote.
type declaredNames map[string]bool

// path is a property name as a step of a path: marked as written by the author when no schema declares it.
func (n declaredNames) path(name string) string {
	if n[name] {
		return name
	}
	return authored(name)
}

// add collects the names under "properties" and "required", at any depth.
func (n declaredNames) add(doc any) {
	switch x := doc.(type) {
	case map[string]any:
		if props, ok := x["properties"].(map[string]any); ok {
			for name := range props {
				n[name] = true
			}
		}
		if required, ok := x["required"].([]any); ok {
			for _, name := range required {
				if s, ok := name.(string); ok {
					n[s] = true
				}
			}
		}
		for _, v := range x {
			n.add(v)
		}
	case []any:
		for _, v := range x {
			n.add(v)
		}
	}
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
	names := declaredNames{}
	names.add(doc)
	for _, ref := range refs {
		names.add(ref)
	}
	j.sch, j.names = sch, names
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
		leaves := orderedLeaves(sch, v, ve)
		if len(leaves) == 0 {
			return &fieldError{"", "the data does not conform to the JSON Schema"}
		}
		first := faultOf(leaves[0], v, c.json.names)
		if n := len(leaves) - 1; n > 0 {
			return &fieldError{first.path, fmt.Sprintf("%s (and %d more faults)", first.msg, n)}
		}
		return first
	}
	return fmt.Errorf("the data cannot be checked against the JSON Schema: %v", err)
}

var english = textmsg.NewPrinter(language.English)

// orderedLeaves are the leaves of faultLeaves in an order that does not change from a run to the next
// (the library visits the properties in none): by place, the items of an array by rank, then by keyword.
func orderedLeaves(sch *jsonschema.Schema, v any, ve *jsonschema.ValidationError) []*jsonschema.ValidationError {
	var leaves []*jsonschema.ValidationError
	faultLeaves(ve, &leaves)
	placeNames(sch, v, leaves)
	name := func(l *jsonschema.ValidationError) string {
		if k, ok := l.ErrorKind.(*kind.PropertyNames); ok {
			return k.Property
		}
		return ""
	}
	for _, l := range leaves {
		if k, ok := l.ErrorKind.(*kind.AdditionalProperties); ok {
			slices.Sort(k.Properties)
		}
	}
	slices.SortStableFunc(leaves, func(a, b *jsonschema.ValidationError) int {
		return cmp.Or(slices.CompareFunc(a.InstanceLocation, b.InstanceLocation, compareSteps),
			slices.Compare(a.ErrorKind.KeywordPath(), b.ErrorKind.KeywordPath()),
			strings.Compare(name(a), name(b)), strings.Compare(a.SchemaURL, b.SchemaURL))
	})
	return leaves
}

// placeNames gives the refusals of a name their place again. The library (v6.0.3) leaves in them the array in which it goes on
// writing the path of the values that it visits next: its length holds, its steps may be those of another value. The object at
// fault is the one, at that depth and with that name, whose refusal goes away with the name.
func placeNames(sch *jsonschema.Schema, v any, leaves []*jsonschema.ValidationError) {
	refused := func(url, name string) (n int) {
		var ve *jsonschema.ValidationError
		if errors.As(sch.Validate(v), &ve) {
			var now []*jsonschema.ValidationError
			faultLeaves(ve, &now)
			for _, l := range now {
				if k, ok := l.ErrorKind.(*kind.PropertyNames); ok && l.SchemaURL == url && k.Property == name {
					n++
				}
			}
		}
		return n
	}
	taken := map[string]bool{}
	for _, l := range leaves {
		k, ok := l.ErrorKind.(*kind.PropertyNames)
		if !ok {
			continue
		}
		var at [][]string
		objectsWith(v, k.Property, len(l.InstanceLocation), nil, &at)
		at = slices.DeleteFunc(at, func(p []string) bool { return taken[l.SchemaURL+"\x00"+k.Property+"\x00"+strings.Join(p, "\x00")] })
		for i, p := range at {
			// The last one left needs no proof, and past MaxRefusals of them none is asked for.
			if i < len(at)-1 && i < MaxRefusals {
				before, obj := refused(l.SchemaURL, k.Property), objectAt(v, p)
				held := obj[k.Property]
				delete(obj, k.Property)
				after := refused(l.SchemaURL, k.Property)
				if obj[k.Property] = held; after >= before {
					continue
				}
			}
			l.InstanceLocation = p
			taken[l.SchemaURL+"\x00"+k.Property+"\x00"+strings.Join(p, "\x00")] = true
			break
		}
	}
}

// objectsWith lists the places of the objects that hold a property name, depth steps under v, in an order that does not change.
func objectsWith(v any, name string, depth int, at []string, out *[][]string) {
	switch x := v.(type) {
	case map[string]any:
		if depth == 0 {
			if _, ok := x[name]; ok {
				*out = append(*out, slices.Clone(at))
			}
			return
		}
		for _, k := range slices.Sorted(maps.Keys(x)) {
			objectsWith(x[k], name, depth-1, append(at, k), out)
		}
	case []any:
		if depth > 0 {
			for i, e := range x {
				objectsWith(e, name, depth-1, append(at, strconv.Itoa(i)), out)
			}
		}
	}
}

func objectAt(v any, at []string) map[string]any {
	for _, s := range at {
		if list, ok := v.([]any); ok {
			v = list[atoi(s)]
		} else {
			v = v.(map[string]any)[s]
		}
	}
	return v.(map[string]any)
}

func compareSteps(a, b string) int {
	if i, j := atoi(a), atoi(b); i >= 0 && j >= 0 {
		return cmp.Compare(i, j)
	}
	return strings.Compare(a, b)
}

// faultLeaves lists the leaves of the errors of the library: the keyword that failed, where, and
// why. The groups that only hold others (allOf, $ref, the schema itself) say nothing of their own;
// anyOf, oneOf, not and contains do, since their causes are alternatives and none is the fault, and
// propertyNames, whose causes are about a name and not about a value of the message.
func faultLeaves(ve *jsonschema.ValidationError, out *[]*jsonschema.ValidationError) {
	switch ve.ErrorKind.(type) {
	case *kind.AnyOf, *kind.OneOf, *kind.Not, *kind.Contains, *kind.MinContains, *kind.PropertyNames:
		*out = append(*out, ve)
		return
	}
	if len(ve.Causes) == 0 {
		*out = append(*out, ve)
		return
	}
	for _, c := range ve.Causes {
		faultLeaves(c, out)
	}
}

// faultOf words a leaf. A missing property and a property that is too many are named by their
// own path, as the field at fault. What cites the value that was written is marked as such (see
// shown), as the Avro encoder does, for Redacted.
func faultOf(ve *jsonschema.ValidationError, root any, names declaredNames) *fieldError {
	at := pathIn(root, ve.InstanceLocation, names)
	switch k := ve.ErrorKind.(type) {
	case *kind.Required:
		return &fieldError{sub(at, k.Missing[0]), "missing, and the schema requires it"}
	case *kind.AdditionalProperties:
		return &fieldError{sub(at, names.path(k.Properties[0])), "additional property, which the schema does not allow"}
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
	// The library says how long what was written is, or which of its items: marked, as the values are.
	case *kind.MinLength:
		return &fieldError{at, fmt.Sprintf("minLength: got %s, want %d", num(int64(k.Got)), k.Want)}
	case *kind.MaxLength:
		return &fieldError{at, fmt.Sprintf("maxLength: got %s, want %d", num(int64(k.Got)), k.Want)}
	case *kind.MinItems:
		return &fieldError{at, fmt.Sprintf("minItems: got %s, want %d", num(int64(k.Got)), k.Want)}
	case *kind.MaxItems:
		return &fieldError{at, fmt.Sprintf("maxItems: got %s, want %d", num(int64(k.Got)), k.Want)}
	case *kind.MinProperties:
		return &fieldError{at, fmt.Sprintf("minProperties: got %s, want %d", num(int64(k.Got)), k.Want)}
	case *kind.MaxProperties:
		return &fieldError{at, fmt.Sprintf("maxProperties: got %s, want %d", num(int64(k.Got)), k.Want)}
	case *kind.AdditionalItems:
		return &fieldError{at, fmt.Sprintf("last %s additionalItem(s) not allowed", num(int64(k.Count)))}
	case *kind.UniqueItems:
		return &fieldError{at, fmt.Sprintf("items at %s and %s are equal", num(int64(k.Duplicates[0])), num(int64(k.Duplicates[1])))}
	case *kind.MinContains:
		return &fieldError{at, fmt.Sprintf("min %d items required to match contains schema, but %s matched", k.Want, num(int64(len(k.Got))))}
	case *kind.MaxContains:
		return &fieldError{at, fmt.Sprintf("max %d items required to match contains schema, but %s matched", k.Want, num(int64(len(k.Got))))}
	}
	return &fieldError{at, ve.ErrorKind.LocalizedString(english)}
}

// pathIn writes where a location is in the JSON, as the Avro encoder does (a.b[2].c): the
// library gives the steps, and the value says which are the members of an array.
func pathIn(v any, steps []string, names declaredNames) string {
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
		b.WriteString(names.path(s))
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
