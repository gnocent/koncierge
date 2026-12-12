package security

import (
	"cmp"
	"slices"
	"strings"
)

// FlowMaxPrincipals is how many principals the flow names: the busiest ones.
const FlowMaxPrincipals = 8

// Kinds of a node of the flow.
const (
	FlowPrincipal = "principal" // a principal, by name
	FlowOthers    = "others"    // the principals past the busiest ones, folded
	FlowOperation = "operation" // an operation
	FlowResource  = "resource"  // a prefix or a wildcard resource, by pattern
	FlowNamed     = "named"     // the exact names of a resource type, folded
)

// FlowNode is a node of one of the three columns of the flow. Names is the
// number of principals folded in an "others" node, or of names folded in a
// "named" node.
type FlowNode struct {
	ID    string       `json:"id"`
	Kind  string       `json:"kind"`
	Name  string       `json:"name,omitempty"`
	Type  ResourceType `json:"resource_type,omitempty"`
	Names int          `json:"names,omitempty"`
	// Count is the number of ACLs through the node, Denies those that deny, Broad those of a wide right.
	Count  int `json:"count"`
	Denies int `json:"denies"`
	Broad  int `json:"broad"`
}

// FlowLink joins a node of a column to one of the next.
type FlowLink struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Count  int    `json:"count"`
	Denies int    `json:"denies"`
	Broad  int    `json:"broad"`
}

// Flow is the ACLs gathered by principal, operation and resource.
type Flow struct {
	Total      int        `json:"total"`
	Principals []FlowNode `json:"principals"`
	Operations []FlowNode `json:"operations"`
	Resources  []FlowNode `json:"resources"`
	Links      []FlowLink `json:"links"`
}

// IsBroad says whether an ACL gives a wide right: a wildcard principal or a
// wildcard resource.
func (a ACL) IsBroad() bool {
	return a.Principal == "User:"+Wildcard || a.Name == Wildcard
}

// BuildFlow gathers the ACLs by principal, operation and resource. The
// busiest FlowMaxPrincipals principals are named and the others folded in one
// node; the exact names of a resource type are folded in one node per type, the
// prefixes and the wildcards stay apart. Every node and link counts the ACLs
// through it, the denials and the wide rights among them.
func BuildFlow(acls []ACL) Flow {
	f := Flow{Total: len(acls), Principals: []FlowNode{}, Operations: []FlowNode{}, Resources: []FlowNode{}, Links: []FlowLink{}}
	if len(acls) == 0 {
		return f
	}
	load := map[string]int{}
	for _, a := range acls {
		load[a.Principal]++
	}
	names := make([]string, 0, len(load))
	for p := range load {
		names = append(names, p)
	}
	slices.SortFunc(names, func(x, y string) int {
		if c := cmp.Compare(load[y], load[x]); c != 0 {
			return c
		}
		return strings.Compare(x, y)
	})
	named := map[string]string{}
	for i, p := range names {
		if i < FlowMaxPrincipals {
			named[p] = "p:" + p
		} else {
			named[p] = "p:others"
		}
	}
	nodes := map[string]*FlowNode{}
	order := map[string][]string{}
	node := func(col string, n FlowNode) *FlowNode {
		if x, ok := nodes[n.ID]; ok {
			return x
		}
		x := n
		nodes[n.ID] = &x
		order[col] = append(order[col], n.ID)
		return &x
	}
	links := map[[2]string]*FlowLink{}
	tally := func(n *FlowNode, deny, broad bool) {
		n.Count++
		if deny {
			n.Denies++
		}
		if broad {
			n.Broad++
		}
	}
	link := func(from, to string, deny, broad bool) {
		k := [2]string{from, to}
		l, ok := links[k]
		if !ok {
			l = &FlowLink{From: from, To: to}
			links[k] = l
		}
		l.Count++
		if deny {
			l.Denies++
		}
		if broad {
			l.Broad++
		}
	}
	folded := map[string]map[string]bool{}
	othersSeen := map[string]bool{}
	for _, a := range acls {
		deny, broad := a.Permission == Deny, a.IsBroad()
		pid := named[a.Principal]
		var p *FlowNode
		if pid == "p:others" {
			p = node("p", FlowNode{ID: pid, Kind: FlowOthers})
			if !othersSeen[a.Principal] {
				othersSeen[a.Principal] = true
				p.Names++
			}
		} else {
			p = node("p", FlowNode{ID: pid, Kind: FlowPrincipal, Name: a.Principal})
		}
		o := node("o", FlowNode{ID: "o:" + string(a.Operation), Kind: FlowOperation, Name: string(a.Operation)})
		var r *FlowNode
		if a.Pattern == Literal && a.Name != Wildcard {
			id := "r:" + string(a.ResourceType) + ":named"
			r = node("r", FlowNode{ID: id, Kind: FlowNamed, Type: a.ResourceType})
			if folded[id] == nil {
				folded[id] = map[string]bool{}
			}
			if !folded[id][a.Name] {
				folded[id][a.Name] = true
				r.Names++
			}
		} else {
			id := "r:" + string(a.ResourceType) + ":" + string(a.Pattern) + ":" + a.Name
			r = node("r", FlowNode{ID: id, Kind: FlowResource, Type: a.ResourceType, Name: a.Name})
		}
		tally(p, deny, broad)
		tally(o, deny, broad)
		tally(r, deny, broad)
		link(p.ID, o.ID, deny, broad)
		link(o.ID, r.ID, deny, broad)
	}
	collect := func(col string, less func(x, y *FlowNode) int) []FlowNode {
		out := make([]FlowNode, 0, len(order[col]))
		for _, id := range order[col] {
			out = append(out, *nodes[id])
		}
		slices.SortFunc(out, func(x, y FlowNode) int { return less(&x, &y) })
		return out
	}
	byLoad := func(x, y *FlowNode) int {
		if c := cmp.Compare(y.Count, x.Count); c != 0 {
			return c
		}
		return strings.Compare(x.ID, y.ID)
	}
	f.Principals = collect("p", func(x, y *FlowNode) int {
		// The folded node closes the column.
		if (x.Kind == FlowOthers) != (y.Kind == FlowOthers) {
			if x.Kind == FlowOthers {
				return 1
			}
			return -1
		}
		return byLoad(x, y)
	})
	f.Operations = collect("o", byLoad)
	f.Resources = collect("r", byLoad)
	for _, l := range links {
		f.Links = append(f.Links, *l)
	}
	slices.SortFunc(f.Links, func(x, y FlowLink) int {
		if c := strings.Compare(x.From, y.From); c != 0 {
			return c
		}
		return strings.Compare(x.To, y.To)
	})
	return f
}
