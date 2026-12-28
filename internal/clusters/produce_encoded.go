package clusters

import (
	"context"
	"maps"
	"strconv"

	"koncierge/internal/api"
	"koncierge/internal/registry"
	"koncierge/internal/registry/decode"
)

// producedSchema is the schema that a message.produce encodes the value (or the key) with:
// the typed text is JSON, and what is sent is the wire format of the Schema Registry, the
// identifier of the schema first. Subject and Version name it, or Latest for the last
// version of the subject. Message is, for Protobuf, the qualified name of the message of
// the file (the first one by default).
type producedSchema struct {
	Subject string `json:"subject"`
	Version int    `json:"version,omitempty"`
	Latest  bool   `json:"latest,omitempty"`
	Message string `json:"message,omitempty"`
}

// checkProducedSchemas refuses a schema that is not named whole, and one on another kind
// than a message to produce, where it would be ignored.
func checkProducedSchemas(b actionBody) error {
	for field, s := range map[string]*producedSchema{"value_schema": b.ValueSchema, "key_schema": b.KeySchema} {
		switch {
		case s == nil:
		case b.Kind != actProduce:
			return api.BadRequest(field + " applies to message.produce, not to " + b.Kind)
		case s.Subject == "":
			return api.BadRequest(field + ": the subject is required")
		case s.Latest && s.Version != 0:
			return api.BadRequest(field + ": a version or latest, not both")
		case !s.Latest && s.Version < 1:
			return api.BadRequest(field + ": name a version (1 or more) or set latest")
		}
	}
	return nil
}

// producedSide is a schema of a message.produce, resolved once for the whole gesture: the messages are
// encoded with it one by one.
type producedSide struct {
	name string // "value" or "key"
	ref  *producedSchema
	id   int
	// info is what the plan says of the schema: its identifier, subject, version and type, and for
	// Protobuf the message.
	info map[string]any
	// usable says that the schema was found: when it is not, the plan is blocked and the messages
	// are shown as they were typed.
	usable bool
}

// produceEncoder encodes the messages of a gesture with the schemas of their value and key.
type produceEncoder struct {
	c *Cluster
	p *prepared
	// value and key are nil when the side has no schema: the text typed is what is sent.
	value, key *producedSide
	// basis is the identifiers of the schemas: a new version, with "latest", makes the plan stale.
	basis map[string]int
}

// newProduceEncoder resolves the schemas of a message.produce, once whatever the number of messages. What
// cannot be done is a blocker that names the side (value or key).
func newProduceEncoder(ctx context.Context, c *Cluster, p *prepared, b actionBody) *produceEncoder {
	e := &produceEncoder{c: c, p: p, basis: map[string]int{}}
	if b.ValueSchema == nil && b.KeySchema == nil {
		return e
	}
	if c.Cfg.SchemaRegistry == nil || c.schemas == nil || c.decoder == nil {
		detail := ""
		if c.schemasErr != nil {
			detail = c.schemasErr.Error()
		}
		e.block(nil, "", "no_schema_registry", detail)
		e.value, e.key = unusable("value", b.ValueSchema), unusable("key", b.KeySchema)
		return e
	}
	e.value, e.key = e.resolve(ctx, "value", b.ValueSchema), e.resolve(ctx, "key", b.KeySchema)
	return e
}

func unusable(name string, ref *producedSchema) *producedSide {
	if ref == nil {
		return nil
	}
	return &producedSide{name: name, ref: ref}
}

// block adds a reason not to go on with, on the message index (nil: on the gesture). part is the side that
// it is about ("key", "value"), empty for neither.
func (e *produceEncoder) block(index *int, part, code, detail string) {
	e.p.plan.Blockers = append(e.p.plan.Blockers, note{Code: code, Part: part, Detail: detail, Index: index})
}

