package sim

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"sort"
	"strings"
	"time"

	"koncierge/internal/source"
)

// CoupeAfter is the time since the creation at which the preset coupe stops answering.
const CoupeAfter = time.Minute

// Preset returns the Spec of a named cluster:
//   - small: the bench of bench (3 racks, 12 brokers, its topics
//     and groups), seed.sh and traffic.sh frozen into a Spec;
//   - large: 36 brokers, 25,000 topics, 100,000 partitions, 2,000 groups;
//   - dense: 96 brokers (3 racks of 8 machines of 4) and 300 topics, where the
//     map of the web interface turns dense; a machine fails after 2 minutes;
//   - pessimistic: large at its hardest for the collection and the storage;
//   - pessimistic10: a tenth of pessimistic (2,500 topics, 10,000 partitions, 400 groups), the cluster of the long
//     storage pass and of the demo that runs on the history it left;
//   - cycle, cycle-calm: a small cluster (30 topics, 22 groups) whose production has a marked day and night; cycle
//     adds the incidents of the demo of the v25 in the first hours (cycle.go), cycle-calm none: it writes the history;
//   - demo: small with the demo script, its consumers reading a copy of
//     their rack;
//   - agents: small whose agents of metrics are not all well: that of broker 3 and
//     that of the machine kafka-c are silent, broker 2 exports no CPU, the request
//     threads of broker 4 are saturated and a file system of kafka-b is nearly full
//     (for a cluster that declares metrics and hosts with sim: true);
//   - showcase2, showcase3, showcase5: clusters of 2, 3 and 5 racks whose
//     script plays twelve hours of incidents, for a replay of 12h;
//   - mute: small whose broker 7 says nothing to the collection from the fifth second on: the
//     collection shows it stale (the end-to-end tests of the interface);
//   - coupe: small which answers nothing any more from the first minute on: the collection fails on a cluster it
//     had read (the problem collection_failed);
//   - swapped: small whose cluster id changes at the tenth second, as an address that comes to serve another
//     cluster: the collection enters the state of the cluster changed (the problem cluster_changed);
//   - partial: small whose reading of the topology, complete for the first ten seconds, then lacks for good the
//     topics payments, audit-log and hot-events and the half of the partitions of clickstream (16 of 130
//     partitions), as the reading of a broker that lags behind its peers; the other brokers, which know
//     the whole cluster, give the second opinion (Partial): the problem reading_incomplete. The source of this
//     preset is the Partial of the simulator, which opens it (clusters.openSource);
//   - noposition: small and a topic written to (commandes.validees.v3) read by three groups, one of which has members
//     assigned it and never a position (commandes-notifications), another a silent topic and no position either
//     (audit-lecteur), a third commits (commandes-facturation): the problem group_no_position, after the grace of the
//     collector (see nopositionSpec);
//   - timeline: small and a topic of 1,200 partitions (wide.events), whose log holds a
//     fixed number of messages, for the axis of time of the end-to-end tests;
//   - meta: small and three topics of a payments domain (payments.orders of 16 partitions kept three
//     days, payments.orders.retry, and one with a long name), whose journal the end-to-end tests
//     write in advance (web/e2e/seed);
//   - controllers: small whose quorum is three dedicated controllers (ids 3000 to 3002), no
//     broker of the cluster, as on a KRaft cluster that separates the roles;
//   - manual: small and four consumers that assign their partitions themselves, which Kafka sees Empty:
//     ledger-sink commits (active), nightly-export stops after 3 minutes (inactive five minutes later),
//     fraud-feed no longer commits one of its partitions (partial), legacy-loader never committed since
//     Koncierge looks (unknown);
//   - storm: small and two groups that rebalance without end, one that leaves and comes back every 2
//     minutes with rebalances of 48 s (stock-reservations), one of the consumer protocol (KIP-848)
//     whose epoch rises by 2 every minute (fraud-scorer-v2); the others are calm;
//   - rewind: small and two groups whose positions are moved from outside Koncierge: commandes-notifications is
//     put back by 200,000 messages on each of the 6 partitions it reads (20 s after the creation), audit-archivage
//     commits a million messages past the end of its only partition (25 s after); relance, with no member, is for the
//     resets that Koncierge runs;
//   - verdicts: small's topics and eight groups, one for each verdict of a group (stuck and the manual ones
//     need the 5 minutes of the window of the advances; see verdictsSpec);
//   - silent: small and a topic written to for 7 days that stops after exactly 7 days (see silentSpec), for
//     the problem producer_silent on a cluster started 7 days and a few hours in the past (demo);
//   - writes: 12 brokers on three racks, five topics (700 bytes at 4.3 messages a batch, logs of 10 KiB at one, one well grouped, a
//     trickle, one read by a group) and the disk of broker 5 slow for the last 2 h 40 of WritesReplay (see writesSpec);
//   - logs: 12 brokers on three racks, 25 topics of logs of one message a batch (some under 2 messages a second a partition), two
//     well grouped ones, and the answers of broker 7 late by 45 ms for the last 2 h 40 of LogsReplay (see logsSpec);
//   - fleet: small and what the home screen of the fleet shows that is not a problem: a reassignment that does not end
//     under a limit of rate, leaders away from their preferred replica after a restart of a broker, and a group that
//     needs hours to catch up its lag (see fleetSpec);
//   - gestes: small and billing-sink, three members on three machines, that reads orders (24 partitions, one of which, the
//     19th, it no longer commits) and orders.retry, a stopped group behind to run the gestures of a group (orders-archive),
//     and a compacted topic (customers) with a stopped group (customers-sync);
//   - retard: small and the groups that the screens of the lag show (a slope each, a healthy one, a burst of production, a sink of
//     Connect, two Streams groups, a name too long, a group close to its retention, states of Kafka that are not Stable; see retardSpec);
//   - racine: small, topics of factor 2 and 3 read by groups that lag, and the loss of the rack dc-b at 60 s (see racineSpec): the root
//     rack_lost and what coincides with it (the alerts that D3b groups under their root);
//   - place: small on nine racks of one broker, one of them empty and another with a long name (place.go);
//   - place12: small on three machines of 12 brokers each (place.go);
//   - wide: 2,000 topics and three groups, one of which reads them all;
//   - replicas-isr, replicas-crowd: the copies that one broker takes from another stall, among 12 brokers with an empty one, or
//     36 brokers of about 3,000 replicas each (see replicas.go);
//   - stuck: the cluster of rolling where broker 3 stops and does not come back, then broker 7 (see stuckSpec);
//   - climb, climbed, climb96: climbs from 3.9 to 4.0 as the screen Versions reads them, with
//     the fixes said by the agents and the metadata still in 3.9 (climb.go);
//   - upgrade: a rolling and the climb of the software from 3.9 to 4.0 broker by broker (see upgradeSpec): the twelfth is forgotten
//     in 3.9, the mix does not end; the topic ledger has a minimum equal to its factor;
//   - streams: small and three Kafka Streams applications (orders-enricher, certain, of two
//     sub-topologies and three stores; fraud-scoring-stream, certain, of one store;
//     legacy-billing-sync, emptied, known by its changelog only), and a group
//     (orders-enricher-canary) that reads the repartition of the first;
//   - streams33: twelve topics replayed over eight days for the screens of Kafka Streams of v33 (streams33_spec.go);
//   - split31: small and the topics of the distribution and of the number of partitions (lot C3a of v31): one for each verdict, a heavy
//     partition, a concentrated topic, a rule of the racks broken, compacted and co-partitioned topics, 400 partitions, a refused group (see split31Spec).
//   - topics32: small and the topics of the largest timestamp (lot C3b of v32): messages dated in the future, a compacted topic, topics
//     silent for months, an empty one, a limit of advance already set, a topic that the account may not describe (see topics32Spec).
//   - topologie: small and the screens of the topology of the consumers (lot B3 of v31): five subnets, an IPv6 address, an address of
//     37 members, a group of 12 members for 6 partitions, a leader that takes 14 s, a group that commits at every message, a broker that leads
//     9 partitions of __consumer_offsets, a group of the consumer protocol, a Streams and a share one, a rebalance timeout of 30 min, a long
//     name, a broker set aside (see topologieSpec);
//   - suite: small and the sequel of the topology of the consumers (lot B3b of v32), replayed over 24 hours: nine groups that lose their
//     coordinator with broker 3 (the partition of __consumer_offsets they designate has one copy), a static member gone from a group whose
//     session lasts 30 minutes, positions that expire or are deleted, a group that commits every four minutes, the assignor range with
//     seven rebalances a day (see suiteSpec);
//   - jbod: six brokers on three racks with two log directories each and their runs told as facts: the broker 2 restarts five
//     times (stopped, then killed, in turn), the 4 leaves cleanly and stays away, the 5 is killed and returns with its second
//     directory gone, the 3 and the 6 have their two directories on one disk (see jbodSpec);
//   - drift: small whose brokers differ (see driftSpec): one keeps its logs 3 days, another runs 16 I/O threads, a third announces
//     a listener more (EXTERNAL);
//   - topics30: small and the topics of the retention and configuration screens (lot C2 of v30), one for each verdict of the
//     effective retention (size, time, size_soon, not_yet, unlimited, compacted), one of 96 partitions, one without message,
//     the technical topics (Streams, Connect, MirrorMaker 2, others) and the long names (see topics30Spec).
//   - certificates: small whose accounts are named by their certificate (SecuritySpec.Certificates), as video-prod-ams1 is.
//
// Every preset but wide has an authorizer, with the ACLs, the SCRAM accounts and
// the quotas that its topology suggests; large keeps its super.users and
// allow.everyone.if.no.acl.found out of the broker configurations, as real
// brokers do, the others show them.
//   - sante: a day of the health of twelve brokers: one that writes far more, one restarted, a disk that passes 85 %, a
//     silent agent and a broker gone (see santeSpec);
func Preset(name string) (Spec, error) {
	if spec, ok := scaleSpec(name); ok {
		return spec, nil
	}
	spec, err := presetSpec(name)
	if err != nil {
		return Spec{}, err
	}
	if name != "wide" {
		// The clusters of the video hide super.users and the default of the ACLs, as real brokers do: the demonstration declares them.
		spec.Security = &SecuritySpec{ShowSettings: name != "large" && !strings.HasPrefix(name, "video-"), Certificates: name == "certificates" || name == VideoAms1}
	}
	return spec, nil
}

