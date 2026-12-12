package collector

import (
	"slices"
	"sort"

	"koncierge/internal/diag"
)

// viewMax is the number of names a view lists; the totals say the rest.
const viewMax = 20

// ClientsView is what the follow says of one group for a page. It is a copy: nothing in it points into the tracker. A group
// not read at the last reading (Read false) says only when its follow began: nothing is told new, gone or changing of it,
// and no date is promised.
type ClientsView struct {
	Read       bool
	SinceMs    int64    // the start of the follow
	ReadyMs    int64    // when the follow is primed (new names are told from then); 0 once primed
	GoneFromMs int64    // when "gone" starts to be told after a start; 0 once it does
	Churning   bool     // the names change too fast to be followed one by one
	New        []string // told new in the last 24 h, the latest first, viewMax at most
	NewTotal   int
	Gone       []string // told gone in the last 24 h and not back, the latest first, viewMax at most
	GoneTotal  int
	// New24h is the number of names seen first in the last 24 h, the count that decides "churning"; set only then.
	New24h int
	// ReadMs is the last reading of the group; set only when it was not read at the last one.
	ReadMs int64
	// StartedMs is the start of Koncierge; set only while GoneFromMs is.
	StartedMs int64
	// GoneMinMs and GoneMaxMs are the least and the greatest span between the first and the last sight of the names in Gone.
	GoneMinMs, GoneMaxMs int64
}

// GoneHost is an address told gone: its true last sight and the span between its first and last sight.
type GoneHost struct {
	Host   string
	LastMs int64
	SpanMs int64
	Groups []string // the last groups it was seen in
}

// HostsView is the same for the addresses of the cluster.
type HostsView struct {
	Read       bool
	SinceMs    int64
	ReadyMs    int64
	GoneFromMs int64
	Churning   bool
	New24h     int              // as ClientsView: set only when Churning
	ReadMs     int64            // as ClientsView: set only when not read
	StartedMs  int64            // as ClientsView: set only while GoneFromMs is
	NewSince   map[string]int64 // address -> its first sight, for those told new in the last 24 h
	Gone       []GoneHost       // told gone in the last 24 h and not back, all of them, the latest first: the caller keeps the ones its reader may see, and bounds them
}

// View is the follow of a group at the instant given. ok is false for a group the follow does not know.
func (t *ClientTracker) View(group string, now int64) (ClientsView, bool) {
	g := t.groups[group]
	if g == nil {
		return ClientsView{}, false
	}
	v := ClientsView{SinceMs: g.since.FirstMs}
	if t.lastAt == 0 || g.since.LastMs != t.lastAt {
		v.ReadMs = g.since.LastMs
		return v, true // not read at the last reading: its follow is all that is known
	}
	v.Read = true
	v.ReadyMs, v.GoneFromMs = t.dates(g.since.JudgedMs, now)
	if v.GoneFromMs != 0 {
		v.StartedMs = t.started
	}
	newIn24h := 0
	type named struct {
		name string
		at   int64
	}
	var fresh, gone []named
	for name, r := range g.rows {
		if newAfterPrime(r.FirstMs, g.since.JudgedMs, now) {
			newIn24h++
		}
		if r.NewMs != 0 && now-r.NewMs < diag.ClientChurnWindow.Milliseconds() {
			fresh = append(fresh, named{name, r.NewMs})
		}
		if r.GoneMs != 0 && now-r.GoneMs < diag.ClientChurnWindow.Milliseconds() {
			gone = append(gone, named{name, r.GoneMs})
		}
	}
	v.Churning = diag.ClientsChurning(newIn24h, g.since.EvictedMs, now, false)
	if v.Churning {
		v.New24h = newIn24h
		return v, true
	}
	v.New, v.NewTotal = latest(fresh, func(n named) (string, int64) { return n.name, n.at })
	v.Gone, v.GoneTotal = latest(gone, func(n named) (string, int64) { return n.name, n.at })
	for i, name := range v.Gone {
		r := g.rows[name]
		span := max(r.LastMs-r.FirstMs, 0)
		if i == 0 || span < v.GoneMinMs {
			v.GoneMinMs = span
		}
		v.GoneMaxMs = max(v.GoneMaxMs, span)
	}
	return v, true
}

