// Package export pushes what Koncierge knows of its clusters to the
// observability stack of the organization: a Frame per cluster and per period
// for the figures, down to the partition, and Events for the journal.
//
// A Frame is neutral: it holds the figures as the screens give them, without
// the shape of any target. The sinks (OTLP, Elastic) turn it into their own
// documents; the Runner hands it to each of them without ever holding back the
// collection or the screens: a target that is still busy with the last period
// skips the next one, and the skip is counted.
package export

import (
	"context"
	"time"

	"koncierge/internal/brokermetrics"
	"koncierge/internal/collector"
	"koncierge/internal/hostmetrics"
)

// Unknown stands for a figure that could not be measured, which is not the same
// as zero: a disk that does not report its size, a rate before the second
// reading, an offset the cluster did not answer. A sink leaves it out.
const Unknown = -1

// Frame is the reading of one cluster, in one period. It is shared by all the
// sinks and the slices it holds are shared with the reading of the collector:
// nothing may modify it. The order of its lists carries no meaning: sorted by
// name when nothing is cut, the most important first when the cap cuts a level.
type Frame struct {
	// Cluster is the ID of the cluster in Koncierge, Name how it is shown and
	// KafkaID the cluster.id Kafka gives it, empty when unknown.
	Cluster string
	Name    string
	KafkaID string
	// At is the date of the reading the frame describes: the latest sample of
	// the offsets, or the capture of the topology before the first sample. A
	// collection that slows down repeats a date, which a sink may take for the
	// same point again: the runner does not send a target the frame of a cluster
	// whose date is that of the last one that went through to it, but the cluster
	// level (see Light).
	At time.Time
	// Period is how often the frames are sent, the window of a rate.
	Period time.Duration

	Totals  Totals
	Brokers []Broker
	// BrokerMetrics and HostMetrics are what the agents of the brokers and of the hosts
	// said at their last reading; empty where the cluster reads none.
	BrokerMetrics []BrokerMetrics
	HostMetrics   []HostMetrics
	Topics        []Topic
	Groups        []Group
	Pairs         []Pair
	Partitions    []Partition
	Positions     []Position
	Problems      []Problem

	// Series is the number of series the frame holds, counted as Cap says, and
	// Dropped the number the cap cut. Cut is the level that did not fit, empty
	// when nothing was cut: the levels before it are complete, the levels after
	// it are empty.
	Series  int
	Dropped int
	Cut     Level

	// Failing says that the collection of the cluster fails: the figures are those
	// of the last reading that went through, At its date, and a problem says so (collection_failed, or cluster_changed).
	Failing bool
	// Light says that the frame holds the cluster level only, Totals and Problems,
	// stamped with the time of the period rather than the date of a reading: the
	// runner makes it of a frame that has not moved since the last one sent, so that
	// the problems of a cluster that cannot be read still leave, and that the figures
	// of its objects, which are old, do not leave again.
	Light bool
}

// Totals are the figures of the cluster as a whole. They count what the reading
// holds, whatever the cap keeps of the objects. A count is Unknown when the
// cluster could not be read, and a sink then leaves it out.
type Totals struct {
	BrokersOnline int
	// BrokersLost are the brokers that a replica or the quorum still names and
	// that no longer answer.
	BrokersLost int
	Topics      int
	Partitions  int
	Groups      int
	// Severe, Warn and Info count the problems open, as the home screen lists them.
	Severe, Warn, Info int
}

// Broker is one node. DiskUsed and DiskTotal add up its log directories, in
// bytes, Unknown when it does not report them (and for a lost broker).
type Broker struct {
	ID        int32
	Rack      string
	Host      string
	Port      int32
	Online    bool
	DiskUsed  int64
	DiskTotal int64
	// Partitions are the replicas it holds, Leaders those it leads.
	Partitions int
	Leaders    int
}

// BrokerMetrics are the internal metrics of one broker, under the normalized names of
// internal/brokermetrics: a gauge as read, a counter as its rate per second, the idle
// time of the request handlers as a ratio. A metric that the agent did not give, and the
// rates of a first reading, are not there. Its series are those of its values.
type BrokerMetrics struct {
	Broker int32
	Rack   string
	Host   string
	Port   int32
	// Agent is host:port of the agent the metrics come from.
	Agent  string
	Values map[brokermetrics.Metric]float64
}

// HostMetrics are the metrics of one host, by metric and item (the mount point, the disk
// or the interface; "" for the host as a whole), under the names of internal/hostmetrics
// and of the two ratios of the collector. Brokers are those that run on it.
type HostMetrics struct {
	Host    string
	Brokers []int32
	Agent   string
	Values  map[hostmetrics.Key]float64
}

// series counts the documents of a host for the cap: one for its CPU, one for its memory,
// and one for each of its file systems, disks and interfaces.
func (m *HostMetrics) series() int {
	var cpu, memory bool
	fs, disks, nics := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for k := range m.Values {
		switch k.Metric {
		case hostmetrics.CPUBusy, hostmetrics.CPUCores:
			cpu = true
		case hostmetrics.MemoryTotal, hostmetrics.MemoryAvailable, collector.HostMemoryUsed:
			memory = true
		case hostmetrics.FSSize:
			fs[k.Item] = true
		case hostmetrics.DiskRead, hostmetrics.DiskWritten, hostmetrics.DiskIOTime:
			disks[k.Item] = true
		case hostmetrics.NetReceived, hostmetrics.NetTransmitted:
			nics[k.Item] = true
		}
	}
	n := len(fs) + len(disks) + len(nics)
	for _, whole := range []bool{cpu, memory} {
		if whole {
			n++
		}
	}
	return max(n, 1)
}