func presetSpec(name string) (Spec, error) {
	if build, ok := videoPresets[name]; ok {
		s := build()
		s.ResolveRetention = true // the clusters of the demo answer as a real one
		return s, nil
	}
	switch name {
	case "place":
		return placeSpec(), nil
	case "place12":
		return place12Spec(), nil
	case "wide":
		s := wideSpec()
		s.ResolveRetention = true
		return s, nil
	case "crowd":
		s := crowdSpec()
		s.ResolveRetention = true
		return s, nil
	case "replicas-isr":
		return replicasISRSpec(), nil
	case "replicas-crowd":
		return replicasCrowdSpec(), nil
	case "showcase2":
		return showcase2(), nil
	case "showcase3":
		return showcase3(), nil
	case "showcase5":
		return showcase5(), nil
	case "small":
		return smallSpec(), nil
	case "large":
		return largeSpec(), nil
	case "dense":
		s := denseSpec()
		s.ResolveRetention = true
		return s, nil
	case "pessimistic":
		return pessimisticSpec(), nil
	case "pessimistic10":
		return Scaled(pessimisticSpec(), 10)
	case "demo":
		s := smallSpec()
		s.Script = demoScript()
		// The demo shows the copy a consumer reads in its rack.
		s.ReplicaSelector = source.RackAwareSelector
		return s, nil
	case "cleanup":
		return cleanupSpec(), nil
	case "cleanup-acl":
		return cleanupACLSpec(), nil
	case "checks":
		// small, plus what the checks of the configuration find: a family of six topics where one keeps a day instead of
		// a week, and a broker that keeps its logs 3 days instead of 7 like its peers.
		s := smallSpec()
		for i, name := range []string{"a", "b", "c", "d", "e", "f"} {
			ts := TopicSpec{Name: "metrics.eu." + name, Partitions: 2, RF: 3, Messages: 20, Retention: 7 * 24 * time.Hour}
			if i == 5 {
				ts.Retention = 24 * time.Hour
			}
			s.Topics = append(s.Topics, ts)
		}
		s.BrokerOverrides = map[int32]map[string]string{7: {"log.retention.hours": "72"}}
		s.ResolveRetention = true
		return s, nil
	case "drift":
		return driftSpec(), nil
	case "rolling":
		return rollingSpec(), nil
	case "stuck":
		return stuckSpec(), nil
	case "climb":
		return climbSpec(), nil
	case "climbed":
		return climbedSpec(), nil
	case "climb96":
		return climb96Spec(), nil
	case "upgrade":
		return upgradeSpec(), nil
	case "upgradepast":
		// The same climb as upgrade, an hour after the start, a broker every 100 minutes, each stopped for 30.
		return upgradeSpecAt(time.Hour, 30*time.Minute, 100*time.Minute), nil
	case "streams":
		return streamsSpec(), nil
	case "streams33":
		return streams33Spec(), nil
	case "topics30":
		return topics30Spec(), nil
	case "split31":
		return split31Spec(), nil
	case "topics32":
		return topics32Spec(), nil
	case "fleet":
		return fleetSpec(), nil
	case "manual":
		return manualSpec(), nil
	case "storm":
		return stormSpec(), nil
	case "timeline":
		s := smallSpec()
		s.Topics = append(s.Topics, TopicSpec{Name: TimelineTopic, Partitions: 1200, RF: 3, Messages: 12_000_000, MsgBytes: 100})
		return s, nil
	case "meta":
		return metaSpec(), nil
	case "rewind":
		return rewindSpec(), nil
	case "verdicts":
		return verdictsSpec(), nil
	case "gestes":
		return gestesSpec(), nil
	case "silent":
		return silentSpec(), nil
	case "writes":
		return writesSpec(), nil
	case "logs":
		return logsSpec(), nil
	case "retard":
		return retardSpec(), nil
	case "retention":
		return retentionSpec(), nil
	case "controllers":
		return controllersSpec(), nil
	case "controllers-down":
		return controllersDownSpec(3002), nil
	case "controllers-down2":
		return controllersDownSpec(3001, 3002), nil
	case "kafka4":
		return kafka4Spec(), nil
	case "convergence":
		return convergenceSpec(), nil
	case "cycle":
		return cycleSpec(true), nil
	case "cycle-calm":
		return cycleSpec(false), nil
	case "fenced":
		return fencedSpec(), nil
	case "restarts":
		return restartsSpec(), nil
	case "sante":
		return santeSpec(), nil
	case "jbod":
		return jbodSpec(), nil
	case "agents":
		s := smallSpec()
		s.Agents = AgentsSpec{SilentBrokers: []int32{3}, SilentHosts: []string{"kafka-c"}, NoCPU: []int32{2}, Saturated: []int32{4}, FullHosts: []string{"kafka-b"}, IPReplication: []int32{3}}
		return s, nil
	case "thresholds":
		// agents with the three shipped thresholds in trouble: failures on 2 (all the production, a quarter of it) and 6, the
		// descriptors of 5 and 9, and brokers 7 and 8 without totals.
		s := smallSpec()
		s.Agents = AgentsSpec{SilentBrokers: []int32{3}, SilentHosts: []string{"kafka-c"}, NoCPU: []int32{2}, Saturated: []int32{4}, FullHosts: []string{"kafka-b"},
			Failing: []int32{2, 6}, FDFull: []int32{5, 9}, NoTotals: []int32{7, 8}}
		return s, nil
	case "mute":
		s := smallSpec()
		s.Script = Script{{5 * time.Second, func(c *Cluster) { _ = c.Mute(7) }}}
		return s, nil
	case "coupe":
		s := smallSpec()
		s.Script = Script{{CoupeAfter, func(c *Cluster) { c.Cut() }}}
		return s, nil
	case "swapped":
		s := smallSpec()
		s.Script = Script{{10 * time.Second, func(c *Cluster) { c.ChangeID() }}}
		return s, nil
	case "certificates":
		return smallSpec(), nil // the accounts and the listeners are those of the certificates (SecuritySpec.Certificates)
	case "partial":
		return smallSpec(), nil // the cut is that of the source (Partial), not of the cluster
	case "refuse":
		return smallSpec(), nil // the account lacks Describe on the groups: the source (Restricted) says it, the cluster is the small one
	case "noposition":
		return nopositionSpec(), nil
	case "topologie":
		return topologieSpec(), nil
	case "suite":
		return suiteSpec(), nil
	case "racine":
		return racineSpec(), nil
	case "clients":
		return clientsSpec(), nil
	case "clients-end":
		return clientsEndSpec(), nil
	}
	return Spec{}, fmt.Errorf("sim: unknown preset %q (small, large, dense, cleanup-acl, drift, rolling, stuck, upgrade, climb, climbed, climb96, pessimistic, pessimistic10, cycle, cycle-calm, demo, agents, thresholds, mute, coupe, swapped, partial, noposition, refuse, certificates, topologie, suite, racine, clients, clients-end, fleet, gestes, timeline, meta, controllers, controllers-down, controllers-down2, kafka4, convergence, fenced, streams, topics30, split31, topics32, manual, storm, rewind, verdicts, silent, writes, logs, retention, retard, showcase2, showcase3, showcase5, wide, streams33, video-prod-par1, video-prod-par1-moving, video-prod-par1-throttled, video-prod-ams1, video-staging, video-analytics)", name)
}

