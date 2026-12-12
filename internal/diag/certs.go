package diag

import (
	"cmp"
	"slices"
	"time"
)

// KindCertExpiring: a certificate that Koncierge reads ends soon, or has ended (alerts.certificates, certs.go).
// One problem for a cluster, whatever the number of certificates.
const KindCertExpiring = "cert_expiring"

// groupShown is how many names of a group of targets an object keeps.
const groupShown = 3

// CertEnd is the end of validity of one source of a cluster, as the collector last read it: the certificate of
// its chain that ends first.
type CertEnd struct {
	// Target is the address (host:port) or the file.
	Target string
	// Source is the kind of source: broker, controller, registry, connect, agent, client or authority.
	Source string
	// For says what a file serves (cluster, controller, registry, connect:<name>, agent:brokers, agent:hosts).
	For string
	// Subject and Role name the certificate that ends first, in the chain or in the file: the role says
	// "intermediate" when it is not the leaf that ends first.
	Subject  string
	Role     string
	NotAfter time.Time
	// Soft says that the end is a guess: a file of authorities judged while no server was read to tell which of
	// its authorities serve. It makes a warning at most, never a severe problem, even once it is past.
	Soft bool
}

// certGroup is what sources of one kind that end in the same minute are: one object of the problem.
type certGroup struct {
	CertEnd
	n       int
	targets []string
}

// CertIssue is the problem cert_expiring of a cluster. It keeps the certificates that end in less than warn,
// or that have ended; it is severe when one ends in less than severe or has ended, and a warning otherwise.
// The objects are sorted by their end, the nearest first; the sources of one kind that end in the same
// minute (the 36 brokers that share a certificate's end) make one object that says how many they are and
// names the first. firstSeen is when the problem was first seen for the cluster, Unix ms: the problem is
// as old as that, or as the end of the nearest certificate when it is past. ok is false when no certificate
// is near enough.
func CertIssue(certs []CertEnd, now time.Time, warn, severe time.Duration, firstSeen int64) (Issue, bool) {
	type key struct {
		source, forWhat string
		minute          int64
		soft            bool
	}
	var groups []*certGroup
	byKey := map[key]*certGroup{}
	for _, c := range certs {
		if c.NotAfter.Sub(now) >= warn {
			continue
		}
		k := key{c.Source, c.For, c.NotAfter.Truncate(time.Minute).Unix(), c.Soft}
		g := byKey[k]
		if g == nil {
			g = &certGroup{CertEnd: c}
			byKey[k] = g
			groups = append(groups, g)
		}
		if c.NotAfter.Before(g.NotAfter) {
			g.CertEnd = c // the group is told by its nearest end
		}
		g.n++
		g.targets = append(g.targets, c.Target)
	}
	if len(groups) == 0 {
		return Issue{}, false
	}
	for _, g := range groups {
		slices.Sort(g.targets)
	}
	slices.SortFunc(groups, func(a, b *certGroup) int {
		return cmp.Or(a.NotAfter.Compare(b.NotAfter), cmp.Compare(a.Source, b.Source), cmp.Compare(a.targets[0], b.targets[0]))
	})
	severity := Warn
	items := make([]Item, 0, min(len(groups), maxItems))
	for i, g := range groups {
		expired := !g.NotAfter.After(now)
		isSevere := !g.Soft && (expired || g.NotAfter.Sub(now) < severe)
		if isSevere {
			severity = Severe
		}
		if i >= maxItems {
			continue
		}
		it := Item{Name: g.targets[0], Source: g.Source, For: g.For, Subject: g.Subject, Role: g.Role,
			NotAfter: g.NotAfter.UnixMilli(), Expired: expired, Severe: isSevere}
		if g.n > 1 {
			it.Group = &CertGroup{Count: g.n, Targets: g.targets[:min(g.n, groupShown)]}
		}
		items = append(items, it)
	}
	since := firstSeen
	if !groups[0].NotAfter.After(now) {
		since = groups[0].NotAfter.UnixMilli()
	}
	return Issue{ID: KindCertExpiring, Kind: KindCertExpiring, Severity: severity, Items: items, Total: len(groups), Since: since, WithinMs: warn.Milliseconds()}, true
}
