package sim

import (
	"context"
	"fmt"
	"hash/fnv"
	"math"
	"time"

	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/source"
)

// The presets cycle and cycle-calm are a small cluster (12 brokers, about thirty topics and twenty groups, a few
// hundred partitions) whose production has a marked day and night, to see on screen what the gap to the usual says
// (the pill « +100 % par rapport à d'habitude », the usual band of a curve, the week before): a cluster whose rates
// are flat has no gap to show.
//
//   - the topics of the cycle are written at their peak (Peak, msgs/s) in the day and at a third of it in the
//     night, by the UTC hour of the simulated clock, with a ramp of eight hours in the morning (03:00 to 11:00) and one
//     in the evening (15:00 to 23:00), and a moderate noise from one day to the next (cycleNoiseShare, drawn from the
//     name of the topic and the date, so that a replay gives the same days);
//   - the flat topics keep one rate all day, for the contrast;
//   - the groups read the topics at the pace of their production (they are caught up, two keep a lag that follows the
//     rate), so that what they read and their lag have a usual too.
//
// cycle-calm is that and nothing else: the preset that writes a history. cycle adds, from CycleIncidentFrom after the
// creation of the cluster until CycleIncidentTo, the incidents of the demo of the v25 (the pass of the usual of the
// server reads the last hour: a server that replays two hours and goes on live finds them in it, at whatever time of
// the day it is started):
//   - CycleDoubled is written twice as much as its cycle, CycleDropped a fifth of it;
//   - the group CycleSlowGroup reads half of what is produced to its topic: its lag rises and it does not catch up;
//   - CycleNewTopic, and the group that reads it, are created at the start: a topic with no reference at all.
//
// The two presets are the same cluster up to what the script does (same seed, same topics and groups at the creation,
// so same cluster id, topic ids and members): a history written by cycle-calm is the history of cycle, which a
// server then replays and goes on with (sim_replay) with the incidents in its last hours.

// cycleStep is the time between two settings of the rates, the length of a slice of the series.
const cycleStep = rhythmStep

// cycleSpan is how far the script goes: a cluster that is left running past it keeps the last rates.
const cycleSpan = 24 * 24 * time.Hour

// cycleNoiseShare is the share of its rate a topic of the cycle differs by from one day to the next, at most.
const cycleNoiseShare = 0.06

// The incidents of the preset cycle.
const (
	CycleIncidentFrom = 50 * time.Minute
	CycleIncidentTo   = 8 * time.Hour
	CycleDoubled      = "shop.orders"
	CycleDropped      = "web.search"
	CycleSlowGroup    = "iot-aggregator"
	CycleSlowTopic    = "iot.telemetry"
	CycleNewTopic     = "shop.returns-v2"
	CycleNewGroup     = "shop-returns-processor"
)

// CycleTopic is a topic of the preset whose production follows the day.
type CycleTopic struct {
	Name       string
	Partitions int
	// Peak is the rate at the top of the day, in msgs/s; the night is at a third of it.
	Peak float64
}

// CycleTopics are the topics of the cycle.
var CycleTopics = []CycleTopic{
	{"shop.orders", 12, 120}, {"shop.payments", 6, 80}, {"shop.carts", 12, 150}, {"shop.stock", 6, 60}, {"shop.reviews", 3, 25},
	{"web.pageviews", 12, 200}, {"web.clicks", 12, 160}, {"web.search", 6, 90}, {"web.sessions", 6, 70},
	{"mobile.events", 12, 130}, {"mobile.crashes", 3, 12},
	{"iot.telemetry", 12, 180}, {"iot.alerts", 3, 20},
	{"logistics.parcels", 6, 50}, {"logistics.tracking", 6, 100},
	{"billing.invoices", 6, 40}, {"billing.refunds", 3, 15},
	{"crm.contacts", 3, 30}, {"crm.activities", 3, 45},
	{"ads.impressions", 12, 220}, {"ads.clicks", 6, 60},
	{"audit.events", 3, 35}, {"notifications.push", 6, 90},
}

// cycleFlat are the topics that keep one rate all day.
var cycleFlat = []TopicSpec{
	{Name: "ref.currencies", Partitions: 1, RF: 3, RateMsgsPerSec: 2, Compact: true},
	{Name: "config.changes", Partitions: 1, RF: 3, RateMsgsPerSec: 5},
	{Name: "system.heartbeat", Partitions: 3, RF: 3, RateMsgsPerSec: 20},
	{Name: "metrics.internal", Partitions: 6, RF: 3, RateMsgsPerSec: 40},
	{Name: "batch.exports", Partitions: 3, RF: 3, RateMsgsPerSec: 10},
	{Name: "legacy.sync", Partitions: 3, RF: 3, RateMsgsPerSec: 8},
	{Name: "dlq.shop", Partitions: 1, RF: 3, RateMsgsPerSec: 1},
	{Name: "dlq.web", Partitions: 1, RF: 3, RateMsgsPerSec: 1},
}

