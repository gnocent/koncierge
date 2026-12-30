package sim

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

// retentionOf is the age past which messages are deleted under cfg: 0 when
// none are, the topic being compacted only or its retention.ms negative
// (infinite); defaultRetention when cfg does not set it.
func retentionOf(cfg map[string]string) (time.Duration, error) {
	if policy := cfg["cleanup.policy"]; policy != "" && !strings.Contains(policy, "delete") {
		return 0, nil
	}
	v, set := cfg["retention.ms"]
	if !set {
		return defaultRetention, nil
	}
	ms, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return 0, refusal(40, "sim: retention.ms %q: %v", v, err)
	}
	if ms < 0 {
		return 0, nil
	}
	return max(minRetention, time.Duration(ms)*time.Millisecond), nil
}

// TopicCreate creates a topic, as the admin API would.
func (c *Cluster) TopicCreate(_ context.Context, name string, partitions int32, replication int16, config map[string]*string) error {
	ts := TopicSpec{Name: name, Partitions: int(partitions), RF: int(replication), Config: map[string]string{}}
	for key, v := range config {
		if v == nil {
			continue
		}
		ts.Config[key] = *v
		if key == "min.insync.replicas" {
			n, err := strconv.Atoi(*v)
			if err != nil {
				return refusal(40, "sim: min.insync.replicas %q: %v", *v, err)
			}
			ts.MinISR = int32(n)
		}
	}
	retention, err := retentionOf(ts.Config)
	if err != nil {
		return err
	}
	if policyRefuses(name) {
		return policyRefusal(name)
	}
	c.sync()
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.addTopic(ts, c.now()); err != nil {
		return err
	}
	c.byName[name].retention = retention
	return nil
}

// TopicAlter sets and removes keys of a topic.
func (c *Cluster) TopicAlter(_ context.Context, name string, config map[string]*string) error {
	if policyRefuses(name) {
		return policyRefusal(name)
	}
	c.sync()
	c.mu.Lock()
	defer c.mu.Unlock()
	tp := c.byName[name]
	if tp == nil {
		return fmt.Errorf("sim: unknown topic %q", name)
	}
	cfg := make(map[string]string, len(tp.config)+len(config))
	for key, v := range tp.config {
		cfg[key] = v
	}
	for key, v := range config {
		if v == nil {
			delete(cfg, key)
			if key == "min.insync.replicas" {
				tp.minISR = defaultMinISR
			}
			continue
		}
		cfg[key] = *v
		if key == "min.insync.replicas" {
			n, err := strconv.Atoi(*v)
			if err != nil {
				return refusal(40, "sim: min.insync.replicas %q: %v", *v, err)
			}
			tp.minISR = int32(n)
		}
	}
	retention, err := retentionOf(cfg)
	if err != nil {
		return err
	}
	tp.config, tp.retention = cfg, retention
	tp.sizeLimit, tp.segBytes = sizeLimitsOf(cfg)
	return nil
}

// TopicPartitions brings a topic to total partitions.
func (c *Cluster) TopicPartitions(_ context.Context, name string, total int) error {
	c.mu.Lock()
	tp := c.byName[name]
	n := 0
	if tp != nil {
		n = len(tp.parts)
	}
	c.mu.Unlock()
	return c.AddPartitions(name, total-n)
}

// TopicDelete deletes a topic.
func (c *Cluster) TopicDelete(_ context.Context, name string) error { return c.DeleteTopic(name) }

// RecordsDelete moves the start of partitions up to the offsets given, as
// DeleteRecords does: the messages before them are gone, the size of the
// partition falls with them, and the retention goes on from there. A topic
// kept by compaction only refuses, an offset outside the log too.
func (c *Cluster) RecordsDelete(ctx context.Context, topic string, before map[int32]int64) error {
	now, err := c.readTime(ctx)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	tp := c.byName[topic]
	if tp == nil {
		return fmt.Errorf("sim: unknown topic %q", topic)
	}
	policy := tp.config["cleanup.policy"]
	var errs []error
	for _, id := range slices.Sorted(maps.Keys(before)) {
		i := slices.IndexFunc(tp.parts, func(p partition) bool { return p.id == id })
		if i < 0 {
			errs = append(errs, fmt.Errorf("%s/%d: no such partition", topic, id))
			continue
		}
		p := &tp.parts[i]
		start, end := tp.startAt(p, now), p.endAt(now)
		switch to := before[id]; {
		case policy != "" && !strings.Contains(policy, "delete"):
			errs = append(errs, refusal(44, "%s/%d: POLICY_VIOLATION: Kafka does not delete the messages of a topic whose cleanup.policy has no \"delete\"", topic, id))
		case p.leader < 0:
			errs = append(errs, fmt.Errorf("%s/%d: no leader for this partition", topic, id))
		case to < start || to > end:
			errs = append(errs, refusal(1, "%s/%d: OFFSET_OUT_OF_RANGE: %d is not within %d and %d", topic, id, to, start, end))
		default:
			p.floor = to
		}
	}
	return errors.Join(errs...)
}

