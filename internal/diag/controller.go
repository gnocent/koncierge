package diag

import (
	"slices"

	"koncierge/internal/source"
)

// QuorumInfo says how many voters of the metadata quorum answer: the quorum needs a majority of
// them to change the metadata.
type QuorumInfo struct {
	// Responding is the number of voters that fetch, Voters the number of voters.
	// Absent when the quorum does not answer its reading (Unread): nobody knows.
	Responding int `json:"responding,omitempty"`
	Voters     int `json:"voters"`
	// Unread says that the quorum, read before, no longer answers while the brokers do (source.QuorumLost):
	// Voters is the number it had at its last reading.
	Unread bool `json:"unread,omitempty"`
}

// SilentControllers lists the dedicated controllers that the quorum shows out of reach, sorted. A
// voter is a dedicated controller when none of the voters is a broker: none is known as one, none
// is listed, none is named by a replica (isBroker says it of the last two). A quorum with a broker
// among its voters is combined, and a voter of it that stops is a lost broker, as the history may
// have forgotten that it was one. The quorum must be readable and must date its fetches
// (Quorum.Silent): a nil quorum, an older Kafka or a missing right say nothing.
func SilentControllers(q *source.Quorum, known map[int32]source.Broker, isBroker func(int32) bool) []int32 {
	if q == nil {
		return nil
	}
	for _, v := range q.Voters {
		if _, seen := known[v]; seen || isBroker(v) {
			return nil
		}
	}
	var out []int32
	for _, v := range q.Voters {
		if q.Silent(v) {
			out = append(out, v)
		}
	}
	slices.Sort(out)
	return out
}

// controllerLostIssue is controller_lost: one problem for the cluster, whose objects are the
// dedicated controllers that do not answer, with the date of their last fetch. Warn while the voters
// that answer are still the majority, severe when they no longer are: the metadata can no longer
// change.
func controllerLostIssue(in Input, l *layout) (Issue, bool) {
	if ql := in.Topology.QuorumLost; ql != nil && in.Topology.Quorum == nil {
		return quorumLostIssue(in, l, ql), true
	}
	q := in.Topology.Quorum
	if q == nil {
		q = in.Topology.QuorumHeld // its reading fails, and not for long enough to say it is lost: the last state stands
	}
	silent := SilentControllers(q, in.Known, func(id int32) bool { _, ok := l.brokers[id]; return ok })
	if len(silent) == 0 {
		return Issue{}, false
	}
	items := make([]Item, 0, min(len(silent), maxItems))
	var since int64
	for i, id := range silent {
		at := q.LastFetchOf(id)
		if i < maxItems {
			items = append(items, Item{Name: strconvID(id), Since: at})
		}
		since = max(since, at)
	}
	info := &QuorumInfo{Voters: len(q.Voters)}
	for _, v := range q.Voters {
		if !q.Silent(v) {
			info.Responding++
		}
	}
	severity := Warn
	if info.Responding*2 <= info.Voters {
		severity = Severe
	}
	return Issue{ID: KindControllerLost, Kind: KindControllerLost, Severity: severity, Items: items, Total: len(silent), Since: since, Quorum: info}, true
}

// quorumLostIssue is controller_lost when the quorum no longer answers its reading while the brokers do
// (source.QuorumLost): Kafka answers no more once the controllers that remain are not the majority, and
// no change of metadata goes through. Severe; it says how many voters the quorum had and not how many
// answer, which nobody knows; its objects are the controllers already silent at its last reading.
func quorumLostIssue(in Input, l *layout, ql *source.QuorumLost) Issue {
	silent := SilentControllers(ql.Last, in.Known, func(id int32) bool { _, ok := l.brokers[id]; return ok })
	items := make([]Item, 0, min(len(silent), maxItems))
	for i, id := range silent {
		if i < maxItems {
			items = append(items, Item{Name: strconvID(id), Since: ql.Last.LastFetchOf(id)})
		}
	}
	return Issue{ID: KindControllerLost, Kind: KindControllerLost, Severity: Severe, Items: items, Total: len(silent), Since: ql.Since, Quorum: &QuorumInfo{Voters: len(ql.Last.Voters), Unread: true}}
}

// controllersActiveIssue is controllers_active: two controllers or more say that they are the active one. One
// problem for the cluster, severe: the metadata may be written by two at once (in ZooKeeper mode a split
// brain of the controller; in KRaft, where Raft elects one leader by epoch, two actives are only seen for an
// instant, which is why the alerts wait for their minimal duration). Its objects are the nodes, by id. The
// controllers that the agents do not read (dedicated KRaft ones) are not counted: nothing without an agent.
func controllersActiveIssue(in Input) (Issue, bool) {
	var ids []int32
	for _, id := range in.ActiveControllers {
		// a reading of a node that the current topology does not have is a past one
		if in.Topology != nil && slices.ContainsFunc(in.Topology.Brokers, func(b source.Broker) bool { return b.ID == id }) {
			ids = append(ids, id)
		}
	}
	if len(ids) < 2 {
		return Issue{}, false
	}
	slices.Sort(ids)
	items := make([]Item, 0, min(len(ids), maxItems))
	for i, id := range ids {
		if i < maxItems {
			items = append(items, Item{Name: strconvID(id)})
		}
	}
	return Issue{ID: KindControllersActive, Kind: KindControllersActive, Severity: Severe, Items: items, Total: len(ids), Focus: Focus{Brokers: ids}}, true
}
