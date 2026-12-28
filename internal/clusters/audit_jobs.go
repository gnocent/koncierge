package clusters

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// JobReader is what the tie of the changes to the jobs reads of the store.
type JobReader interface {
	MoveJobsNear(ctx context.Context, cluster string, from, to int64) ([]store.MoveJob, error)
	MovedIn(ctx context.Context, job int64, refs []source.PartitionRef) (map[source.PartitionRef]bool, error)
}

// refOfSubject reads the partition that a change of replicas names (`topic/partition`).
func refOfSubject(subject string) (source.PartitionRef, bool) {
	i := strings.LastIndex(subject, "/")
	n, err := strconv.Atoi(subject[i+1:])
	if i <= 0 || err != nil {
		return source.PartitionRef{}, false
	}
	return source.PartitionRef{Topic: subject[:i], Partition: int32(n)}, true
}

// throttleReader is the part of a JobReader that says what a job throttles (store.Store).
type throttleReader interface {
	ThrottledTopics(ctx context.Context, job int64, topics []string) ([]string, error)
	ThrottledBrokers(ctx context.Context, job store.MoveJob) ([]int32, error)
	ThrottleNames(ctx context.Context, job int64, topic string, follower bool, replicas []store.TopicReplica) (bool, error)
	MoveRates(ctx context.Context, job store.MoveJob) ([]int64, error)
}

// The settings of a throttle, which a job writes and takes off on the topics and the brokers it moves.
var throttleKeys = map[string][]string{
	store.EvTopicConfigChanged:  {kafkaclient.LeaderThrottleReplicas, kafkaclient.FollowerThrottleReplicas},
	store.EvBrokerConfigChanged: {kafkaclient.LeaderThrottleRate, kafkaclient.FollowerThrottleRate},
}

// A topic or a broker whose throttle changed is asked of the jobs as a partition that none has: the partition -1 of the
// topic, or the partition numbered as the broker of the topic without a name.
const throttledSubject = -1

// throttleGone is how long after the end of a job the throttle it took off may still be read: Koncierge takes it off before it
// dates the end, and Kafka takes some seconds to apply it.
const throttleGone = 10 * time.Second

// throttleChange is a change of the settings of a throttle alone: a throttle taken off, or one set with these values.
type throttleChange struct {
	topic   string // empty: of a broker
	removed bool
	values  []setting // those set, or those taken off when known
	lo, hi  int64     // ms, the interval of the change
}

// setting is one value of a change of settings.
type setting struct{ key, value string }

// throttleRef reads what a change of the settings of a throttle alone is about. A change that holds another key, that
// carries its entry of the journal or that the collection said made by someone is not one a job explains, nor one that takes a
// setting off and sets another.
func throttleRef(c Change) (source.PartitionRef, *throttleChange, bool) {
	keys := throttleKeys[c.Type]
	var d struct {
		By      string              `json:"by"`
		AuditID int64               `json:"audit_id"`
		Changes []map[string]string `json:"changes"`
	}
	if keys == nil || json.Unmarshal(c.Details, &d) != nil || d.By != "" || d.AuditID != 0 || len(d.Changes) == 0 ||
		slices.ContainsFunc(d.Changes, func(x map[string]string) bool { return !slices.Contains(keys, x["key"]) }) {
		return source.PartitionRef{}, nil, false
	}
	t := &throttleChange{lo: c.TsLo, hi: c.TsHi}
	for _, x := range d.Changes {
		if x["to"] != "" {
			t.values = append(t.values, setting{x["key"], x["to"]})
		}
	}
	if t.removed = len(t.values) == 0; !t.removed && len(t.values) != len(d.Changes) {
		return source.PartitionRef{}, nil, false
	}
	for _, x := range d.Changes {
		if t.removed && x["from"] != "" {
			t.values = append(t.values, setting{x["key"], x["from"]})
		}
	}
	if c.Type == store.EvTopicConfigChanged {
		t.topic = c.Subject
		return source.PartitionRef{Topic: c.Subject, Partition: throttledSubject}, t, true
	}
	id, err := strconv.ParseInt(c.Subject, 10, 32)
	return source.PartitionRef{Partition: int32(id)}, t, err == nil
}

