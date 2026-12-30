package sim

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"koncierge/internal/brokermetrics"
	"koncierge/internal/hostmetrics"
)

// The simulated cluster answers as the agents of metrics of its brokers and of its
// machines would, with no network: the figures follow the traffic it simulates (what its
// topics produce, what its groups read, the partitions each broker leads) so that a
// demonstration and the tests of the screens have curves that mean something. A
// collector asks for them with the address it builds from the topology: the host and the
// port that the broker announces, and for a machine the host of its first broker.

// AgentsSpec shapes the agents of a simulated cluster. The zero value is a cluster whose
// agents all answer, with every metric.
type AgentsSpec struct {
	// Patches gives the version that the agent of a broker says ("3.9.1") for the line of
	// software it runs; a line that is not there, no version.
	Patches map[string]string
	// SilentBrokers and SilentHosts are the agents that never answer.
	SilentBrokers []int32
	SilentHosts   []string
	// NoCPU are the brokers whose agent does not export the CPU of the process, as the
	// Kafka example of the jmx_exporter does not.
	NoCPU []int32
	// Saturated are the brokers whose request handler threads are almost never idle.
	Saturated []int32
	// FullHosts are the machines whose first data file system is nearly full.
	FullHosts []string
	// Failing are the brokers on which a quarter of the produce requests and an eighth
	// of the fetch requests fail.
	Failing []int32
	// FDFull are the brokers whose JVM has 93 % of its file descriptors open.
	FDFull []int32
	// NoTotals are the brokers whose agent does not export the totals of the requests
	// (a rules file older than v31): no share of failures can be worked out for them.
	NoTotals []int32
	// IPReplication are the brokers that announce their replication listener by an IP address, the others by their name.
	IPReplication []int32
}

const (
	// agentCapacity is the traffic (bytes per second) at which a simulated broker is busy.
	agentCapacity = 200 << 20
	// hostCores and hostMemory are those of every simulated machine.
	hostCores  = 16
	hostMemory = 64 << 30
	// rootSize is the size of the root file system of a machine.
	rootSize = 200 << 30
	// fullShare is the share used of the data file system of a broker of a full machine.
	fullShare = 0.92
	// failingProduce and failingFetch are the shares of failures of the Failing brokers.
	failingProduce, failingFetch = 0.25, 0.12
	// fdFullShare is the share of file descriptors open on an FDFull broker; maxFDs the limit of all.
	fdFullShare = 0.93
	maxFDs      = 1048576
)

// fullBrokers are the brokers that sit on the first data file system of a machine of
// FullHosts: their file system and their log directory are nearly full. Called with mu held.
func (c *Cluster) fullBrokers() map[int32]bool {
	var out map[int32]bool
	for _, m := range c.machines {
		if len(m.brokers) > 0 && slices.Contains(c.agents.spec.FullHosts, m.name) {
			if out == nil {
				out = map[int32]bool{}
			}
			out[m.brokers[0].id] = true
		}
	}
	return out
}

// agentSim is the state of the simulated agents: the counters, which only go up until the
// process restarts.
type agentSim struct {
	spec    AgentsSpec
	brokers map[int32]*brokerCounters
	hosts   map[string]*hostCounters
}

type brokerCounters struct {
	at                                    time.Time
	bytesIn, bytesOut, messagesIn, idleNs float64
	shrinks, expands                      float64
	produceReqs, fetchReqs                float64
	produceFailed, fetchFailed            float64
	// the requests of the followers, and the sums (mean times count) of the three kinds of request
	followerReqs                      float64
	produceSum, fetchSum, followerSum float64
	// the sums of the five steps of a produce request (see produceSteps): queue, leader, copies, response queue, send
	stepSums        [5]float64
	underReplicated int
	// the counters of the topics that were asked of it (ReadTopics)
	topics map[string]*brokermetrics.TopicCount
}

