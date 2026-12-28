package diag

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/moves"
	"koncierge/internal/source"
)

// Limits of the list of what is outside Koncierge: a panel shows a few lines and the totals, the form of a gesture takes more.
const (
	OutsideTopicsShown   = 20
	OutsidePartsPerTopic = 10
	OutsideAllPartitions = 5000
	OutsideAllTopics     = 200
	// OutsideBrokersShown bounds the brokers listed: a gesture takes 200 at most.
	OutsideBrokersShown = 200
	// OutsideBytesShown bounds the JSON that a form or a tool takes from the list, under the 1 MiB that a body keeps.
	OutsideBytesShown = 900 << 10
)

// OutsideJob is what a job of Koncierge accounts for: the partitions it sent, the topics it throttled, the brokers that carry its
// rate. Active says that it still runs; a finished one counts only when it ended after the reading it is compared with.
type OutsideJob struct {
	ID      int64
	Active  bool
	Ended   int64
	Parts   map[string]bool // source.PartitionKey of each partition sent
	Topics  map[string]bool // topics throttled
	Brokers []int32
	// Left lists the topics whose throttle the job said it left behind (reason throttle_left).
	Left []string
}

// OutsideMove is a partition that a reassignment moves, which no job of Koncierge accounts for.
type OutsideMove struct {
	Partition int32   `json:"partition"`
	Adding    []int32 `json:"adding,omitempty"`
	Removing  []int32 `json:"removing,omitempty"`
	// To is the replica list the reassignment aims at: the replicas without the ones that leave.
	To []int32 `json:"to"`
	// Size is that of one replica, Copied what the arriving replicas have, all together; each absent when not read.
	Size   *int64 `json:"size,omitempty"`
	Copied *int64 `json:"copied,omitempty"`
}

// OutsideTopicMoves groups the moves of a topic.
type OutsideTopicMoves struct {
	Topic      string        `json:"topic"`
	Partitions int           `json:"partitions"`
	Parts      []OutsideMove `json:"parts"`
}

// OutsideArrival is a partition that a reassignment outside Koncierge has moved: the replicas that left and those that arrived.
type OutsideArrival struct {
	Topic     string  `json:"topic"`
	Partition int32   `json:"partition"`
	From      []int32 `json:"from"`
	To        []int32 `json:"to"`
	Size      *int64  `json:"size,omitempty"`
}

// OutsideThrottledTopic is a topic that throttles replicas, which no job of Koncierge accounts for.
type OutsideThrottledTopic struct {
	Topic    string `json:"topic"`
	Leader   string `json:"leader,omitempty"`
	Follower string `json:"follower,omitempty"`
	// Star says that a list is "*": every replica of the topic.
	Star bool `json:"star,omitempty"`
	// Replicas counts the replicas throttled, all those of the topic for a star.
	Replicas int `json:"replicas"`
	// Job is the job of Koncierge that ended with this throttle left (reason throttle_left), 0 if none says so.
	Job int64 `json:"job,omitempty"`
	At  int64 `json:"at,omitempty"`
}

// OutsideBroker is a broker that carries a throttle rate, which no job of Koncierge accounts for.
type OutsideBroker struct {
	ID       int32 `json:"id"`
	Leader   int64 `json:"leader,omitempty"`
	Follower int64 `json:"follower,omitempty"`
	At       int64 `json:"at,omitempty"`
}

// Outside is what the last capture shows that Koncierge did not start.
type Outside struct {
	// MovesAt is the date of the reading of the reassignments; MovesUnread says that none succeeded.
	MovesAt int64 `json:"moves_at"`
	// Receivers and Givers are what the moves do to each broker, as for a job (see OutsideProgressOf).
	Receivers []moves.Receiver `json:"receivers,omitempty"`
	Givers    []moves.Giver    `json:"givers,omitempty"`
	// ETA is the speed and the end of all the moves together, as for a job; absent without a reading of the sizes.
	ETA *moves.ETA `json:"eta,omitempty"`
	// SinceMs dates the start of the oldest move still on the way; Arrived counts the partitions that arrived since, Arrivals lists the
	// latest of them. Absent when the history does not go back far enough.
	SinceMs         int64                   `json:"since_ms,omitempty"`
	Arrived         *int                    `json:"arrived,omitempty"`
	Arrivals        []OutsideArrival        `json:"arrivals,omitempty"`
	MovesUnread     bool                    `json:"moves_unread,omitempty"`
	MovePartitions  int                     `json:"move_partitions"`
	MoveTopics      int                     `json:"move_topics"`
	Moves           []OutsideTopicMoves     `json:"moves"`
	MovesTruncated  bool                    `json:"moves_truncated,omitempty"`
	ThrottleAt      int64                   `json:"throttle_at,omitempty"`
	ThrottleTopics  int                     `json:"throttle_topics"`
	ThrottleReplica int                     `json:"throttle_replicas"`
	Topics          []OutsideThrottledTopic `json:"topics"`
	TopicsTruncated bool                    `json:"topics_truncated,omitempty"`
	Brokers         []OutsideBroker         `json:"brokers"`
	// BrokersTotal counts the brokers that carry a rate, whatever the list shows; BrokersTruncated says that it cuts them.
	BrokersTotal     int  `json:"brokers_total"`
	BrokersTruncated bool `json:"brokers_truncated,omitempty"`
}

// jobMoves says that a job accounts for the reassignment of a partition read at movesAt.
func jobMoves(jobs []OutsideJob, movesAt int64, key string) bool {
	return slices.ContainsFunc(jobs, func(j OutsideJob) bool { return (j.Active || j.Ended > movesAt) && j.Parts[key] })
}

