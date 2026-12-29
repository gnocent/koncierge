package sim

import (
	"fmt"
	"slices"
	"time"

	"koncierge/internal/kafkaclient"
)

// Behaviour is how a consumer group follows its topics.
type Behaviour string

const (
	// CaughtUp commits within a couple of seconds of the end.
	CaughtUp Behaviour = "caught_up"
	// Lagging stays a constant number of messages behind the end.
	Lagging Behaviour = "lagging"
	// Growing consumes slower than the production: its lag grows.
	Growing Behaviour = "growing"
	// Stopped has no member and its commits are frozen.
	Stopped Behaviour = "stopped"
	// Draining consumes faster than the production from a lag at the start, and ends up to date: its
	// lag shrinks (twice the production by default, RateMsgsPerSec otherwise).
	Draining Behaviour = "draining"
)

func (b Behaviour) valid() bool {
	switch b {
	case CaughtUp, Lagging, Growing, Draining, Stopped, Stuck, NoPosition:
		return true
	}
	return false
}

// Spec describes a cluster. Its zero values give the reference architecture:
// three racks of one machine of four brokers.
type Spec struct {
	// DirsByBroker puts the log directory of each broker on the mount its agent reports, /data/broker-N.
	DirsByBroker      bool
	Seed              int64
	Racks             []string // default dc-a, dc-b, dc-c
	MachinesPerRack   int      // default 1
	BrokersPerMachine int      // default 4
	DiskPerBroker     int64    // bytes, default 2 TiB
	Topics            []TopicSpec
	Groups            []GroupSpec
	// RefusedGroups are the groups that the account of Koncierge may not describe nor read the positions of
	// (GROUP_AUTHORIZATION_FAILED), whatever the others: the reading says so, as a real cluster does.
	RefusedGroups []string
	Generate      *Generator // adds generated topics and groups
	// Releases gives the line of the software of the brokers that do not run the default one (releases.go).
	Releases map[int32]string
	Script   Script
	Swing    float64 // share of its mean a production rate swings by, under 1; default 5 %
	// SecondLogDir gives each broker a second log directory, which half of its replicas live in and which
	// SetLogDirOffline can fail (logdir.go); false keeps the single directory of the reference architecture.
	SecondLogDir bool
	// Runs makes the cluster tell the runs of its brokers as facts (registrations, shutdowns asked, isolements,
	// BrokerRunner) and the last fetch of the brokers that left: the clusters whose brokers are stopped and started
	// by StopBroker, KillBroker and StartBroker (runs.go). Without it the cluster tells nothing of them.
	Runs bool
	// SharedDisk lists the brokers whose two log directories sit on one disk (same total and free space), with
	// SecondLogDir.
	SharedDisk []int32
	// SmallSecondDir makes the second log directory of every broker 90 % of the first, with SecondLogDir (two disks
	// that are not of one size); only the preset jbod sets it.
	SmallSecondDir bool
	// ReplicaSelector is the replica.selector.class of every broker; empty
	// keeps Kafka's default, every consumer reading the leader.
	ReplicaSelector string
	// BrokerConfig sets keys of the configuration of every broker, over the defaults (the preset rolling turns the
	// automatic rebalance of the leaders off).
	BrokerConfig map[string]string
	// BrokerOverrides sets keys of the configuration of single brokers, by broker id, over BrokerConfig: a broker that
	// differs from its peers.
	BrokerOverrides map[int32]map[string]string
	// ResolveRetention makes the reading give the retention in force of every topic (source.Topic.RetentionRead), as a real
	// cluster does; by default only the topics that the future-timestamp diagnosis needs have it.
	ResolveRetention bool
	// Security gives the cluster an authorizer with its ACLs, SCRAM accounts and
	// quotas; nil leaves it without one.
	Security *SecuritySpec
	// Agents shapes the agents of metrics the cluster answers for; the zero value gives
	// agents that all answer.
	Agents AgentsSpec
	// Controllers, when given, are the ids of dedicated KRaft controllers: they alone vote in
	// the quorum, never answer a metadata request, and are always up (controllers.go).
	Controllers []int32
	// Certs are the certificates that the cluster is known by, with their ends relative to its creation
	// (certs.go); none is the common case.
	Certs []CertSpec
	// Features are the finalized features the cluster announces, as a Kafka 4.x does (nil: none, as
	// before the version of its brokers can tell). Pinned fixes the state of partitions, ELR included.
	// See kafka4.go.
	Features *kafkaclient.Features
	Pinned   []PinnedPartition
}

