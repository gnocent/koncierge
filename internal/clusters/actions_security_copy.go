package clusters

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/security"
)

// The copy of the rights of an account to another: the server makes the list, so that the screen
// holds neither the 500 ACLs that it may read (and that are 30 seconds old), nor the calculation
// of what a denial left out would give back.

// aclCopy asks for the ACLs that name From to be written for To, but for Without (ACLs of the
// source, those that the source no longer has are ignored).
type aclCopy struct {
	From    string         `json:"from"`
	To      string         `json:"to"`
	Without []security.ACL `json:"without,omitempty"`
	// Seen fingerprints the ACLs of the source as the plan saw them. Koncierge writes it when it plans
	// the copy; a request that waits keeps it, and is blocked when the source is no more the same.
	Seen string `json:"seen,omitempty"`
}

// aclCopyView is what the drawing of a copy adds to the plan of ACLs.
type aclCopyView struct {
	From string `json:"from"`
	To   string `json:"to"`
	// Held counts the ACLs that To had before.
	Held int `json:"held"`
	// Entries are the ACLs of the source, in the order of the drawing, under its name: copyShown at most, those that the
	// destination holds left out first. Counts is about them all, and EntriesMore says how many are not there.
	Entries     []aclCopyEntry `json:"entries"`
	EntriesMore int            `json:"entries_more,omitempty"`
	Counts      aclCopyCounts  `json:"counts"`
	// More is what the accounts get because denials of the source are left out of the copy, To or those that a denial of
	// everyone would have hit: the rights that these denials alone would have taken. MoreTotal counts them all.
	More      []security.Row `json:"more"`
	MoreTotal int            `json:"more_total"`
	// MoreUnnamed says that accounts that other ACLs name may gain too: they were too many to compare.
	MoreUnnamed bool `json:"more_unnamed,omitempty"`
	// SourceSuper says that the source is a super user: a denial binds nothing to it, so nothing is forbidden to it.
	SourceSuper bool `json:"source_super,omitempty"`
}

// Copy states of an entry.
const (
	copyCreate  = "create"
	copyHeld    = "held"
	copyRemoved = "removed"
)

type aclCopyEntry struct {
	ACL   security.ACL `json:"acl"`
	State string       `json:"state"`
}

// aclCopyCounts counts the ACLs of the source by what the copy makes of them.
type aclCopyCounts struct {
	Create  int `json:"create"`
	Held    int `json:"held"`
	Removed int `json:"removed"`
}

// copyShown bounds the ACLs that the drawing of a copy lists: an account of a large cluster may have thousands.
const copyShown = 1000

// checkCopy refuses a copy on the wrong gesture, or with another way to list the ACLs, or between
// names that are not principals.
func checkCopy(b actionBody) error {
	if b.Copy == nil {
		return nil
	}
	switch {
	case b.Kind != actACLCreate:
		return api.BadRequest("copy applies to acl.create, not to " + b.Kind)
	case len(b.ACLs) > 0 || b.Recipe != nil:
		return api.BadRequest("copy, acls or recipe: one of them")
	}
	for field, who := range map[string]string{"from": b.Copy.From, "to": b.Copy.To} {
		probe := security.ACL{ResourceType: security.Topic, Pattern: security.Literal, Name: "x", Principal: who, Host: security.Wildcard, Operation: security.Read, Permission: security.Allow}
		if code, _ := probe.Problem(); code == "acl_principal" {
			return api.BadRequest(field + " is not a principal (User:name)")
		}
	}
	return nil
}

// copyProblems are the copies that no reading of the cluster could allow.
func copyProblems(c aclCopy) []note {
	switch {
	case c.From == c.To:
		return []note{{Code: "copy_same"}}
	case c.From == security.WildcardPrincipal:
		return []note{{Code: "copy_everyone"}}
	}
	return nil
}

// sourceSeen fingerprints the ACLs of the source of a copy.
func (cp *copying) sourceSeen() string { return security.NewIndex(cp.source).Digest() }

// copying is a copy laid out from what the cluster holds.
type copying struct {
	req aclCopy
	// source are the ACLs that name the source; wanted those it gives, under the name of the
	// destination; denied the denials that it does not give.
	source, wanted, denied []security.ACL
}

// copyStops says why the ACLs of a copy cannot be written: more than a request takes, or some that no request or no command could
// carry as they are (see security.ACL.Copyable), the first of which are named.
func copyStops(apply []security.ACL) []note {
	var out []note
	if len(apply) > maxACLs {
		out = append(out, note{Code: "copy_too_many", Detail: fmt.Sprint(len(apply))})
	}
	const named = 3
	var bad []string
	for _, a := range apply {
		if !a.Copyable() {
			bad = append(bad, fmt.Sprintf("%s %s:%q", a.Operation, a.ResourceType, a.Name))
		}
	}
	if len(bad) > 0 {
		detail := strings.Join(bad[:min(len(bad), named)], ", ")
		if len(bad) > named {
			detail += fmt.Sprintf(" (+%d)", len(bad)-named)
		}
		out = append(out, note{Code: "copy_unwritable", Detail: detail})
	}
	return out
}