// namedReplicas reads the replicas that the throttle of a topic names (`partition:broker,…`).
func namedReplicas(value string) ([]store.TopicReplica, bool) {
	var out []store.TopicReplica
	for _, entry := range strings.Split(value, ",") {
		p, b, ok := strings.Cut(entry, ":")
		partition, err1 := strconv.ParseInt(p, 10, 32)
		broker, err2 := strconv.ParseInt(b, 10, 32)
		if !ok || err1 != nil || err2 != nil {
			return nil, false
		}
		out = append(out, store.TopicReplica{Partition: int32(partition), Broker: int32(broker)})
	}
	return out, true
}

// wrote says that a job alive for a change of a throttle, on what it throttles, made it: a job takes its throttle off at its
// end, and sets its own rates and replicas only, from its creation on. Another tool may have made any other change. rates keeps
// those of the jobs already read, by job.
func wrote(ctx context.Context, src throttleReader, job store.MoveJob, c *throttleChange, rates map[int64][]int64) (bool, error) {
	if c.removed {
		// lo is the reading before, which still had the value.
		if job.Ended == 0 || c.hi < max(job.Created, job.Ended-gestureSlack.Milliseconds()) ||
			c.lo > job.Ended+throttleGone.Milliseconds() {
			return false, nil
		}
	} else if c.hi < job.Created || job.Ended != 0 && c.lo > job.Ended {
		return false, nil
	}
	for _, v := range c.values {
		if c.topic != "" {
			replicas, ok := namedReplicas(v.value)
			if !ok {
				return false, nil
			}
			follower := v.key == kafkaclient.FollowerThrottleReplicas
			if ok, err := src.ThrottleNames(ctx, job.ID, c.topic, follower, replicas); err != nil || !ok {
				return false, err
			}
			continue
		}
		rate, err := strconv.ParseInt(v.value, 10, 64)
		if err != nil {
			return false, nil
		}
		if rate == job.Rate {
			continue
		}
		had, read := rates[job.ID]
		if !read {
			if had, err = src.MoveRates(ctx, job); err != nil {
				return false, err
			}
			rates[job.ID] = had
		}
		if !slices.Contains(had, rate) {
			return false, nil
		}
	}
	return true, nil
}

// JobSpansNear gives the periods during which a job of Koncierge worked on the cluster at some moment of [from, to] (ms), as spans
// that diag.MatchJobs reads, with the jobs by id: the partitions of a span are those among refs that the job sent to Kafka (one
// query for the jobs, one for the partitions each of them sent, whatever the number of refs). A function of this shape, injected,
// is how F2 gives the matching its declared operations in the same list.
func JobSpansNear(ctx context.Context, src JobReader, cluster string, from, to int64, refs []source.PartitionRef) ([]diag.JobSpan, map[int64]store.MoveJob, error) {
	jobs, err := src.MoveJobsNear(ctx, cluster, from, to)
	if err != nil {
		return nil, nil, err
	}
	var spans []diag.JobSpan
	byID := map[int64]store.MoveJob{}
	for _, job := range jobs {
		sent, err := src.MovedIn(ctx, job.ID, refs)
		if err != nil {
			return nil, nil, err
		}
		if t, ok := src.(throttleReader); ok {
			var topics []string
			ofBrokers := false
			for _, r := range refs {
				if r.Partition == throttledSubject {
					topics = append(topics, r.Topic)
				} else if r.Topic == "" {
					ofBrokers = true
				}
			}
			slices.Sort(topics)
			topics, err := t.ThrottledTopics(ctx, job.ID, slices.Compact(topics))
			if err != nil {
				return nil, nil, err
			}
			for _, topic := range topics {
				sent[source.PartitionRef{Topic: topic, Partition: throttledSubject}] = true
			}
			if ofBrokers {
				brokers, err := t.ThrottledBrokers(ctx, job)
				if err != nil {
					return nil, nil, err
				}
				for _, b := range brokers {
					sent[source.PartitionRef{Partition: b}] = true
				}
			}
		}
		byID[job.ID] = job
		spans = append(spans, diag.JobSpan{ID: job.ID, Cluster: cluster, From: job.Created, To: job.Ended, Parts: func(r source.PartitionRef) bool { return sent[r] }})
	}
	return spans, byID, nil
}