// streamsSpec is small and the applications of Kafka Streams of the screen Streams: the groups
// carry the assignor stream, their internal topics are named after their application.id, and
// nobody marks them internal.
func streamsSpec() Spec {
	const repartition = "orders-enricher-KSTREAM-AGGREGATE-0000000004-repartition"
	s := smallSpec()
	s.Topics = append(s.Topics,
		TopicSpec{Name: "orders.v2.events", Partitions: 12, RF: 3, RateMsgsPerSec: 40},
		TopicSpec{Name: "payments.card-auth", Partitions: 12, RF: 3, RateMsgsPerSec: 30},
		TopicSpec{Name: "customers.v1.profiles", Partitions: 6, RF: 3, Compact: true, Messages: 600},
		TopicSpec{Name: "orders.v2.enriched", Partitions: 12, RF: 3, RateMsgsPerSec: 40},
		TopicSpec{Name: "fraud.scores", Partitions: 6, RF: 3, RateMsgsPerSec: 10},
		TopicSpec{Name: "billing.invoices.v1", Partitions: 12, RF: 3, Messages: 5000},
		TopicSpec{Name: repartition, Partitions: 12, RF: 3, RateMsgsPerSec: 20},
		TopicSpec{Name: "orders-enricher-orders-store-changelog", Partitions: 12, RF: 3, Compact: true, RateMsgsPerSec: 10},
		TopicSpec{Name: "orders-enricher-orders-dedup-store-changelog", Partitions: 12, RF: 3, Compact: true, RateMsgsPerSec: 10},
		TopicSpec{Name: "orders-enricher-orders-by-customer-store-changelog", Partitions: 12, RF: 3, Compact: true, RateMsgsPerSec: 10},
		TopicSpec{Name: "fraud-scoring-stream-scores-store-changelog", Partitions: 6, RF: 3, Compact: true, RateMsgsPerSec: 5},
		TopicSpec{Name: "legacy-billing-sync-invoice-state-store-changelog", Partitions: 12, RF: 3, Compact: true, Messages: 5000})
	s.Groups = append(s.Groups,
		GroupSpec{Name: "orders-enricher", Protocol: "stream", Members: 3, Behaviour: Lagging, Lag: 40,
			Topics: []string{"orders.v2.events", "payments.card-auth", "customers.v1.profiles", repartition}},
		GroupSpec{Name: "fraud-scoring-stream", Protocol: "stream", Members: 2, Behaviour: Growing, RateMsgsPerSec: 8, Lag: 200,
			Topics: []string{"payments.card-auth", "customers.v1.profiles"}},
		GroupSpec{Name: "legacy-billing-sync", Behaviour: Stopped, Lag: 300, Topics: []string{"billing.invoices.v1"}},
		GroupSpec{Name: "orders-enricher-canary", Topics: []string{repartition}})
	return s
}

