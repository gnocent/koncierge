package clusters

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"koncierge/internal/api"
	"koncierge/internal/registry"
)

// The writes of the schemas of the Schema Registry: a new version of a subject (schema.register), a
// deletion of a version or of a subject (schema.delete). They take the road of the other actions on a
// cluster open to actions, for the operator, and need no topology. The registry decides what is
// compatible, what is referenced and what its mode allows; the plan asks it, and tells its answers as
// it gives them.

// A subject is named by a text that fits a path of the registry, whatever it holds.
const subjectMax = 255

func checkSubject(subject string) error {
	switch {
	case subject == "":
		return api.BadRequest("subject is required")
	case len(subject) > subjectMax || subject == "." || subject == ".." || strings.TrimSpace(subject) != subject || strings.IndexFunc(subject, unicode.IsControl) >= 0:
		return api.BadRequest("subject is a name of at most 255 characters, without control characters or spaces at its ends")
	}
	return nil
}

// registerState is a subject as a registration sees it: its last version and the level that applies.
// Mode is the one that applies to its writes.
type registerState struct {
	Subject string `json:"subject"`
	Type    string `json:"type,omitempty"`
	// Version is 0 for a subject that has no version.
	Version int    `json:"version"`
	ID      int    `json:"id,omitempty"`
	Level   string `json:"level,omitempty"`
	Mode    string `json:"mode,omitempty"`
}

// registerBasis is what the plan of a registration depends on.
type registerBasis struct {
	Version int    `json:"version"`
	Level   string `json:"level"`
}

// registered is what a registration did.
type registered struct {
	Subject string `json:"subject"`
	Version int    `json:"version,omitempty"`
	ID      int    `json:"id"`
	// Reread says that the answer of the registry was lost: the schema was found there afterwards.
	Reread bool `json:"reread,omitempty"`
}

// registryModeOf tells the mode that applies to the writes of a subject, the global one for the
// empty subject; "" when the registry does not say (it then refuses by itself what it does not allow).
func (c *Cluster) registryModeOf(ctx context.Context, subject string) string {
	var mode string
	var err error
	if subject == "" {
		mode, err = c.schemas.Mode(ctx)
	} else {
		mode, err = c.schemas.SubjectMode(ctx, subject)
	}
	if err != nil {
		return ""
	}
	return mode
}

// lastVersion reads the last version of a subject that was not deleted; none (Version 0) for a
// subject that has none.
func (c *Cluster) lastVersion(ctx context.Context, subject string) (registry.Schema, error) {
	s, err := c.schemas.Version(ctx, subject, registry.Latest)
	if registry.NotFound(err) {
		return registry.Schema{}, nil
	}
	return s, err
}

