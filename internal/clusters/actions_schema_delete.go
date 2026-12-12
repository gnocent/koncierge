package clusters

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/registry"
)

// The deletion of a version of a schema, or of a subject with all its versions. The registry does it
// in two times: a first deletion keeps the versions out of sight (they are still held, and read with
// the deleted ones), a second one, "permanent", removes versions that were deleted first. The first is
// not destructive; the second is, and the name of the subject is typed again.

const (
	scopeVersion = "version"
	scopeSubject = "subject"
)

// versionState is a version of a subject as a deletion sees it.
type versionState struct {
	Version int `json:"version"`
	// Deleted says that it was deleted softly: the registry keeps it out of sight and still holds it.
	Deleted bool `json:"deleted,omitempty"`
}

// deletionState is the versions of a subject, with what each is.
type deletionState struct {
	Subject  string         `json:"subject"`
	Versions []versionState `json:"versions"`
}

// referenceEdge says which schemas refer to a version.
type referenceEdge struct {
	Version int      `json:"version"`
	By      []string `json:"by"`
}

// deletionBasis is what the plan of a deletion depends on: the versions, deleted or not, and who
// refers to the ones it takes.
type deletionBasis struct {
	Versions   []versionState  `json:"versions"`
	Referenced []referenceEdge `json:"referenced,omitempty"`
}

// deletionResult is what a deletion did.
type deletionResult struct {
	Subject   string `json:"subject"`
	Scope     string `json:"scope"`
	Permanent bool   `json:"permanent"`
	Versions  []int  `json:"versions"`
	// Reread says that the answer of the registry was lost: what it holds afterwards is what was asked.
	Reread bool `json:"reread,omitempty"`
}

