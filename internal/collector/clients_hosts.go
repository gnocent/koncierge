package collector

import (
	"encoding/json"
	"slices"
	"sort"
	"strings"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// hostGroupsMax is the number of last groups kept for an address; at that many, its absence is never judged.
const (
	hostGroupsMax = 100
	hostsMax      = 20_000
)

// hostRow is one address of the cluster: its row, and the last groups it was seen in.
type hostRow struct {
	clientRow
	grps []string
}

// HostDelta is what a reading says of the addresses of the cluster. The event carries none of them (an address serves several
// groups); the topology reads them here.
type HostDelta struct {
	New, Gone           []string
	NewTotal, GoneTotal int
	Churning            bool
}

// loadHosts takes the address rows of the last run.
func (t *ClientTracker) loadHosts(rows []store.ClientSeen) {
	for _, r := range rows {
		switch {
		case r.Kind == store.ClientKindSince && r.Grp == "":
			t.hostSince, t.hostFollowed = r, true
		case r.Kind == store.ClientKindHost:
			var g []string
			_ = json.Unmarshal([]byte(r.Grps), &g)
			t.hosts[r.Name] = &hostRow{clientRow: clientRow{ClientSeen: r, wroteLast: r.LastMs}, grps: g}
		}
	}
}

// HostDelta is the change of the addresses at the last reading.
func (t *ClientTracker) HostDelta() HostDelta { return t.hostDelta }

// HostSince is the start of the follow of the addresses, whether primed at the instant given, and ok false when not followed yet.
func (t *ClientTracker) HostSince(now int64) (startMs int64, primed, ok bool) {
	if !t.hostFollowed {
		return 0, false, false
	}
	return t.hostSince.FirstMs, diag.ClientsPrimed(t.hostSince.JudgedMs, now), true
}

func (t *ClientTracker) observeHosts(now, elapsed int64, groups []GroupSeen) {
	t.hostDelta = HostDelta{}
	seen := map[string]map[string]bool{}
	read := map[string]bool{}
	for _, gs := range groups {
		if !gs.Read {
			continue
		}
		read[gs.Name] = true
		for _, m := range gs.Members {
			if m.Host == "" {
				continue
			}
			if seen[m.Host] == nil {
				seen[m.Host] = map[string]bool{}
			}
			seen[m.Host][gs.Name] = true
		}
	}
	if len(seen) == 0 && len(read) == 0 {
		// Nothing was observed: the follow and every address move on by the time that passed.
		if t.hostFollowed && elapsed > 0 {
			t.hostSince.JudgedMs += elapsed
			t.hostTouched, t.hostStructural = true, true
			for _, r := range t.hosts {
				r.JudgedMs += elapsed
				r.structural = true
			}
		}
		return
	}
	if !t.hostFollowed {
		if len(seen) == 0 {
			return
		}
		t.hostSince = store.ClientSeen{Kind: store.ClientKindSince, FirstMs: now, LastMs: now, JudgedMs: now}
		t.hostFollowed, t.hostTouched = true, true
	}
	if t.mute {
		t.hostSince.JudgedMs += elapsed
		t.hostTouched, t.hostStructural = true, true
	}
	primed := diag.ClientsPrimed(t.hostSince.JudgedMs, now)
	newIn24h := 0
	for _, r := range t.hosts {
		if newAfterPrime(r.FirstMs, t.hostSince.JudgedMs, now) {
			newIn24h++
		}
	}
	var fresh []string
	for host, in := range seen {
		r := t.hosts[host]
		if r == nil {
			r = &hostRow{clientRow: clientRow{ClientSeen: store.ClientSeen{Kind: store.ClientKindHost, Name: host, FirstMs: now, LastMs: now, JudgedMs: now, Days: 1}, structural: true}}
			t.hosts[host] = r
			r.urgent = primed
			if primed {
				newIn24h++
			}
			// An address seen only in groups that are not primed is not new: a right given reveals all its machines at once.
			if diag.ClientIsNew(false, primed && t.anyPrimed(in, now)) {
				fresh = append(fresh, host)
			}
		} else {
			if t.mute {
				r.JudgedMs += elapsed // the silence between two readings was not observed
			}
			if absent := now - r.JudgedMs; absent > clientGapMin && absent > r.GapMaxMs && !t.InWindow(now) {
				r.GapMaxMs, r.structural = absent, true
			}
			if dayOf(now) != dayOf(r.LastMs) {
				r.Days++
				r.structural = true
			}
			if r.GoneMs != 0 {
				r.GoneMs, r.structural = 0, true
			}
			r.LastMs, r.JudgedMs = now, now
		}
		r.setGroups(mergeGroups(r.grps, in, read, true))
	}
	t.evictHosts(now)
	churning := diag.ClientsChurning(newIn24h, t.hostSince.EvictedMs, now, true)
	var gone []string
	for host, r := range t.hosts {
		if seen[host] != nil {
			continue
		}
		judged := len(r.grps) > 0 && len(r.grps) < hostGroupsMax
		for _, g := range r.grps {
			judged = judged && read[g]
		}
		if !judged || t.mute {
			// Not every group of the address was read: its absence is not observed.
			r.JudgedMs += elapsed
			r.structural = r.structural || elapsed > 0
		} else if diag.ClientGone(diag.ClientTrack{FirstMs: r.FirstMs, LastMs: r.LastMs, JudgedMs: r.JudgedMs, Days: r.Days, GapMaxMs: r.GapMaxMs, GoneMs: r.GoneMs}, now, t.minGone, t.InWindow(now)) {
			gone = append(gone, host)
		}
		if len(r.grps) < hostGroupsMax {
			r.setGroups(mergeGroups(r.grps, nil, read, false))
		}
	}
	slices.Sort(fresh)
	slices.Sort(gone)
	if !churning {
		for _, h := range fresh {
			t.hosts[h].NewMs = now
		}
	}
	for _, h := range gone {
		t.hosts[h].GoneMs, t.hosts[h].structural, t.hosts[h].urgent = now, true, true
	}
	if churning {
		fresh, gone = nil, nil
	}
	t.hostSince.LastMs, t.hostTouched = now, true
	t.hostDelta = HostDelta{New: fresh, Gone: gone, NewTotal: len(fresh), GoneTotal: len(gone), Churning: churning}
}

func (t *ClientTracker) anyPrimed(groups map[string]bool, now int64) bool {
	for g := range groups {
		if _, primed, ok := t.Since(g, now); ok && primed {
			return true
		}
	}
	return false
}

// mergeGroups gives the last groups of an address: the ones it is seen in, the ones not read (they stay), and, when it is
// absent from every group read, the ones of the last reading where it was present. 100 at most.
func mergeGroups(old []string, in map[string]bool, read map[string]bool, present bool) []string {
	set := map[string]bool{}
	for g := range in {
		set[g] = true
	}
	for _, g := range old {
		if !read[g] {
			set[g] = true
		}
	}
	if len(set) == 0 && !present {
		for _, g := range old {
			set[g] = true // the groups of the last reading where it was present, not one of them
		}
	}
	out := make([]string, 0, len(set))
	for g := range set {
		out = append(out, g)
	}
	sort.Strings(out)
	if len(out) > hostGroupsMax {
		out = out[:hostGroupsMax]
	}
	return out
}

func (r *hostRow) setGroups(g []string) {
	if strings.Join(g, "\x00") == strings.Join(r.grps, "\x00") {
		return
	}
	r.grps, r.structural = g, true
	b, _ := json.Marshal(g)
	r.Grps = string(b)
}

// evictHosts keeps the cluster at 20 000 addresses: the oldest last sight goes, never the newcomer. One sort.
func (t *ClientTracker) evictHosts(now int64) {
	if len(t.hosts) <= hostsMax {
		return
	}
	all := make([]*hostRow, 0, len(t.hosts))
	for _, r := range t.hosts {
		all = append(all, r)
	}
	slices.SortFunc(all, func(a, b *hostRow) int { return olderRow(&a.clientRow, &b.clientRow) })
	for _, r := range all[:len(all)-hostsMax] {
		delete(t.hosts, r.Name)
	}
	t.hostSince.EvictedMs, t.hostTouched = now, true
}