type hostCounters struct {
	at                        time.Time
	busy, total               float64
	read, written, io, rx, tx float64
}

func newAgentSim(spec AgentsSpec) agentSim {
	return agentSim{spec: spec, brokers: map[int32]*brokerCounters{}, hosts: map[string]*hostCounters{}}
}

// SetAgentSilent makes the agent of a broker answer again, or stop answering.
func (c *Cluster) SetAgentSilent(broker int32, silent bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.agents.spec.SilentBrokers = slices.DeleteFunc(c.agents.spec.SilentBrokers, func(b int32) bool { return b == broker })
	if silent {
		c.agents.spec.SilentBrokers = append(c.agents.spec.SilentBrokers, broker)
	}
}

// SetHostSilent makes the agent of a machine answer again, or stop answering.
func (c *Cluster) SetHostSilent(host string, silent bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.agents.spec.SilentHosts = slices.DeleteFunc(c.agents.spec.SilentHosts, func(h string) bool { return h == host })
	if silent {
		c.agents.spec.SilentHosts = append(c.agents.spec.SilentHosts, host)
	}
}

// BrokerAgents is the reader of the agents of the brokers of the cluster.
func (c *Cluster) BrokerAgents() brokermetrics.Reader { return brokerAgents{c} }

// HostAgents is the reader of the agents of the machines of the cluster.
func (c *Cluster) HostAgents() hostmetrics.Reader { return hostAgents{c} }

type brokerAgents struct{ c *Cluster }
type hostAgents struct{ c *Cluster }

var errRefused = errors.New("connection refused")

// load is what a broker does at one moment.
type load struct {
	bytesIn, bytesOut, msgsIn float64 // per second
	underReplicated           int
	disk                      int64 // bytes its replicas hold
	// the batches it receives per second, those of them whose partition has a broker with a slow disk in its ISR (and their
	// mean wait for the copies and its longest), and the messages per second it copies as a follower
	lots, waitLots, waitSum, maxWait, copied float64
}

// loads works out the load of every broker. Called with mu held.
func (c *Cluster) loads(now time.Time) map[int32]*load {
	out := make(map[int32]*load, len(c.brokers))
	for _, b := range c.brokers {
		out[b.id] = &load{}
	}
	readers := map[string]int{}
	for _, g := range c.groups {
		if g.behaviour == Stopped {
			continue
		}
		for _, name := range g.topics {
			readers[name]++
		}
	}
	for _, tp := range c.topics {
		for i := range tp.parts {
			p := &tp.parts[i]
			full := tp.sizeAt(p, now)
			for _, r := range p.replicas {
				if c.byID[r].up {
					out[r].disk += p.replicaSize(r, full, now)
				}
			}
			l := out[p.leader]
			if p.leader < 0 || l == nil || !c.byID[p.leader].up {
				continue
			}
			lots := tp.lotsOf(p)
			l.lots += lots
			if w := c.waitOf(p); w > 0 {
				l.waitLots += lots
				l.waitSum += lots * w
				l.maxWait = max(l.maxWait, w)
			}
			for _, r := range p.replicas {
				if f := out[r]; r != p.leader && f != nil && c.byID[r].up {
					f.copied += p.rate
				}
			}
			bytes := p.rate * float64(tp.msgBytes)
			l.msgsIn += p.rate
			l.bytesIn += bytes
			l.bytesOut += bytes * float64(readers[tp.name])
			if len(p.isr) < len(p.replicas) {
				l.underReplicated++
			}
		}
	}
	return out
}

// swing is a gentle swell of a figure around 1, different for each broker or machine.
func swing(now time.Time, phase int32, share float64) float64 {
	return 1 + share*math.Sin(2*math.Pi*float64(now.Unix())/600+float64(phase))
}

