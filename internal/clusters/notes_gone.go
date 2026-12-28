package clusters

import (
	"context"

	"koncierge/internal/store"
)

// noteDeletions gives the latest deletion (Unix ms) of each topic and consumer group that the journal tells up to
// the date of the view, over the time the journal is kept. The answer of the live view is kept for its reading.
func (c *Cluster) noteDeletions(ctx context.Context, v *view) (map[noteObject]int64, error) {
	if v.Live {
		if got, ok := c.goneMemo.get("", v.Topology, 0); ok {
			return got.(map[noteObject]int64), nil
		}
	}
	// Live, up to the end of the journal: an event may be dated after the reading that the view holds.
	to := int64(1 << 62)
	if !v.Live {
		to = v.At
	}
	from := max(v.At-c.Cfg.Retention.EventsKept().Milliseconds(), 0)
	out := map[noteObject]int64{}
	var cur *store.EventCursor
	for {
		page, next, err := c.hist.Events(ctx, from, to, []string{store.EvTopicDeleted, store.EvGroupDeleted}, 1000, cur)
		if err != nil {
			return nil, err
		}
		for _, e := range page { // newest first
			o := noteObject{noteTopic, e.Subject}
			if e.Type == store.EvGroupDeleted {
				o.Kind = noteGroup
			}
			if _, seen := out[o]; !seen {
				out[o] = e.TsHi
			}
		}
		if next == nil || len(page) == 0 {
			break
		}
		cur = next
	}
	if v.Live {
		c.goneMemo.put("", v.Topology, 0, out)
	}
	return out, nil
}

// noteGone gives the deletions that may be said at the view: of objects that are absent from it, and from the
// cluster today. unknown says that the reading cannot tell for some or all of them.
func (c *Cluster) noteGone(ctx context.Context, v *view) (gone map[noteObject]int64, unknown bool, err error) {
	// A reading that lacks a part of the cluster writes deletions that did not happen.
	if c.coll.Health().ReadingIncomplete != nil {
		return nil, true, nil
	}
	deleted, err := c.noteDeletions(ctx, v)
	if err != nil {
		return nil, false, err
	}
	teams := c.teamsNow()
	there := noteObjects(v.Topology, teams)
	if now := c.coll.Latest().Topology; !v.Live && now != nil {
		for o, team := range noteObjects(now, teams) {
			there[o] = team
		}
	}
	gone = map[noteObject]int64{}
	for o, at := range deleted {
		switch _, ok := there[o]; {
		case ok:
		case o.Kind == noteGroup && v.Topology.GroupUnread(o.Name):
			unknown = true
		default:
			gone[o] = at
		}
	}
	return gone, unknown, nil
}