// Topic is one topic. Bytes is what all its replicas hold, as the API says, and
// Rate what is produced into it in messages per second, Unknown before the
// second reading of the offsets. UnderReplicated counts the partitions that
// have a leader and fewer replicas in sync than replicas.
type Topic struct {
	Name            string
	Partitions      int
	Bytes           int64
	Rate            float64
	UnderReplicated int
}

// Partition is one partition of a topic: Leader is -1 when offline, Replicas and
// ISR list the brokers. Bytes is what all its replicas hold, ReplicaBytes what
// each replica holds (parallel to Replicas, Unknown for one that its broker did
// not report, nil when no replica size was read), Newest and Oldest its end and
// start offsets and Rate what is produced into it in messages per second, all
// Unknown when not read.
type Partition struct {
	Topic        string
	ID           int32
	Leader       int32
	Replicas     []int32
	ISR          []int32
	Bytes        int64
	ReplicaBytes []int64
	Newest       int64
	Oldest       int64
	Rate         float64
}

// Group is one consumer group. Lag adds up its lag on every partition, Unknown
// before the first reading of the offsets, and Read adds up what it reads, in
// messages per second. Behind bounds the delay of its worst partition, nil when
// no partition is known to be behind.
type Group struct {
	ID      string
	State   string
	Members int
	Lag     int64
	Read    float64
	Behind  *Behind
	// Share says it is a share group: its lag is the one its broker counts, and it has no delay in
	// seconds, not even a caught up one. Not sent.
	Share bool
}

// Behind bounds a delay, in milliseconds: the true one is between Lo and Hi, and
// beyond Lo with no known end when Open.
type Behind struct {
	Lo   int64
	Hi   int64
	Open bool
}

// Pair is a group on a topic. Retention is how long the topic keeps its
// messages, in milliseconds, 0 when it never deletes them; Lost says that a
// commit stands before the start of the log: messages went unread.
type Pair struct {
	Group     string
	Topic     string
	Lag       int64
	Read      float64
	Behind    *Behind
	Lost      bool
	Retention int64
	Share     bool // as Group.Share
}

// Position is a group on a partition: where it stands and how far from the end
// of the log, Unknown when the end was not read.
type Position struct {
	Group     string
	Topic     string
	Partition int32
	Committed int64
	Lag       int64
}

// Problem is one problem open, as the home screen words it.
type Problem struct {
	ID       string
	Kind     string
	Severity string
	Subject  string
	// Total is the number of objects it concerns.
	Total int
	// Since is when it began, zero when unknown.
	Since time.Time
}

// clusterLevel is the frame reduced to the cluster level (Totals and Problems),
// stamped at. When the collection fails, the counts of the objects are those of an
// old reading and are Unknown: only the problems are current.
func (f *Frame) clusterLevel(at time.Time) Frame {
	light := Frame{Cluster: f.Cluster, Name: f.Name, KafkaID: f.KafkaID, At: at, Period: f.Period,
		Totals: f.Totals, Problems: f.Problems, Series: 1, Failing: f.Failing, Light: true}
	if f.Failing {
		t := &light.Totals
		t.BrokersOnline, t.BrokersLost, t.Topics, t.Partitions, t.Groups = Unknown, Unknown, Unknown, Unknown, Unknown
	}
	return light
}

// Level is a level of the frame, from the one that counts first to the one that
// is cut first.
type Level string

// Levels of the frame, in the order in which the cap takes them.
const (
	LevelCluster       Level = "cluster"
	LevelBroker        Level = "broker"
	LevelBrokerMetrics Level = "broker_metrics"
	LevelHostMetrics   Level = "host_metrics"
	LevelTopic         Level = "topic"
	LevelGroup         Level = "group"
	LevelPair          Level = "pair"
	LevelPartition     Level = "partition"
	LevelPosition      Level = "position"
)

// Sources of an event.
const (
	SourceHistory = "history"
	SourceAudit   = "audit"
	SourceAlert   = "alert"
	SourceAction  = "action"
)

// Event is one line of the journal: a change of the cluster, an entry of the
// audit trail, a phase of an alert, an action. Each is sent once to each target.
type Event struct {
	Cluster string
	// ID is deterministic: the same event has the same ID whenever it is read
	// again, so that a target that already has it can say so.
	ID string
	At time.Time
	// Source is one of the Source constants; Type says what happened within it.
	Source   string
	Type     string
	Severity string
	Subject  string
	// Message is a sentence for people.
	Message string
	// Link is the path of the screen that shows it, which starts with /c/ and the
	// cluster, such as /c/prod/events.
	Link   string
	Fields map[string]string
}

// Sink is a target of the export. Its calls honor the context: the runner gives
// each send one period, and ends them when the instance stops. SendMetrics is
// never called twice at the same time on a sink, but it may run next to
// SendEvents and Check. A sink never modifies what it is given, and never puts a
// secret or a URL with credentials in an error: it returns an *Error whose Kind
// says what failed.
type Sink interface {
	// Name is the target label of the state on /metrics, such as otlp or elastic.
	Name() string
	// SendMetrics sends the frames of one period, one per cluster.
	SendMetrics(ctx context.Context, frames []Frame) error
	// SendEvents sends events, each of which must reach the target once.
	SendEvents(ctx context.Context, events []Event) error
	// Check tries the target without sending any figure: it reaches it and
	// authenticates, and says what it cannot do.
	Check(ctx context.Context) error
}
