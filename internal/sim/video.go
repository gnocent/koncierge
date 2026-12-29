package sim

import (
	"math"
	"slices"
	"time"
)

// The presets of the demo for the presentation video: four clusters of a fictional shop
// (video-prod-par1, video-prod-ams1, video-staging, video-analytics), meant to be started 15 days in the past
// (sim_replay: 360h) and to catch up with now. The scripts do not count from the start of the cluster but from the end
// of its replay (start + videoReplay, the "now" of the demo), in the time of Paris: the cases are placed "J-9 at 14:10" whatever the
// hour the demo is started at. Two generations from one start give the same series.
//
// A script step every videoStep sets the production of every topic (the day and the night of Paris, the week-end at 70 %, a
// moderate noise of the day), then the pace of the groups that have one: a group with a pace reads at the rate its members can
// (members x capacity), a lag that grows when it is under the production and falls when it is over. The number of members is
// thus what sets the speed (cases 11 and 12), and a change of it is made in the same step as the event that tells it.

const (
	videoStep   = rhythmStep
	videoReplay = 360 * time.Hour
	videoSpan   = videoReplay + 20*24*time.Hour
)

// The names of the presets of the video.
const (
	VideoPar1      = "video-prod-par1"
	VideoAms1      = "video-prod-ams1"
	VideoStaging   = "video-staging"
	VideoAnalytics = "video-analytics"
)

var videoParis = func() *time.Location {
	if l, err := time.LoadLocation("Europe/Paris"); err == nil {
		return l
	}
	return time.UTC
}()

// videoShape is the share of its peak a topic is written at: a trough near 4:00 (a third), a plateau in the afternoon and a peak from
// 19:00 to 21:00 in the time of Paris, 70 % on Saturday and Sunday.
func videoShape(t time.Time) float64 {
	l := t.In(videoParis)
	h := float64(l.Hour()) + float64(l.Minute())/60
	bump := func(mu, s float64) float64 {
		d := math.Abs(h - mu)
		d = math.Min(d, 24-d)
		return math.Exp(-d * d / (2 * s * s))
	}
	return (0.25 + 0.45*bump(13, 4.5) + 0.55*bump(20, 2)) / 0.95 * videoWeekend(t)
}

// videoWeekend is the share of a working day that the day of t is written at: 70 % on Saturday and Sunday (the time of Paris), 1 otherwise.
func videoWeekend(t time.Time) float64 {
	if wd := t.In(videoParis).Weekday(); wd == time.Saturday || wd == time.Sunday {
		return 0.7
	}
	return 1
}

// VideoEnd is the end of the replay of a cluster of the video, the "now" its cases count from: the start of its script plus the replay. The
// Connect of the demo counts its dates from the same one. false for a cluster without a script.
func (c *Cluster) VideoEnd() (time.Time, bool) {
	if c.scriptStart.IsZero() {
		return time.Time{}, false
	}
	return c.scriptStart.Add(videoReplay), true
}

// videoCtx is what a case counts its dates from: the end of the replay, the "now" of the demo.
type videoCtx struct{ end time.Time }

// at is the date `back` days before the day of now, at h:m in the time of Paris.
func (v videoCtx) at(back, h, m int) time.Time {
	e := v.end.In(videoParis)
	return time.Date(e.Year(), e.Month(), e.Day()-back, h, m, 0, 0, videoParis)
}

type videoTopic struct {
	TopicSpec
	Peak float64 // msgs/s at the top of the day; with Flat the constant rate
	Flat bool
	Key  string // the name the noise of the day is drawn from, default the name
	Mult func(v videoCtx, t time.Time) float64
}

type videoPace struct {
	Group, Topic string
	Members      func(v videoCtx, t time.Time) int
	// Rate is what the group reads, msgs/s over all the partitions, with that many members.
	Rate func(v videoCtx, t time.Time, members int) float64
}

type videoEvent struct {
	At func(v videoCtx) time.Time
	Do func(*Cluster)
}

func evAt(back, h, m int, do func(*Cluster)) videoEvent {
	return videoEvent{At: func(v videoCtx) time.Time { return v.at(back, h, m) }, Do: do}
}

type videoCluster struct {
	Spec   Spec
	Topics []videoTopic
	Paces  []videoPace
	Events []videoEvent
}