// aclCopyOf lays a copy out, or says why there is none to make: no ACL names the source, which is
// told to be a super user when the brokers say so, and perhaps to be one when they hide it.
func aclCopyOf(current []security.ACL, req aclCopy, s security.Settings) (*copying, *note) {
	cp := &copying{req: req}
	for _, a := range current {
		if a.Principal == req.From {
			cp.source = append(cp.source, a)
		}
	}
	slices.SortFunc(cp.source, copyOrder)
	if len(cp.source) == 0 {
		n := &note{Code: "copy_nothing"}
		switch su := s.SuperUser(req.From); {
		case su == nil:
			n.Detail = "super_unknown"
		case *su:
			n.Detail = "super_user"
		}
		return nil, n
	}
	for _, a := range cp.source {
		to := a
		to.Principal = req.To
		switch {
		case !slices.Contains(req.Without, a):
			cp.wanted = append(cp.wanted, to)
		case a.Permission == security.Deny:
			cp.denied = append(cp.denied, to)
		}
	}
	return cp, nil
}

// copyOrder is the order of the drawing, and of the ACLs written: reads, writes, denials, then the rest;
// by name inside. Kafka lists its ACLs in no fixed order, and a plan must not change with it.
func copyOrder(x, y security.ACL) int {
	rank := func(a security.ACL) int {
		switch {
		case a.Permission == security.Deny:
			return 2
		case a.Operation == security.Read:
			return 0
		case a.Operation == security.Write:
			return 1
		}
		return 3
	}
	return cmp.Or(
		cmp.Compare(rank(x), rank(y)),
		cmp.Compare(x.Name, y.Name),
		cmp.Compare(x.ResourceType, y.ResourceType),
		cmp.Compare(x.Pattern, y.Pattern),
		cmp.Compare(x.Operation, y.Operation),
		cmp.Compare(x.Host, y.Host),
	)
}

// view draws the copy: held is what the destination holds (the ACLs in its name) and count its ACLs.
func (cp *copying) view(held map[security.ACL]bool, count int) *aclCopyView {
	v := &aclCopyView{From: cp.req.From, To: cp.req.To, Held: count, Entries: []aclCopyEntry{}, More: []security.Row{}}
	for _, a := range cp.source {
		to := a
		to.Principal = cp.req.To
		e := aclCopyEntry{ACL: a, State: copyCreate}
		switch {
		case held[to]:
			e.State = copyHeld
			v.Counts.Held++
		case slices.Contains(cp.req.Without, a):
			e.State = copyRemoved
			v.Counts.Removed++
		default:
			v.Counts.Create++
		}
		v.Entries = append(v.Entries, e)
	}
	if n := len(v.Entries); n > copyShown {
		// What stops the copy and what it writes come first: a copy that runs (500 ACLs at most) shows all that it writes.
		slices.SortStableFunc(v.Entries, func(x, y aclCopyEntry) int {
			return cmp.Compare(shownRank(x), shownRank(y))
		})
		v.Entries, v.EntriesMore = v.Entries[:copyShown:copyShown], n-copyShown
	}
	return v
}

func shownRank(e aclCopyEntry) int {
	switch {
	case e.State == copyCreate && !e.ACL.Copyable():
		return 0
	case e.State == copyCreate:
		return 1
	case e.State == copyRemoved:
		return 2
	}
	return 3
}

// gives keeps of the rows of a comparison the rights that the destination gains.
func gives(pv security.Preview) []security.Row {
	rows := []security.Row{}
	for _, r := range pv.Rows {
		if len(r.Gains) > 0 {
			r.Losses = []security.Grant{}
			rows = append(rows, r)
		}
	}
	return rows
}

// moreText words what the denials left out give back: "User:p: Read on topic:audit.v1", the first rows. unnamed says that
// others may gain too, that were not compared.
func moreText(rows []security.Row, unnamed bool) string {
	const shown = 3
	var out []string
	for _, r := range rows[:min(len(rows), shown)] {
		ops := make([]string, len(r.Gains))
		for i, g := range r.Gains {
			ops[i] = string(g.Operation)
			if g.Host != "" {
				ops[i] += " from " + g.Host
			}
		}
		what := r.Name
		if r.Count > 1 {
			what = fmt.Sprintf("%s (%d)", r.Name, r.Count)
		}
		out = append(out, fmt.Sprintf("%s: %s on %s:%s", r.Principal, strings.Join(ops, ", "), r.ResourceType, what))
	}
	text := strings.Join(out, "; ")
	if len(rows) > shown {
		text += fmt.Sprintf(" (+%d)", len(rows)-shown)
	}
	if unnamed {
		text = strings.TrimPrefix(text+"; accounts that other ACLs name, too many to compare", "; ")
	}
	return text
}
