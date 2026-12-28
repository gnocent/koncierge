package clusters

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"koncierge/internal/registry"
	"koncierge/internal/registry/semdiff"
	"koncierge/internal/store"
)

// The shape of a version is its number of fields and what changed against the version before it: it is read once, after
// the pass, from the two texts and keeps it with the detail of the subject, so that the list draws the past of a subject without any text.

// schemaShapeBudget is how many texts are asked of the registry to count shapes after a pass, and schemaShapeTime how
// long that may take. Variables, for the tests.
var (
	schemaShapeBudget = 200
	schemaShapeTime   = 30 * time.Second
)

// shapesInList is how many of the last versions of a subject a list carries.
const shapesInList = 8

// schemaShape is a version in numbers of fields.
type schemaShape struct {
	Version int `json:"version"`
	// Fields is absent while the version is not counted.
	Fields  *int `json:"fields,omitempty"`
	Added   int  `json:"added,omitempty"`
	Removed int  `json:"removed,omitempty"`
	Changed int  `json:"changed,omitempty"`
	// Backward and Forward say that the version and the one before it read each other; absent: not judged.
	Backward *bool `json:"backward,omitempty"`
	Forward  *bool `json:"forward,omitempty"`
	Deleted  bool  `json:"deleted,omitempty"`
	// Against is the version this one was compared with, 0 for none. Never served.
	Against int `json:"against,omitempty"`
	// Unread marks a version whose text could not be read: tried again at the next turn of its subject. Never served.
	Unread bool `json:"unread,omitempty"`
}

var errShapeBudget = errors.New("the pass has read its texts")

// fillShapes gives each detail the shapes of its versions, the known ones copied from the detail before; countShapes
// counts the others once the pass is over.
func (c *Cluster) fillShapes(order []string, details map[string]schemaDetail) {
	for _, name := range order {
		d, ok := details[name]
		if !ok {
			continue
		}
		prev := c.schemaSt.subject[name] // only the pass writes it, and the passes are one at a time
		known := map[int]schemaShape{}
		if textsChanged(prev, d) {
			c.schemaTx.forgetSubject(name) // the texts kept are those of the subject as it was
		} else if prev != nil {
			for _, sh := range prev.Detail.Shapes {
				known[sh.Version] = sh
			}
		}
		versions := d.allVersions()
		d.Shapes = make([]schemaShape, len(versions))
		for i, v := range versions {
			sh := known[v]
			sh.Version, sh.Deleted = v, slices.Contains(d.DeletedVersions, v)
			sh.Unread = false // the subject was read again: a text that failed is tried once more
			d.Shapes[i] = sh
		}
		for i, sh := range d.Shapes {
			if sh.Against != againstOf(d.Shapes, i) { // a deletion has moved what it is compared with
				d.Shapes[i] = schemaShape{Version: sh.Version, Deleted: sh.Deleted}
			}
		}
		details[name] = d
	}
}

// countShapes counts the missing shapes of the subjects, the recent versions of every subject first, within the budget and
// the time. It reads the texts without holding the pass, and keeps the counts of the subjects whose versions have not moved.
// A registry that stops answering ends the counting.
func (c *Cluster) countShapes(ctx context.Context, order []string) {
	s := &c.schemaSt
	details := map[string]schemaDetail{}
	s.mu.Lock()
	for _, name := range order {
		if st := s.subject[name]; st != nil && st.ReadMs != 0 && st.Detail.missingShapes() {
			d := st.Detail
			d.Shapes = slices.Clone(d.Shapes)
			details[name] = d
		}
	}
	s.mu.Unlock()
	if len(details) == 0 {
		return
	}
	bounded, cancel := context.WithTimeout(ctx, schemaShapeTime)
	defer cancel()
	c.readShapes(bounded, order, details)
	c.keepShapes(ctx, details)
}