// spec gives the Spec with the topics and the script.
func (m videoCluster) spec() Spec {
	s := m.Spec
	for _, tp := range m.Topics {
		ts := tp.TopicSpec
		if ts.Age == 0 {
			ts.Age = 40 * 24 * time.Hour
		}
		if ts.RateMsgsPerSec == 0 {
			ts.RateMsgsPerSec = tp.Peak * 0.4
		}
		s.Topics = append(s.Topics, ts)
	}
	for after := time.Duration(0); after <= videoSpan; after += videoStep {
		s.Script = append(s.Script, Step{after, func(c *Cluster) { m.tick(c, after) }})
	}
	return s
}

func (m videoCluster) tick(c *Cluster, after time.Duration) {
	t := c.scriptStart.Add(after)
	end, _ := c.VideoEnd()
	v := videoCtx{end: end}
	for _, e := range m.Events {
		if at := e.At(v); !at.After(t) && at.After(t.Add(-videoStep)) {
			e.Do(c)
		}
	}
	rates := map[string]float64{}
	for _, tp := range m.Topics {
		if tp.Peak == 0 {
			continue
		}
		r := tp.Peak
		if !tp.Flat {
			key := tp.Key
			if key == "" {
				key = tp.Name
			}
			r *= videoShape(t) * cycleNoise(key, t)
		}
		if tp.Mult != nil {
			r *= tp.Mult(v, t)
		}
		rates[tp.Name] = r
		_ = c.SetTopicRate(tp.Name, r)
	}
	for _, p := range m.Paces {
		cons := p.Rate(v, t, p.Members(v, t))
		b := Draining
		if cons < rates[p.Topic] {
			b = Growing
		}
		c.setGroupPace(p.Group, b, cons)
	}
}

// setGroupPace makes a group read at rate msgs/s from its current positions, as a group that grows or drains does; a stopped group is left.
func (c *Cluster) setGroupPace(name string, b Behaviour, rate float64) {
	c.sync()
	c.mu.Lock()
	defer c.mu.Unlock()
	g := c.byGroup[name]
	if g == nil || g.behaviour == Stopped {
		return
	}
	now := c.now()
	c.reanchor(g, now)
	was := g.behaviour
	g.behaviour, g.rate = b, rate
	c.regroup(g, was, now)
}

// moveOff reassigns the partitions that a broker holds to a sibling of its rack (the ids of the rack are those of the broker's block of four).
func moveOff(c *Cluster, from int32) {
	type move struct {
		topic string
		part  int32
		reps  []int32
	}
	var moves []move
	c.mu.Lock()
	for _, tp := range c.topics {
		for i := range tp.parts {
			p := &tp.parts[i]
			if !slices.Contains(p.replicas, from) {
				continue
			}
			reps := slices.Clone(p.replicas)
			base := (from-1)/4*4 + 1
			for k := int32(0); k < 4; k++ {
				if id := base + k; id != from && !slices.Contains(reps, id) {
					reps[slices.Index(reps, from)] = id
					break
				}
			}
			moves = append(moves, move{tp.name, p.id, reps})
		}
	}
	c.mu.Unlock()
	for _, mv := range moves {
		_ = c.Reassign(mv.topic, mv.part, mv.reps)
	}
}

func constMembers(n int) func(videoCtx, time.Time) int {
	return func(videoCtx, time.Time) int { return n }
}

// hourly is a deviation of the hour of a name, in [-1, 1].
func hourly(name string, t time.Time) float64 { return cycleDayNoise(name, t.Unix()/3600) }

func init() {
	videoPresets = map[string]func() Spec{
		VideoPar1:          func() Spec { return videoPar1().spec() },
		VideoPar1Moving:    func() Spec { return videoPar1Moving().spec() },
		VideoPar1Throttled: func() Spec { return videoPar1Throttled().spec() },
		VideoPar1Writes:    func() Spec { return videoPar1Writes().spec() },
		VideoAms1:          func() Spec { return videoAms1().spec() },
		VideoStaging:       func() Spec { return videoStaging().spec() },
		VideoAnalytics:     func() Spec { return videoAnalytics().spec() },
	}
}

// videoPresets are the presets of the video, found by presetSpec.
var videoPresets map[string]func() Spec