// MetaLongTopic is the topic of the preset meta whose name is as long as a real one can be.
const MetaLongTopic = "logistics.parcel-tracking-events-enriched-with-carrier-and-customs-status.v3"

// metaSpec is small and the topics of the journal of the metadata (web/e2e/seed): payments.orders,
// whose partition 3 is replicated on broker 7, has 16 partitions placed on the three racks.
func metaSpec() Spec {
	s := smallSpec()
	assignment := make([][]int32, 16)
	for i := range assignment {
		assignment[i] = []int32{int32(1 + i%4), int32(5 + (i+3)%4), int32(9 + (i+2)%4)}
	}
	s.Topics = append(s.Topics,
		TopicSpec{Name: "payments.orders", Assignment: assignment, Retention: 72 * time.Hour, Messages: 1200},
		TopicSpec{Name: "payments.orders.retry", Partitions: 3, RF: 3, Messages: 20},
		TopicSpec{Name: MetaLongTopic, Partitions: 3, RF: 3, Messages: 300})
	return s
}

// TimelineTopic is the topic of 1,200 partitions of the preset timeline.
const TimelineTopic = "wide.events"

// WideTopics is the number of topics of the preset wide.
const WideTopics = 2000

// wideSpec is a cluster of many topics read by few groups, as some fleets
// have: ingest reads every topic, archive stopped behind on all of them, and
// audit reads the first half of them more slowly than they are produced.
func wideSpec() Spec {
	families := []string{"ingest.orders", "ingest.events", "ingest.audit", "ingest.metrics"}
	counts := []int{1, 2, 3, 6}
	topics := make([]TopicSpec, WideTopics)
	names := make([]string, WideTopics)
	for i := range topics {
		names[i] = fmt.Sprintf("%s.%04d", families[i%len(families)], i)
		topics[i] = TopicSpec{Name: names[i], Partitions: counts[i%len(counts)], RateMsgsPerSec: float64(1 + i%7)}
	}
	return Spec{
		Seed:   4,
		Topics: topics,
		Groups: []GroupSpec{
			{Name: "ingest", Topics: names, Members: 3},
			{Name: "archive", Topics: names, Behaviour: Stopped},
			{Name: "audit", Topics: names[:WideTopics/2], Members: 2, Behaviour: Growing},
		},
	}
}

