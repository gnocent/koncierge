package diag

import "time"

// The rules of "new" and "gone" among the clients of a group and the machines of a cluster (B3c). They are pure: the collector
// keeps the rows and the time that was not observed, and asks here what a row says. All dates are ms; "judged" is the date of
// the last sight moved on by the time not observed, so that an absence counted from it is an observed one.
const (
	ClientPrime       = 24 * time.Hour     // observed time that a group (or the cluster) is followed before a new client is said
	ClientGoneDays    = 5                  // distinct days a client was seen before its going is said
	ClientGoneSpan    = 7 * 24 * time.Hour // between its first and its last sight
	ClientChurnNames  = 10                 // new names in 24 h in a group from which none is said one by one
	ClientChurnHosts  = 20                 // the same for the addresses of a cluster
	ClientChurnWindow = 24 * time.Hour     // the window of the count, and how long an eviction says "changing names"
)

// ClientTrack is what the collector keeps of one client name of a group, or of one address.
type ClientTrack struct {
	FirstMs, LastMs, JudgedMs int64
	Days                      int
	GapMaxMs                  int64 // the longest absence so far
	NewMs, GoneMs             int64 // when it was said; 0: never (GoneMs: or back since)
}

// ClientsPrimed says whether a group (or the cluster) was observed long enough for a new client to be told: 24 h since the
// start of its follow (followJudgedMs, the since row, moved on by the time not observed). Without that row (0) it is not:
// the first reading, a group empty at the start, a right given for the first time all learn without saying anything.
func ClientsPrimed(followJudgedMs, nowMs int64) bool {
	return followJudgedMs > 0 && nowMs-followJudgedMs >= ClientPrime.Milliseconds()
}

// ClientIsNew says that a client absent from the table is new: said from its first sight once the follow is primed, whether
// Koncierge just restarted or not.
func ClientIsNew(known, primed bool) bool { return !known && primed }

// ClientGone says that a client is gone: seen on 5 distinct days and over 7 days between its first and its last sight, and
// absent for more than the larger of minAbsentMs (2 grains of the writes) and twice its longest absence so far, which protects
// the daily and the monthly batches. It is said once (GoneMs), and never in the window that follows a start (inWindow), when the
// last sights on the disk can lag.
func ClientGone(t ClientTrack, nowMs, minAbsentMs int64, inWindow bool) bool {
	if inWindow || t.GoneMs != 0 || t.FirstMs <= 0 {
		return false
	}
	if t.Days < ClientGoneDays || t.LastMs-t.FirstMs < ClientGoneSpan.Milliseconds() {
		return false
	}
	return nowMs-t.JudgedMs > max(minAbsentMs, 2*t.GapMaxMs)
}

// ClientsChurning says that the names of a group (the addresses of a cluster when hosts) change too fast to be followed one
// by one: 10 new names (20 addresses) in 24 h, or a table that evicted a row in the last 24 h. None is then said, and the page
// says "changing names".
func ClientsChurning(newIn24h int, evictedMs, nowMs int64, hosts bool) bool {
	limit := ClientChurnNames
	if hosts {
		limit = ClientChurnHosts
	}
	if newIn24h >= limit {
		return true
	}
	return evictedMs > 0 && nowMs-evictedMs < ClientChurnWindow.Milliseconds()
}

// ClientsGoneSaid gives the names to say gone: none when the group has lost all its members (group_emptied and
// stopped_with_lag say it already, one mention is enough) or when its names are changing.
func ClientsGoneSaid(gone []string, membersNow int, churning bool) []string {
	if membersNow == 0 || churning {
		return nil
	}
	return gone
}