func (e *produceEncoder) resolve(ctx context.Context, name string, ref *producedSchema) *producedSide {
	if ref == nil {
		return nil
	}
	sd := &producedSide{name: name, ref: ref}
	version := ref.Version
	if ref.Latest {
		version = registry.Latest
	}
	s, err := e.c.schemas.Version(ctx, ref.Subject, version)
	switch {
	case registry.NotFound(err):
		e.block(nil, name, "schema_unknown", name+": "+ref.Subject+versionText(ref))
		return sd
	case err != nil:
		e.block(nil, name, "schema_unavailable", name+": "+err.Error())
		return sd
	}
	sd.id = s.ID
	e.basis[name] = s.ID
	sd.info = map[string]any{"id": s.ID, "subject": ref.Subject, "version": s.Version, "type": s.Type}
	if s.Type == registry.Protobuf {
		names, err := e.c.decoder.Messages(ctx, s.ID)
		switch {
		case err != nil:
			e.block(nil, name, encodeCode(err), name+": "+err.Error())
			return sd
		case ref.Message != "":
			sd.info["message"] = ref.Message
		case len(names) > 0:
			sd.info["message"] = names[0]
		}
	}
	sd.usable = true
	return sd
}

// encoded is a message as it is sent.
type encoded struct {
	value, key []byte
	// valueInfo and keyInfo, when the side has a schema, are what the plan says of it with the size
	// and the digest of the bytes sent (of this message).
	valueInfo, keyInfo map[string]any
	// conformity says whether the message conforms to its schemas: "none" when it has none, "conform",
	// "refused" when an encoding failed (a JSON Schema message is validated against its schema too).
	conformity string
}

// encode makes a message of the text typed. index, when the gesture is a list of messages, says which
// one a blocker is about; for the first form (one message) it is nil.
func (e *produceEncoder) encode(ctx context.Context, index *int, m producedMessage) encoded {
	out := encoded{value: []byte(m.Value), conformity: "none"}
	if m.Key != "" {
		out.key = []byte(m.Key)
	}
	refused, schemas := false, 0
	one := func(sd *producedSide, text []byte) ([]byte, map[string]any) {
		if sd == nil {
			return text, nil
		}
		schemas++
		if !sd.usable {
			refused = true
			return text, nil
		}
		if len(text) == 0 {
			e.block(index, sd.name, "encode_failed", sd.name+": nothing to encode (the "+sd.name+" is empty)")
			refused = true
			return text, nil
		}
		info := maps.Clone(sd.info)
		wire, err := e.c.decoder.EncodeMessage(ctx, sd.id, text, sd.ref.Message)
		if err != nil {
			n := note{Code: encodeCode(err), Part: sd.name, Detail: sd.name + ": " + err.Error(), safe: sd.name + ": " + decode.Redacted(err), Index: index}
			if n.Code == "encode_failed" {
				n.listFields(e.c.decoder.Refusals(ctx, sd.id, text, sd.ref.Message))
			}
			e.p.plan.Blockers = append(e.p.plan.Blockers, n)
			refused = true
			return text, info
		}
		// The size of what is sent, and no digest of it (see produce.go).
		info["size"] = len(wire)
		return wire, info
	}
	out.value, out.valueInfo = one(e.value, out.value)
	out.key, out.keyInfo = one(e.key, out.key)
	switch {
	case refused:
		out.conformity = "refused"
	case schemas > 0:
		out.conformity = "conform"
	}
	return out
}

// listFields puts on a note the fields refused, with and without the values that they cite.
func (n *note) listFields(refusals []decode.Refusal, more int) {
	if len(refusals) == 0 {
		return
	}
	fields, safe := make([]noteField, len(refusals)), make([]noteField, len(refusals))
	for i, r := range refusals {
		fields[i] = noteField{Path: r.Path, Code: r.Code, Expected: r.Expected, Detail: r.Detail}
		safe[i] = fields[i]
		safe[i].Path, safe[i].Detail = r.SafePath, r.Safe
	}
	n.Fields, n.safeFields, n.FieldsMore = &fields, &safe, more
}

// encodeCode says which blocker an error of the decoder is: the registry that does not answer,
// or a text that the schema does not take.
func encodeCode(err error) string {
	if decode.Unavailable(err) {
		return "schema_unavailable"
	}
	return "encode_failed"
}

func versionText(ref *producedSchema) string {
	if ref.Latest {
		return ""
	}
	return " v" + strconv.Itoa(ref.Version)
}