func smallSpec() Spec {
	return Spec{
		Seed: 1,
		Topics: []TopicSpec{
			{Name: "__consumer_offsets", Partitions: 50, RF: 3, Compact: true, Internal: true},
			{Name: "__transaction_state", Partitions: 50, RF: 3, Compact: true, Internal: true},
			{Name: "orders", Partitions: 6, RF: 3, Messages: 3000},
			{Name: "clickstream", Partitions: 12, RF: 3, RateMsgsPerSec: 60},
			{Name: "payments", Partitions: 3, RF: 3, Messages: 600},
			{Name: "audit-log", Partitions: 4, RF: 3, Compact: true, Messages: 40},
			{Name: "legacy-events", Assignment: [][]int32{{1}, {1}}, MinISR: 1, Messages: 2},
			{Name: "hot-events", Assignment: [][]int32{{1, 2, 3}, {2, 3, 1}, {3, 1, 2}}, Messages: 120},
		},
		Groups: []GroupSpec{
			{Name: "billing", Topics: []string{"orders"}, Members: 2},
			{Name: "analytics", Topics: []string{"orders"}, Behaviour: Stopped, Lag: 333},
			{Name: "clickstream-agg", Topics: []string{"clickstream"}, Behaviour: Growing, RateMsgsPerSec: 30, Lag: 500},
			{Name: "payments-svc", Topics: []string{"payments"}},
		},
	}
}

