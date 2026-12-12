package collector

import (
	"cmp"
	"slices"
	"sort"
	"strings"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// ClientTracker follows the client names of the groups: who is new, who is gone, since when each group is followed (B3c).
// It is pure memory with no clock of its own: the caller gives it the instant of each reading, and the rows it keeps are the
// ones of store.ClientSeen. Not safe for concurrent use.
type ClientTracker struct {
	groups  map[string]*clientGroup
	lastAt  int64 // the instant of the previous reading, 0 before the first
	started int64 // the instant of the start; "gone" is not said before started + the window
	window  int64 // ms after a start in which nobody is said gone
	minGone int64 // ms, the least absence before "gone" (2 grains of the writes)

	hostSince      store.ClientSeen // the follow of the addresses of the cluster (kind since, no group)
	hostFollowed   bool
	hostTouched    bool
	hostStructural bool // the judged date of the follow moved
	hostWrote      int64
	hosts          map[string]*hostRow
	hostDelta      HostDelta
	muteAfter      int64 // a reading later than this after the previous one follows a silence (0: not detected)
	mute           bool  // the last reading came after a silence longer than clientGapMin: that time was not observed
}

type clientGroup struct {
	since      store.ClientSeen // kind since
	rows       map[string]*clientRow
	touched    bool  // the since row changed
	counted    int64 // up to this instant the time not observed (or empty) is in judged_ms: memory only
	structural bool  // its judged date moved: written at the next write, not at the due date of the grain
	wrote      int64
}

type clientRow struct {
	store.ClientSeen
	structural bool  // something other than the last sight moved: written at the next write
	urgent     bool  // a first sight after the priming, or a fact said: written with its capture, not at the due date
	wroteLast  int64 // last_ms as written
}

// MemberSeen is one member of a group at a reading: its client.id, as the coordinator gave it.
type MemberSeen struct{ ClientID, Host string }

// GroupSeen is what one reading says of one group. Read false: the group was not listed, not described (the right is
// refused) or not read (no coordinator): the time is not observed, and nothing is said of it.
type GroupSeen struct {
	Name    string
	Read    bool
	Members []MemberSeen
}

// ClientDelta is what a reading says changed in one group: the names that came and the names that left.
type ClientDelta struct {
	Group      string
	New, Gone  []string
	NewTotal   int
	GoneTotal  int
	LastReadMs int64 // the last reading of the group before this one (0: none), the lower bound of the date
	Churning   bool
	// GoneMinMs and GoneMaxMs are the least and the greatest span between first and last sight among the names Gone (the first 20,
	// those the event lists); 0 when none is gone.
	GoneMinMs, GoneMaxMs int64
	// OneReading: the arrival is bounded by one reading of the group (the previous one is not older than the silence threshold).
	OneReading bool
}

// NewClientTracker makes a tracker started at the given instant. The window without "gone" lasts max(2 h, 2 grains).
func NewClientTracker(startMs int64) *ClientTracker {
	return &ClientTracker{groups: map[string]*clientGroup{}, hosts: map[string]*hostRow{}, started: startMs, window: max(2*time.Hour, 2*store.ClientGrain).Milliseconds(), minGone: store.ClientGoneMin.Milliseconds()}
}

// clientGapMin is the absence that counts as a gap for gap_max_ms: below it, a client is only between two readings.
const clientGapMin = int64(10 * 60 * 1000)

// Load takes the rows of the last run (store.LoadClientSeen has already moved them on by the stop).
func (t *ClientTracker) Load(rows []store.ClientSeen) {
	t.loadHosts(rows)
	for _, r := range rows {
		if r.Kind == store.ClientKindSince && r.Grp != "" {
			t.group(r.Grp).since = r
		}
	}
	for _, r := range rows {
		if r.Kind == store.ClientKindClient {
			g := t.group(r.Grp)
			g.rows[r.Name] = &clientRow{ClientSeen: r, wroteLast: r.LastMs}
		}
	}
}

func (t *ClientTracker) group(name string) *clientGroup {
	g := t.groups[name]
	if g == nil {
		g = &clientGroup{rows: map[string]*clientRow{}}
		t.groups[name] = g
	}
	return g
}

// Resume says when the collection starts: a silence from then on is time not observed.
func (t *ClientTracker) Resume(now int64) {
	t.lastAt = now
	for _, g := range t.groups {
		g.counted = now // the load moved the judged dates on by the stop
	}
}

// InWindow says whether nobody is said gone yet: the writes on the disk may lag, and a stop was not observed.
func (t *ClientTracker) InWindow(now int64) bool { return now < t.started+t.window }

// Observe takes one reading, whole: the groups it read, and those it could not. A group known and absent from groups is
// unobserved like one with Read false. It returns the groups whose clients changed, sorted.
func (t *ClientTracker) Observe(now int64, groups []GroupSeen) []ClientDelta {
	elapsed := int64(0)
	if t.lastAt > 0 && now > t.lastAt {
		elapsed = now - t.lastAt
	}
	t.lastAt = now
	t.mute = t.muteAfter > 0 && elapsed > t.muteAfter
	listed := map[string]bool{}
	var out []ClientDelta
	for _, gs := range groups {
		listed[gs.Name] = true
		if !gs.Read {
			t.unobserved(gs.Name, now, elapsed)
			continue
		}
		if t.mute {
			t.unobserved(gs.Name, now, elapsed) // a silence of the whole collection is time not observed, for the groups read after it too
		}
		if d, ok := t.observeGroup(now, gs); ok {
			out = append(out, d)
		}
	}
	for name := range t.groups {
		if !listed[name] {
			t.unobserved(name, now, elapsed)
		}
	}
	t.observeHosts(now, elapsed, groups)
	sort.Slice(out, func(i, j int) bool { return out[i].Group < out[j].Group })
	return out
}

// unobserved moves the judged dates of a group on by the time that was not observed; its rows are changed, so they are written.
func (t *ClientTracker) unobserved(name string, now, elapsed int64) {
	g := t.groups[name]
	if g == nil || elapsed == 0 {
		return
	}
	g.since.JudgedMs += elapsed
	g.touched, g.structural, g.counted = true, true, now
	for _, r := range g.rows {
		r.JudgedMs += elapsed
		r.structural = true
	}
}

func (t *ClientTracker) observeGroup(now int64, gs GroupSeen) (ClientDelta, bool) {
	g := t.groups[gs.Name]
	if g == nil {
		if len(gs.Members) == 0 {
			return ClientDelta{}, false // empty at the start: nothing to learn from yet
		}
		g = t.group(gs.Name)
		g.since = store.ClientSeen{Kind: store.ClientKindSince, Grp: gs.Name, FirstMs: now, LastMs: now, JudgedMs: now}
		g.touched = true
	}
	d := ClientDelta{Group: gs.Name, LastReadMs: g.since.LastMs}
	prevRead := g.since.LastMs
	d.OneReading = prevRead > 0 && t.muteAfter > 0 && now-prevRead <= t.muteAfter
	if len(gs.Members) == 0 {
		// Time without a member does not count towards the priming; no row is judged.
		// Only the time not yet counted (by the load or by an unobserved reading) moves the follow and the names on.
		if from := max(prevRead, g.counted); now > from {
			g.since.JudgedMs += now - from
			g.structural = true
			for _, r := range g.rows {
				r.JudgedMs += now - from
				r.structural = true
			}
		}
		g.counted = max(g.counted, now)
		g.since.LastMs, g.touched = now, true
		return d, false
	}
	primed := diag.ClientsPrimed(g.since.JudgedMs, now)
	present := map[string]bool{}
	for _, m := range gs.Members {
		present[diag.ClientName(m.ClientID)] = true
	}
	newIn24h := 0
	for _, r := range g.rows {
		if newAfterPrime(r.FirstMs, g.since.JudgedMs, now) {
			newIn24h++
		}
	}
	var fresh []string
	for name := range present {
		r := g.rows[name]
		if r == nil {
			r = &clientRow{ClientSeen: store.ClientSeen{Kind: store.ClientKindClient, Grp: gs.Name, Name: name, FirstMs: now, LastMs: now, JudgedMs: now, Days: 1}, structural: true}
			g.rows[name] = r
			if primed {
				newIn24h++
			}
			r.urgent = primed
			if diag.ClientIsNew(false, primed) {
				fresh = append(fresh, name)
			}
			continue
		}
		if absent := now - r.JudgedMs; absent > clientGapMin && absent > r.GapMaxMs && !t.InWindow(now) {
			r.GapMaxMs, r.structural = absent, true
		}
		if dayOf(now) != dayOf(r.LastMs) {
			r.Days++
			r.structural = true
		}
		if r.GoneMs != 0 {
			r.GoneMs, r.structural = 0, true // back
		}
		r.LastMs, r.JudgedMs = now, now
	}
	t.evict(g, now)
	d.Churning = diag.ClientsChurning(newIn24h, g.since.EvictedMs, now, false)
	var gone []string
	for name, r := range g.rows {
		if present[name] || r.GoneMs != 0 {
			continue
		}
		if diag.ClientGone(diag.ClientTrack{FirstMs: r.FirstMs, LastMs: r.LastMs, JudgedMs: r.JudgedMs, Days: r.Days, GapMaxMs: r.GapMaxMs, GoneMs: r.GoneMs}, now, t.minGone, t.InWindow(now)) {
			gone = append(gone, name)
		}
	}
	slices.Sort(fresh)
	slices.Sort(gone)
	if !d.Churning {
		for _, n := range fresh {
			g.rows[n].NewMs = now
		}
	}
	for _, n := range gone {
		g.rows[n].GoneMs, g.rows[n].structural, g.rows[n].urgent = now, true, true // judged once; said only if the names are steady
	}
	if d.Churning {
		fresh, gone = nil, nil
	}
	gone = diag.ClientsGoneSaid(gone, len(present), d.Churning)
	g.since.LastMs, g.touched = now, true
	d.New, d.Gone, d.NewTotal, d.GoneTotal = fresh, gone, len(fresh), len(gone)
	for i, n := range gone[:min(len(gone), viewMax)] {
		span := max(g.rows[n].LastMs-g.rows[n].FirstMs, 0)
		if i == 0 || span < d.GoneMinMs {
			d.GoneMinMs = span
		}
		d.GoneMaxMs = max(d.GoneMaxMs, span)
	}
	return d, len(fresh)+len(gone) > 0
}

// evict keeps the group at 500 names: the oldest last sight goes, never the newcomer, and the follow says when. One sort.
func (t *ClientTracker) evict(g *clientGroup, now int64) {
	if len(g.rows) <= 500 {
		return
	}
	all := make([]*clientRow, 0, len(g.rows))
	for _, r := range g.rows {
		all = append(all, r)
	}
	slices.SortFunc(all, olderRow)
	for _, r := range all[:len(all)-500] {
		delete(g.rows, r.Name)
	}
	g.since.EvictedMs, g.touched = now, true
}

// olderRow orders the rows by last sight, then first sight, then name: the first is the one that goes.
func olderRow(a, b *clientRow) int {
	return cmp.Or(cmp.Compare(a.LastMs, b.LastMs), cmp.Compare(a.FirstMs, b.FirstMs), strings.Compare(a.Name, b.Name))
}

// newAfterPrime says whether a row counts among the new names of the last 24 h: first seen after the priming of its follow
// (the names learned while it is primed are not new), and within the window.
func newAfterPrime(firstMs, followJudgedMs, now int64) bool {
	return followJudgedMs > 0 && firstMs >= followJudgedMs+diag.ClientPrime.Milliseconds() && now-firstMs < diag.ClientChurnWindow.Milliseconds()
}

func dayOf(ms int64) int64 { return ms / 86_400_000 }

// Dirty gives the rows to write: those that changed in more than their last sight, and those whose last sight moved by a
// grain or more since they were written. nil rows when nothing changed.
func (t *ClientTracker) Dirty() []store.ClientSeen {
	var out []store.ClientSeen
	grain := store.ClientGrain.Milliseconds()
	if t.hostTouched && (t.hostStructural || t.hostWrote == 0 || t.hostSince.LastMs-t.hostWrote >= grain || t.hostSince.EvictedMs != 0) {
		out = append(out, t.hostSince)
	}
	for _, r := range t.hosts {
		if r.structural || r.LastMs-r.wroteLast >= grain {
			out = append(out, r.ClientSeen)
		}
	}
	for _, g := range t.groups {
		if g.touched && (g.structural || g.wrote == 0 || g.since.LastMs-g.wrote >= grain || g.since.EvictedMs != 0) {
			out = append(out, g.since)
		}
		for _, r := range g.rows {
			if r.structural || r.LastMs-r.wroteLast >= grain {
				out = append(out, r.ClientSeen)
			}
		}
	}
	return out
}

// Written says that these rows are on the disk.
func (t *ClientTracker) Written(rows []store.ClientSeen) {
	for _, w := range rows {
		if w.Kind == store.ClientKindHost {
			if r := t.hosts[w.Name]; r != nil {
				r.written(w)
			}
			continue
		}
		if w.Kind == store.ClientKindSince && w.Grp == "" {
			t.hostWrote = w.LastMs
			if sameSince(t.hostSince, w) {
				t.hostTouched, t.hostStructural = false, false
			}
			continue
		}
		g := t.groups[w.Grp]
		if g == nil {
			continue
		}
		switch w.Kind {
		case store.ClientKindSince:
			g.wrote = w.LastMs
			if sameSince(g.since, w) {
				g.touched, g.structural = false, false
			}
		case store.ClientKindClient:
			if r := g.rows[w.Name]; r != nil {
				r.written(w)
			}
		}
	}
}

// written notes that a row is on the disk as w: what changed since the snapshot (other than the last sight) stays to write.
func (r *clientRow) written(w store.ClientSeen) {
	r.wroteLast = w.LastMs
	if sameSince(r.ClientSeen, w) {
		r.structural, r.urgent = false, false
	}
}

// sameSince says that a row is what was written, but for its last sight: what moved since the snapshot stays to write.
func sameSince(cur, w store.ClientSeen) bool {
	cur.LastMs = w.LastMs
	return cur == w
}

// Since is the follow of a group: its start, in ms, and whether it is primed at the instant given. ok is false for a group unknown.
func (t *ClientTracker) Since(group string, now int64) (startMs int64, primed, ok bool) {
	g := t.groups[group]
	if g == nil {
		return 0, false, false
	}
	return g.since.FirstMs, diag.ClientsPrimed(g.since.JudgedMs, now), true
}

// Urgent gives the rows to write with the capture that said them: the first sights after the priming, the names said new
// or gone. The others wait for the due date of the marks.
func (t *ClientTracker) Urgent() []store.ClientSeen {
	var out []store.ClientSeen
	for _, r := range t.hosts {
		if r.urgent {
			out = append(out, r.ClientSeen)
		}
	}
	for _, g := range t.groups {
		for _, r := range g.rows {
			if r.urgent {
				out = append(out, r.ClientSeen)
			}
		}
	}
	return out
}