// cycleGroups are the groups: caught up unless it says so.
var cycleGroups = []GroupSpec{
	{Name: "shop-orders-fulfilment", Topics: []string{"shop.orders"}, Members: 3},
	{Name: "shop-orders-invoicing", Topics: []string{"shop.orders"}, Members: 2},
	{Name: "shop-payments-ledger", Topics: []string{"shop.payments"}, Members: 2},
	{Name: "shop-carts-analytics", Topics: []string{"shop.carts"}, Members: 3},
	{Name: "shop-stock-sync", Topics: []string{"shop.stock"}},
	{Name: "web-pageviews-agg", Topics: []string{"web.pageviews", "web.clicks"}, Members: 4, Hosts: 2},
	{Name: "web-search-indexer", Topics: []string{"web.search"}, Members: 2},
	{Name: "web-sessions-builder", Topics: []string{"web.sessions"}, Members: 2},
	{Name: "mobile-events-etl", Topics: []string{"mobile.events"}, Members: 3},
	{Name: "mobile-crash-alerts", Topics: []string{"mobile.crashes"}},
	{Name: CycleSlowGroup, Topics: []string{CycleSlowTopic}, Members: 4},
	{Name: "iot-alerting", Topics: []string{"iot.alerts"}},
	{Name: "logistics-tracking-view", Topics: []string{"logistics.tracking"}, Members: 2},
	{Name: "logistics-parcels-sync", Topics: []string{"logistics.parcels"}, Behaviour: Lagging},
	{Name: "billing-invoices-export", Topics: []string{"billing.invoices"}},
	{Name: "crm-activities-sync", Topics: []string{"crm.activities"}},
	{Name: "ads-impressions-agg", Topics: []string{"ads.impressions"}, Members: 4},
	{Name: "ads-clicks-billing", Topics: []string{"ads.clicks"}, Members: 2, Behaviour: Lagging},
	{Name: "audit-archiver", Topics: []string{"audit.events"}},
	{Name: "notifications-sender", Topics: []string{"notifications.push"}, Members: 2},
	{Name: "metrics-collector", Topics: []string{"metrics.internal"}},
	{Name: "batch-exports-loader", Topics: []string{"batch.exports"}},
}

func ease(x float64) float64 {
	x = math.Min(1, math.Max(0, x))
	return x * x * (3 - 2*x)
}

// cycleShape is the share of its peak a topic is written at, at a time of the UTC day: a third from 23:00 to 03:00,
// all of it from 11:00 to 15:00, the ramps between (smooth: an hour changes the rate by a quarter at most).
func cycleShape(t time.Time) float64 {
	h := float64(t.Hour()) + float64(t.Minute())/60
	return 1.0/3 + 2.0/3*(ease((h-3)/8)-ease((h-15)/8))
}

// cycleDayNoise is the deviation of a day of a topic, in [-1, 1], drawn from the name and the number of the UTC day.
func cycleDayNoise(topic string, day int64) float64 {
	h := fnv.New64a()
	fmt.Fprintf(h, "%s/%d", topic, day)
	return float64(h.Sum64()%2001)/1000 - 1
}

// cycleNoise is the factor the day puts on the rate of a topic at t: its deviation of the day, eased into the next
// one from midnight to midnight so that the rate does not jump.
func cycleNoise(topic string, t time.Time) float64 {
	x := float64(t.Unix()) / 86400
	day := math.Floor(x)
	f := ease(x - day)
	return 1 + cycleNoiseShare*((1-f)*cycleDayNoise(topic, int64(day))+f*cycleDayNoise(topic, int64(day)+1))
}

// CycleRate is the rate in msgs/s that the preset gives a topic at a date, `after` being the time since the start of
// the cluster and incidents whether the preset is cycle (true) or cycle-calm; false for a topic that has no cycle.
func CycleRate(topic string, t time.Time, after time.Duration, incidents bool) (float64, bool) {
	for _, ct := range CycleTopics {
		if ct.Name != topic {
			continue
		}
		rate := ct.Peak * cycleShape(t) * cycleNoise(topic, t)
		if incidents && after >= CycleIncidentFrom && after < CycleIncidentTo {
			switch topic {
			case CycleDoubled:
				rate *= 2
			case CycleDropped:
				rate *= 0.2
			}
		}
		return rate, true
	}
	if topic == CycleNewTopic {
		return 15 * cycleShape(t) * cycleNoise(topic, t), true
	}
	return 0, false
}