func largeSpec() Spec {
	return Spec{
		Seed:            2,
		MachinesPerRack: 3,
		Generate:        &Generator{TopicCount: 25_000, GroupCount: 2_000, RateMsgsPerSec: 40_000},
	}
}

// denseSpec is large on 8 machines a rack, with a few hundred topics: the size
// at which the map of the interface shows a cell a broker. One machine fails
// after 2 minutes and returns after 7, as in demo.
func denseSpec() Spec {
	return Spec{
		Seed:            6,
		MachinesPerRack: 8,
		Generate:        &Generator{TopicCount: 300, GroupCount: 60, RateMsgsPerSec: 4_000},
		Script: Script{
			{2 * time.Minute, func(c *Cluster) { c.MachineDown("kafka-b3") }},
			{7 * time.Minute, func(c *Cluster) { c.MachineUp("kafka-b3") }},
		},
	}
}

// pessimisticSpec is large with more groups, topics of 1,200 partitions,
// bursts, irregular commits, short-lived topics, and a production that no real
// cluster reaches, 2,000 msgs/s on every partition: 200 million msgs/s in all.
// It bounds what a real traffic can cost, whatever it looks like: a block
// holds differences, 3 bytes each at this rate, 1.4 on large.
func pessimisticSpec() Spec {
	return Spec{
		Seed:            3,
		MachinesPerRack: 3,
		Swing:           0.9,
		Script:          churnScript(26 * 24 * time.Hour), // longer than the longest pass (22 days then 72 h): the churn of a day is the same on every day compared
		Generate: &Generator{
			TopicCount: 25_000, GroupCount: 4_000, RateMsgsPerSec: 40_000, MinPartitionRate: 2_000,
			Partitions:  append(slices.Clone(defaultShares), Share{1200, 0.0004}),
			CommitEvery: []time.Duration{0, 5 * time.Second, 30 * time.Second, time.Minute, 5 * time.Minute},
		},
	}
}

// Scaled gives spec with its generated cluster divided by n: its topics, its groups and its total rate. A preset
// that is not generated has no size to divide. The load pass and the preset pessimistic10 build their cluster by
// it, so that a server may run on the history the pass left.
func Scaled(spec Spec, n int) (Spec, error) {
	if n <= 1 {
		return spec, nil
	}
	if spec.Generate == nil {
		return Spec{}, fmt.Errorf("sim: a preset that is not generated cannot be scaled")
	}
	g := *spec.Generate
	g.TopicCount, g.GroupCount, g.RateMsgsPerSec = g.TopicCount/n, g.GroupCount/n, g.RateMsgsPerSec/float64(n)
	spec.Generate = &g
	return spec, nil
}

// churnScript creates a topic every 10 minutes, deleted an hour later.
func churnScript(span time.Duration) Script {
	const every, life = 10 * time.Minute, time.Hour
	var s Script
	for at, i := every, 0; at < span; at, i = at+every, i+1 {
		name := fmt.Sprintf("tmp.churn.%05d", i)
		s = append(s,
			Step{at, func(c *Cluster) { c.CreateTopic(TopicSpec{Name: name, Partitions: 3, RateMsgsPerSec: 30}) }},
			Step{at + life, func(c *Cluster) { c.DeleteTopic(name) }})
	}
	return s
}