// latest sorts by date, latest first and then by name, and keeps viewMax of them.
func latest[T any](in []T, key func(T) (string, int64)) ([]string, int) {
	sort.Slice(in, func(i, j int) bool {
		ni, ai := key(in[i])
		nj, aj := key(in[j])
		if ai != aj {
			return ai > aj
		}
		return ni < nj
	})
	var out []string
	for i := 0; i < len(in) && i < viewMax; i++ {
		n, _ := key(in[i])
		out = append(out, n)
	}
	return out, len(in)
}

// dates gives when the follow will be primed (0 if it is) and when "gone" is told again after a start (0 if it is).
func (t *ClientTracker) dates(followJudgedMs, now int64) (readyMs, goneFromMs int64) {
	if !diag.ClientsPrimed(followJudgedMs, now) {
		readyMs = followJudgedMs + diag.ClientPrime.Milliseconds()
	}
	if t.InWindow(now) {
		goneFromMs = t.started + t.window
	}
	return readyMs, goneFromMs
}

// HostsView is the follow of the addresses at the instant given. ok is false before the first address was followed.
func (t *ClientTracker) HostsView(now int64) (HostsView, bool) {
	if !t.hostFollowed {
		return HostsView{}, false
	}
	v := HostsView{SinceMs: t.hostSince.FirstMs}
	if t.lastAt == 0 || t.hostSince.LastMs != t.lastAt {
		v.ReadMs = t.hostSince.LastMs
		return v, true
	}
	v.Read = true
	v.ReadyMs, v.GoneFromMs = t.dates(t.hostSince.JudgedMs, now)
	if v.GoneFromMs != 0 {
		v.StartedMs = t.started
	}
	newIn24h := 0
	var gone []GoneHost
	for host, r := range t.hosts {
		if newAfterPrime(r.FirstMs, t.hostSince.JudgedMs, now) {
			newIn24h++
		}
		if r.NewMs != 0 && now-r.NewMs < diag.ClientChurnWindow.Milliseconds() {
			if v.NewSince == nil {
				v.NewSince = map[string]int64{}
			}
			v.NewSince[host] = r.FirstMs
		}
		if r.GoneMs != 0 && now-r.GoneMs < diag.ClientChurnWindow.Milliseconds() {
			gone = append(gone, GoneHost{Host: host, LastMs: r.LastMs, SpanMs: r.LastMs - r.FirstMs, Groups: slices.Clone(r.grps)})
		}
	}
	v.Churning = diag.ClientsChurning(newIn24h, t.hostSince.EvictedMs, now, true)
	if v.Churning {
		v.New24h = newIn24h
		v.NewSince = nil
		return v, true
	}
	sort.Slice(gone, func(i, j int) bool {
		if gone[i].LastMs != gone[j].LastMs {
			return gone[i].LastMs > gone[j].LastMs
		}
		return gone[i].Host < gone[j].Host
	})
	v.Gone = gone
	return v, true
}

// ClientsOf is what the follow says of a group now. ok is false when nothing follows it yet.
func (c *Cluster) ClientsOf(group string) (ClientsView, bool) {
	c.clientMu.Lock()
	defer c.clientMu.Unlock()
	if c.clients == nil {
		return ClientsView{}, false
	}
	return c.clients.View(group, c.clk.Now().UnixMilli())
}

// ClientHosts is what the follow says of the addresses of the cluster now. ok is false when nothing follows them yet.
func (c *Cluster) ClientHosts() (HostsView, bool) {
	c.clientMu.Lock()
	defer c.clientMu.Unlock()
	if c.clients == nil {
		return HostsView{}, false
	}
	return c.clients.HostsView(c.clk.Now().UnixMilli())
}