// cycleSpec is the cluster of the presets cycle (incidents true) and cycle-calm.
func cycleSpec(incidents bool) Spec {
	s := Spec{Seed: 7}
	s.Topics = append(s.Topics, TopicSpec{Name: "__consumer_offsets", Partitions: 12, RF: 3, Compact: true, Internal: true})
	for _, ct := range CycleTopics {
		s.Topics = append(s.Topics, TopicSpec{Name: ct.Name, Partitions: ct.Partitions, RF: 3, RateMsgsPerSec: ct.Peak * 2 / 3})
	}
	s.Topics = append(s.Topics, cycleFlat...)
	s.Groups = append(s.Groups, cycleGroups...)
	if incidents {
		// Before the rates (the steps of one date keep their order), so that the new topic has a rate at its first step.
		s.Script = append(s.Script, Step{0, func(c *Cluster) {
			_ = c.CreateTopic(TopicSpec{Name: CycleNewTopic, Partitions: 3, RF: 3, RateMsgsPerSec: 5})
			_ = c.CreateGroup(GroupSpec{Name: CycleNewGroup, Topics: []string{CycleNewTopic}})
		}})
	}
	// __consumer_offsets holds records in the format of Kafka (see cycleOffsetRecords), to read them with value_as=kafka.
	for after := time.Duration(0); after <= cycleSpan; after += cycleInternalEvery {
		s.Script = append(s.Script, Step{after, func(c *Cluster) { cycleOffsetRecords(c, after) }})
	}
	for after := time.Duration(0); after <= cycleSpan; after += cycleStep {
		s.Script = append(s.Script, Step{after, func(c *Cluster) {
			now := c.stepTime()
			for _, ct := range CycleTopics {
				rate, _ := CycleRate(ct.Name, now, after, incidents)
				_ = c.SetTopicRate(ct.Name, rate)
			}
			if incidents {
				rate, _ := CycleRate(CycleNewTopic, now, after, incidents)
				_ = c.SetTopicRate(CycleNewTopic, rate)
			}
		}})
	}
	if incidents {
		s.Script = append(s.Script,
			Step{CycleIncidentFrom, func(c *Cluster) { _ = c.SetGroupBehaviour(CycleSlowGroup, Growing) }},
			Step{CycleIncidentTo, func(c *Cluster) { _ = c.SetGroupBehaviour(CycleSlowGroup, CaughtUp) }})
	}
	return s
}

// cycleInternalEvery is the pace at which the groups of the cycle write their records into __consumer_offsets.
const cycleInternalEvery = 6 * time.Hour

// cycleOffsetRecords writes, for each group of the cycle, the metadata of the group (version 2 of the key, a member per
// member of the group) and the commit of the first partition of its first topic, in the format that Kafka writes
// (kmsg encodes the same bytes the brokers do). The metadata of a commit is left empty, as a client that writes none.
func cycleOffsetRecords(c *Cluster, after time.Duration) {
	now := c.stepTime()
	proto, protocol := "consumer", "range"
	for _, g := range cycleGroups {
		leader := g.Name + "-1"
		gk := kmsg.GroupMetadataKey{Version: 2, Group: g.Name}
		gv := kmsg.GroupMetadataValue{Version: 3, ProtocolType: proto, Generation: int32(after/cycleInternalEvery) + 1, Protocol: &protocol, Leader: &leader, CurrentStateTimestamp: now.UnixMilli()}
		for i := 1; i <= g.Members; i++ {
			gv.Members = append(gv.Members, kmsg.GroupMetadataValueMember{MemberID: fmt.Sprintf("%s-%d", g.Name, i), ClientID: g.Name,
				ClientHost: fmt.Sprintf("/10.1.0.%d", 10+i), SessionTimeoutMillis: 45000, RebalanceTimeoutMillis: 300000})
		}
		_, _, _ = c.Produce(context.Background(), "__consumer_offsets", source.Record{Partition: -1, Key: gk.AppendTo(nil), Value: gv.AppendTo(nil)})
		ck := kmsg.OffsetCommitKey{Version: 1, Group: g.Name, Topic: g.Topics[0], Partition: 0}
		cv := kmsg.OffsetCommitValue{Version: 3, Offset: 1000 + int64(after/time.Minute), LeaderEpoch: 1, CommitTimestamp: now.UnixMilli()}
		_, _, _ = c.Produce(context.Background(), "__consumer_offsets", source.Record{Partition: -1, Key: ck.AppendTo(nil), Value: cv.AppendTo(nil)})
	}
}
