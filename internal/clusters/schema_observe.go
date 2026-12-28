package clusters

import (
	"context"
	"encoding/json"
	"slices"

	"koncierge/internal/registry"
	"koncierge/internal/registry/semdiff"
	"koncierge/internal/store"
)

// What the collection of the registry makes of two readings of a subject: the rows of schema_change, which say when a
// version came, went, or when a level changed, and the events of the journal. A date is a window: the change happened after
// the pass that did not see it and by the pass that did (source "seen"). At the start of the following, what is already
// there is "before" and the level found is "start"; no event is written for it.

// schemaVersionsRead bounds the versions of a subject whose text a pass reads to sum them up: past it a version is told
// without the summary of what changed.
const schemaVersionsRead = 20

// schemaObservation is what one subject, or the global settings ("" and "*"), gave this pass.
type schemaObservation struct {
	subject string
	changes []store.SchemaChange
	events  []store.NewEvent
	since   int64 // the last date where the state before the change was seen
}

// allVersions are the versions of a detail, live and deleted, in order.
func (d schemaDetail) allVersions() []int {
	all := append(slices.Clone(d.Versions), d.DeletedVersions...)
	slices.Sort(all)
	return all
}

// observeSchemaSubject compares the detail just read of a subject with the one before (prev: nil for its first detail).
// start says that the subject was there when the following began.
func (c *Cluster) observeSchemaSubject(ctx context.Context, subject string, prev *subjectState, cur schemaDetail, now, sinceMs int64, start bool) (schemaObservation, error) {
	obs := schemaObservation{subject: subject}
	lo := int64(0)
	var old schemaDetail
	first := prev == nil || prev.ReadMs == 0
	if first {
		if prev != nil {
			lo = prev.Detail.LoMs
		}
	} else {
		lo, old = prev.ReadMs, prev.Detail
	}
	obs.since = lo
	seen := func(kind string, version, id int, value string) store.SchemaChange {
		return store.SchemaChange{Subject: subject, Kind: kind, Version: version, SchemaID: id, Value: value, AtMs: now, LoMs: lo, Source: store.SchemaSourceSeen}
	}
	if first && start {
		for _, n := range cur.allVersions() {
			obs.changes = append(obs.changes, store.SchemaChange{Subject: subject, Kind: store.SchemaRegistered, Version: n, Source: store.SchemaSourceBefore})
			if slices.Contains(cur.DeletedVersions, n) {
				obs.changes = append(obs.changes, store.SchemaChange{Subject: subject, Kind: store.SchemaSoftDeleted, Version: n, Source: store.SchemaSourceBefore})
			}
		}
		// A subject that follows the global level has no level of its own: its row says "" (follows the global one), and its band
		// is the global band, which moves with the global level.
		obs.changes = append(obs.changes, store.SchemaChange{Subject: subject, Kind: store.SchemaLevel, Value: cur.OwnLevel, AtMs: sinceMs, Source: store.SchemaSourceStart})
		return obs, nil
	}
	before := old.allVersions()
	now2 := cur.allVersions()
	read := 0
	for _, n := range now2 {
		if slices.Contains(before, n) {
			continue
		}
		ch := seen(store.SchemaRegistered, n, 0, "")
		ev := map[string]any{"version": n}
		if read < schemaVersionsRead {
			read++
			if s, err := c.schemas.AnyVersion(ctx, subject, n); err == nil {
				ch.SchemaID = s.ID
				ev["id"], ev["type"] = s.ID, schemaTypeOf(s.Type)
				if res := c.summarizeVersion(ctx, subject, n, s, now2); res != nil {
					raw, _ := json.Marshal(res)
					ch.Summary = string(raw)
					ev["summary"] = res
				}
			} else if !registry.NotFound(err) {
				return obs, err
			}
		}
		obs.changes = append(obs.changes, ch)
		obs.events = append(obs.events, store.NewEvent{Type: store.EvSchemaRegistered, Severity: store.SevInfo, Subject: subject, Details: ev})
		if slices.Contains(cur.DeletedVersions, n) { // registered and deleted between two passes
			obs.changes = append(obs.changes, seen(store.SchemaSoftDeleted, n, ch.SchemaID, ""))
			obs.events = append(obs.events, store.NewEvent{Type: store.EvSchemaDeleted, Severity: store.SevWarn, Subject: subject, Details: map[string]any{"version": n, "permanent": false}})
		}
	}
	for _, n := range before {
		switch {
		case !slices.Contains(now2, n):
			obs.changes = append(obs.changes, seen(store.SchemaHardDeleted, n, 0, ""))
			obs.events = append(obs.events, store.NewEvent{Type: store.EvSchemaDeleted, Severity: store.SevWarn, Subject: subject, Details: map[string]any{"version": n, "permanent": true}})
		case slices.Contains(cur.DeletedVersions, n) && !slices.Contains(old.DeletedVersions, n):
			obs.changes = append(obs.changes, seen(store.SchemaSoftDeleted, n, 0, ""))
			obs.events = append(obs.events, store.NewEvent{Type: store.EvSchemaDeleted, Severity: store.SevWarn, Subject: subject, Details: map[string]any{"version": n, "permanent": false}})
		}
	}
	if cur.OwnLevel != old.OwnLevel {
		obs.changes = append(obs.changes, seen(store.SchemaLevel, 0, 0, cur.OwnLevel))
		obs.events = append(obs.events, store.NewEvent{Type: store.EvSchemaLevelChanged, Severity: store.SevInfo, Subject: subject,
			Details: map[string]any{"scope": "subject", "from": old.OwnLevel, "to": cur.OwnLevel}})
	}
	return obs, nil
}

