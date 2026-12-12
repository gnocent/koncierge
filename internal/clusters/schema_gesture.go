package clusters

import (
	"context"
	"slices"

	"koncierge/internal/registry"
	"koncierge/internal/store"
)

// What a gesture of Koncierge changes in the registry is dated by the clock of the gesture and signed: who asked, who approved when it
// was approved. The journal of the gestures (the audit trail) is not changed; runAction tells the gesture, once it is journaled, who
// the author is (prepared.done), and the rows of the history are written then, over the dates that the reading made at once had observed.

// schemaGestureRows says what a gesture changed: a version registered or deleted, a level set or removed.
type schemaGesture struct{ rows []store.SchemaChange }

// versionsHeld are the versions that the registry holds of a subject (the deleted ones too) just before a gesture registers a schema,
// to tell a version that the gesture made from one that was there: registering a schema that is already there makes nothing, and the
// registry answers with the version it has, which is not dated by the gesture. sure is false when the registry could not be asked:
// the gesture then signs nothing, since it could be signing an old version with today's date.
func (c *Cluster) versionsHeld(ctx context.Context, subject string) (versions []int, sure bool) {
	all, err := c.schemas.AllVersions(ctx, subject)
	if registry.NotFound(err) {
		return nil, true // a subject that is new
	}
	return all, err == nil
}

func (g *schemaGesture) registered(c *Cluster, subject string, version, id int, held []int, sure bool) {
	if !sure || version == 0 || slices.Contains(held, version) {
		return // the schema was there: nothing was registered
	}
	g.rows = append(g.rows, store.SchemaChange{Subject: subject, Kind: store.SchemaRegistered, Version: version, SchemaID: id, AtMs: c.clk.Now().UnixMilli(), Source: store.SchemaSourceGesture})
}

func (g *schemaGesture) deleted(c *Cluster, subject string, versions []int, permanent bool) {
	kind := store.SchemaSoftDeleted
	if permanent {
		kind = store.SchemaHardDeleted
	}
	for _, n := range versions {
		g.rows = append(g.rows, store.SchemaChange{Subject: subject, Kind: kind, Version: n, AtMs: c.clk.Now().UnixMilli(), Source: store.SchemaSourceGesture})
	}
}

func (g *schemaGesture) level(c *Cluster, subject, level string) {
	g.rows = append(g.rows, store.SchemaChange{Subject: subject, Kind: store.SchemaLevel, Value: level, AtMs: c.clk.Now().UnixMilli(), Source: store.SchemaSourceGesture})
}

// signed gives what runAction calls when the gesture is journaled: the rows are written with their author.
func (g *schemaGesture) signed(c *Cluster) func(actor, approver string, approval int64) {
	return func(actor, approver string, approval int64) {
		if c.hist == nil || len(g.rows) == 0 {
			return
		}
		for _, row := range g.rows {
			row.Actor, row.Approver, row.ApprovalID = actor, approver, approval
			if _, err := c.hist.UpsertSchemaChange(context.Background(), row); err != nil {
				c.log.Warn("schemas: a gesture could not be written to the history", "cluster", c.Cfg.ID, "subject", row.Subject, "err", err)
			}
		}
	}
}

// schemaAuthor says who a gesture is of: the person connected, or, for a request that was approved, its author (who asked) and the person
// who approved it.
func schemaAuthor(user string, extra map[string]any) (actor, approver string, approval int64) {
	actor = user
	if by, ok := extra["requested_by"].(string); ok && by != "" {
		actor, approver = by, user
	}
	if id, ok := extra["approval"].(int64); ok {
		approval = id
	}
	return actor, approver, approval
}
