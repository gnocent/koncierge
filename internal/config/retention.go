package config

import (
	"fmt"
	"time"
)

// The retention of the history, by nature (the key retention of each cluster):
//
//   - fine, coarse: the offsets samples of each partition (15 s, then 1 minute): 3h and 72h, the bulk of what is written;
//   - aggregates, topology: the detail, the series per topic and per group and the topology at a date: 360h at least
//     (MinDetailRetention), which a save of the settings enforces;
//   - events: the journal of the changes, 4320h by default, never under topology.
const (
	// DefaultEventsRetention is how long the journal of the events is kept when nothing says: 180 days.
	DefaultEventsRetention = 180 * 24 * time.Hour
	// MinDetailRetention is the floor of retention.aggregates and retention.topology: 15 days. It is enforced when the
	// settings are saved; a configuration that is already under it starts, with a warning (RetentionWarnings).
	MinDetailRetention = 15 * 24 * time.Hour
)

// EventsKept is how long the journal is kept: Events (DefaultEventsRetention when it says nothing), raised to Topology
// when it is shorter, since the journal is also what the weeks of the topology hold. A zero Retention (a test, a
// configuration built by hand) keeps the default.
func (r Retention) EventsKept() time.Duration {
	ev := r.Events
	if ev == 0 {
		ev = DefaultEventsRetention
	}
	return max(ev, r.Topology)
}

// RetentionWarnings says what is wrong, and tolerated, in the retention of a cluster already written: a detail kept
// under the floor of MinDetailRetention starts all the same.
func RetentionWarnings(r Retention) []string {
	var out []string
	for _, d := range []struct {
		name string
		v    time.Duration
	}{{"aggregates", r.Aggregates}, {"topology", r.Topology}} {
		if d.v > 0 && d.v < MinDetailRetention {
			out = append(out, fmt.Sprintf("retention.%s is %s, under the floor of %s: the detail of a week is kept less than it is worth; raise it (a save of the settings would be refused)", d.name, d.v, MinDetailRetention))
		}
	}
	return out
}

// detailKept is a retention of the detail as the cluster will have it: the default (the floor) when it says nothing.
func detailKept(d time.Duration) time.Duration {
	if d == 0 {
		return MinDetailRetention
	}
	return d
}

// detailRetentions are the two retentions that the floor and the confirmation are about, by their key.
func detailRetentions(r Retention) map[string]time.Duration {
	return map[string]time.Duration{"aggregates": detailKept(r.Aggregates), "topology": detailKept(r.Topology)}
}

// retentionOf finds a cluster of a document by its identifier.
func retentionOf(cs []Cluster, id string) (Retention, bool) {
	for _, c := range cs {
		if c.ID == id {
			return c.Retention, true
		}
	}
	return Retention{}, false
}

// checkRetentionFloor refuses a save of the settings that poses, or lowers, retention.aggregates or retention.topology
// of a cluster under MinDetailRetention: a detail kept under 15 days is not worth the disk it spares. A value that was
// already under it and is not lowered goes through (the file that holds it started with a warning), so that another
// part of the settings can be saved. Only the clusters of the settings are looked at, not those of the file.
func checkRetentionFloor(settings, previous string) error {
	next, err := decodeConfig(settings)
	if err != nil {
		return nil // Compose reports it
	}
	prev, _ := decodeConfig(previous)
	for i, c := range next.Clusters {
		was, existed := Retention{}, false
		if prev != nil {
			was, existed = retentionOf(prev.Clusters, c.ID)
		}
		before := detailRetentions(was)
		for _, key := range []string{"aggregates", "topology"} {
			now := detailRetentions(c.Retention)[key]
			if now >= MinDetailRetention || (existed && now >= before[key]) {
				continue
			}
			return &Located{Section: "clusters", Msg: fmt.Sprintf("clusters[%d].retention.%s (%s) is under the floor of %s (%d hours): the detail of the history is kept 15 days at least",
				i, key, now, MinDetailRetention, int(MinDetailRetention.Hours()))}
		}
	}
	return nil
}

// retentionExtended lists what a save asks to keep longer than the floor, and longer than it did: a detail of a cluster
// (as "<cluster>: retention.<key>") that goes above 15 days, new or raised. It costs disk (about 20 MiB a day for 10,000
// partitions, measured), so it is confirmed.
func retentionExtended(a, b *Config) []string {
	var out []string
	for _, c := range b.Clusters {
		was, existed := retentionOf(a.Clusters, c.ID)
		before := detailRetentions(was)
		for _, key := range []string{"aggregates", "topology"} {
			now := detailRetentions(c.Retention)[key]
			if now > MinDetailRetention && (!existed || now > before[key]) {
				out = append(out, c.ID+": retention."+key)
			}
		}
	}
	return out
}