func schemaTypeOf(t string) string {
	if t == "" {
		return registry.Avro
	}
	return t
}

// summarizeVersion says what changed in a version against the one before it: its text and the previous one's are read
// from the registry, and compared by semdiff. nil when there is no version before, or a text cannot be compared.
func (c *Cluster) summarizeVersion(ctx context.Context, subject string, version int, s registry.Schema, all []int) *semdiff.Summary {
	prevN := 0
	for _, n := range all {
		if n < version {
			prevN = n
		}
	}
	if prevN == 0 {
		return nil
	}
	p, err := c.schemas.AnyVersion(ctx, subject, prevN)
	if err != nil {
		return nil
	}
	oldRefs, newRefs := c.refTexts(ctx, p.References), c.refTexts(ctx, s.References)
	if missedRefs(p.References, oldRefs) || missedRefs(s.References, newRefs) {
		return nil // counted without what it imports, the summary would be false
	}
	res, err := semdiff.DiffRefs(schemaTypeOf(s.Type), p.Schema, s.Schema, oldRefs, newRefs)
	if err != nil {
		return nil
	}
	return &res.Summary
}

// refTexts reads the schemas that a version imports, by the name it gives them; one that cannot be read is left out.
func (c *Cluster) refTexts(ctx context.Context, refs []registry.Reference) semdiff.Refs {
	if len(refs) == 0 {
		return nil
	}
	out := semdiff.Refs{}
	for _, r := range refs[:min(len(refs), 10)] {
		if s, err := c.schemas.AnyVersion(ctx, r.Subject, r.Version); err == nil {
			out[r.Name] = s.Schema
		}
	}
	return out
}

// observeSchemaGone says what became of a subject that left the registry: every version it had is deleted for good.
func observeSchemaGone(subject string, old *subjectState, now int64) schemaObservation {
	obs := schemaObservation{subject: subject, since: old.ReadMs}
	if old.ReadMs == 0 {
		return obs
	}
	for _, n := range old.Detail.allVersions() {
		obs.changes = append(obs.changes, store.SchemaChange{Subject: subject, Kind: store.SchemaHardDeleted, Version: n, AtMs: now, LoMs: old.ReadMs, Source: store.SchemaSourceSeen})
		obs.events = append(obs.events, store.NewEvent{Type: store.EvSchemaDeleted, Severity: store.SevWarn, Subject: subject, Details: map[string]any{"version": n, "permanent": true}})
	}
	return obs
}

// observeSchemaGlobal compares the global level and mode with the ones before; first says that the following begins.
func observeSchemaGlobal(first bool, sinceMs, lastMs, now int64, oldLevel, oldMode, level, mode string) schemaObservation {
	obs := schemaObservation{subject: "*", since: lastMs}
	if first {
		obs.changes = append(obs.changes, store.SchemaChange{Kind: store.SchemaLevel, Value: level, AtMs: sinceMs, Source: store.SchemaSourceStart})
		if mode != "" {
			obs.changes = append(obs.changes, store.SchemaChange{Kind: store.SchemaMode, Value: mode, AtMs: sinceMs, Source: store.SchemaSourceStart})
		}
		return obs
	}
	if level != oldLevel {
		obs.changes = append(obs.changes, store.SchemaChange{Kind: store.SchemaLevel, Value: level, AtMs: now, LoMs: lastMs, Source: store.SchemaSourceSeen})
		obs.events = append(obs.events, store.NewEvent{Type: store.EvSchemaLevelChanged, Severity: store.SevInfo, Subject: "*",
			Details: map[string]any{"scope": "global", "from": oldLevel, "to": level}})
	}
	if mode != oldMode && mode != "" {
		obs.changes = append(obs.changes, store.SchemaChange{Kind: store.SchemaMode, Value: mode, AtMs: now, LoMs: lastMs, Source: store.SchemaSourceSeen})
		obs.events = append(obs.events, store.NewEvent{Type: store.EvSchemaModeChanged, Severity: store.SevInfo, Subject: "*",
			Details: map[string]any{"from": oldMode, "to": mode}})
	}
	return obs
}