const (
	videoPaymentsPeak   = 55.0
	videoClickstreamMax = 6000.0
)

// videoClickAssignment spreads the 48 partitions of the clickstream over the 12 brokers, three racks of four: a third of them led by
// broker 3 (the hot leader of the case 3), the others by the 11 other brokers in turn; two partitions are far heavier (a hot key), which
// makes the topic under partitioned for the product (a partition over a tenth of the disk of a broker).
func videoClickAssignment() ([][]int32, map[int]int32, []float64) {
	var others []int32
	for id := int32(1); id <= 12; id++ {
		if id != 3 {
			others = append(others, id)
		}
	}
	assign := make([][]int32, 48)
	leaders := map[int]int32{}
	weights := make([]float64, 48)
	for i := range assign {
		lead, w := others[i%len(others)], 0.8
		if i%3 == 0 {
			lead, w = 3, 1.1
			leaders[i] = 3
		}
		if i < 2 {
			w = 10 // two partitions of a hot key: each takes about a tenth of the disk of a broker
		}
		rack := (lead - 1) / 4
		r2 := (rack+1)%3*4 + 1 + int32(i%4)
		r3 := (rack+2)%3*4 + 1 + int32(i/4%4)
		assign[i] = []int32{lead, r2, r3}
		weights[i] = w
	}
	return assign, leaders, weights
}

