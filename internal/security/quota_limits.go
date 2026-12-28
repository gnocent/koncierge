package security

import "slices"

// atDefaultNames bounds the accounts at the default that a summary names.
const atDefaultNames = 40

// QuotaLimit is what becomes of one limit for the connections that an entry covers, as Kafka reads the entries (3.9
// documentation, "Quota Configuration", and "IP Quotas" for the addresses: see quotaLevels): first present wins, limit
// by limit. Value is the one of the entry, absent when it sets none. Masked is the entry read in its place, for all its
// connections. Fallback is what applies to all of them when it sets none; absent, nothing covers them all (a part of them
// may still be limited, see QuotaScope.Except). ByAccount says that, for an entry of a client, the limit depends on the
// account that connects.
type QuotaLimit struct {
	Value     *float64    `json:"value,omitempty"`
	Masked    *QuotaMask  `json:"masked,omitempty"`
	Fallback  *QuotaValue `json:"fallback,omitempty"`
	ByAccount bool        `json:"by_account,omitempty"`
}

// QuotaLimits gives the limits of each quota, in the order received, scopes being those of QuotaScopes. The keys are
// those that an entry of the same family (accounts and clients, or addresses) sets somewhere; a key of which there is
// nothing to say for an entry is left out.
func QuotaLimits(quotas []Quota, scopes []QuotaScope) []map[string]QuotaLimit {
	covers := make([]coverage, len(quotas))
	var order []int // the entries of the precedence, the first read first
	keys, ipKeys := map[string]bool{}, map[string]bool{}
	ipDefault := -1
	for i, q := range quotas {
		covers[i] = coverageOf(q)
		of := keys
		if covers[i].level >= 0 {
			order = append(order, i)
		} else {
			of = ipKeys
			if defaultAddress(q) {
				ipDefault = i
			}
		}
		for key := range q.Values {
			of[key] = true
		}
	}
	slices.SortStableFunc(order, func(a, b int) int { return covers[a].level - covers[b].level })

	out := make([]map[string]QuotaLimit, len(quotas))
	for i, q := range quotas {
		cv, family := covers[i], keys
		if cv.level < 0 {
			family = ipKeys
		}
		out[i] = map[string]QuotaLimit{}
		for key := range family {
			var l QuotaLimit
			if v, ok := q.Values[key]; ok {
				l.Value = &v
				if m, ok := scopes[i].Masked[key]; ok {
					l.Masked = &m
				}
			} else if cv.level < 0 {
				if ipDefault >= 0 && ipDefault != i {
					if v, ok := quotas[ipDefault].Values[key]; ok {
						l.Fallback = &QuotaValue{Value: v, Level: LevelIP, Entity: quotas[ipDefault].Entity, Default: true}
					}
				}
			} else {
				for _, j := range order {
					v, ok := quotas[j].Values[key]
					if ok && j != i && covers[j].contains(cv) {
						lv := quotaLevels[covers[j].level]
						l.Fallback = &QuotaValue{Value: v, Level: lv.name, Entity: quotas[j].Entity, Default: lv.defaultOnly}
						break
					}
				}
			}
			if cv.level >= 0 && quotaLevels[cv.level].user == absent && l.Masked == nil {
				l.ByAccount = slices.ContainsFunc(order, func(j int) bool {
					_, ok := quotas[j].Values[key]
					return ok && covers[j].level < cv.level && quotaLevels[covers[j].level].user != absent && covers[j].overlaps(cv)
				})
			}
			if l.Value != nil || l.Fallback != nil || l.ByAccount {
				out[i][key] = l
			}
		}
	}
	return out
}

func defaultAddress(q Quota) bool {
	return len(q.Entity) == 1 && q.Entity[0].Type == QuotaIP && q.Entity[0].Name == ""
}

// QuotaSummary is the figures of the quotas of a cluster, whatever the filters.
type QuotaSummary struct {
	Quotas int `json:"quotas"`
	Limits int `json:"limits"`
	// Masked counts the limits that are never read.
	Masked int `json:"masked"`
	// Own counts the accounts that have a quota of their own, whatever the client.
	Own int `json:"own"`
	// AtDefault is absent when the accounts are not read.
	AtDefault *QuotaAtDefault `json:"at_default,omitempty"`
	// Lowest is the lowest rate in bytes per second that is read, absent when there is none.
	Lowest *QuotaLowest `json:"lowest,omitempty"`
}

// QuotaAtDefault are the SCRAM accounts without a quota of their own. Limited says that a default of the accounts exists:
// without one they have no limit of their account (a quota of a client may still apply).
type QuotaAtDefault struct {
	Count   int      `json:"count"`
	Names   []string `json:"names"`
	Limited bool     `json:"limited"`
}

// QuotaLowest is a limit in bytes per second and the entry that sets it.
type QuotaLowest struct {
	Value  float64       `json:"value"`
	Entity []QuotaEntity `json:"entity"`
	Key    string        `json:"key"`
}

// SummarizeQuotas counts over the whole list of the quotas and of the accounts.
func SummarizeQuotas(quotas []Quota, scopes []QuotaScope, users []SCRAMUser, usersRead bool) QuotaSummary {
	s := QuotaSummary{Quotas: len(quotas)}
	own, limited := map[string]bool{}, false
	for i, q := range quotas {
		s.Limits += len(q.Values)
		s.Masked += len(scopes[i].Masked)
		switch scopes[i].Level {
		case LevelUser:
			own[q.Entity[0].Name] = true
		case LevelUserDefault:
			limited = true
		}
		for _, key := range []string{"producer_byte_rate", "consumer_byte_rate"} {
			v, ok := q.Values[key]
			if _, masked := scopes[i].Masked[key]; ok && !masked && (s.Lowest == nil || v < s.Lowest.Value) {
				s.Lowest = &QuotaLowest{Value: v, Entity: q.Entity, Key: key}
			}
		}
	}
	s.Own = len(own)
	if usersRead {
		d := &QuotaAtDefault{Names: []string{}, Limited: limited}
		for _, u := range users {
			if !own[u.Name] {
				d.Count++
				if len(d.Names) < atDefaultNames {
					d.Names = append(d.Names, u.Name)
				}
			}
		}
		s.AtDefault = d
	}
	return s
}