// MatchMoveJobs ties the changes of replicas of a page to the job of Koncierge that moved the partition, and the changes of the
// settings of a throttle to the job that throttles the topic or the broker and wrote that value (see wrote): the partition is one that
// the job sent, and the life of the job, widened by gestureLead before and by a capture interval and gestureSlack after, overlaps the
// interval of the change. The changes whose windows are close are read together: for each group, one query for the jobs alive
// then of the cluster, and one for the partitions each of them sent (the primary key of the job), so that a page of changes of
// replicas of one job reads twice; a change of a throttle also reads what the job throttles, and its rates once. A correlation,
// not a proof: the page says so, with the link to the job. A change that no job explains is absent.
func MatchMoveJobs(ctx context.Context, src JobReader, changes []Change, interval func(cluster string) time.Duration) (map[string]store.MoveJob, error) {
	type pending struct {
		diag.PartitionChange
		lo, hi   int64           // the window in which a job may be alive for it
		throttle *throttleChange // nil for a change of replicas
	}
	by := map[string][]pending{}
	for _, c := range changes {
		ref, ok := refOfSubject(c.Subject)
		var throttle *throttleChange
		if c.Type != store.EvReplicasChanged {
			ref, throttle, ok = throttleRef(c)
		}
		if !ok {
			continue
		}
		from := c.TsLo
		if from <= 0 || from > c.TsHi {
			from = c.TsHi
		}
		slack := interval(c.Cluster) + gestureSlack
		by[c.Cluster] = append(by[c.Cluster], pending{
			PartitionChange: diag.PartitionChange{Key: c.ID, Cluster: c.Cluster, Ref: ref, TsLo: c.TsLo, TsHi: c.TsHi},
			lo:              from - slack.Milliseconds(), hi: c.TsHi + gestureLead.Milliseconds(), throttle: throttle,
		})
	}
	out := map[string]store.MoveJob{}
	rates := map[int64][]int64{}
	for cluster, todo := range by {
		slices.SortFunc(todo, func(a, b pending) int { return cmp.Compare(a.lo, b.lo) })
		for i := 0; i < len(todo); {
			j, hi := i+1, todo[i].hi
			for j < len(todo) && todo[j].lo <= hi {
				hi = max(hi, todo[j].hi)
				j++
			}
			group := todo[i:j]
			i = j
			refs := make([]source.PartitionRef, len(group))
			for k, p := range group {
				refs[k] = p.Ref
			}
			spans, byID, err := JobSpansNear(ctx, src, cluster, group[0].lo, hi, refs)
			if err != nil {
				return out, err
			}
			slackOf := func(c string) time.Duration { return interval(c) + gestureSlack }
			var changesOf []diag.PartitionChange
			for _, p := range group {
				if p.throttle == nil {
					changesOf = append(changesOf, p.PartitionChange)
					continue
				}
				// Of the jobs that throttle it, those that may have made this change.
				var made []diag.JobSpan
				for _, s := range spans {
					if t, is := src.(throttleReader); is && s.Parts(p.Ref) {
						ok, err := wrote(ctx, t, byID[s.ID], p.throttle, rates)
						if err != nil {
							return out, err
						}
						if ok {
							made = append(made, s)
						}
					}
				}
				for key, id := range diag.MatchJobs([]diag.PartitionChange{p.PartitionChange}, made, gestureLead, slackOf) {
					out[key] = byID[id]
				}
			}
			for key, id := range diag.MatchJobs(changesOf, spans, gestureLead, slackOf) {
				out[key] = byID[id]
			}
		}
	}
	return out, nil
}