// cleanupSpec is the demo plus the topics and the groups that no longer serve (the cleanup screen): a topic never
// written, one emptied by its retention (written, then stopped, and a retention of a minute erases what is left), one
// that stopped being written and is still read by a stopped group, one that stopped and nobody reads, and that group,
// without member. The three that stop do so at the first minute; the last two keep their messages for 90 days, so that
// they are idle after 30 days and have no reader before.
func cleanupSpec() Spec {
	s := smallSpec()
	s.Topics = append(s.Topics,
		TopicSpec{Name: "pricing.promo-campaigns-2027", Partitions: 3, RF: 3},
		TopicSpec{Name: "reports.quarterly-2025q3", Partitions: 3, RF: 3, Messages: 400, RateMsgsPerSec: 5, Retention: time.Minute},
		TopicSpec{Name: "inventory.stock-adjustments", Partitions: 3, RF: 3, Messages: 800, RateMsgsPerSec: 5, Retention: 90 * 24 * time.Hour},
		TopicSpec{Name: "geo.vehicle-positions", Partitions: 6, RF: 3, Messages: 1200, RateMsgsPerSec: 10, Retention: 90 * 24 * time.Hour})
	s.Groups = append(s.Groups, GroupSpec{Name: "stock-reconciler", Topics: []string{"inventory.stock-adjustments"}, Behaviour: Stopped, Lag: 12})
	s.Script = append(demoScript(), Step{time.Minute, func(c *Cluster) {
		for _, name := range []string{"inventory.stock-adjustments", "geo.vehicle-positions", "reports.quarterly-2025q3"} {
			c.SetTopicRate(name, 0)
		}
	}})
	s.ReplicaSelector = source.RackAwareSelector
	return s
}

// CleanupDeletedTopic is the topic that cleanup-acl deletes on the second day. It is alone in its family: once it is
// gone, its ACLs cover no topic.
const CleanupDeletedTopic = "marketing.loyalty-export"

// cleanupACLSpec is cleanup with an authorizer, and the ACLs that a deleted topic leaves behind.
func cleanupACLSpec() Spec {
	s := cleanupSpec()
	s.Security = &SecuritySpec{}
	s.Topics = append(s.Topics, TopicSpec{Name: CleanupDeletedTopic, Partitions: 3, RF: 3})
	s.Script = append(s.Script, Step{48 * time.Hour, func(c *Cluster) { _ = c.DeleteTopic(CleanupDeletedTopic) }})
	return s
}

// demoScript plays the incidents of the demo over twelve minutes.
func demoScript() Script {
	return Script{
		{2 * time.Minute, func(c *Cluster) { c.MachineDown("kafka-b") }},
		{7 * time.Minute, func(c *Cluster) { c.MachineUp("kafka-b") }},
		{10 * time.Minute, func(c *Cluster) {
			c.Reassign("legacy-events", 0, []int32{1, 5, 9})
			c.Reassign("legacy-events", 1, []int32{1, 6, 10})
		}},
		{12 * time.Minute, func(c *Cluster) { c.SetGroupBehaviour("analytics", CaughtUp) }},
	}
}

// defaultShares has a mean of 4 partitions per topic.
var defaultShares = []Share{{1, 0.30}, {2, 0.22}, {3, 0.19}, {4, 0.07}, {6, 0.13}, {12, 0.06}, {24, 0.022}, {48, 0.008}}

// The families of generated topics: 8 domains × 5 entities, 40 dotted
// prefixes of skewed sizes.
var (
	familyDomains  = []string{"sales", "billing", "logistics", "fraud", "iot", "web", "mobile", "hr"}
	familyEntities = []string{"orders", "events", "audit", "metrics", "sync"}
	familyRegions  = []string{"eu", "us", "ap"}
	familySizes    = []int64{256, 512, 1024, 2048}
	familyAges     = []time.Duration{24 * time.Hour, 72 * time.Hour, 168 * time.Hour, 720 * time.Hour}
	// familyRetentions: zero keeps the cluster's default of 7 days.
	familyRetentions = []time.Duration{0, 0, 24 * time.Hour, 72 * time.Hour}
)

