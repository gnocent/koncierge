package security

// Touched counts the objects of one kind that a principal's patterns cover,
// and among them those that were used in the period.
type Touched struct {
	Covered int `json:"covered"`
	Used    int `json:"used"`
}

// Touches is the "touch ≈" of a principal: the topics its patterns cover for
// writing and, among them, those that were written; the groups they cover for
// reading and, among them, the active ones. It is what the patterns reach, not
// what the principal itself did.
type Touches struct {
	Topics Touched `json:"topics"`
	Groups Touched `json:"groups"`
}

// covered says whether the ACLs of a principal (and of everyone) leave an
// operation allowed on a name: some right is allowed, for every host or for a
// named one, and no denial refuses it from every host.
func covered(among *Index, t ResourceType, name string, op Operation) bool {
	ids := among.matching(t, name)
	if len(ids) == 0 {
		return false
	}
	acls := make([]ACL, len(ids))
	for i, id := range ids {
		acls[i] = among.acls[id]
	}
	r, ok := rightFor(op, acls)
	if !ok {
		return false
	}
	if r.Effect == EffectAllow {
		return true
	}
	if r.Effect == EffectDeny {
		return false
	}
	for _, h := range r.Hosts {
		if h.Effect == EffectAllow {
			return true
		}
	}
	return false
}

// TouchesOf works out the touches of a principal over the topics and groups
// that exist. written holds the topics that were written to and active the
// groups that read, in the period of the caller. A denial of another pattern
// takes a name away, and the ACLs of everyone count.
func (x *Index) TouchesOf(principal string, names Names, written, active map[string]bool) Touches {
	ids := x.byPrincipal[principal]
	if principal != WildcardPrincipal {
		ids = append(append([]int32(nil), ids...), x.byPrincipal[WildcardPrincipal]...)
	}
	mine := make([]ACL, len(ids))
	for i, id := range ids {
		mine[i] = x.acls[id]
	}
	among := NewIndex(mine)
	var out Touches
	for _, n := range names.Topics {
		if covered(among, Topic, n, Write) {
			out.Topics.Covered++
			if written[n] {
				out.Topics.Used++
			}
		}
	}
	for _, n := range names.Groups {
		if covered(among, Group, n, Read) {
			out.Groups.Covered++
			if active[n] {
				out.Groups.Used++
			}
		}
	}
	return out
}
