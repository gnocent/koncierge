package clusters

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"

	"koncierge/internal/connect"
)

// Log levels of a Connect cluster: pure calculations over the loggers that /admin/loggers lists (connect.Logger, sorted by name). Connect 3.9
// lists the loggers that were set explicitly, 4.x all of them at their effective level; the rules below hold for both.

// rootLogger is the logger of which every other one descends.
const rootLogger = "root"

// maxOwnLevels is how many descendants with a level of their own a gesture on a logger accepts (the problem too_many_levels beyond).
const maxOwnLevels = 50

// isAncestor says whether a is above b in the hierarchy of the names (dots), root being above all but itself.
func isAncestor(a, b string) bool {
	return a != b && (a == rootLogger || strings.HasPrefix(b, a+"."))
}

// loggersOverlap says whether two loggers are the same or one is the ancestor of the other: a temporary level on one would be changed by the other.
func loggersOverlap(a, b string) bool { return a == b || isAncestor(a, b) || isAncestor(b, a) }

// depth orders the ancestors of a logger: root is the shortest, whatever its name looks like.
func depth(name string) int {
	if name == rootLogger {
		return 0
	}
	return len(name)
}

// nearestListed gives the listed logger that is the closest ancestor of name (the deepest), false when none is listed.
func nearestListed(levels []connect.Logger, name string) (connect.Logger, bool) {
	var best connect.Logger
	found := false
	for _, l := range levels {
		if isAncestor(l.Name, name) && (!found || depth(l.Name) > depth(best.Name)) {
			best, found = l, true
		}
	}
	return best, found
}

// effectiveLevel is the level of a logger: its own when listed, else the one of the nearest listed ancestor, else the one of root.
// ok is false when none of them is listed.
func effectiveLevel(levels []connect.Logger, name string) (level string, ok bool) {
	for _, l := range levels {
		if l.Name == name {
			return l.Level, true
		}
	}
	if a, found := nearestListed(levels, name); found {
		return a.Level, true
	}
	return "", false
}

// ownLevels lists the descendants of a logger that have a level of their own: a level different from the one of their nearest listed
// ancestor. In 4.x every logger is listed at its effective level, so a descendant equal to its ancestor is not one. Ordered from the
// shortest name to the longest, the order in which they are put back.
func ownLevels(levels []connect.Logger, name string) []connect.Logger {
	var out []connect.Logger
	for _, l := range levels {
		if !isAncestor(name, l.Name) {
			continue
		}
		if a, ok := nearestListed(levels, l.Name); ok && a.Level == l.Level {
			continue
		}
		out = append(out, l)
	}
	slices.SortFunc(out, func(a, b connect.Logger) int {
		if len(a.Name) != len(b.Name) {
			return len(a.Name) - len(b.Name)
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out
}

// addressesFingerprint is a hash of the sorted addresses of a Connect cluster: what a line of levels keeps, never an address (it may hold credentials).
func addressesFingerprint(addrs []string) string {
	s := slices.Clone(addrs)
	slices.Sort(s)
	sum := sha256.Sum256([]byte(strings.Join(s, "\n")))
	return hex.EncodeToString(sum[:8])
}

// What the return of a temporary level does, from the level read on the logger.
const (
	revertWrite   = "write"   // put the level back (and the descendants)
	revertChanged = "changed" // somebody else changed it: write nothing
)

// revertConduct is the table of the return: the level read is the one that was set (posed) or the original one (before: a worker that
// answers may have restarted, the others are still at the posed level), so it is written again; any other level is a third party's.
func revertConduct(read, posed, before string) string {
	if read == posed || read == before {
		return revertWrite
	}
	return revertChanged
}