// generateTopics draws g.TopicCount topics, sorted by name so that a family
// is contiguous. Partition counts follow the shares exactly, whatever the
// seed, and the production is skewed: few topics carry most of it.
func generateTopics(r *rand.Rand, g Generator) []TopicSpec {
	shares := g.Partitions
	if len(shares) == 0 {
		shares = defaultShares
	}
	counts := partitionCounts(r, g.TopicCount, shares)
	var families []string
	var cumulative []float64
	sum := 0.0
	domains := g.Domains
	if len(domains) == 0 {
		domains = familyDomains
	}
	for _, d := range domains {
		for _, e := range familyEntities {
			sum += 1 / math.Sqrt(float64(len(families)+1))
			families = append(families, d+"."+e)
			cumulative = append(cumulative, sum)
		}
	}
	out := make([]TopicSpec, g.TopicCount)
	total := 0.0
	for i := range out {
		f, _ := slices.BinarySearch(cumulative, r.Float64()*sum)
		weight := min(math.Pow(1-r.Float64(), -1/1.3), 2000) * float64(counts[i])
		total += weight
		out[i] = TopicSpec{
			Name:           fmt.Sprintf("%s.%s.%05d", families[f], familyRegions[r.IntN(len(familyRegions))], i),
			Partitions:     counts[i],
			RF:             defaultRF,
			RateMsgsPerSec: weight,
			MsgBytes:       familySizes[r.IntN(len(familySizes))],
			Age:            familyAges[r.IntN(len(familyAges))],
			Retention:      familyRetentions[r.IntN(len(familyRetentions))],
			Compact:        r.IntN(20) == 0,
		}
	}
	for i := range out {
		out[i].RateMsgsPerSec = out[i].RateMsgsPerSec*g.RateMsgsPerSec/total + g.MinPartitionRate*float64(out[i].Partitions)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// partitionCounts gives n topics their partition counts, in random order.
func partitionCounts(r *rand.Rand, n int, shares []Share) []int {
	sum := 0.0
	for _, s := range shares {
		sum += s.Weight
	}
	out := make([]int, 0, n)
	for _, s := range shares {
		k := int(math.Round(float64(n) * s.Weight / sum))
		for i := 0; i < k && len(out) < n; i++ {
			out = append(out, s.Partitions)
		}
	}
	for len(out) < n {
		out = append(out, shares[0].Partitions)
	}
	r.Shuffle(n, func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}

// generateGroups draws g.GroupCount groups, each reading a run of topics of
// one family: most are caught up, some behind, a few stopped; many topics
// keep no reader.
// troubledDomains gives the share of groups in difficulty by domain, the
// others having almost none: trouble clusters around a team on a real cluster,
// it does not touch a little of everyone.
var troubledDomains = map[string]float64{"iot": 0.45, "mobile": 0.12}

func generateGroups(r *rand.Rand, g Generator, topics []TopicSpec) []GroupSpec {
	if len(topics) == 0 {
		return nil
	}
	out := make([]GroupSpec, g.GroupCount)
	for i := range out {
		first := r.IntN(len(topics))
		fam := family(topics[first].Name)
		gs := GroupSpec{Name: fmt.Sprintf("%s-app-%04d", fam, i), Members: 1 + r.IntN(6)}
		rate := 0.0
		for j := first; j < min(first+1+r.IntN(24), len(topics)) && family(topics[j].Name) == fam; j++ {
			gs.Topics = append(gs.Topics, topics[j].Name)
			rate += topics[j].RateMsgsPerSec
		}
		risk := 0.01
		if v, ok := troubledDomains[strings.SplitN(fam, ".", 2)[0]]; ok {
			risk = v
		}
		switch d := r.Float64(); {
		case d >= risk:
			gs.Behaviour = CaughtUp
		case d < 0.4*risk:
			gs.Behaviour = Lagging
		case d < 0.8*risk:
			gs.Behaviour, gs.RateMsgsPerSec = Growing, 0.7*rate
		default:
			gs.Behaviour = Stopped
		}
		if len(g.CommitEvery) > 0 {
			gs.CommitEvery = g.CommitEvery[r.IntN(len(g.CommitEvery))]
		}
		out[i] = gs
	}
	return out
}

// family is the dotted prefix of a generated topic: domain.entity.
func family(name string) string {
	return strings.Join(strings.SplitN(name, ".", 3)[:2], ".")
}

// kafka4Spec is small as a cluster of Kafka 4.x shows it in the v17: each part of the version
// fills its own function, in its own file, and nothing else of the preset.
func kafka4Spec() Spec {
	s := smallSpec()
	kafka4Groups(&s)
	kafka4Cluster(&s)
	kafka4Certs(&s)
	kafka4Rules(&s)
	kafka4OutsideACLs(&s)
	return s
}