func planSchemaRegister(ctx context.Context, c *Cluster, b actionBody) (*prepared, error) {
	if err := c.needRegistry(); err != nil {
		return nil, err
	}
	if err := checkSubject(b.Subject); err != nil {
		return nil, err
	}
	typ := cmp.Or(b.SchemaType, registry.Avro)
	switch {
	case strings.TrimSpace(b.Schema) == "":
		return nil, api.BadRequest("schema is required")
	case typ != registry.Avro && typ != registry.Protobuf && typ != registry.JSONSchema:
		return nil, api.BadRequest("schema_type is AVRO, PROTOBUF or JSON")
	}
	for _, ref := range b.References {
		if ref.Name == "" || ref.Subject == "" || ref.Version < 1 {
			return nil, api.BadRequest("a reference has a name, a subject and a version from 1")
		}
	}
	candidate := registry.Schema{Type: typ, Schema: b.Schema, References: b.References}

	last, err := c.lastVersion(ctx, b.Subject)
	if err != nil {
		return nil, schemaError(err)
	}
	level, err := c.schemas.Level(ctx, b.Subject)
	if err != nil {
		return nil, schemaError(err)
	}
	mode := c.registryModeOf(ctx, b.Subject)
	before := registerState{Subject: b.Subject, Type: last.Type, Version: last.Version, ID: last.ID, Level: level, Mode: mode}
	p := &prepared{plan: planOut{Target: b.Subject, Before: before}, basis: registerBasis{Version: last.Version, Level: level}, quiet: true}
	after := registerState{Subject: b.Subject, Type: typ, Level: level, Mode: mode}
	if registry.ReadOnly(mode) {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "registry_readonly", Detail: mode})
	}

	// A reference to a subject or a version that does not exist is said before the registry is asked: its refusal would only say
	// that the schema is invalid.
	refsBad, err := c.unknownReferences(ctx, p, b.References)
	if err != nil {
		return nil, schemaError(err)
	}
	var known registry.Schema
	if !refsBad {
		known, err = c.schemas.Lookup(ctx, b.Subject, candidate)
	}
	switch {
	case refsBad:
		// Blocked above: nothing more to tell.
	case err == nil:
		// The registry does not register a schema again: it gives the version and the identifier it has.
		after.Version, after.ID = known.Version, known.ID
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "already_registered", Detail: "version " + strconv.Itoa(known.Version) + ", id " + strconv.Itoa(known.ID)})
	case registry.Refused(err):
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "invalid_schema", Detail: err.Error()})
	case registry.NotFound(err):
		if last.Version == 0 {
			p.plan.Warnings = append(p.plan.Warnings, note{Code: "new_subject"})
		} else {
			if err := c.testCompatibility(ctx, p, b.Subject, candidate); err != nil {
				return nil, err
			}
			// The registry is asked about the last version only (see testCompatibility): a transitive
			// level compares with all of them, and refuses at the registration what is green here.
			if strings.HasSuffix(level, "_TRANSITIVE") {
				p.plan.Warnings = append(p.plan.Warnings, note{Code: "compat_latest_only", Detail: level})
			}
		}
		after.Version = 1
		if all, err := c.schemas.AllVersions(ctx, b.Subject); err == nil && len(all) > 0 {
			after.Version = slices.Max(all) + 1
		}
	default:
		return nil, schemaError(err)
	}
	p.plan.After = after
	p.plan.SchemaReaders = c.schemaReadersOf(ctx, b.Subject, level)

	var gesture schemaGesture
	p.done = gesture.signed(c)
	p.run = func(ctx context.Context) (any, error) {
		known, sure := c.versionsHeld(ctx, b.Subject)
		id, err := c.schemas.Register(ctx, b.Subject, candidate)
		out := registered{Subject: b.Subject, ID: id}
		if registry.StateUnknown(err) {
			// The answer was lost: what the registry holds says whether the schema went in.
			if f, lerr := c.schemas.Lookup(ctx, b.Subject, candidate); lerr == nil {
				out.ID, out.Version, out.Reread, err = f.ID, f.Version, true, nil
			}
		}
		// What the screens know of the registry is read again at once (the collection, schema_state.go).
		c.refreshSchemaSubject(ctx, b.Subject)
		if err != nil {
			return nil, err
		}
		if out.Version == 0 {
			if f, err := c.schemas.Lookup(ctx, b.Subject, candidate); err == nil {
				out.Version = f.Version
			}
		}
		gesture.registered(c, b.Subject, out.Version, out.ID, known, sure)
		return out, nil
	}
	return p, nil
}

// testCompatibility asks the registry whether a schema fits the last version of a subject, and
// adds what it says to the plan as it says it: one blocker for each reason. Only the last version
// is tested: a test against each one would be a request for each version.
func (c *Cluster) testCompatibility(ctx context.Context, p *prepared, subject string, candidate registry.Schema) error {
	res, err := c.schemas.Compatibility(ctx, subject, registry.Latest, candidate)
	switch {
	case registry.SubjectNotFound(err):
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "new_subject"})
	case registry.Refused(err):
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "invalid_schema", Detail: err.Error()})
	case err != nil:
		return schemaError(err)
	case !res.Compatible && len(res.Messages) == 0:
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "incompatible"})
	case !res.Compatible:
		for _, m := range res.Messages {
			p.plan.Blockers = append(p.plan.Blockers, note{Code: "incompatible", Detail: m})
		}
	}
	return nil
}

// unknownReferences blocks the plan for each reference whose subject or version the registry does not hold (reference_unknown:
// the subject, the version asked for, the last version, "" when the subject has none). It says whether it blocked.
func (c *Cluster) unknownReferences(ctx context.Context, p *prepared, refs []registry.Reference) (bool, error) {
	bad := false
	for _, ref := range refs {
		_, err := c.schemas.Version(ctx, ref.Subject, ref.Version)
		if err == nil {
			continue
		}
		if !registry.NotFound(err) {
			return false, err
		}
		last := ""
		if l, lerr := c.lastVersion(ctx, ref.Subject); lerr == nil && l.Version > 0 {
			last = strconv.Itoa(l.Version)
		}
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "reference_unknown", Detail: ref.Name,
			Names: namesOf([]string{ref.Name, ref.Subject, strconv.Itoa(ref.Version), last})})
		bad = true
	}
	return bad, nil
}
