package alerts

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// release judges, on the state, what each root still holds, and sends the start of the linked alerts it no longer
// holds back. It runs at the end of each pass of Observe, on a reading that is complete or not, channel by channel.
// The channels of a root keep only those where its start stands (received, or still queued); a linked alert that is
// held on a channel whose root is gone from the rows, absent for the minimal duration, silenced or no longer holding it sends its start there.
// Only the silence of the linked alert itself delays its release; an absent one keeps what it holds.
func (e *Engine) release(ctx context.Context, cluster string, now int64, silences []store.Silence) error {
	return e.releaseSeen(ctx, cluster, now, silences, nil)
}

// releaseSeen is release on a reading that is complete (issues is not nil): a linked alert seen in it is judged again on
// what it shows now.
func (e *Engine) releaseSeen(ctx context.Context, cluster string, now int64, silences []store.Silence, issues map[string]*diag.Issue) error {
	known, err := e.st.Alerts(ctx, cluster)
	if err != nil {
		return err
	}
	byID := make(map[string]*store.Alert, len(known))
	for i := range known {
		byID[known[i].ID] = &known[i]
	}
	// The channels where the start of a root stands.
	for i := range known {
		r := &known[i]
		if len(r.Link.Channels) == 0 {
			continue
		}
		ep, err := e.st.EpisodeOf(ctx, cluster, r.ID)
		if err != nil {
			return err
		}
		kept := r.Link.Channels[:0:0]
		for _, ch := range r.Link.Channels {
			stands, err := e.st.StartStands(ctx, ep, ch)
			if err != nil {
				return err
			}
			if stands {
				kept = append(kept, ch)
			}
		}
		if len(kept) != len(r.Link.Channels) {
			r.Link.Channels = kept
			if err := e.st.PutAlert(ctx, *r); err != nil {
				return err
			}
		}
	}
	for i := range known {
		a := &known[i]
		if len(a.Link.Held) == 0 && len(a.Link.HeldMore) == 0 || a.Gone != 0 || silenced(silences, a.Kind, a.Subject, a.Items, a.Total) {
			continue
		}
		r := byID[a.Link.Root]
		holding := r != nil && (r.Gone == 0 || now-r.Gone < e.waitOf(r.Kind)) && r.Notified != 0 && !silenced(silences, r.Kind, r.Subject, r.Items, r.Total)
		otherEpisode := false
		if holding { // the root of this episode, not one that came back under the same identifier
			if ep, err := e.st.EpisodeOf(ctx, cluster, r.ID); err != nil {
				return err
			} else if ep != a.Link.Episode {
				holding, otherEpisode = false, true
			}
		}
		// A linked alert seen in a complete reading is judged again on what it shows: it holds only while all its objects
		// touch its root, it is no worse than it, and it did not come back after the window. The root being gone and
		// replaced is the business of succeed.
		if holding && !inWindow(a.Link.At, r.Link.Opened) { // it returned after the window: seen, silenced or growing, it is its own problem
			holding = false
		}
		if iss := issues[a.ID]; holding && iss != nil && a.Worse == 0 { // a growth waiting to be told judges its own objects
			// The objects are judged only while the root is seen: without it, Correlate draws no link at all.
			if diag.Worse(a.Severity, r.Severity) ||
				r.Gone == 0 && (iss.Link == nil || !iss.Link.All() || iss.Link.Root != a.Link.Root) {
				holding = false
			}
		}
		if _, expected := e.ExpectedBy(cluster, a.Link.Root); expected { // a root that an operation expects holds nothing back
			holding = false
		}
		var freed []string
		for _, ch := range append(slices.Clone(a.Link.Held), a.Link.HeldMore...) {
			if !holding || !slices.Contains(r.Link.Channels, ch) {
				freed = append(freed, ch)
			}
		}
		if len(freed) == 0 {
			continue
		}
		if err := e.sendReleased(ctx, a, freed, now, r == nil || otherEpisode || r.Gone != 0 && now-r.Gone >= e.waitOf(r.Kind)); err != nil {
			return err
		}
	}
	return nil
}

// sendReleased queues the start of a linked alert on the channels it was held back from, and takes them off its lists.
// The channels are judged on the worst severity told, as an end is. The journal of the export is not written again.
func (e *Engine) sendReleased(ctx context.Context, a *store.Alert, freed []string, now int64, ended bool) error {
	n, heard := e.announce(a, PhaseStart, now, a.Diagnosis, a.Told.Teams)
	kind, subject, _ := strings.Cut(a.Link.Root, ":")
	n.WasLinked = &WasLinked{ID: a.Link.Root, Kind: kind, Subject: subject, Ended: ended}
	n.Episode, _ = e.st.EpisodeOf(ctx, a.Cluster, a.ID)
	n.gate = cmp.Or(a.Told.Severity, a.Severity)
	channels, payload, err := e.outbox(n, heard)
	if err != nil {
		return err
	}
	// A channel that heard a start (HeldMore) is sent one only for what it does not have: a growth held, then gone again,
	// is not told twice.
	more := !exceeds(a, a.Link.Heard)
	channels = slices.DeleteFunc(channels, func(ch string) bool {
		return !slices.Contains(freed, ch) || more && !slices.Contains(a.Link.Held, ch)
	})
	gone := func(ch string) bool { return slices.Contains(freed, ch) }
	a.Link.Held = slices.DeleteFunc(slices.Clone(a.Link.Held), gone)
	// What a channel that heard a start still lacks stays on its list while the alert shows no more than it heard: it
	// is judged again at each pass, and sent at the first excess.
	if !more {
		a.Link.HeldMore = slices.DeleteFunc(slices.Clone(a.Link.HeldMore), gone)
	}
	if len(a.Link.HeldMore) == 0 {
		a.Link.Heard = nil
	}
	return e.st.ReleaseAlert(ctx, *a, channels, payload, now)
}

// exceeds says whether an alert shows more than what a channel was told: a higher severity, a bigger total, an object
// not named. Without a record of it, it does.
func exceeds(a *store.Alert, heard *store.Told) bool {
	if heard == nil || diag.Worse(a.Severity, heard.Severity) || a.Total > heard.Total {
		return true
	}
	if a.Total > len(a.Items) { // a list cut short shows its biggest objects, not the newest: only its total tells
		return false
	}
	return slices.ContainsFunc(a.Items, func(name string) bool { return !slices.Contains(heard.Items, name) })
}