func videoPar1() videoCluster {
	assign, leaders, weights := videoClickAssignment()
	const kb = 1024
	return videoCluster{
		Spec: Spec{
			Seed:              11,
			Racks:             []string{"par1-a", "par1-c", "par1-b"}, // broker 7 is in the second block, the rack par1-c
			MachinesPerRack:   1,
			BrokersPerMachine: 4,
			Runs:              true,
			Topics:            []TopicSpec{{Name: "__consumer_offsets", Partitions: 12, RF: 3, Compact: true, Internal: true}},
			Groups: []GroupSpec{
				{Name: "order-service-consumer", Topics: []string{"orders.created.v1", "orders.status-changed.v1"}, Members: 4, Hosts: 2, RackPerHost: true},
				{Name: "order-analytics-consumer", Topics: []string{"orders.created.v1", "orders.status-changed.v1"}, Members: 2}, // the third reader of orders.* (dashboard video)
				{Name: "payment-processor-consumer", Topics: []string{"payments.authorized.v1"}, Members: 3, Hosts: 2, Behaviour: Draining, Lag: 200},
				{Name: "fraud-scoring-consumer", Topics: []string{"payments.authorized.v1"}, Members: 4, Hosts: 2, Behaviour: Draining, Lag: 200},
				// Case 0.57: one slow machine; 8 members on 4 machines, one rack per machine (RackPerHost), so the lag is on the machine 0 alone and the machine, not the rack, is what the radiography keeps.
				{Name: "eta-predictor-consumer", Topics: []string{"shipments.tracking-events.v1"}, Members: 8, Hosts: 4, RackPerHost: true},
				{Name: "inventory-sync-consumer", Topics: []string{"inventory.stock-levels.v1"}, Members: 2},
				{Name: "shipment-tracker-consumer", Topics: []string{"shipments.tracking-events.v1"}, Members: 3, Hosts: 3},
				{Name: "clickstream-enricher-consumer", Topics: []string{"web.clickstream.raw.v1"}, Members: 3, Hosts: 3, Behaviour: Draining, Lag: 200},
				{Name: "notification-sender-consumer", Topics: []string{"notifications.email.outbox.v1"}, Members: 2},
				{Name: "audit-archiver-consumer", Topics: []string{"audit.user-actions.v1"}, Members: 2, Behaviour: Draining, Lag: 200},
				{Name: "legacy-order-importer", Topics: []string{"orders.created.v0-legacy"}, Members: 2}, // case 8: stops at J-12
			},
		},
		Topics: []videoTopic{
			{TopicSpec: TopicSpec{Name: "orders.created.v1", PerBatch: 3, Partitions: 24, RF: 3, MsgBytes: 900}, Peak: 45},
			{TopicSpec: TopicSpec{Name: "orders.status-changed.v1", PerBatch: 2.4, Partitions: 24, RF: 3, MsgBytes: 400}, Peak: 70,
				// Case 10: after a release, J-5 at 10:00, 1.6 times the traffic, for good.
				Mult: func(v videoCtx, t time.Time) float64 {
					if t.Before(v.at(5, 10, 0)) {
						return 1
					}
					return 1.6
				}},
			{TopicSpec: TopicSpec{Name: "orders.created.dlq", PerBatch: 1, Partitions: 3, RF: 3, MsgBytes: 1200}, Peak: 0.5},
			{TopicSpec: TopicSpec{Name: "payments.authorized.v1", PerBatch: 1, Partitions: 12, RF: 3, MsgBytes: 700}, Peak: videoPaymentsPeak},
			{TopicSpec: TopicSpec{Name: "payments.refunded.v1", PerBatch: 2, Partitions: 6, RF: 3, MsgBytes: 600}, Peak: 6},
			{TopicSpec: TopicSpec{Name: "inventory.stock-levels.v1", PerBatch: 12, Partitions: 12, RF: 3, Compact: true, MsgBytes: 300}, Peak: 20},
			{TopicSpec: TopicSpec{Name: "customers.profiles.v1", PerBatch: 1, Partitions: 12, RF: 3, Compact: true, MsgBytes: 1500}, Peak: 8},
			{TopicSpec: TopicSpec{Name: "shipments.tracking-events.v1", PerBatch: 6, Partitions: 12, RF: 3, MsgBytes: 500}, Peak: 40},
			// Case 3: badly spread, a third of the partitions led by broker 3.
			{TopicSpec: TopicSpec{Name: "web.clickstream.raw.v1", PerBatch: 4.3, Partitions: 48, RF: 3, MsgBytes: 700, Assignment: assign, Leaders: leaders, Weights: weights}, Peak: videoClickstreamMax},
			{TopicSpec: TopicSpec{Name: "notifications.email.outbox.v1", PerBatch: 8, Partitions: 6, RF: 3, MsgBytes: 2 * kb}, Peak: 25},
			// Case 4: a week of retention and a size limit that its pace is about to reach.
			{TopicSpec: TopicSpec{Name: "audit.user-actions.v1", PerBatch: 1, Partitions: 12, RF: 3, MsgBytes: 1500, Retention: 7 * 24 * time.Hour,
				RetentionBytes: 5<<30 + 512<<20, SegmentBytes: 1 << 30, Age: time.Hour}, Peak: 120},
			// Case 8: written, read by nobody since J-12.
			{TopicSpec: TopicSpec{Name: "orders.created.v0-legacy", PerBatch: 2, Partitions: 6, RF: 3, MsgBytes: 800}, Peak: 3},
		},
		Paces: []videoPace{
			// Case 1: its capacity is just under the peak of the evening, so that it falls behind about 20:00 and catches up before 22:00, on
			// every day, the week-end too (its capacity follows the day's production).
			{Group: "payment-processor-consumer", Topic: "payments.authorized.v1", Members: constMembers(3),
				Rate: func(_ videoCtx, t time.Time, _ int) float64 { return 0.86 * videoPaymentsPeak * videoWeekend(t) }},
			// Case 11: four members keep up with a variable lag; from J-3 at 11:00 three members read less than is written.
			{Group: "fraud-scoring-consumer", Topic: "payments.authorized.v1",
				Members: func(v videoCtx, t time.Time) int {
					if t.Before(v.at(3, 11, 0)) {
						return 4
					}
					return 3
				},
				Rate: func(v videoCtx, t time.Time, n int) float64 {
					per := 0.2
					if t.Before(v.at(3, 11, 0)) {
						per = 0.275
					}
					return float64(n) * per * videoPaymentsPeak * (1 + 0.25*hourly("fraud-scoring-consumer", t))
				}},
			// Case 4: from J-6 the archiver reads next to nothing, its lag climbs until it nears the retention of the topic (7 days).
			{Group: "audit-archiver-consumer", Topic: "audit.user-actions.v1", Members: constMembers(2),
				Rate: func(v videoCtx, t time.Time, _ int) float64 {
					if t.Before(v.at(6, 0, 0)) {
						return 2 * 120
					}
					return 1.5
				}},
			// Case 12: from J-6 each member reads less (a heavier enrichment), the lag climbs; five members from J-2 at 16:00 resorb it.
			{Group: "clickstream-enricher-consumer", Topic: "web.clickstream.raw.v1",
				Members: func(v videoCtx, t time.Time) int {
					if t.Before(v.at(2, 16, 0)) {
						return 3
					}
					return 5
				},
				Rate: func(v videoCtx, t time.Time, n int) float64 {
					per := 0.3
					if !t.Before(v.at(6, 6, 0)) {
						per = 0.18
					}
					return float64(n) * per * videoClickstreamMax
				}},
		},
		Events: []videoEvent{
			// Case 2: broker 7 stops at J-9 14:10, partitions are under-replicated, a reassignment at 15:30 puts them back, the broker comes back at J-8.
			evAt(9, 14, 10, func(c *Cluster) { _ = c.StopBroker(7) }),
			evAt(9, 15, 30, func(c *Cluster) { moveOff(c, 7) }),
			evAt(8, 10, 0, func(c *Cluster) { _ = c.StartBroker(7, DirsSame) }),
			// Case 5: the group rebalances in a loop from J-4 to J-3.
			evAt(4, 9, 0, func(c *Cluster) { _ = c.SetRebalanceLoop("shipment-tracker-consumer", 4*time.Minute) }),
			evAt(3, 9, 0, func(c *Cluster) { _ = c.SetRebalanceLoop("shipment-tracker-consumer", 0) }),
			// Cases 11 and 12: the members change in the step of the change of pace.
			evAt(3, 11, 0, func(c *Cluster) { _ = c.SetGroupMembers("fraud-scoring-consumer", 3) }),
			evAt(2, 16, 0, func(c *Cluster) { _ = c.SetGroupMembers("clickstream-enricher-consumer", 5) }),
			// Case 0.57: from 3 hours before the end, the machine 0 of the eta predictor reads half as fast.
			{At: func(v videoCtx) time.Time { return v.end.Add(-3 * time.Hour) },
				Do: func(c *Cluster) { _ = c.SetGroupSlowHost("eta-predictor-consumer", 0, 0.5) }},
			// Case 8.
			evAt(12, 7, 0, func(c *Cluster) { _ = c.SetGroupBehaviour("legacy-order-importer", Stopped) }),
		},
	}
}