// utilization is how busy a broker is, from 0 to 1.
func (c *Cluster) utilization(b *broker, l *load, now time.Time) float64 {
	if slices.Contains(c.agents.spec.Saturated, b.id) {
		return 0.95 + 0.02*math.Sin(float64(now.Unix())/90)
	}
	return min(0.02+(l.bytesIn+l.bytesOut)/agentCapacity+c.slowDisks[b.id].busier(), 0.9)
}

// Read answers as the agent of the broker that announces e.Host and e.Port.
func (a brokerAgents) Read(ctx context.Context, e brokermetrics.Endpoint) (brokermetrics.Sample, error) {
	return a.read(ctx, e, nil)
}

// ReadTopics is Read, with the counters of the topics asked (at most brokermetrics.MaxTopics) of which the broker leads a
// partition: from the first time they are asked, as the counters of a process that has just started (a broker that stops starts
// them again).
func (a brokerAgents) ReadTopics(ctx context.Context, e brokermetrics.Endpoint, topics []string) (brokermetrics.Sample, error) {
	return a.read(ctx, e, topics)
}

var _ brokermetrics.TopicReader = brokerAgents{}

func (a brokerAgents) read(ctx context.Context, e brokermetrics.Endpoint, topics []string) (brokermetrics.Sample, error) {
	c := a.c
	now, err := c.readTime(ctx)
	if err != nil {
		return brokermetrics.Sample{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var b *broker
	for _, x := range c.brokers {
		if x.host == e.Host && int(x.port) == e.Port {
			b = x
		}
	}
	if b == nil || !b.up || slices.Contains(c.agents.spec.SilentBrokers, b.id) {
		if b != nil && !b.up {
			delete(c.agents.brokers, b.id) // the process is gone: its counters start again
		}
		return brokermetrics.Sample{At: now}, errRefused
	}
	l := c.loads(now)[b.id]
	u := c.utilization(b, l, now)
	k := swing(now, b.id, 0.08)
	ctr := c.agents.brokers[b.id]
	if ctr == nil {
		ctr = &brokerCounters{at: now, underReplicated: l.underReplicated}
		// Counters that were never zero: the broker has been up for a while.
		ctr.bytesIn, ctr.bytesOut, ctr.messagesIn, ctr.idleNs = 5e9, 8e9, 4e7, 3e14
		ctr.produceReqs, ctr.fetchReqs, ctr.followerReqs = 2e7, 9e7, 3e7
		ctr.produceSum, ctr.fetchSum, ctr.followerSum = 2e7*1.5, 9e7*12, 3e7*0.5
		ctr.stepSums = [5]float64{2e7 * 0.2, 2e7 * 0.2, 2e7 * 0.9, 2e7 * 0.1, 2e7 * 0.1}
		c.agents.brokers[b.id] = ctr
	}
	if dt := now.Sub(ctr.at).Seconds(); dt > 0 {
		ctr.bytesIn += l.bytesIn * k * dt
		ctr.bytesOut += l.bytesOut * k * dt
		ctr.messagesIn += l.msgsIn * k * dt
		// The produce requests count by batch written (a floor of requests, and the batches of the partitions it leads), the fetch ones by partition read.
		produce, fetch := 2+l.lots*k, 4+l.msgsIn*k/2
		ctr.produceReqs += produce * dt
		ctr.fetchReqs += fetch * dt
		// the mean time of the requests of the interval, and the requests of the followers
		follower := 1 + l.msgsIn*k/8
		ctr.followerReqs += follower * dt
		sd := c.slowDisks[b.id]
		var share, wait float64
		if l.lots > 0 {
			share = l.waitLots / l.lots
		}
		if l.waitLots > 0 {
			wait = l.waitSum / l.waitLots
		}
		steps := produceSteps(u, k, sd.LeaderMs, share, wait, c.lateAnswers[b.id])
		for i, m := range steps {
			ctr.stepSums[i] += m * produce * dt
		}
		ctr.produceSum += sumOf(steps) * produce * dt
		ctr.fetchSum += (10 + 30*u) * fetch * dt
		ctr.followerSum += (0.4 + 0.5*u) * follower * dt
		if slices.Contains(c.agents.spec.Failing, b.id) {
			ctr.produceFailed += produce * failingProduce * dt
			ctr.fetchFailed += fetch * failingFetch * dt
		}
		idle := 1 - u
		if slices.Contains(c.voters, b.id) {
			idle += 0.99 // Kafka 3.9 in combined mode: the counter adds the pool of the controller, almost free
		}
		ctr.idleNs += idle * dt * 1e9
		switch {
		case l.underReplicated > ctr.underReplicated:
			ctr.shrinks += float64(l.underReplicated - ctr.underReplicated)
		case l.underReplicated < ctr.underReplicated:
			ctr.expands += float64(ctr.underReplicated - l.underReplicated)
		}
		ctr.at, ctr.underReplicated = now, l.underReplicated
		c.countTopics(b, ctr, k, dt)
	}
	voter := slices.Contains(c.voters, b.id)
	line := b.release
	if line == "" {
		line = defaultRelease
	}
	s := brokermetrics.Sample{
		Version: c.agents.spec.Patches[line],
		At:      now, Source: brokermetrics.SourcePrometheus, AllPools: voter,
		Gauges: map[brokermetrics.Metric]float64{
			brokermetrics.RequestQueueSize:         math.Round(u * u * 40),
			brokermetrics.NetworkIdle:              1 - u/2,
			brokermetrics.UnderReplicatedPartition: float64(l.underReplicated),
			brokermetrics.ProduceP99:               c.p99Of(b, l, 4+60*u*u+2*k),
			brokermetrics.FetchConsumerP99:         470 + 120*u + 6*k,
			brokermetrics.FetchFollowerP99:         480 + 80*u,
			brokermetrics.HeapUsed:                 2.2e9 + 0.5e9*math.Abs(math.Sin(float64(now.Unix())/420+float64(b.id))),
			brokermetrics.MaxFDs:                   maxFDs,
			brokermetrics.OpenFDs:                  4000 + 30*float64(l.underReplicated) + 100*math.Abs(math.Sin(float64(now.Unix())/300+float64(b.id))),
		},
		Counters: map[brokermetrics.Metric]float64{
			brokermetrics.BytesIn:                  ctr.bytesIn,
			brokermetrics.BytesOut:                 ctr.bytesOut,
			brokermetrics.BytesRejected:            0,
			brokermetrics.MessagesIn:               ctr.messagesIn,
			brokermetrics.ProduceFailed:            ctr.produceFailed,
			brokermetrics.FetchFailed:              ctr.fetchFailed,
			brokermetrics.IsrShrinks:               ctr.shrinks,
			brokermetrics.IsrExpands:               ctr.expands,
			brokermetrics.UncleanLeaderElections:   0,
			brokermetrics.RequestHandlerIdle:       ctr.idleNs,
			brokermetrics.ProduceMean:              ctr.produceReqs,
			brokermetrics.FetchConsumerMean:        ctr.fetchReqs,
			brokermetrics.FetchFollowerMean:        ctr.followerReqs,
			brokermetrics.ProduceQueueMean:         ctr.produceReqs,
			brokermetrics.ProduceLocalMean:         ctr.produceReqs,
			brokermetrics.ProduceRemoteMean:        ctr.produceReqs,
			brokermetrics.ProduceResponseQueueMean: ctr.produceReqs,
			brokermetrics.ProduceSendMean:          ctr.produceReqs,
			brokermetrics.ProduceThrottleMean:      ctr.produceReqs,
		},
		Sums: map[brokermetrics.Metric]float64{
			brokermetrics.ProduceMean:              ctr.produceSum,
			brokermetrics.ProduceQueueMean:         ctr.stepSums[0],
			brokermetrics.ProduceLocalMean:         ctr.stepSums[1],
			brokermetrics.ProduceRemoteMean:        ctr.stepSums[2],
			brokermetrics.ProduceResponseQueueMean: ctr.stepSums[3],
			brokermetrics.ProduceSendMean:          ctr.stepSums[4],
			brokermetrics.ProduceThrottleMean:      0,
			brokermetrics.FetchConsumerMean:        ctr.fetchSum,
			brokermetrics.FetchFollowerMean:        ctr.followerSum,
		},
	}
	if !slices.Contains(c.agents.spec.NoTotals, b.id) {
		s.Counters[brokermetrics.ProduceRequests] = ctr.produceReqs
		s.Counters[brokermetrics.FetchRequests] = ctr.fetchReqs
	}
	if slices.Contains(c.agents.spec.FDFull, b.id) {
		s.Gauges[brokermetrics.OpenFDs] = math.Round(fdFullShare * maxFDs)
	}
	if !slices.Contains(c.agents.spec.NoCPU, b.id) {
		s.Gauges[brokermetrics.ProcessCPU] = processShare(u)
	}
	if voter {
		s.Gauges[brokermetrics.ActiveController] = 0
		if b.id == c.qLeader {
			s.Gauges[brokermetrics.ActiveController] = 1
		}
		offline := 0
		for _, tp := range c.topics {
			for i := range tp.parts {
				if tp.parts[i].leader < 0 {
					offline++
				}
			}
		}
		s.Gauges[brokermetrics.OfflinePartitions] = float64(offline)
	}
	if len(topics) > 0 {
		s.Topics = c.askTopics(b, ctr, topics)
	}
	for _, d := range brokermetrics.Catalog() {
		_, g := s.Gauges[d.Metric]
		_, n := s.Counters[d.Metric]
		if !g && !n {
			s.Missing = append(s.Missing, d.Metric)
		}
	}
	return s, nil
}

// produceSteps gives the mean time, in ms, of the five steps of a produce request of a broker at a utilization u (and a
// swell k): the queue (what the load adds, 6u2, goes there), the leader, the copies (acks=all), the queue of the response and its
// sending. Their sum is the total time, which without incident is 1 + 6u2 + k/4: the copies are what is left of it.
//
// A broker whose disk is slow takes leaderMs more at the leader; a share of its batches (share, 0 to 1) wait wait ms for the copies,
// the others as long as usual. Late answers (lateMs) add to the sending of the response.
func produceSteps(u, k, leaderMs, share, wait, lateMs float64) [5]float64 {
	queue, local, respQueue, send := 0.1+6*u*u, 0.2, 0.05, 0.05
	remote := 1 + 6*u*u + k/4 - queue - local - respQueue - send
	remote = (1-share)*remote + share*wait
	local += leaderMs
	send += lateMs
	return [5]float64{queue, local, remote, respQueue, send}
}

func sumOf(a [5]float64) float64 {
	var t float64
	for _, v := range a {
		t += v
	}
	return t
}

// mountOf names the file system of a broker's data on its machine.
func mountOf(b *broker) string { return fmt.Sprintf("/data/broker-%d", b.id) }

// Read answers as the node_exporter of the machine whose first broker announces e.Host.
func (a hostAgents) Read(ctx context.Context, e hostmetrics.Endpoint) (hostmetrics.Sample, error) {
	c := a.c
	now, err := c.readTime(ctx)
	if err != nil {
		return hostmetrics.Sample{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var m *machine
	for _, x := range c.machines {
		if x.name == e.Host {
			m = x
		}
	}
	if m == nil || slices.Contains(c.agents.spec.SilentHosts, m.name) {
		return hostmetrics.Sample{At: now}, errRefused
	}
	loads := c.loads(now)
	var in, out, disk float64
	var cpu float64
	for _, b := range m.brokers {
		if !b.up {
			continue
		}
		l := loads[b.id]
		in += l.bytesIn
		out += l.bytesOut
		cpu += processShare(c.utilization(b, l, now))
	}
	k := swing(now, int32(len(m.name)), 0.1)
	busy := min(0.03+cpu, 0.95) // the processes of its brokers, and the system around them
	ctr := c.agents.hosts[m.name]
	if ctr == nil {
		ctr = &hostCounters{at: now, busy: 4e6, total: 3e7, read: 2e11, written: 9e11, io: 2e6, rx: 8e11, tx: 1e12}
		c.agents.hosts[m.name] = ctr
	}
	if dt := now.Sub(ctr.at).Seconds(); dt > 0 {
		ctr.total += hostCores * dt
		ctr.busy += hostCores * busy * k * dt
		disk = (in + out*0.1) * k
		ctr.read += (out*0.1 + 5e3) * dt
		ctr.written += (in*1.3*k + 50e3) * dt
		io := min(0.02+disk/(400<<20), 0.95)
		for _, b := range m.brokers {
			if b.up && c.slowDisks[b.id].LeaderMs > 0 {
				io = 0.95 // the slow disk is busy all the time
			}
		}
		ctr.io += io * dt
		ctr.rx += (in*1.5 + 20e3) * k * dt
		ctr.tx += (out + in*0.8 + 20e3) * k * dt
		ctr.at = now
	}
	s := hostmetrics.Sample{
		At:     now,
		Gauges: map[hostmetrics.Key]float64{},
		Counters: map[hostmetrics.Key]float64{
			{Metric: hostmetrics.CPUBusySeconds}:               ctr.busy,
			{Metric: hostmetrics.CPUTotalSeconds}:              ctr.total,
			{Metric: hostmetrics.DiskRead, Item: "nvme0n1"}:    ctr.read,
			{Metric: hostmetrics.DiskWritten, Item: "nvme0n1"}: ctr.written,
			{Metric: hostmetrics.DiskIOTime, Item: "nvme0n1"}:  ctr.io,
			{Metric: hostmetrics.NetReceived, Item: "eth0"}:    ctr.rx,
			{Metric: hostmetrics.NetTransmitted, Item: "eth0"}: ctr.tx,
		},
	}
	g := s.Gauges
	g[hostmetrics.Key{Metric: hostmetrics.CPUCores}] = hostCores
	g[hostmetrics.Key{Metric: hostmetrics.MemoryTotal}] = hostMemory
	g[hostmetrics.Key{Metric: hostmetrics.MemoryAvailable}] = hostMemory * (0.35 - 0.1*cpu/float64(len(m.brokers)))
	fs := func(mount string, size, used float64) {
		g[hostmetrics.Key{Metric: hostmetrics.FSSize, Item: mount}] = size
		g[hostmetrics.Key{Metric: hostmetrics.FSFree, Item: mount}] = size - used
		g[hostmetrics.Key{Metric: hostmetrics.FSAvail, Item: mount}] = size - used
	}
	fs("/", rootSize, 0.31*rootSize)
	// The other mount points of a machine, under the 85 % of the alert host_disk_full.
	fs("/var", 100<<30, 0.62*(100<<30))
	fs("/var/log", 40<<30, 0.71*(40<<30))
	full := c.fullBrokers()
	for _, b := range m.brokers {
		used := float64(loads[b.id].disk)
		if full[b.id] {
			used = fullShare * float64(b.total)
		}
		fs(mountOf(b), float64(b.total), used)
	}
	return s, nil
}

// SetSaturated makes the request handler threads of a broker almost never idle again, or idle.
func (c *Cluster) SetSaturated(broker int32, saturated bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.agents.spec.Saturated = slices.DeleteFunc(c.agents.spec.Saturated, func(b int32) bool { return b == broker })
	if saturated {
		c.agents.spec.Saturated = append(c.agents.spec.Saturated, broker)
	}
}

// processShare is the share of its whole machine that a broker process uses at a utilization u.
func processShare(u float64) float64 { return 0.04 + 0.5*u }