// OutsideOf lists the reassignments and the throttles that the capture shows and that no job accounts for. It is pure: the jobs
// are given (the active one and the last finished ones). all lifts the limits of the panel to those of a form.
func OutsideOf(t *source.Topology, jobs []OutsideJob, all bool) Outside {
	out := Outside{Moves: []OutsideTopicMoves{}, Topics: []OutsideThrottledTopic{}, Brokers: []OutsideBroker{}}
	if t == nil {
		return out
	}
	out.MovesAt, out.MovesUnread = cmp.Or(t.MovesAt, t.At), t.MovesUnread
	mine := func(key string) bool { return jobMoves(jobs, out.MovesAt, key) }
	topicsShown, partsShown := OutsideTopicsShown, OutsidePartsPerTopic
	if all {
		topicsShown, partsShown = OutsideAllTopics, OutsideAllPartitions
	}
	budget := OutsideAllPartitions
	var found []OutsideTopicMoves
	for i := range t.Topics {
		tp := &t.Topics[i]
		var g OutsideTopicMoves
		for j := range tp.Partitions {
			p := &tp.Partitions[j]
			if len(p.Adding) == 0 && len(p.Removing) == 0 || mine(source.PartitionKey(tp.Name, p.ID)) {
				continue
			}
			g.Partitions++
			g.Parts = append(g.Parts, OutsideMove{Partition: p.ID, Adding: p.Adding, Removing: p.Removing, To: slices.DeleteFunc(slices.Clone(p.Replicas), func(b int32) bool { return slices.Contains(p.Removing, b) })})
		}
		if g.Partitions > 0 {
			g.Topic = tp.Name
			out.MovePartitions += g.Partitions
			found = append(found, g)
		}
	}
	out.MoveTopics = len(found)
	slices.SortFunc(found, func(a, b OutsideTopicMoves) int {
		return cmp.Or(cmp.Compare(b.Partitions, a.Partitions), cmp.Compare(a.Topic, b.Topic))
	})
	for _, g := range found {
		if (!all && len(out.Moves) >= topicsShown) || budget <= 0 {
			out.MovesTruncated = true
			break
		}
		if all {
			if len(g.Parts) > budget {
				g.Parts, out.MovesTruncated = g.Parts[:budget], true
			}
		} else if len(g.Parts) > partsShown {
			g.Parts = g.Parts[:partsShown]
		}
		budget -= len(g.Parts)
		out.Moves = append(out.Moves, g)
	}

	// Throttles of topics.
	var oldest int64
	var topics []OutsideThrottledTopic
	for i := range t.Topics {
		tp := &t.Topics[i]
		lead, fol := tp.Config[kafkaclient.LeaderThrottleReplicas], tp.Config[kafkaclient.FollowerThrottleReplicas]
		if lead == "" && fol == "" {
			continue
		}
		at := cmp.Or(tp.ConfigAt, t.At)
		var left int64
		skip := false
		for _, j := range jobs {
			switch {
			case j.Active && j.Topics[tp.Name]:
				skip = true
			// A throttle that a finished job said it left is linked to that job, whenever the capture read it: a new reading
			// does not make it anonymous.
			case !j.Active && slices.Contains(j.Left, tp.Name):
				left = max(left, j.ID)
			case !j.Active && j.Ended > at && j.Topics[tp.Name]:
				skip = true
			}
		}
		if skip {
			continue
		}
		e := OutsideThrottledTopic{Topic: tp.Name, Leader: lead, Follower: fol, Job: left, At: at}
		e.Star = lead == "*" || fol == "*"
		if e.Star {
			for _, p := range tp.Partitions {
				e.Replicas += len(p.Replicas)
			}
		} else {
			e.Replicas = max(listed(lead), listed(fol))
		}
		if oldest == 0 || at < oldest {
			oldest = at
		}
		topics = append(topics, e)
	}
	out.ThrottleTopics = len(topics)
	for _, e := range topics {
		out.ThrottleReplica += e.Replicas
	}
	slices.SortFunc(topics, func(a, b OutsideThrottledTopic) int {
		return cmp.Or(cmp.Compare(b.Replicas, a.Replicas), cmp.Compare(a.Topic, b.Topic))
	})
	if len(topics) > topicsShown {
		topics, out.TopicsTruncated = topics[:topicsShown], true
	}
	if len(topics) > 0 {
		out.Topics = topics
	}

	// Rates of brokers.
	for _, b := range t.Brokers {
		lead, _ := strconv.ParseInt(b.Config[kafkaclient.LeaderThrottleRate], 10, 64)
		fol, _ := strconv.ParseInt(b.Config[kafkaclient.FollowerThrottleRate], 10, 64)
		if lead <= 0 && fol <= 0 {
			continue
		}
		at := cmp.Or(b.ConfigAt, t.At)
		held := slices.ContainsFunc(jobs, func(j OutsideJob) bool {
			return (j.Active || j.Ended > at) && slices.Contains(j.Brokers, b.ID)
		})
		if held {
			continue
		}
		out.Brokers = append(out.Brokers, OutsideBroker{ID: b.ID, Leader: max(lead, 0), Follower: max(fol, 0), At: at})
		if oldest == 0 || at < oldest {
			oldest = at
		}
	}
	slices.SortFunc(out.Brokers, func(a, b OutsideBroker) int { return cmp.Compare(a.ID, b.ID) })
	out.BrokersTotal = len(out.Brokers)
	if len(out.Brokers) > OutsideBrokersShown {
		out.Brokers, out.BrokersTruncated = out.Brokers[:OutsideBrokersShown], true
	}
	out.ThrottleAt = oldest
	return out
}

// listed counts the entries of a "partition:broker,partition:broker" list.
func listed(v string) int {
	if strings.TrimSpace(v) == "" {
		return 0
	}
	return strings.Count(v, ",") + 1
}