// videoMirror is a topic that MirrorMaker 2 copies from par1: the rate of its source, and the same noise.
func videoMirror(name string, parts int, compact bool, peak float64, bytes int64) videoTopic {
	return videoTopic{TopicSpec: TopicSpec{Name: "par1." + name, Partitions: parts, RF: 3, Compact: compact, MsgBytes: bytes}, Peak: peak, Key: name}
}

func videoAms1() videoCluster {
	return videoCluster{
		Spec: Spec{
			Seed:              12,
			Racks:             []string{"ams1-a", "ams1-b"},
			MachinesPerRack:   1,
			BrokersPerMachine: 3,
			Topics:            []TopicSpec{{Name: "__consumer_offsets", Partitions: 12, RF: 3, Compact: true, Internal: true}},
			Groups: []GroupSpec{
				{Name: "dr-order-service-consumer", Topics: []string{"par1.orders.created.v1"}, Members: 4, Behaviour: Stopped}, // stopped by design
				{Name: "mirrormaker2-par1-consumer", Topics: []string{"par1.orders.created.v1", "par1.payments.authorized.v1", "par1.customers.profiles.v1"}, Members: 3},
			},
			// Case 9: the certificate of the brokers ends 9 days and a half after the end of the replay.
			Certs: []CertSpec{{Source: "broker", Target: "kafka-prod-ams1-01.exemple.net:9093", Subject: "CN=kafka-prod-ams1.exemple.net", In: videoReplay + 9*24*time.Hour + certHalfDay}},
		},
		Topics: []videoTopic{
			videoMirror("orders.created.v1", 24, false, 45, 900),
			videoMirror("payments.authorized.v1", 12, false, videoPaymentsPeak, 700),
			videoMirror("customers.profiles.v1", 12, true, 8, 1500),
			{TopicSpec: TopicSpec{Name: "mm2-offset-syncs.par1.internal", Partitions: 1, RF: 3, MsgBytes: 100}, Peak: 4},
			{TopicSpec: TopicSpec{Name: "heartbeats", Partitions: 1, RF: 3, MsgBytes: 60}, Peak: 1, Flat: true},
		},
	}
}

