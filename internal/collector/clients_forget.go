package collector

import "koncierge/internal/store"

// Forget drops from memory what the store drops at a write (decision 7): a row 90 observed days after its last sight, a group
// (or the cluster, for its addresses) not read for 90 calendar days, whole and with its "since", and the addresses left with no
// group. It returns the keys to delete on the disk.
func (t *ClientTracker) Forget(now int64) []store.ClientSeenKey {
	cut := now - store.ClientForgetAfter.Milliseconds()
	var keys []store.ClientSeenKey
	var lost []string
	for name, g := range t.groups {
		if g.since.Kind != "" && g.since.LastMs < cut {
			keys = append(keys, store.ClientSeenKey{Kind: store.ClientKindSince, Grp: name})
			for n := range g.rows {
				keys = append(keys, store.ClientSeenKey{Kind: store.ClientKindClient, Grp: name, Name: n})
			}
			delete(t.groups, name)
			lost = append(lost, name)
			continue
		}
		for n, r := range g.rows {
			if r.JudgedMs > 0 && r.JudgedMs < cut {
				keys = append(keys, store.ClientSeenKey{Kind: store.ClientKindClient, Grp: name, Name: n})
				delete(g.rows, n)
			}
		}
	}
	if t.hostFollowed && t.hostSince.LastMs < cut {
		keys = append(keys, store.ClientSeenKey{Kind: store.ClientKindSince})
		for n := range t.hosts {
			keys = append(keys, store.ClientSeenKey{Kind: store.ClientKindHost, Name: n})
		}
		t.hosts, t.hostSince, t.hostFollowed, t.hostTouched = map[string]*hostRow{}, store.ClientSeen{}, false, false
		return keys
	}
	for n, r := range t.hosts {
		drop := r.JudgedMs > 0 && r.JudgedMs < cut
		if !drop && len(lost) > 0 {
			var left []string
			for _, g := range r.grps {
				if !contains(lost, g) {
					left = append(left, g)
				}
			}
			if len(left) != len(r.grps) {
				if len(left) == 0 {
					drop = true
				} else {
					r.setGroups(left)
				}
			}
		}
		if drop {
			keys = append(keys, store.ClientSeenKey{Kind: store.ClientKindHost, Name: n})
			delete(t.hosts, n)
		}
	}
	return keys
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}
