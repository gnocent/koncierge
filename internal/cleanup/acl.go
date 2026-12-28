package cleanup

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"

	"koncierge/internal/security"
)

// CodeDeleted is the gate of an ACL whose topic was deleted less than the idle delay ago.
const CodeDeleted = "deleted"

// OrphanACL is an ACL that no topic answers to any more. Topic is the latest deleted one that it covers, Deleted
// when; Used is held while that is within the idle delay.
type OrphanACL struct {
	ACL     security.ACL
	Topic   string
	Deleted time.Time
	Used    Gate
}

// OrphanACLs picks, among acls, those that allow something on topics that are all gone: a literal or prefixed topic
// name, never `*`, that no existing topic answers to and that covers at least one topic known to be deleted (deleted:
// name to date). An ACL set before its topic has no known deletion and is never picked, nor is a denial, whose removal
// would open an access. The result follows the order of the seven fields, whatever that of acls.
func OrphanACLs(acls []security.ACL, topics []string, deleted map[string]time.Time, now time.Time, idle time.Duration) []OrphanACL {
	// Sorted, the names that an ACL covers follow one another from the place of its own: an ACL is not held against
	// every topic, of which there are as many as ACLs.
	names, gone := slices.Sorted(slices.Values(topics)), slices.Sorted(maps.Keys(deleted))
	var out []OrphanACL
	for _, a := range acls {
		if a.Permission != security.Allow || a.ResourceType != security.Topic || a.Name == "" || a.Name == security.Wildcard {
			continue
		}
		var covers func(string) bool
		switch a.Pattern {
		case security.Literal:
			covers = func(name string) bool { return name == a.Name }
		case security.Prefixed:
			covers = func(name string) bool { return strings.HasPrefix(name, a.Name) }
		default:
			continue
		}
		if i, _ := slices.BinarySearch(names, a.Name); i < len(names) && covers(names[i]) {
			continue
		}
		o := OrphanACL{ACL: a, Used: Gate{State: Passed}}
		first, _ := slices.BinarySearch(gone, a.Name)
		for _, name := range gone[first:] {
			if !covers(name) {
				break
			}
			// Two topics deleted at the same moment: the first by name stays.
			if at := deleted[name]; o.Topic == "" || at.After(o.Deleted) {
				o.Topic, o.Deleted = name, at
			}
		}
		if o.Topic == "" {
			continue
		}
		if now.Sub(o.Deleted) < idle {
			o.Used = Gate{State: Held, Code: CodeDeleted, Name: o.Topic, At: o.Deleted.UnixMilli()}
		}
		out = append(out, o)
	}
	slices.SortFunc(out, func(x, y OrphanACL) int {
		a, b := x.ACL, y.ACL
		return cmp.Or(cmp.Compare(a.ResourceType, b.ResourceType), cmp.Compare(a.Name, b.Name), cmp.Compare(a.Pattern, b.Pattern),
			cmp.Compare(a.Principal, b.Principal), cmp.Compare(a.Host, b.Host), cmp.Compare(a.Operation, b.Operation), cmp.Compare(a.Permission, b.Permission))
	})
	return out
}