func videoStaging() videoCluster {
	return videoCluster{
		Spec: Spec{
			Seed:              13,
			Racks:             []string{"stg1-a"},
			MachinesPerRack:   1,
			BrokersPerMachine: 3,
			Topics:            []TopicSpec{{Name: "__consumer_offsets", Partitions: 6, RF: 3, Compact: true, Internal: true}},
			Groups: []GroupSpec{
				{Name: "order-service-consumer", Topics: []string{"orders.created.v1"}, Members: 2},
				{Name: "payment-processor-consumer", Topics: []string{"payments.authorized.v1"}, Members: 1},
				{Name: "inventory-sync-consumer", Topics: []string{"inventory.stock-levels.v1"}},
				{Name: "notification-sender-consumer", Topics: []string{"notifications.email.outbox.v1"}, Members: 2},
				{Name: "load-test-consumer", Topics: []string{"orders.created.v1", "payments.authorized.v1"}},
			},
		},
		Topics: []videoTopic{
			{TopicSpec: TopicSpec{Name: "orders.created.v1", Partitions: 6, RF: 3, MsgBytes: 900}, Peak: 4},
			{TopicSpec: TopicSpec{Name: "payments.authorized.v1", Partitions: 3, RF: 3, MsgBytes: 700}, Peak: 3},
			{TopicSpec: TopicSpec{Name: "inventory.stock-levels.v1", Partitions: 3, RF: 3, Compact: true, MsgBytes: 300}, Peak: 1.5},
			{TopicSpec: TopicSpec{Name: "notifications.email.outbox.v1", Partitions: 3, RF: 3, MsgBytes: 2048}, Peak: 2},
		},
		Events: []videoEvent{
			// Case 6: the sender is stopped from J-2.
			evAt(2, 9, 30, func(c *Cluster) { _ = c.SetGroupBehaviour("notification-sender-consumer", Stopped) }),
		},
	}
}

func videoAnalytics() videoCluster {
	return videoCluster{
		Spec: Spec{
			Seed:              14,
			Racks:             []string{"an1-a", "an1-b"},
			MachinesPerRack:   1,
			BrokersPerMachine: 3,
			// Case 4: small disks, which the campaign topic fills from J-6.
			DiskPerBroker: videoAnalyticsDisk,
			Topics:        []TopicSpec{{Name: "__consumer_offsets", Partitions: 12, RF: 3, Compact: true, Internal: true}},
			Groups: []GroupSpec{
				{Name: "spark-sessionizer-consumer", Topics: []string{"web.clickstream.sessionized.v1"}, Members: 4},
				{Name: "bi-hourly-aggregator-consumer", Topics: []string{"metrics.business.hourly.v1"}},
				{Name: "connect-s3-sink-clickstream", Topics: []string{"web.clickstream.sessionized.v1"}, Members: 2},
			},
		},
		Topics: []videoTopic{
			{TopicSpec: TopicSpec{Name: "web.clickstream.sessionized.v1", Partitions: 12, RF: 3, MsgBytes: 2048, Retention: 7 * 24 * time.Hour}, Peak: 1500},
			{TopicSpec: TopicSpec{Name: "metrics.business.hourly.v1", Partitions: 3, RF: 3, MsgBytes: 400}, Peak: 3},
			{TopicSpec: TopicSpec{Name: "crm.accounts.snapshot.v1", Partitions: 3, RF: 3, Compact: true, MsgBytes: 1500}, Peak: 6},
			{TopicSpec: TopicSpec{Name: "marketing.campaign-events.v1", Partitions: 6, RF: 3, MsgBytes: 3072, Retention: 7 * 24 * time.Hour}, Peak: 200,
				// From J-6 the campaigns send more every day: the disks fill.
				Mult: func(v videoCtx, t time.Time) float64 {
					from := v.at(6, 0, 0)
					if t.Before(from) {
						return 1
					}
					return 1 + 2.5*t.Sub(from).Hours()/(6*24)
				}},
		},
		Events: []videoEvent{
			// Case 7: the sink fails at J-1, 3:00; its group stops with it.
			evAt(1, 3, 0, func(c *Cluster) { _ = c.SetGroupBehaviour("connect-s3-sink-clickstream", Stopped) }),
		},
	}
}

const videoAnalyticsDisk = 780 << 30
