package diag

import (
	"slices"
	"strings"
	"time"

	"koncierge/internal/source"
)

// FutureStamp is the largest timestamp of a partition as the collector read it (ms), with the clock of that reading.
type FutureStamp struct {
	Topic     string
	Partition int32
	At        int64
	ReadAt    int64
}

// FutureTopic is a topic where a message dated in the future holds back the purge: its partitions, and Until, the date from
// which the oldest of them no longer holds it back (the latest date plus retention.ms, ms).
type FutureTopic struct {
	Name       string
	Partitions []int32
	Until      int64
	// Latest is the largest timestamp among those partitions (ms): the date of the message that holds the purge back.
	Latest int64
}

// CleanupDeletes says whether the cleanup.policy in force is known and contains delete; known is false when it was not read
// (a topic that sets none takes the broker's default, which only the configuration in force tells).
func CleanupDeletes(tp *source.Topic) (deletes, known bool) {
	policy := tp.CleanupPolicy
	if policy == "" {
		policy = tp.Config["cleanup.policy"]
	}
	if policy == "" {
		return false, false
	}
	for _, s := range strings.Split(policy, ",") {
		if strings.TrimSpace(s) == "delete" {
			return true, true
		}
	}
	return false, true
}

// RetainsByAge says that a message dated in the future holds back the purge: the policy contains delete, retention.ms was read
// and is not negative, and the data are in the brokers' logs (a remote storage keeps them by another clock). limit is retention.ms.
func RetainsByAge(tp *source.Topic) (retains bool, limit int64) {
	if d, known := CleanupDeletes(tp); !d || !known {
		return false, 0
	}
	if !tp.RetentionRead || tp.RetentionMs < 0 || tp.RemoteStorage {
		return false, 0
	}
	return true, tp.RetentionMs
}

// FutureTopics judges the stamps with the threshold in force (alerts.future_timestamp.ahead, from the clock of the reading): the
// topics with a partition dated beyond it that keep their data by age, by name. A topic that does not (compacted only, no limit,
// configuration not read, remote storage) is not one: the page says it, nothing is signalled.
func FutureTopics(topics []source.Topic, stamps []FutureStamp, ahead time.Duration) []FutureTopic {
	by := map[string][]FutureStamp{}
	for _, s := range stamps {
		if s.At >= 0 && s.At > s.ReadAt+ahead.Milliseconds() {
			by[s.Topic] = append(by[s.Topic], s)
		}
	}
	var out []FutureTopic
	for i := range topics {
		tp := &topics[i]
		fs := by[tp.Name]
		if len(fs) == 0 {
			continue
		}
		keeps, limit := RetainsByAge(tp)
		if !keeps {
			continue
		}
		f := FutureTopic{Name: tp.Name}
		var latest int64
		for _, s := range fs {
			f.Partitions = append(f.Partitions, s.Partition)
			latest = max(latest, s.At)
		}
		slices.Sort(f.Partitions)
		f.Until = latest + limit
		f.Latest = latest
		out = append(out, f)
	}
	slices.SortFunc(out, func(a, b FutureTopic) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// futureIssue lists the topics where a message in the future holds back the purge, one warning for the cluster. The value of an
// object is the date from which the purge goes on (ms), its Of the number of partitions that hold such a message.
func futureIssue(in Input) (Issue, bool) {
	if in.Topology == nil || len(in.Future) == 0 || in.FutureAhead <= 0 {
		return Issue{}, false
	}
	fut := FutureTopics(in.Topology.Topics, in.Future, in.FutureAhead)
	if len(fut) == 0 {
		return Issue{}, false
	}
	items := make([]Item, 0, min(len(fut), maxItems))
	nParts := 0
	for i, f := range fut {
		nParts += len(f.Partitions)
		if i < maxItems {
			parts := f.Partitions
			items = append(items, Item{Name: f.Name, Value: f.Until, Of: len(f.Partitions), Parts: &parts, Latest: f.Latest})
		}
	}
	teams := in.ownersOf(KindFutureTimestamp, func(yield func(string) bool) {
		for _, f := range fut {
			if !yield(f.Name) {
				return
			}
		}
	})
	all := make([]string, len(fut))
	for i, f := range fut {
		all[i] = f.Name
	}
	return Issue{ID: KindFutureTimestamp, Kind: KindFutureTimestamp, Severity: Warn, Levels: ObjLevels(ObjTopic, LevelWarn, all), Focus: Focus{Topics: names(items)}, Counts: Counts{Partitions: nParts}, Items: items, Total: len(fut), Teams: teams}, true
}