// TopicSpec describes a topic.
type TopicSpec struct {
	Name           string
	Partitions     int
	RF             int           // default 3
	MinISR         int32         // set on the topic when positive; default 2, the cluster's
	RateMsgsPerSec float64       // production over all the partitions, created ones get more
	MsgBytes       int64         // default 512
	Retention      time.Duration // set on the topic when positive; default 7 days
	Compact        bool          // cleanup.policy=compact: nothing is deleted
	// RetentionBytes is retention.bytes of the topic (a limit by partition), SegmentBytes its segment.bytes;
	// both set on the topic when positive. The start of the log follows the size too: see sizeCut.
	RetentionBytes int64
	SegmentBytes   int64
	Messages       int64         // already in the log at creation, spread evenly
	Age            time.Duration // since creation; default 24 h in a Spec, 0 in CreateTopic
	Internal       bool
	// Undescribable is a topic that the account of Koncierge may no longer describe: the topology shows it marked (source.Topic.Undescribable)
	// and without partitions, and Topic() answers kerr.TopicAuthorizationFailed, as Kafka does.
	Undescribable bool
	Config        map[string]string
	Assignment    [][]int32 // replicas by partition, instead of Partitions, RF and the rack-aware placement
	// Weights are the relative loads of the partitions, by partition: the production rate and the messages already in the log
	// are shared out by them (default: about the same, each within 20 % of the mean). Their number is that of the partitions.
	Weights []float64
	// Leaders names the leader of partitions that are not led by their first replica, by partition number: a replica of the
	// partition that is up (the others keep their first replica as leader).
	Leaders map[int]int32
	// Even gives every partition the same share of the rate (default: shares between 0.8 and 1.2 of the mean, drawn).
	Even bool
	// Producers is the number of idempotent producers writing to it while it
	// has a rate; default one, and one more per four partitions, up to six.
	// The topics of a family share theirs: a service writes to several.
	Producers int
	// Burst makes the production come in bursts instead of a smooth rate (burst.go).
	Burst *Burst
	// Newest shapes the largest timestamp of partitions, by partition number (newest.go).
	Newest map[int]NewestShape
	// Batches shapes the batches of partitions, by partition number (batches.go).
	Batches map[int]BatchShape
	// PerBatch is the mean number of messages of a batch of the topic (0: defaultPerBatch); a partition with a BatchShape follows it.
	// SetPerBatch changes it. The same number tells the batches that are read (BatchesOf) and the counters of the agents.
	PerBatch float64
}

// GroupSpec describes a consumer group.
type GroupSpec struct {
	Name    string
	Topics  []string
	Members int // default 1
	Hosts   int // machines the members are spread over, round-robin; default 1 (all on the address of the group)
	// RackPerHost: the members of one machine declare its rack (the rack follows the machine, not the rank), so that two
	// machines can share a rack and a machine never shows two racks.
	RackPerHost bool
	// Instances are the group.instance.id of the members, by rank: "" (or no entry) is a dynamic member, a name a static one
	// (KIP-345). The instance stays when the member comes back under another id.
	Instances []string
	// Gone are the ranks of members that no longer commit and no longer beat, though Kafka still lists them (their session has not
	// ended): the partitions they were dealt are frozen, as those of a Manual group are, the others go on (suite.go).
	Gone           []int
	Behaviour      Behaviour // default CaughtUp
	RateMsgsPerSec float64   // Growing, Draining: consumption over all the partitions; default half (Draining: twice) the production
	Lag            int64     // messages per partition: Lagging and Stopped (default one minute of traffic), Growing at the start, Draining (default one minute of traffic) at the start
	// State forces the state of the group that Kafka reports ("Assigning", "Reconciling", a name that
	// Koncierge does not know), whatever its members do; empty keeps the one the behaviour gives.
	State string
	// CommitEvery spaces the commits of a CaughtUp group; default a commit at
	// each reading.
	CommitEvery time.Duration
	// Protocol is the assignor the group declares ("stream" for a Kafka Streams application);
	// default roundrobin. A group without members, a Stopped one, declares none.
	Protocol string
	// Range deals the partitions as the range assignor of Kafka does, topic by topic from the first member, instead of in turn over
	// all of them: over topics of one or two partitions, two members read everything and the others nothing (crowd.go).
	Range bool
	// Manual makes it a consumer that assigns its partitions itself (assign(), Flink, Spark): Kafka
	// sees it Empty, with no member and no protocol type, whatever it does; the behaviour says only
	// whether its commits move (Stopped: they do not). See manual.go.
	Manual bool
	// Frozen are partitions of a Manual group that it no longer commits: it starts Lag messages behind
	// on them (default one minute of traffic) and falls further behind.
	Frozen []int32
	// RebalanceTook is how long each rebalance of the group lasts; default 3 s.
	RebalanceTook time.Duration
	// RebalanceEvery makes a member leave and come back every that long, a rebalance each time (a
	// consumer that restarts in a loop); 0 is none. See rebalance.go.
	RebalanceEvery time.Duration
	// Consumer makes it a group of the consumer protocol (KIP-848): type "consumer", and an epoch that
	// rises at each rebalance, which the stream of __consumer_offsets does not tell.
	Consumer bool
	// Converging freezes a group of the consumer protocol with four members in the scene of convergence.go: stable with three
	// members, then a fourth arrives: two members at the epoch of the group on their target, one behind that holds only what it
	// keeps, one arrived that waits for the partition the third must give up.
	Converging bool
	// Type is the type of the group: "classic" (default), "consumer" (the same as Consumer), "streams"
	// (KIP-1071: no assignor, its commits are those of any group) or "share" (see share.go).
	Type string
	// Threads makes the group an application of Kafka Streams whose instances run that many threads (default 0: one
	// consumer per member, client.id "<group>-<rank>"). Members are then the threads of all the instances, Threads of
	// each in turn: the client.id of a member is "<group>-<process id>-StreamThread-<n>-consumer", the process id the
	// same for the threads of an instance, and they share its address (streams33.go).
	Threads int
	// Host is the address of the first member (no leading slash), the others being the following addresses of its last
	// number or group (Hosts); empty: an address drawn from the seed. An address that is not IPv4 keeps one machine.
	Host string
	// Churn makes the client.id of all the members change each Churn of simulated time (clients.go); 0: they keep theirs.
	Churn time.Duration
	// Aged makes the names of a group with Churn go on from where they would be if it had been created this long ago (a cluster started
	// at the end of a history that was played earlier); 0: it starts with its first names.
	Aged time.Duration
	// Leader is the rank of the member that leads a classic group (the one that computes the assignment); default the
	// first. AssignTook is how long it takes (default 300 ms), RebalanceTimeout and SessionTimeout the delays the members
	// declare (default 5 min and 45 s). The stream of __consumer_offsets tells them (leader.go).
	Leader           int
	AssignTook       time.Duration
	RebalanceTimeout time.Duration
	SessionTimeout   time.Duration
	// ShareLag is the lag of a share group, all its partitions together: the messages the broker
	// counts as not acknowledged, spread over the partitions in fixed proportions. A share group has
	// no commit; its Lag is not read. Behaviour Stopped leaves it without members.
	ShareLag int64
	// ShareSwing is the share of its lag that the lag of a share group swings by, under 1; 0 keeps
	// the lag fixed.
	ShareSwing float64
	// ShareUnreadable makes the lag of a share group unreadable, for that cause (the broker refused
	// the request); its lag is then unknown.
	ShareUnreadable string
}

