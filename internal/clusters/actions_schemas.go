package clusters

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/registry"
)

// The change of the compatibility level of the Schema Registry: of a subject, or
// of the registry as a whole. It takes the road of the other actions (a plan that
// writes nothing, a confirmation, an audit) on a cluster open to actions, and for
// the operator. It writes nothing to Kafka and nothing to the schemas: the
// versions that exist stay, and the level decides which schemas the registry
// takes from now on.

// compatLevels are the levels that the registry takes.
var compatLevels = []string{"BACKWARD", "BACKWARD_TRANSITIVE", "FORWARD", "FORWARD_TRANSITIVE", "FULL", "FULL_TRANSITIVE", "NONE"}

// globalTarget names the registry in the audit trail when no subject is given.
const globalTarget = "(global)"

// looks says how far a level looks, in each direction of reading: 0 not at all,
// 1 at the last version, 2 at every version.
func looks(level string) (backward, forward int) {
	switch level {
	case "BACKWARD":
		return 1, 0
	case "BACKWARD_TRANSITIVE":
		return 2, 0
	case "FORWARD":
		return 0, 1
	case "FORWARD_TRANSITIVE":
		return 0, 2
	case "FULL":
		return 1, 1
	case "FULL_TRANSITIVE":
		return 2, 2
	}
	return 0, 0
}

// loosens says that a change of level stops checking something that was checked:
// a schema that was refused may be taken.
func loosens(from, to string) bool {
	fb, ff := looks(from)
	tb, tf := looks(to)
	return tb < fb || tf < ff
}

// compatState is where the compatibility level stands: Own is the one set on the
// subject, absent when it follows the global one; Effective is the one that applies.
type compatState struct {
	Subject   string `json:"subject,omitempty"`
	Own       string `json:"own,omitempty"`
	Global    string `json:"global"`
	Effective string `json:"effective"`
}

// readCompat reads the levels at the registry, a subject's own level included
// when one is given.
func (c *Cluster) readCompat(ctx context.Context, subject string) (compatState, error) {
	st := compatState{Subject: subject}
	var err error
	if subject != "" {
		if st.Own, err = c.schemas.OwnLevel(ctx, subject); err != nil {
			return st, err
		}
	}
	if st.Global, err = c.schemas.Level(ctx, ""); err != nil {
		return st, err
	}
	st.Effective = cmp.Or(st.Own, st.Global)
	return st, nil
}

func planSchemaCompat(ctx context.Context, c *Cluster, b actionBody) (*prepared, error) {
	if err := c.needRegistry(); err != nil {
		return nil, err
	}
	switch {
	case b.Reset && b.Level != "":
		return nil, api.BadRequest("level or reset, not both")
	case b.Reset && b.Subject == "":
		return nil, api.BadRequest("reset applies to a subject: the global level follows no other")
	case !b.Reset && !slices.Contains(compatLevels, b.Level):
		return nil, api.BadRequest("level is " + strings.Join(compatLevels, ", "))
	}
	before, err := c.readCompat(ctx, b.Subject)
	if err != nil {
		return nil, schemaError(err)
	}
	after := before
	switch {
	case b.Reset:
		after.Own = ""
	case b.Subject == "":
		after.Global = b.Level
	default:
		after.Own = b.Level
	}
	after.Effective = cmp.Or(after.Own, after.Global)

	p := &prepared{plan: planOut{Target: cmp.Or(b.Subject, globalTarget), Reversible: true, Before: before, After: after}, basis: before, quiet: true}
	// A level is a write: the registry in READONLY (the mode of the subject winning over the global one) does not take it.
	if mode := c.registryModeOf(ctx, b.Subject); registry.ReadOnly(mode) {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "registry_readonly", Detail: mode})
	}
	if after == before {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "no_change"})
	}
	if b.Subject != "" {
		// A level may be set before the first schema, which is what the registry allows.
		if _, err := c.schemas.Versions(ctx, b.Subject); registry.NotFound(err) {
			p.plan.Warnings = append(p.plan.Warnings, note{Code: "subject_unknown"})
		} else if err != nil {
			return nil, schemaError(err)
		}
	}
	switch {
	case after.Effective == "NONE" && before.Effective != "NONE":
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "compat_none"})
	case loosens(before.Effective, after.Effective):
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "compat_looser", Detail: before.Effective + " → " + after.Effective})
	}

	p.plan.SchemaReaders = c.schemaReadersOf(ctx, b.Subject, after.Effective)

	var gesture schemaGesture
	p.done = gesture.signed(c)
	p.run = func(ctx context.Context) (any, error) {
		var err error
		if b.Reset {
			err = c.schemas.DeleteLevel(ctx, b.Subject)
		} else {
			err = c.schemas.SetLevel(ctx, b.Subject, b.Level)
		}
		if err != nil {
			return nil, err
		}
		// What the screens know of the registry is read again at once (the collection, schema_state.go).
		c.refreshSchemaSubject(ctx, b.Subject)
		gesture.level(c, b.Subject, b.Level) // "" for a level removed
		now, err := c.readCompat(ctx, b.Subject)
		if err != nil {
			return nil, fmt.Errorf("the level was written, but could not be read back: %w", err)
		}
		return now, nil
	}
	return p, nil
}
