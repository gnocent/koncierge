package alerts

import (
	"context"
	"slices"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

const (
	// linkBefore and linkAfter bound the window of a link around the opening of the root: a problem that opens (or
	// grows) from 2 minutes before to 30 minutes after it coincides with it. Later, it is a problem of its own.
	linkBefore = 2 * time.Minute
	linkAfter  = 30 * time.Minute
)

// inWindow says whether an instant falls in the window of a root opened at opened (ms).
func inWindow(at, opened int64) bool {
	return at >= opened-linkBefore.Milliseconds() && at <= opened+linkAfter.Milliseconds()
}

// rootOf gives the root alert of a problem, when it can be linked to it: the one Correlate named, written, its start
// queued, still seen in this reading, with an episode. nil otherwise.
func rootOf(iss *diag.Issue, byID map[string]*store.Alert, seen map[string]bool) *store.Alert {
	if iss.Link == nil || diag.ClassOf(iss.Kind) == diag.LinkNever || diag.ClassOf(iss.Kind) == diag.LinkRoot {
		return nil
	}
	r := byID[iss.Link.Root]
	if r == nil || !seen[r.ID] || r.Notified == 0 || r.Link.Opened == 0 {
		return nil
	}
	return r
}

// link gives what ties an alert to its root, judged at the instant it opened (or grew): the window around the opening of
// the root, the objects that touch it, the root it is linked to. An empty link when there is none.
func (e *Engine) link(ctx context.Context, iss *diag.Issue, a *store.Alert, at int64, byID map[string]*store.Alert, seen map[string]bool) (store.AlertLink, error) {
	r := rootOf(iss, byID, seen)
	if r == nil || !inWindow(at, r.Link.Opened) {
		return store.AlertLink{}, nil
	}
	ep, err := e.st.EpisodeOf(ctx, r.Cluster, r.ID)
	if err != nil || ep == 0 {
		return store.AlertLink{}, err
	}
	return store.AlertLink{Root: r.ID, Episode: ep, Touch: iss.Link.Touch, Of: iss.Link.Of, At: at}, nil
}

// rootStart writes on a root what its start reaches: its brokers, the opening of its succession, and the channels the
// start was queued on, added to those it already had.
func rootStart(a *store.Alert, iss *diag.Issue, channels []string) {
	if a.Link.Opened == 0 {
		a.Link.Opened = a.Since
	}
	a.Link.Brokers = slices.Clone(iss.Focus.Brokers)
	for _, ch := range channels {
		if !slices.Contains(a.Link.Channels, ch) {
			a.Link.Channels = append(a.Link.Channels, ch)
		}
	}
}

// growth is what a start that follows a first one says of its instant and of the worst severity told before it.
type growth struct {
	at     int64
	told   string
	before store.Told // all that was told before it
}

// held gives the channels that the first start of a linked alert is held back from: those that the start of its root
// reached and still stands on (received, or still queued). Nothing is held when the alert is not of a held class, when
// an object does not touch the root or the names are not all known, when it is worse than its root, or when the root is
// not seen, has sent nothing, is under a silence or has no channel.
func (e *Engine) held(ctx context.Context, iss *diag.Issue, a *store.Alert, growth *growth, channels []string, byID map[string]*store.Alert, seen map[string]bool, silences []store.Silence) ([]string, error) {
	if diag.ClassOf(iss.Kind) != diag.LinkHeld || a.Link.Root == "" || iss.Link == nil || !iss.Link.All() {
		return nil, nil
	}
	r := rootOf(iss, byID, seen)
	if r == nil || r.ID != a.Link.Root || diag.Worse(a.Severity, r.Severity) || silenced(silences, r.Kind, r.Subject, r.Items, r.Total) {
		return nil, nil
	}
	// The root that came back under the same identifier is another episode: it holds nothing of the first one.
	if ep, err := e.st.EpisodeOf(ctx, r.Cluster, r.ID); err != nil || ep != a.Link.Episode {
		return nil, err
	}
	// A growth is held only in the window of its root, and when it is no worse than what was told.
	if growth != nil && (!inWindow(growth.at, r.Link.Opened) || diag.Worse(a.Severity, growth.told)) {
		return nil, nil
	}
	var out []string
	for _, ch := range channels {
		if !slices.Contains(r.Link.Channels, ch) {
			continue
		}
		// Link.Episode is the episode of the root.
		stands, err := e.st.StartStands(ctx, a.Link.Episode, ch)
		if err != nil {
			return nil, err
		}
		if !stands {
			continue
		}
		out = append(out, ch)
	}
	return out, nil
}

// holdStart sets what the start of an alert that is queued on channels leaves held: the first start, by the channels of
// its root; a growth, by the same on the channels that its objects new to the root do not touch. A start queued on a
// channel takes it out of both lists (Held, HeldMore): that channel hears the end. It gives the channels served.
func (e *Engine) holdStart(ctx context.Context, iss *diag.Issue, a *store.Alert, first bool, g *growth, channels []string, byID map[string]*store.Alert, seen map[string]bool, silences []store.Silence) ([]string, error) {
	if first {
		g = nil
	}
	held, err := e.held(ctx, iss, a, g, channels, byID, seen, silences)
	if err != nil {
		return nil, err
	}
	served := slices.DeleteFunc(slices.Clone(channels), func(ch string) bool { return slices.Contains(held, ch) })
	if first {
		a.Link.Held = held
		return served, nil
	}
	gone := func(ch string) bool { return slices.Contains(served, ch) }
	a.Link.Held = slices.DeleteFunc(slices.Clone(a.Link.Held), gone)
	a.Link.HeldMore = slices.DeleteFunc(slices.Clone(a.Link.HeldMore), gone)
	for _, ch := range held {
		if !slices.Contains(a.Link.Held, ch) && !slices.Contains(a.Link.HeldMore, ch) {
			a.Link.HeldMore = append(a.Link.HeldMore, ch)
			if a.Link.Heard == nil { // what those channels have: the earliest state is the safe one to compare with
				before := g.before
				a.Link.Heard = &before
			}
		}
	}
	if len(a.Link.HeldMore) == 0 {
		a.Link.Heard = nil
	}
	return served, nil
}

// withoutHeld gives channels less those that an alert is held back from: they heard no start, they hear nothing after it.
func withoutHeld(channels, held []string) []string {
	if len(held) == 0 {
		return channels
	}
	return slices.DeleteFunc(slices.Clone(channels), func(ch string) bool { return slices.Contains(held, ch) })
}