// Generator adds a mass of topics and groups to a Spec.
type Generator struct {
	TopicCount     int
	Partitions     []Share // default mostly 1 to 6 partitions, a few 12 to 48
	GroupCount     int
	RateMsgsPerSec float64 // total production, skewed over the topics
	// MinPartitionRate adds that many msgs/s to every partition. A series holds
	// differences: their size follows the rate, not its irregularity.
	MinPartitionRate float64
	CommitEvery      []time.Duration // drawn for each group
	// Domains name the families, each with the same five entities; default
	// eight domains, iot and mobile among them, where groups struggle most.
	Domains []string
}

// Share is the weight of a partition count among the generated topics.
type Share struct {
	Partitions int
	Weight     float64
}

// Step is one action of a Script. Do runs once, at After past the creation
// of the cluster; it may call the actions of the Cluster, not its readings.
type Step struct {
	After time.Duration
	Do    func(*Cluster)
}

// Script is a list of steps, applied as the clock passes them, at each
// Topology, Offsets or action.
type Script []Step

func (s Spec) withDefaults() Spec {
	if len(s.Racks) == 0 {
		s.Racks = []string{"dc-a", "dc-b", "dc-c"}
	}
	if s.MachinesPerRack == 0 {
		s.MachinesPerRack = 1
	}
	if s.BrokersPerMachine == 0 {
		s.BrokersPerMachine = 4
	}
	if s.DiskPerBroker == 0 {
		s.DiskPerBroker = defaultDisk
	}
	return s
}

func (s Spec) validate() error {
	sorted := slices.Sorted(slices.Values(s.Racks))
	if len(slices.Compact(sorted)) != len(s.Racks) {
		return fmt.Errorf("sim: duplicate racks in %v", s.Racks)
	}
	if s.MachinesPerRack < 0 || s.BrokersPerMachine < 0 || s.DiskPerBroker < 0 {
		return fmt.Errorf("sim: negative size in the spec")
	}
	if s.Swing < 0 || s.Swing >= 1 {
		return fmt.Errorf("sim: swing %g out of [0, 1)", s.Swing)
	}
	if g := s.Generate; g != nil && (g.TopicCount < 0 || g.GroupCount < 0) {
		return fmt.Errorf("sim: negative count in the generator")
	}
	if g := s.Generate; g != nil && (g.RateMsgsPerSec < 0 || g.MinPartitionRate < 0) {
		return fmt.Errorf("sim: negative rate in the generator")
	}
	for _, ts := range s.Topics {
		if ts.RateMsgsPerSec < 0 || ts.Messages < 0 {
			return fmt.Errorf("sim: topic %q: negative rate or messages", ts.Name)
		}
	}
	for i, st := range s.Script {
		if st.Do == nil || st.After < 0 {
			return fmt.Errorf("sim: script step %d: no action or negative time", i)
		}
	}
	return nil
}
