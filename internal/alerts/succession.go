package alerts

import (
	"context"
	"maps"
	"slices"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// inherit gives a root that opens in the place of another the opening of the first of its succession (rack_lost, machine_lost,
// broker_lost, broker_fenced change their identifier as a failure spreads or narrows): a root known that left the reading with
// a broker in common. The window of the links stays the one of the first root.
func inherit(a *store.Alert, iss *diag.Issue, byID map[string]*store.Alert, seen map[string]bool) {
	if a.Link.Opened != 0 {
		return
	}
	for _, p := range byID {
		if p.ID == a.ID || seen[p.ID] || p.Gone == 0 || p.Link.Opened == 0 || diag.ClassOf(p.Kind) != diag.LinkRoot {
			continue
		}
		if !slices.ContainsFunc(p.Link.Brokers, func(b int32) bool { return slices.Contains(iss.Focus.Brokers, b) }) {
			continue
		}
		if a.Link.Opened == 0 || p.Link.Opened < a.Link.Opened {
			a.Link.Opened = p.Link.Opened
		}
	}
}

// succeed hands the linked alerts held behind a root that is gone (absent for its minimal duration) to the root that took
// its place, channel by channel: what a linked alert holds stays held on the channels the new root holds, if all its objects
// touch it and it is no worse than it; the rest is released. It runs after the roots of the reading are seen, before the
// ends: a new root not yet announced takes nothing, and the release sends the linked alerts as it does for any root gone.
//
// With alerts.min_duration at 0 there is neither inheritance nor transfer, on the safe side: a root gone is told over at the
// pass where it leaves, before any other is announced, so the linked alerts it held are released and sent as for any root gone.
func (e *Engine) succeed(ctx context.Context, cluster string, now int64, issues []diag.Issue, byID map[string]*store.Alert, seen map[string]bool, silences []store.Silence) error {
	ids := slices.Sorted(maps.Keys(byID)) // the same order at each pass
	for _, pid := range ids {
		p := byID[pid]
		if diag.ClassOf(p.Kind) != diag.LinkRoot || seen[p.ID] || p.Gone == 0 || p.Link.Opened == 0 || now-p.Gone < e.waitOf(p.Kind) {
			continue
		}
		for _, bid := range ids {
			b := byID[bid]
			if b.Link.Root != p.ID || b.Gone != 0 || !seen[b.ID] || len(b.Link.Held)+len(b.Link.HeldMore) == 0 || silenced(silences, b.Kind, b.Subject, b.Items, b.Total) {
				continue
			}
			var iss *diag.Issue
			for i := range issues {
				if issues[i].ID == b.ID {
					iss = &issues[i]
				}
			}
			// The root that takes its place is the one the linked alert coincides with now: announced, of the same succession,
			// with channels.
			var s *store.Alert
			var ep int64
			if iss != nil && iss.Link != nil {
				if c := byID[iss.Link.Root]; c != nil && c.ID != p.ID && seen[c.ID] && diag.ClassOf(c.Kind) == diag.LinkRoot && c.Notified != 0 &&
					c.Link.Opened == p.Link.Opened && len(c.Link.Channels) > 0 {
					s = c
					var err error
					if ep, err = e.st.EpisodeOf(ctx, cluster, s.ID); err != nil {
						return err
					}
				}
			}
			if s == nil { // no root has taken its place (yet): the release sends it, once the end of the root is told
				continue
			}
			ok := iss.Link.All() && !diag.Worse(b.Severity, s.Severity) && ep != 0
			var freed []string
			for _, ch := range append(slices.Clone(b.Link.Held), b.Link.HeldMore...) {
				if !ok || !slices.Contains(s.Link.Channels, ch) {
					freed = append(freed, ch)
				}
			}
			var err error
			if len(freed) > 0 {
				err = e.sendReleased(ctx, b, freed, now, true) // still named by its first root
			}
			if err == nil && ok {
				b.Link.Root, b.Link.Episode, b.Link.Touch, b.Link.Of = s.ID, ep, iss.Link.Touch, iss.Link.Of
				err = e.st.PutAlert(ctx, *b)
			}
			if err != nil {
				return err
			}
		}
	}
	return nil
}