// keepShapes writes the counted shapes into the states, the base first.
func (c *Cluster) keepShapes(ctx context.Context, details map[string]schemaDetail) {
	s := &c.schemaSt
	s.pass.Lock()
	defer s.pass.Unlock()
	kept := map[string]subjectState{}
	var rows []store.SchemaSubjectState
	for name, d := range details {
		st := s.subject[name]
		if st == nil || st.Detail.Latest.ID != d.Latest.ID || !slices.Equal(st.Detail.Versions, d.Versions) ||
			!slices.Equal(st.Detail.DeletedVersions, d.DeletedVersions) {
			continue // the subject has moved: its next pass counts it
		}
		next := *st
		next.Detail.Shapes = d.Shapes
		kept[name] = next
		raw, _ := json.Marshal(next.Detail)
		rows = append(rows, store.SchemaSubjectState{Subject: name, FirstMs: next.FirstMs, ReadMs: next.ReadMs, State: string(raw)})
	}
	if c.hist != nil && len(rows) > 0 {
		put := s.put
		if put == nil {
			put = c.hist.PutSchemaSubjectStates
		}
		if err := put(ctx, rows, nil, nil); err != nil {
			if !errors.Is(err, store.ErrSuspended) && ctx.Err() == nil {
				c.log.Warn("schemas: the shapes could not be kept", "cluster", c.Cfg.ID, "err", err)
			}
			return
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for name, st := range kept {
		s.subject[name] = &st
	}
}

func (c *Cluster) readShapes(ctx context.Context, order []string, details map[string]schemaDetail) {
	budget := schemaShapeBudget
	text := func(subject string, version int) (registry.Schema, error) {
		if _, ok := c.schemaTx.get(textKey{subject, version}); !ok {
			if budget == 0 {
				return registry.Schema{}, errShapeBudget
			}
			budget--
		}
		t, err := c.schemaTextOf(ctx, subject, version)
		return t.s, err
	}
	for depth, more := 0, true; more; depth++ {
		more = false
		for _, name := range order {
			shapes := details[name].Shapes
			i := len(shapes) - 1 - depth
			if i < 0 {
				continue
			}
			more = true
			if shapes[i].Fields == nil && !countShape(ctx, name, shapes, i, text) {
				return
			}
		}
	}
}

// countShape counts the version at i against the one before it; false ends the counting of the pass.
func countShape(ctx context.Context, subject string, shapes []schemaShape, i int, text func(string, int) (registry.Schema, error)) bool {
	sh := &shapes[i]
	sh.Unread = false
	var stop bool
	get := func(subject string, version int) (registry.Schema, semdiff.Refs, bool) {
		s, err := text(subject, version)
		var refs semdiff.Refs
		if err == nil {
			for _, ref := range s.References[:min(len(s.References), 10)] {
				r, rerr := text(ref.Subject, ref.Version)
				if rerr != nil {
					err = rerr // without it, what would be counted is false
					break
				}
				if refs == nil {
					refs = semdiff.Refs{}
				}
				refs[ref.Name] = r.Schema
			}
		}
		if err != nil {
			stop = errors.Is(err, errShapeBudget) || registry.Unreachable(err) || ctx.Err() != nil
			sh.Unread = !stop
			return s, nil, false
		}
		return s, refs, true
	}
	cur, curRefs, ok := get(subject, sh.Version)
	if !ok {
		return !stop
	}
	format := schemaTypeOf(cur.Type)
	sh.Against = againstOf(shapes, i)
	if sh.Against != 0 {
		old, oldRefs, ok := get(subject, sh.Against)
		if !ok {
			return !stop
		}
		if schemaTypeOf(old.Type) == format {
			if res, err := semdiff.DiffRefs(format, old.Schema, cur.Schema, oldRefs, curRefs); err == nil {
				sh.Added, sh.Removed, sh.Changed = res.Summary.Added, res.Summary.Removed, res.Summary.Changed
				n := res.FieldsNew
				sh.Fields = &n
				if v := res.Verdict; v != nil && !v.Partial {
					sh.Backward, sh.Forward = &v.Backward, &v.Forward
				}
				return true
			}
		}
	}
	fields, err := semdiff.Fields(format, cur.Schema, curRefs)
	if err != nil {
		sh.Unread = true
		return true
	}
	n := len(fields)
	sh.Fields = &n
	return true
}

// againstOf is the version that the one at i is compared with, 0 for none: the one before it, and for a live version the
// live one before it, as the registry does.
func againstOf(shapes []schemaShape, i int) int {
	for j := i - 1; j >= 0; j-- {
		if shapes[i].Deleted || !shapes[j].Deleted {
			return shapes[j].Version
		}
	}
	return 0
}

// missingShapes says that a version of a subject was never counted, nor marked as unreadable.
func (d schemaDetail) missingShapes() bool {
	done := map[int]bool{}
	for _, sh := range d.Shapes {
		done[sh.Version] = sh.Fields != nil || sh.Unread
	}
	return slices.ContainsFunc(d.allVersions(), func(v int) bool { return !done[v] })
}

// shapeLog is what is served of the last versions of a subject (all of them with last 0), the oldest first.
func shapeLog(shapes []schemaShape, last int) []schemaShape {
	if last > 0 && len(shapes) > last {
		shapes = shapes[len(shapes)-last:]
	}
	out := slices.Clone(shapes)
	for i := range out {
		out[i].Unread, out[i].Against = false, 0
	}
	return out
}