// Produce appends a record; the key picks the partition when none is given.
func (c *Cluster) Produce(ctx context.Context, topic string, rec source.Record) (int32, int64, error) {
	return c.produce(ctx, topic, rec, time.Time{})
}

// ProduceAt appends a record that keeps the date given instead of the time of the write: the history of a topic that
// is written to only (a compacted topic with no rate and no message at its creation holds nothing else), as the
// registry's topic of a simulated cluster, whose versions were registered months ago. The dates follow one another:
// a record older than the last one written is refused, and so is one that lies in the future.
func (c *Cluster) ProduceAt(ctx context.Context, topic string, rec source.Record, at time.Time) (int32, int64, error) {
	if at.IsZero() {
		return 0, 0, fmt.Errorf("sim: ProduceAt without a date")
	}
	return c.produce(ctx, topic, rec, at)
}

func (c *Cluster) produce(ctx context.Context, topic string, rec source.Record, dated time.Time) (int32, int64, error) {
	now, err := c.readTime(ctx)
	if err != nil {
		return 0, 0, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	tp := c.byName[topic]
	if tp == nil {
		return 0, 0, fmt.Errorf("sim: unknown topic %q", topic)
	}
	id := rec.Partition
	if id < 0 && rec.Key != nil {
		// A key decides as it does on a real cluster, where the client hashes it as the Java one does:
		// the preview of a message to produce says the partition, and the simulator must write there.
		id = int32(kafkaclient.KeyPartition(rec.Key, len(tp.parts)))
	} else if id < 0 {
		// No key: a real client picks as it goes, the simulator always the first.
		id = 0
	}
	i := slices.IndexFunc(tp.parts, func(p partition) bool { return p.id == id })
	if i < 0 {
		return 0, 0, fmt.Errorf("sim: %s has no partition %d", topic, id)
	}
	p := &tp.parts[i]
	if p.leader < 0 {
		return 0, 0, fmt.Errorf("sim: no leader for %s/%d", topic, id)
	}
	// The messages written by hand stay in the order of their times.
	at := now
	if !dated.IsZero() {
		if dated.After(now) {
			return 0, 0, fmt.Errorf("sim: %s: a record dated in the future (%s)", topic, dated.UTC().Format(time.RFC3339))
		}
		if n := len(p.produced); n > 0 && p.produced[n-1].at.After(dated) {
			return 0, 0, fmt.Errorf("sim: %s: a record dated before the last one written", topic)
		}
		at = dated
	} else if n := len(p.produced); n > 0 && p.produced[n-1].at.After(at) {
		at = p.produced[n-1].at
	}
	offset := p.endAt(at)
	rec.Partition, rec.Offset, rec.Timestamp = id, offset, at.UnixMilli()
	p.produced = append(p.produced, written{at: at, rec: rec})
	return id, offset, nil
}

// OffsetsCommit writes offsets of a group without members, creating it when
// needed; Kafka refuses the same on a group with members.
func (c *Cluster) OffsetsCommit(_ context.Context, name string, offsets map[string]map[int32]int64) error {
	c.sync()
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	g := c.byGroup[name]
	if g == nil {
		if err := c.addGroup(GroupSpec{Name: name, Behaviour: Stopped}, now); err != nil {
			return err
		}
		g = c.byGroup[name]
	}
	if g.behaviour != Stopped && !g.manual {
		return fmt.Errorf("sim: group %s has active members", name)
	}
	for topic, parts := range offsets {
		tp := c.byName[topic]
		if tp == nil {
			return fmt.Errorf("sim: unknown topic %q", topic)
		}
		if !slices.Contains(g.topics, topic) {
			g.topics = append(g.topics, topic)
			blank := make([]anchor, len(tp.parts))
			for i := range blank {
				blank[i] = anchor{commit: noCommit, at: now}
			}
			g.anchors[topic] = blank
		}
		a := c.anchorsFor(g, tp, now)
		sum := c.groupRate(g)
		for id, v := range parts {
			i := slices.IndexFunc(tp.parts, func(p partition) bool { return p.id == id })
			if i < 0 {
				return fmt.Errorf("sim: %s has no partition %d", topic, id)
			}
			c.rewound(g, topic, id, g.commitAt(topic, &tp.parts[i], a[i], sum, now), v, now)
			a[i] = anchor{commit: v, at: now}
		}
	}
	return nil
}

// OffsetsDelete removes offsets of a group without members; a topic left
// without any is no longer read by the group.
func (c *Cluster) OffsetsDelete(_ context.Context, name string, partitions map[string][]int32) error {
	c.sync()
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	g := c.byGroup[name]
	if g == nil {
		return fmt.Errorf("sim: unknown group %q", name)
	}
	if g.behaviour != Stopped && !g.manual {
		return fmt.Errorf("sim: group %s has active members", name)
	}
	for topic, ids := range partitions {
		tp := c.byName[topic]
		if tp == nil {
			return fmt.Errorf("sim: unknown topic %q", topic)
		}
		a := c.anchorsFor(g, tp, now)
		c.forgot(g, topic, len(ids), now)
		for _, id := range ids {
			if i := slices.IndexFunc(tp.parts, func(p partition) bool { return p.id == id }); i >= 0 {
				a[i] = anchor{commit: noCommit, at: now}
			}
		}
		if !slices.ContainsFunc(a, func(x anchor) bool { return x.commit != noCommit }) {
			g.topics = slices.DeleteFunc(g.topics, func(s string) bool { return s == topic })
			delete(g.anchors, topic)
		}
	}
	return nil
}

// ProduceRecords appends records in order as ProduceBatch does and says for each where it went, or why
// it was refused: a refused record does not stop the next ones.
func (c *Cluster) ProduceRecords(ctx context.Context, topic string, recs []source.Record) ([]source.Written, error) {
	if len(recs) == 0 {
		return nil, nil
	}
	for _, rec := range recs {
		if (rec.Partition >= 0) != (recs[0].Partition >= 0) {
			return nil, errors.New("sim: records with a partition and records without one")
		}
	}
	c.mu.Lock()
	known := c.byName[topic] != nil
	c.mu.Unlock()
	if !known {
		return nil, fmt.Errorf("sim: unknown topic %q", topic)
	}
	out := make([]source.Written, len(recs))
	for i, rec := range recs {
		part, offset, err := c.Produce(ctx, topic, rec)
		out[i] = source.Written{Partition: part, Offset: offset, Err: err}
	}
	return out, nil
}

// ProduceBatch appends records in order, like as many calls to Produce: all
// of them to their partition, or all of them where their key decides.
func (c *Cluster) ProduceBatch(ctx context.Context, topic string, recs []source.Record) error {
	for _, rec := range recs {
		if (rec.Partition >= 0) != (recs[0].Partition >= 0) {
			return errors.New("sim: records with a partition and records without one")
		}
	}
	for i, rec := range recs {
		if _, _, err := c.Produce(ctx, topic, rec); err != nil {
			return &kafkaclient.PartialWrite{Acked: i, Err: fmt.Errorf("sim: %d of %d records acknowledged: %w", i, len(recs), err)}
		}
	}
	return nil
}

// GroupDelete deletes a group that has no member, with its positions, as Kafka does: a group with members is refused
// (NON_EMPTY_GROUP), one that does not exist too (GROUP_ID_NOT_FOUND). A group that reads on its own (it assigns its partitions
// itself) has no member for Kafka, and is deleted: what it commits next makes it again.
func (c *Cluster) GroupDelete(_ context.Context, name string) error {
	c.sync()
	c.mu.Lock()
	defer c.mu.Unlock()
	g := c.byGroup[name]
	if g == nil {
		return fmt.Errorf("sim: delete group %s: %w", name, kerr.GroupIDNotFound)
	}
	if g.behaviour != Stopped && !g.manual {
		return fmt.Errorf("sim: delete group %s: %w", name, kerr.NonEmptyGroup)
	}
	c.groups = slices.DeleteFunc(c.groups, func(x *group) bool { return x == g })
	delete(c.byGroup, name)
	return nil
}

// MemberRemove makes a static member leave: Kafka refuses an instance that no member holds (UNKNOWN_MEMBER_ID) and a member id
// that is no longer the one of the instance (FENCED_INSTANCE_ID, the member came back under another id). The others keep their
// ids and the group rebalances; the last member leaving leaves the group empty, its positions kept.
func (c *Cluster) MemberRemove(_ context.Context, group, member, instance string) error {
	c.sync()
	c.mu.Lock()
	defer c.mu.Unlock()
	g := c.byGroup[group]
	if g == nil {
		return fmt.Errorf("sim: remove member of %s: %w", group, kerr.GroupIDNotFound)
	}
	at := -1
	if instance != "" && g.behaviour != Stopped && !g.manual {
		at = slices.Index(g.instances, instance)
	}
	if at < 0 || at >= len(g.memberIDs) {
		return fmt.Errorf("sim: remove member of %s: %w", group, kerr.UnknownMemberID)
	}
	if g.memberIDs[at] != member {
		return fmt.Errorf("sim: remove member of %s: %w", group, kerr.FencedInstanceID)
	}
	now := c.now()
	if g.members == 1 {
		c.reanchor(g, now)
		was := g.behaviour
		g.behaviour = Stopped
		c.regroup(g, was, now)
		return nil
	}
	went := slices.Clone(g.memberIDs)
	g.memberIDs = slices.Delete(slices.Clone(g.memberIDs), at, at+1)
	g.instances = slices.Delete(slices.Clone(g.instances), at, at+1)
	g.members--
	c.rebalanced(g, now, g.memberIDs, went)
	return nil
}
