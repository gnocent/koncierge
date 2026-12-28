package security

import "slices"

// LevelIP is the level of a quota on an IP address (or of any entity outside the accounts): it is outside the precedence of the accounts, and nothing else is
// computed for it.
const LevelIP = "ip"

// exceptMax bounds the entries that a scope names; the others are counted.
const exceptMax = 5

// QuotaMask is the entry that Kafka reads in place of a limit, for all the connections that the limit covers.
type QuotaMask struct {
	Level  string        `json:"level"`
	Entity []QuotaEntity `json:"entity"`
}

// QuotaScope says whom a quota applies to, given the other quotas of the cluster. Level is the entry of the precedence it
// is; Default says that the entry is a default; Except are the entries placed before it in the precedence that cover a
// part of the connections it covers and set at least one of its limits (so, for those connections, Kafka reads them
// first, limit by limit), at most five, the others counted by ExceptMore; Nobody says that entries placed before it
// cover all its connections for all its limits: it is never read. Masked names, by limit, the first of those that cover
// all its connections for that limit.
type QuotaScope struct {
	Level      string          `json:"level"`
	Default    bool            `json:"default"`
	Except     [][]QuotaEntity `json:"except"`
	ExceptMore int             `json:"except_more"`
	Nobody     bool            `json:"nobody"`
	// Masked is served limit by limit, not with the scope.
	Masked map[string]QuotaMask `json:"-"`
}

// coverage is the connections that an entry would cover if no other were there: a user and a client-id, each one a name
// or any (an entry that names no user, or a default).
type coverage struct {
	level              int // the rank in quotaLevels, -1 outside it
	user, client       string
	anyUser, anyClient bool
}

func coverageOf(q Quota) coverage {
	cv := coverage{level: -1, anyUser: true, anyClient: true}
	var gotUser, gotClient part
	for _, e := range q.Entity {
		p := named
		if e.Name == "" {
			p = dflt
		}
		switch e.Type {
		case QuotaUser:
			gotUser = p
			cv.user, cv.anyUser = e.Name, p != named
		case QuotaClientID:
			gotClient = p
			cv.client, cv.anyClient = e.Name, p != named
		default:
			return coverage{level: -1}
		}
	}
	for i, lv := range quotaLevels {
		if lv.user == gotUser && lv.client == gotClient {
			cv.level = i
		}
	}
	return cv
}

// overlaps says whether some connection is in both.
func (a coverage) overlaps(b coverage) bool {
	return (a.anyUser || b.anyUser || a.user == b.user) && (a.anyClient || b.anyClient || a.client == b.client)
}

// contains says whether every connection of b is in a.
func (a coverage) contains(b coverage) bool {
	return (a.anyUser || !b.anyUser && a.user == b.user) && (a.anyClient || !b.anyClient && a.client == b.client)
}

// QuotaScopes gives the scope of each quota, in the order received. It is computed on the whole list, as the
// precedence of Kafka reads it (see quotaLevels), limit by limit.
func QuotaScopes(quotas []Quota) []QuotaScope {
	covers := make([]coverage, len(quotas))
	for i, q := range quotas {
		covers[i] = coverageOf(q)
	}
	out := make([]QuotaScope, len(quotas))
	for i, q := range quotas {
		cv := covers[i]
		sc := QuotaScope{Level: LevelIP, Except: [][]QuotaEntity{}}
		out[i] = sc
		if cv.level < 0 { // an address, or an entity out of the precedence
			continue
		}
		sc.Level, sc.Default = quotaLevels[cv.level].name, quotaLevels[cv.level].defaultOnly
		// settled are the limits that an entry placed before covers wholly, each with the first that does.
		settled := map[string]QuotaMask{}
		var before []int
		for j, other := range quotas {
			oc := covers[j]
			if oc.level < 0 || oc.level >= cv.level || !oc.overlaps(cv) || !setsOne(other, q) {
				continue
			}
			before = append(before, j)
			if oc.contains(cv) {
				for key := range q.Values {
					if _, ok := other.Values[key]; !ok {
						continue
					}
					if m, ok := settled[key]; !ok || oc.level < rankOfLevel(m.Level) {
						settled[key] = QuotaMask{Level: quotaLevels[oc.level].name, Entity: other.Entity}
					}
				}
			}
		}
		if len(settled) > 0 {
			sc.Masked = settled
		}
		if len(q.Values) > 0 && len(settled) == len(q.Values) {
			sc.Nobody = true
		} else {
			slices.SortStableFunc(before, func(a, b int) int { return covers[a].level - covers[b].level })
			for _, j := range before {
				if len(sc.Except) < exceptMax {
					sc.Except = append(sc.Except, quotas[j].Entity)
				} else {
					sc.ExceptMore++
				}
			}
		}
		out[i] = sc
	}
	return out
}

// rankOfLevel is the place of a level in the precedence.
func rankOfLevel(name string) int {
	return slices.IndexFunc(quotaLevels, func(lv quotaLevel) bool { return lv.name == name })
}

// setsOne says whether other sets at least one of the limits of q.
func setsOne(other, q Quota) bool {
	for key := range q.Values {
		if _, ok := other.Values[key]; ok {
			return true
		}
	}
	return false
}