// referrers names the places of the schemas that refer to a version, "payments-value v1"; a schema that
// the registry cannot place is named by its identifier. The versions of the subject itself are left out
// when it is deleted as a whole.
func (c *Cluster) referrers(ctx context.Context, subject string, version int, wholeSubject bool) ([]string, error) {
	ids, err := c.schemas.ReferencedBy(ctx, subject, version)
	if registry.NotFound(err) {
		return nil, nil // a version that is deleted is referred to by nobody
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, id := range ids {
		places, err := c.schemas.SubjectsOfID(ctx, id)
		if err != nil || len(places) == 0 {
			out = append(out, "schema "+strconv.Itoa(id))
			continue
		}
		for _, pl := range places {
			if wholeSubject && pl.Subject == subject {
				continue
			}
			out = append(out, pl.Subject+" v"+strconv.Itoa(pl.Version))
		}
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

func planSchemaDelete(ctx context.Context, c *Cluster, b actionBody) (*prepared, error) {
	if err := c.needRegistry(); err != nil {
		return nil, err
	}
	if err := checkSubject(b.Subject); err != nil {
		return nil, err
	}
	switch {
	case b.Scope != scopeVersion && b.Scope != scopeSubject:
		return nil, api.BadRequest("scope is version or subject: say which")
	case b.Scope == scopeVersion && b.Version < 1:
		return nil, api.BadRequest("version is a number from 1: the deletion of a version names it")
	case b.Scope == scopeSubject && b.Version != 0:
		return nil, api.BadRequest("version applies to the scope version: the deletion of a subject takes all its versions")
	}
	all, err := c.schemas.AllVersions(ctx, b.Subject)
	if err != nil {
		return nil, schemaError(err)
	}
	live, err := c.schemas.Versions(ctx, b.Subject)
	if err != nil && !registry.NotFound(err) {
		return nil, schemaError(err)
	}
	state := make([]versionState, len(all))
	for i, n := range all {
		state[i] = versionState{Version: n, Deleted: !slices.Contains(live, n)}
	}
	// The versions that the action takes: the one named, or all of the subject.
	var taken []versionState
	for _, v := range state {
		if b.Scope == scopeSubject || v.Version == b.Version {
			taken = append(taken, v)
		}
	}
	if len(taken) == 0 {
		return nil, api.NotFound("Version " + strconv.Itoa(b.Version) + " not found.")
	}

	p := &prepared{plan: planOut{Target: b.Subject, Before: deletionState{b.Subject, state}}}
	if b.Scope == scopeVersion {
		p.plan.Target += "#" + strconv.Itoa(b.Version)
	}
	// The permanent deletion is the one that goes no further back: the name of the subject typed again.
	if b.Permanent {
		p.plan.Destructive, p.plan.Confirm = true, b.Subject
	}
	if mode := c.registryModeOf(ctx, b.Subject); registry.ReadOnly(mode) {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "registry_readonly", Detail: mode})
	}

	// What the registry asks first: the soft deletion, then the permanent one. A version is ready when
	// it is in the state that the deletion starts from: not deleted for the first, deleted for the second.
	ready, waiting := 0, []string{}
	for _, v := range taken {
		if v.Deleted == b.Permanent {
			ready++
		} else {
			waiting = append(waiting, "v"+strconv.Itoa(v.Version))
		}
	}
	switch {
	case !b.Permanent && ready == 0:
		// What is taken was deleted already; if only some of it was, the others go, which is no error.
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "already_deleted"})
	case b.Permanent && len(waiting) > 0:
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "not_deleted_first", Detail: strings.Join(waiting, ", ")})
	}

	// Who refers to what goes: the registry refuses it, and the plan says who.
	basis := deletionBasis{Versions: state}
	for _, v := range taken {
		by, err := c.referrers(ctx, b.Subject, v.Version, b.Scope == scopeSubject)
		if err != nil {
			return nil, schemaError(err)
		}
		if len(by) == 0 {
			continue
		}
		basis.Referenced = append(basis.Referenced, referenceEdge{Version: v.Version, By: by})
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "referenced", Detail: "v" + strconv.Itoa(v.Version) + " by " + strings.Join(by, ", ")})
	}
	p.basis = basis

	// What it becomes: the versions deleted softly, or removed.
	after := deletionState{Subject: b.Subject, Versions: []versionState{}}
	for _, v := range state {
		goes := b.Scope == scopeSubject || v.Version == b.Version
		switch {
		case goes && b.Permanent:
		case goes:
			after.Versions = append(after.Versions, versionState{Version: v.Version, Deleted: true})
		default:
			after.Versions = append(after.Versions, v)
		}
	}
	p.plan.After = after

	var gesture schemaGesture
	p.done = gesture.signed(c)
	p.run = func(ctx context.Context) (any, error) {
		out := deletionResult{Subject: b.Subject, Scope: b.Scope, Permanent: b.Permanent}
		var err error
		if b.Scope == scopeVersion {
			var n int
			if n, err = c.schemas.DeleteVersion(ctx, b.Subject, b.Version, b.Permanent); err == nil {
				out.Versions = []int{n}
			}
		} else {
			out.Versions, err = c.schemas.DeleteSubject(ctx, b.Subject, b.Permanent)
		}
		if registry.StateUnknown(err) && c.deletionHolds(ctx, b, taken) {
			// The answer was lost: what the registry holds says that it went through.
			out.Versions, out.Reread, err = nil, true, nil
			for _, v := range taken {
				out.Versions = append(out.Versions, v.Version)
			}
		}
		// What the screens know of the registry is read again at once (the collection, schema_state.go).
		c.refreshSchemaSubject(ctx, b.Subject)
		if err != nil {
			return nil, err
		}
		gesture.deleted(c, b.Subject, out.Versions, b.Permanent)
		return out, nil
	}
	return p, nil
}

// deletionHolds says that the registry holds what a deletion asked, which tells, after a write that
// was not answered, whether it went through: the versions that the deletion takes are removed, or
// deleted softly.
func (c *Cluster) deletionHolds(ctx context.Context, b actionBody, taken []versionState) bool {
	all, err := c.schemas.AllVersions(ctx, b.Subject)
	if registry.NotFound(err) {
		all, err = nil, nil
	}
	if err != nil {
		return false
	}
	live, err := c.schemas.Versions(ctx, b.Subject)
	if registry.NotFound(err) {
		live, err = nil, nil
	}
	if err != nil {
		return false
	}
	for _, v := range taken {
		if b.Permanent && slices.Contains(all, v.Version) || !b.Permanent && slices.Contains(live, v.Version) {
			return false
		}
	}
	return true
}
