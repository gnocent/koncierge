// Package sim is an in-process Kafka cluster simulator behind
// source.Source: no network, every time read from an injectable clock, so
// that the collector and the views can be unit tested, loaded with 100,000
// partitions, and demonstrated with replayed scenarios without Docker.
//
// A Cluster is built from a Spec (or a preset: small, large, demo). Its
// offsets advance with the clock, its groups consume according to their
// behaviour, and incidents (broker, machine or rack down, reassignment,
// topic changes) are applied by methods on the Cluster or by a Script played
// against the clock. The same seed and the same clock readings give the same
// results.
package sim

import (
	"cmp"
	"encoding/base64"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

var _ source.Source = (*Cluster)(nil)

const (
	defaultMinISR       int32 = 2
	defaultRF                 = 3
	defaultMsgBytes     int64 = 512
	defaultRetention          = 7 * 24 * time.Hour
	minRetention              = time.Minute
	defaultAge                = 24 * time.Hour
	defaultDisk         int64 = 2 << 40  // 2 TiB
	defaultRecovery     int64 = 20 << 20 // 20 MiB/s
	defaultMinRejoin          = 30 * time.Second
	defaultLogDir             = "/var/lib/kafka/data"
	groupLagDefaultSecs       = 60
	noCommit            int64 = -1 // a partition the group has no offset on
)

// Cluster is one simulated cluster. All methods are safe for concurrent use.
type Cluster struct {
	clk clock.Clock
	id  string

	mu       sync.Mutex
	rng      *rand.Rand
	advanced time.Time // last time the pending events were applied up to
	override time.Time // time of the script step being applied (zero outside a step)
	wobble   float64   // amplitude of the noise of the production, in seconds
	// resolveRetention gives every topic its retention in force, as a real reading does (Spec.ResolveRetention).
	resolveRetention bool

	racks    []string
	machines []*machine
	brokers  []*broker // sorted by id
	byID     map[int32]*broker
	rackOf   []int // rack index by broker id
	voters   []int32
	qLeader  int32
	qEpoch   int32
	mute     []int32         // brokers that say nothing to the collection, sorted: see Mute
	cut      bool            // no reading is answered any more: see Cut
	refused  map[string]bool // groups that the account may not describe nor read (Spec.RefusedGroups)
	runs     *brokerRuns     // the runs of the brokers told as facts (Spec.Runs), nil: none (runs.go)
	ctlDown  []int32         // dedicated controllers that do not answer: see ControllerDown
	// quorumLostAt is the first reading (ms) of the run in which the quorum did not answer, 0 while it does.
	quorumLostAt int64

	access *access // nil: no authorizer

	topics  []*topic // sorted by name
	byName  map[string]*topic
	groups  []*group // sorted by name
	byGroup map[string]*group

	scriptMu    sync.Mutex // serializes the application of script steps
	script      Script     // remaining steps, sorted by After
	scriptStart time.Time

	wire Wire // nil: the messages are JSON
	// fetchDelay is the time of each fetch of a read (see SetFetchDelay).
	fetchDelay time.Duration

	offsets *offsetStream // nil until a collector asks for the stream of __consumer_offsets

	agents      agentSim           // the counters and the shape of the simulated agents of metrics
	slowDisks   map[int32]slowDisk // the brokers whose disk is slow (writepath.go)
	lateAnswers map[int32]float64  // the brokers whose answers to the writes leave late, in ms (writepath.go)

	certs    []CertEnd             // the certificates of the spec, dated (certs.go)
	features *kafkaclient.Features // the finalized features announced, nil: none (kafka4.go)
	pinned   []PinnedPartition     // partitions with a state fixed by the spec (kafka4.go)
	fenced   []int32               // the brokers isolated (running, set aside by the controller), sorted (kafka4.go)
}

type machine struct {
	name    string
	brokers []*broker
}

type broker struct {
	id         int32
	host       string
	port       int32
	rack       string
	config     map[string]string
	dir        string
	dir2       string // the second log directory, empty without Spec.SecondLogDir (logdir.go)
	dir2Off    bool   // it has failed: SetLogDirOffline
	dir2Since  time.Time
	total      int64
	up         bool
	downSince  time.Time
	smallDir2  bool              // its second directory is 90 % of the first (Spec.SmallSecondDir)
	sharedDisk bool              // its two directories are on one disk (Spec.SharedDisk)
	throttle   int64             // bytes per second of a move, 0: none
	release    string            // the line of its software ("3.9", "4.0"), "" is the default (releases.go)
	apart      map[string]string // secrets and paths of key stores: in no reading of the topology
}

type topic struct {
	name          string
	id            string
	internal      bool
	undescribable bool // TopicSpec.Undescribable
	config        map[string]string
	minISR        int32
	rf            int
	rateSpec      float64 // msgs/s of the TopicSpec, spread over the initial partitions
	initial       int     // partitions at creation
	producers     int     // idempotent producers while it has a rate
	rate          float64 // current msgs/s, sum of the partitions
	msgBytes      int64
	perBatch      float64       // TopicSpec.PerBatch, 0: defaultPerBatch
	retention     time.Duration // 0: nothing is deleted (compacted)
	// sizeLimit is retention.bytes and segBytes segment.bytes (1 GiB by default): the start of the log is cut by
	// the size too. sizeLimit 0: no limit, or a topic that does not delete.
	sizeLimit, segBytes int64

	placeStart, placeShift int
	parts                  []partition
}

type partition struct {
	id       int32
	leader   int32
	epoch    int32
	replicas []int32 // as reported: target replicas then the ones leaving, during a move
	isr      []int32 // in replica order
	lastISR  []int32 // the ISR before it emptied, while the partition is offline: only they may lead
	created  time.Time
	base     int64   // messages already in the log at creation
	rate     float64 // msgs/s
	rate0    float64 // the rate it was made with, which its history before the first phase keeps (silent.go)
	phase    float64 // of the deterministic noise
	wobble   float64 // its amplitude, in seconds
	catch    []catchup
	move     *move
	produced []written    // messages written by hand, by offset
	floor    int64        // the start a purge left: nothing below it is read, whatever the retention
	burst    *burstShape  // a production in bursts, nil for the smooth one (burst.go)
	phases   []ratePhase  // the rates set since the creation, in order (silent.go)
	newest   *NewestShape // what the partition says of its largest timestamp, nil: the date of its last message (newest.go)
	batches  *BatchShape  // how the partition holds its batches, nil: the topic's compression and defaultPerBatch (batches.go)
}

// written is a message written by hand, at its time of production.
type written struct {
	at  time.Time
	rec source.Record
}

// catchup is a replica copying the log before it rejoins the ISR: total
// bytes, of which share was copied at at, the rest by until at the current
// rate, and never before defaultMinRejoin past from. It is paused while its
// broker is down or the partition has no leader to copy from.
type catchup struct {
	broker    int32
	from      time.Time // start, or return after a pause
	at, until time.Time
	total     int64
	share     float64
	fresh     bool // a new replica, starting empty (otherwise a broker coming back)
	paused    bool
	// stalledFrom is the broker whose copies stopped (stall.go), 0 for none: nothing restarts the copy meanwhile.
	stalledFrom int32
}

// move is a reassignment in progress: it ends once every target replica is
// in the ISR, as in Kafka, so a target broker that goes down holds it.
type move struct {
	target []int32
	from   []int32 // the replicas before it, for a cancellation
}

// defaultProtocol is the assignor of a group that names none.
const defaultProtocol = "roundrobin"

type group struct {
	churn     time.Duration // client.id changes with the time, each churn (0: never)
	born      time.Time     // the creation, from which churn counts
	name      string
	protocol  string   // the assignor it declares while it has members
	topics    []string // sorted
	members   int
	behaviour Behaviour
	state     string  // the state that Kafka reports, forced (empty: the one the behaviour gives)
	rate      float64 // msgs/s consumed over all its partitions (growing); 0: half the production
	lag       int64   // messages per partition (lagging, stopped: 0 is one minute of traffic; growing: at the start)
	delta     time.Duration
	every     time.Duration // between two commits; 0: at each reading
	coord     int
	// rackBase is the broker that the members' racks start from, the coordinator drawn at the creation: the racks the members
	// declare do not follow the coordinator when it moves to the leader of its partition of __consumer_offsets.
	rackBase int
	// offPart is the partition of __consumer_offsets that the name designates, -1 when the cluster has none: its leader
	// is the coordinator (leader.go).
	offPart     int32
	host        string
	hosts       int  // machines of the members: addresses derived from host, no random draw
	rackPerHost bool // the rack of a member follows its machine (GroupSpec.RackPerHost)
	ranged      bool // the partitions are dealt as the range assignor does (GroupSpec.Range)
	memberIDs   []string
	instances   []string        // group.instance.id by rank of member, "" for a dynamic member
	threads     int             // Kafka Streams threads by instance (streams33.go); 0: one consumer per member
	insts       []int           // original rank of each instance still there, after a departure (nil: none left)
	idle        map[string]bool // topics it still holds a position on, without a partition dealt: a repartition the new topology no longer reads (streams33_topics.go)
	paused      []tpart         // partitions an instance that left held, frozen until ResumeInstance (streams33.go)
	// generation is the one of its last rebalance; it commits from commitsFrom until commitsTo (zero:
	// still), for the stream of __consumer_offsets that offsets.go plays.
	generation             int32
	commitsFrom, commitsTo time.Time
	anchors                map[string][]anchor // topic -> committed offset and time the behaviour started from
	// manual: it assigns its partitions itself, so it has no member and no protocol type (manual.go);
	// frozen are the partitions it no longer commits.
	manual bool
	frozen map[tpart]bool
	// frozenAt is the last round before a member was lost (LoseMember): the date of the last commit of its partitions.
	frozenAt time.Time
	// slow are the partitions that a slow machine reads at a fraction of their production since slowFrom (SetGroupSlowHost).
	slow     map[tpart]slowPart
	slowFrom time.Time
	// rebal is how it rebalances (rebalance.go).
	rebal rebalanceState
	// stuckAt is the last round at which a Stuck group advanced, before it froze (stuck.go).
	stuckAt time.Time
	// typ is "share" or "streams" for a group of that type, empty for the others; share is what a
	// share group is given (share.go).
	typ   string
	share shareState
}

// slowPart is a partition read slowly: its commit when the slowness began, and the share of the production it reads.
type slowPart struct {
	base   int64
	factor float64
}

type anchor struct {
	commit int64
	at     time.Time
}

// New builds a preset cluster on clk (nil: the wall clock).
func New(preset string, clk clock.Clock) (*Cluster, error) {
	spec, err := Preset(preset)
	if err != nil {
		return nil, err
	}
	return build(spec, clk)
}

// NewSpec builds a cluster from spec on clk (nil: the wall clock); it
// panics on an invalid spec, being meant for tests.
func NewSpec(spec Spec, clk clock.Clock) *Cluster {
	c, err := build(spec, clk)
	if err != nil {
		panic(err)
	}
	return c
}

func build(spec Spec, clk clock.Clock) (*Cluster, error) {
	if clk == nil {
		clk = clock.Real{}
	}
	spec = spec.withDefaults()
	if err := spec.validate(); err != nil {
		return nil, err
	}
	now := clk.Now().UTC()
	seed := uint64(spec.Seed)
	c := &Cluster{
		clk: clk, advanced: now, qLeader: -1,
		rng:  rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15)),
		byID: map[int32]*broker{}, byName: map[string]*topic{}, byGroup: map[string]*group{},
		racks: spec.Racks, wobble: noiseAmplitude, agents: newAgentSim(spec.Agents), resolveRetention: spec.ResolveRetention,
		certs:  certEnds(spec.Certs, now),
		pinned: spec.Pinned,
	}
	if len(spec.RefusedGroups) > 0 {
		c.refused = map[string]bool{}
		for _, g := range spec.RefusedGroups {
			c.refused[g] = true
		}
	}
	if spec.Features != nil { // read at the creation, as a collector reads them at its start
		f := *spec.Features
		f.At = now.UnixMilli()
		c.features = &f
	}
	if spec.Swing > 0 {
		c.wobble = spec.Swing * noisePeriod / (2 * math.Pi)
	}
	c.id = newID(c.rng)
	id := int32(1)
	for _, rack := range spec.Racks {
		c.voters = append(c.voters, id)
		for m := 1; m <= spec.MachinesPerRack; m++ {
			mach := &machine{name: machineName(rack, m, spec.MachinesPerRack)}
			for k := 0; k < spec.BrokersPerMachine; k++ {
				b := &broker{id: id, host: mach.name, port: int32(9092 + k), rack: rack, up: true, dir: defaultLogDir, total: spec.DiskPerBroker, release: spec.Releases[id]}
				if spec.DirsByBroker {
					b.dir = mountOf(b)
				}
				if spec.SecondLogDir {
					b.dir2 = secondLogDir
				}
				b.config = brokerConfig(b, m == 1 && k == 0)
				if slices.Contains(spec.Agents.IPReplication, id) { // announces its replication listener by address
					announceListeners(b, fmt.Sprintf("10.0.%d.%d", id, k+1))
				}
				if spec.ReplicaSelector != "" {
					b.config["replica.selector.class"] = spec.ReplicaSelector
				}
				b.pose()
				for _, keys := range []map[string]string{spec.BrokerConfig, spec.BrokerOverrides[id]} {
					for k, v := range keys {
						b.set(k, v)
					}
				}
				mach.brokers = append(mach.brokers, b)
				c.brokers = append(c.brokers, b)
				c.byID[id] = b
				id++
			}
			c.machines = append(c.machines, mach)
		}
	}
	if len(spec.Controllers) > 0 {
		c.voters = slices.Clone(spec.Controllers)
	}
	c.rackOf = make([]int, id)
	for _, b := range c.brokers {
		c.rackOf[b.id] = slices.Index(c.racks, b.rack)
	}
	c.updateQuorum()

	topics, groups := spec.Topics, spec.Groups
	if spec.Generate != nil {
		gt := generateTopics(c.rng, *spec.Generate)
		topics = append(slices.Clone(topics), gt...)
		groups = append(slices.Clone(groups), generateGroups(c.rng, *spec.Generate, gt)...)
	}
	// Sorted, every insertion lands at the end of the slices.
	topics = slices.Clone(topics)
	sort.SliceStable(topics, func(i, j int) bool { return topics[i].Name < topics[j].Name })
	for _, ts := range topics {
		if ts.Age <= 0 {
			ts.Age = defaultAge
		}
		if err := c.addTopic(ts, now); err != nil {
			return nil, err
		}
	}
	groups = slices.Clone(groups)
	sort.SliceStable(groups, func(i, j int) bool { return groups[i].Name < groups[j].Name })
	for _, gs := range groups {
		if err := c.addGroup(gs, now); err != nil {
			return nil, err
		}
	}
	if spec.Security != nil {
		c.seedAccess()
		if spec.Security.Certificates {
			c.certifyAccess()
		}
		for _, b := range c.brokers {
			securityConfig(b.config, spec.Security)
			if spec.Security.Certificates {
				certificateListeners(b.config)
			}
		}
	}
	for _, b := range c.brokers {
		b.smallDir2 = spec.SmallSecondDir
	}
	if spec.Runs {
		c.initRuns(now, spec.SharedDisk)
	}
	if len(spec.Script) > 0 {
		c.armScript(spec.Script, now)
	}
	return c, nil
}

// Close releases nothing: the simulator holds no connection.
func (c *Cluster) Close() {}

// machineName is the announced host of the brokers of machine m of rack:
// kafka-a for dc-a with one machine per rack, kafka-a1, kafka-a2...
// with several, kafka-paris-1 for a longer name.
func machineName(rack string, m, perRack int) string {
	short := strings.TrimPrefix(rack, "dc-")
	base := "kafka-" + short
	if perRack == 1 {
		return base
	}
	if len(short) > 1 {
		base += "-"
	}
	return base + strconv.Itoa(m)
}

// announceListeners sets the listeners of a broker: the clients reach it by its host name, the brokers reach each other on a second
// listener (REPLICATION) at the address given, or at its host name when it is empty. The ports follow the broker of its machine.
func announceListeners(b *broker, replicationHost string) {
	if replicationHost == "" {
		replicationHost = b.host
	}
	client, repl := b.port, b.port+10000
	b.config["listeners"] = fmt.Sprintf("CLIENT://:%d,REPLICATION://:%d", client, repl)
	b.config["advertised.listeners"] = fmt.Sprintf("CLIENT://%s:%d,REPLICATION://%s:%d", b.host, client, replicationHost, repl)
	b.config["listener.security.protocol.map"] = "CLIENT:PLAINTEXT,REPLICATION:PLAINTEXT"
	b.config["inter.broker.listener.name"] = "REPLICATION"
}

func brokerConfig(b *broker, controller bool) map[string]string {
	roles := "broker"
	if controller {
		roles = "broker,controller"
	}
	cfg := map[string]string{
		"process.roles":                  roles,
		"broker.rack":                    b.rack,
		"log.dirs":                       b.logDirs(),
		"log.retention.hours":            "168",
		"min.insync.replicas":            strconv.Itoa(int(defaultMinISR)),
		"default.replication.factor":     strconv.Itoa(defaultRF),
		"num.partitions":                 "1",
		"auto.create.topics.enable":      "false",
		"unclean.leader.election.enable": "false",
		// The defaults of Kafka: the leaders come back by themselves, checked every five minutes.
		"auto.leader.rebalance.enable":            "true",
		"leader.imbalance.check.interval.seconds": "300",
	}
	announceListeners(&broker{host: b.host, port: b.port, config: cfg}, "")
	return cfg
}

// now is the time of the action being applied: the step's time inside a
// script step, the clock otherwise. Called with mu held.
func (c *Cluster) now() time.Time {
	if !c.override.IsZero() {
		return c.override
	}
	return c.clk.Now().UTC()
}

// sync applies the due script steps and events before a control method
// acts, unless the method is itself called from a script step.
func (c *Cluster) sync() {
	c.mu.Lock()
	in := !c.override.IsZero()
	c.mu.Unlock()
	if !in {
		c.catchUp(c.clk.Now().UTC())
	}
}

// catchUp plays the script steps due at now, each at its own time, then
// applies the events due up to now.
func (c *Cluster) catchUp(now time.Time) {
	c.scriptMu.Lock()
	defer c.scriptMu.Unlock()
	for {
		c.mu.Lock()
		if len(c.script) == 0 || c.scriptStart.Add(c.script[0].After).After(now) {
			c.advance(now)
			c.mu.Unlock()
			return
		}
		step := c.script[0]
		c.script = c.script[1:]
		at := c.scriptStart.Add(step.After)
		c.advance(at)
		c.override = at
		c.mu.Unlock()
		step.Do(c)
		c.mu.Lock()
		c.override = time.Time{}
		c.mu.Unlock()
	}
}

// armScript schedules the steps of script from start.
func (c *Cluster) armScript(script Script, start time.Time) {
	c.script = slices.Clone(script)
	sort.SliceStable(c.script, func(i, j int) bool { return c.script[i].After < c.script[j].After })
	c.scriptStart = start
}

// advance applies the events due up to now: replicas that finished catching
// up rejoin the ISR, reassignments that finished settle. Called with mu held.
func (c *Cluster) advance(now time.Time) {
	if !now.After(c.advanced) {
		return
	}
	c.reshare(now)
	for _, tp := range c.topics {
		for i := range tp.parts {
			p := &tp.parts[i]
			if len(p.catch) > 0 {
				p.catch = slices.DeleteFunc(p.catch, func(cu catchup) bool {
					if cu.paused || p.leader < 0 || now.Before(cu.until) {
						return false
					}
					p.joinISR(cu.broker)
					return true
				})
			}
			if p.move != nil && p.moveDone() {
				p.finishMove()
			}
		}
	}
	c.playRebalances(now)
	c.advanced = now
}

// updateQuorum elects the first alive voter; the epoch moves with the leader.
func (c *Cluster) updateQuorum() {
	leader := int32(-1)
	for _, v := range c.voters {
		if c.voterUp(v) {
			leader = v
			break
		}
	}
	if leader != c.qLeader {
		c.qLeader = leader
		c.qEpoch++
	}
}

// aliveOrder lists the alive brokers interleaved by rack (one of each
// in turn), the order partitions are placed over.
func (c *Cluster) aliveOrder() []int32 {
	byRack := make([][]int32, len(c.racks))
	for _, b := range c.brokers {
		if b.up {
			r := c.rackOf[b.id]
			byRack[r] = append(byRack[r], b.id)
		}
	}
	var out []int32
	for k := 0; ; k++ {
		added := false
		for _, ids := range byRack {
			if k < len(ids) {
				out = append(out, ids[k])
				added = true
			}
		}
		if !added {
			return out
		}
	}
}

// assign places partition p of a topic over order, rack-aware: the leader
// rotates over order, the followers come from the other racks,
// shifted per topic so that follower sets differ; when the replication
// factor exceeds the racks, the remaining replicas take any broker.
func (c *Cluster) assign(order []int32, start, shift, p, rf int) []int32 {
	n := len(order)
	nr := len(c.racks)
	lead := (start + p) % n
	out := make([]int32, 0, rf)
	out = append(out, order[lead])
	used := make([]bool, nr)
	used[c.rackOf[order[lead]]] = true
	perRack := n / nr
	if perRack < 1 {
		perRack = 1
	}
	off := lead + 1 + nr*((shift+p/n)%perRack)
	for k := 0; k < n && len(out) < rf; k++ {
		b := order[(off+k)%n]
		if slices.Contains(out, b) || used[c.rackOf[b]] {
			continue
		}
		out = append(out, b)
		used[c.rackOf[b]] = true
	}
	for k := 0; k < n && len(out) < rf; k++ {
		b := order[(off+k)%n]
		if !slices.Contains(out, b) {
			out = append(out, b)
		}
	}
	return out
}

// addTopic creates a topic at now, ts.Age old (mu held).
func (c *Cluster) addTopic(ts TopicSpec, now time.Time) error {
	if ts.Name == "" {
		return fmt.Errorf("sim: topic without a name")
	}
	if _, dup := c.byName[ts.Name]; dup {
		return fmt.Errorf("sim: topic %q already exists", ts.Name)
	}
	n, rf := ts.Partitions, ts.RF
	if len(ts.Assignment) > 0 {
		n, rf = len(ts.Assignment), len(ts.Assignment[0])
	}
	if n <= 0 {
		return fmt.Errorf("sim: topic %q: no partitions", ts.Name)
	}
	if rf <= 0 {
		rf = defaultRF
	}
	order := c.aliveOrder()
	if len(ts.Assignment) == 0 && rf > len(order) {
		return fmt.Errorf("sim: topic %q: replication factor %d exceeds the %d alive brokers", ts.Name, rf, len(order))
	}
	for i, r := range ts.Assignment {
		if len(r) == 0 {
			return fmt.Errorf("sim: topic %q: partition %d without replicas", ts.Name, i)
		}
		for _, id := range r {
			if c.byID[id] == nil {
				return fmt.Errorf("sim: topic %q: unknown broker %d in the assignment", ts.Name, id)
			}
		}
	}
	tp := &topic{
		name: ts.Name, id: newID(c.rng), internal: ts.Internal, undescribable: ts.Undescribable, rf: rf,
		rateSpec: ts.RateMsgsPerSec, initial: n, msgBytes: ts.MsgBytes, perBatch: max(ts.PerBatch, 0), retention: ts.Retention,
		minISR: ts.MinISR, config: topicConfig(ts), producers: ts.Producers,
	}
	if tp.producers <= 0 {
		tp.producers = min(6, 1+n/4)
	}
	if tp.msgBytes <= 0 {
		tp.msgBytes = defaultMsgBytes
	}
	if tp.minISR <= 0 {
		tp.minISR = defaultMinISR
	}
	switch {
	case ts.Compact:
		tp.retention = 0
	case tp.retention <= 0:
		tp.retention = defaultRetention
	case tp.retention < minRetention:
		tp.retention = minRetention
	}
	tp.sizeLimit, tp.segBytes = sizeLimitsOf(tp.config)
	tp.placeStart = c.rng.IntN(max(1, len(order)))
	tp.placeShift = c.rng.IntN(max(1, len(order)/len(c.racks)))
	created := now.Add(-ts.Age)
	tp.parts = make([]partition, n)
	weights := make([]float64, n)
	sum := 0.0
	for i := range weights {
		weights[i] = 0.8 + 0.4*c.rng.Float64() // drawn even for an even topic, so that the draws of the others stay the same
		if len(ts.Weights) == n {
			weights[i] = ts.Weights[i]
		} else if ts.Even {
			weights[i] = 1
		}
		sum += weights[i]
	}
	for i := range tp.parts {
		var replicas []int32
		if len(ts.Assignment) > 0 {
			replicas = slices.Clone(ts.Assignment[i])
		} else {
			replicas = c.assign(order, tp.placeStart, tp.placeShift, i, rf)
		}
		p := &tp.parts[i]
		c.initPartition(p, int32(i), replicas, created, tp.rateSpec*weights[i]/sum)
		p.base = ts.Messages / int64(n)
		if int64(i) < ts.Messages%int64(n) {
			p.base++
		}
		if len(ts.Weights) == n {
			p.base = int64(float64(ts.Messages) * weights[i] / sum)
		}
		if l, ok := ts.Leaders[i]; ok && slices.Contains(p.isr, l) {
			p.leader = l
		}
		if ts.Burst != nil {
			p.burst = ts.Burst.shape()
		}
		if sh, ok := ts.Newest[i]; ok {
			p.newest = &sh
		}
		if sh, ok := ts.Batches[i]; ok {
			p.batches = &sh
		}
	}
	c.recomputeRate(tp)
	i := sort.Search(len(c.topics), func(i int) bool { return c.topics[i].name >= tp.name })
	c.topics = slices.Insert(c.topics, i, tp)
	c.byName[tp.name] = tp
	return nil
}

func topicConfig(ts TopicSpec) map[string]string {
	cfg := map[string]string{}
	for k, v := range ts.Config {
		cfg[k] = v
	}
	if ts.RetentionBytes > 0 {
		cfg["retention.bytes"] = strconv.FormatInt(ts.RetentionBytes, 10)
	}
	if ts.SegmentBytes > 0 {
		cfg["segment.bytes"] = strconv.FormatInt(ts.SegmentBytes, 10)
	}
	if ts.Compact {
		cfg["cleanup.policy"] = "compact"
	} else if ts.Retention > 0 {
		cfg["retention.ms"] = strconv.FormatInt(ts.Retention.Milliseconds(), 10)
	}
	if ts.MinISR > 0 {
		cfg["min.insync.replicas"] = strconv.Itoa(int(ts.MinISR))
	}
	if len(cfg) == 0 {
		return nil
	}
	return cfg
}

func (c *Cluster) initPartition(p *partition, id int32, replicas []int32, created time.Time, rate float64) {
	p.id, p.replicas, p.created, p.rate = id, replicas, created, rate
	p.rate0 = rate
	p.phase = c.rng.Float64() * 2 * math.Pi
	p.wobble = c.wobble
	p.isr = make([]int32, 0, len(replicas))
	for _, r := range replicas {
		if c.byID[r].up {
			p.isr = append(p.isr, r)
		}
	}
	p.leader = -1
	if len(p.isr) > 0 {
		p.leader = p.isr[0]
	}
}

func (c *Cluster) recomputeRate(tp *topic) {
	tp.rate = 0
	for i := range tp.parts {
		tp.rate += tp.parts[i].rate
	}
}

// addGroup creates a group at now (mu held).
func (c *Cluster) addGroup(gs GroupSpec, now time.Time) error {
	if gs.Name == "" {
		return fmt.Errorf("sim: group without a name")
	}
	if _, dup := c.byGroup[gs.Name]; dup {
		return fmt.Errorf("sim: group %q already exists", gs.Name)
	}
	b := gs.Behaviour
	if b == "" {
		b = CaughtUp
	}
	if !b.valid() {
		return fmt.Errorf("sim: group %q: unknown behaviour %q", gs.Name, b)
	}
	topics := slices.Compact(slices.Sorted(slices.Values(gs.Topics)))
	for _, name := range topics {
		if c.byName[name] == nil {
			return fmt.Errorf("sim: group %q: unknown topic %q", gs.Name, name)
		}
	}
	g := &group{
		name: gs.Name, protocol: cmp.Or(gs.Protocol, defaultProtocol), topics: topics, members: max(1, gs.Members), behaviour: b, state: gs.State,
		rate: gs.RateMsgsPerSec, lag: gs.Lag, every: gs.CommitEvery,
		delta:   500*time.Millisecond + time.Duration(c.rng.Float64()*float64(1500*time.Millisecond)),
		coord:   c.rng.IntN(len(c.brokers)),
		host:    fmt.Sprintf("10.%d.%d.%d", 1+c.rng.IntN(250), c.rng.IntN(250), 1+c.rng.IntN(250)),
		anchors: map[string][]anchor{}, generation: 1,
		offPart: c.offsetsPartitionOf(gs.Name),
		manual:  gs.Manual, frozen: frozenOf(topics, gs.Frozen, c.partitionsOfRanks(gs.Gone, max(1, gs.Members), gs.Range, topics, nil)), hosts: max(1, gs.Hosts), rackPerHost: gs.RackPerHost, ranged: gs.Range, instances: slices.Clone(gs.Instances), threads: max(0, gs.Threads), churn: gs.Churn, born: now.Add(-gs.Aged),
	}
	if gs.Host != "" {
		g.host = gs.Host
	}
	g.rackBase = g.coord
	c.followOffsetsLeader(g) // the coordinator is the leader of its partition of __consumer_offsets, when the cluster has one
	var err error
	if g.typ, g.share, err = shareOf(gs); err != nil {
		return err
	}
	gs.Consumer = gs.Consumer || gs.Type == "consumer"
	if g.rebal, err = newRebalanceState(gs, now); err != nil {
		return err
	}
	if b != Stopped && b != NoPosition && g.typ != "share" { // a share group has no commit; a group NoPosition never commits
		g.commitsFrom = now
	}
	for i := 0; i < g.members; i++ {
		g.memberIDs = append(g.memberIDs, g.name+"-"+hexID(c.rng))
	}
	for _, name := range g.topics {
		if g.typ != "share" {
			g.anchors[name] = c.initialAnchors(g, c.byName[name], now)
		}
	}
	i := sort.Search(len(c.groups), func(i int) bool { return c.groups[i].name >= g.name })
	c.groups = slices.Insert(c.groups, i, g)
	c.byGroup[g.name] = g
	return nil
}

// initialAnchors gives a group its starting position on a topic: caught
// up, a fixed lag behind, or (growing) at its initial lag, from where it
// falls further behind.
func (c *Cluster) initialAnchors(g *group, tp *topic, now time.Time) []anchor {
	out := make([]anchor, len(tp.parts))
	for i := range tp.parts {
		p := &tp.parts[i]
		var commit int64
		switch {
		case g.behaviour == NoPosition:
			commit = noCommit
		case g.frozen[tpart{tp.name, p.id}]:
			commit = max(0, p.endAt(now)-g.lagFor(p))
		case g.behaviour == CaughtUp:
			commit = p.endAt(now.Add(-g.delta))
		case g.behaviour == Lagging || g.behaviour == Stopped || g.behaviour == Stuck || g.behaviour == Draining:
			commit = max(0, p.endAt(now)-g.lagFor(p))
		default:
			commit = max(0, p.endAt(now)-g.lag)
		}
		out[i] = anchor{commit: commit, at: now}
	}
	return out
}

// anchorsFor returns the anchors of g on tp, one per partition, creating
// the missing ones at offset 0 (new partitions start empty), or without an
// offset for a stopped group, which has consumed nothing there.
func (c *Cluster) anchorsFor(g *group, tp *topic, now time.Time) []anchor {
	a := g.anchors[tp.name]
	for len(a) < len(tp.parts) {
		var commit int64
		if g.behaviour == Stopped || g.behaviour == NoPosition {
			commit = noCommit
		}
		a = append(a, anchor{commit: commit, at: now})
	}
	g.anchors[tp.name] = a
	return a
}

// reanchor restarts the behaviour of g from its current positions.
func (c *Cluster) reanchor(g *group, now time.Time) {
	sum := c.groupRate(g)
	for _, name := range g.topics {
		tp := c.byName[name]
		a := c.anchorsFor(g, tp, now)
		for i := range tp.parts {
			a[i] = anchor{commit: g.commitAt(name, &tp.parts[i], a[i], sum, now), at: now}
		}
	}
}

// commitAt is the committed offset of g on p at now, given its anchor and
// sum, the production rate of its topics.
func (g *group) commitAt(topic string, p *partition, a anchor, sum float64, now time.Time) int64 {
	if g.frozen[tpart{topic, p.id}] {
		return a.commit
	}
	if sp, ok := g.slow[tpart{topic, p.id}]; ok && now.After(g.slowFrom) {
		// Only the date read matters: commitAt is also called at past dates.
		end := p.endAt(now)
		return min(end, max(sp.base, sp.base+int64(sp.factor*float64(end-p.endAt(g.slowFrom)))))
	}
	switch g.behaviour {
	case CaughtUp:
		// A classic group commits nothing while it rebalances.
		if start, paused := g.rebal.pausedAt(now); paused && !g.rebal.consumer && !g.manual {
			now = start
		}
		if g.every > 0 {
			now = now.Truncate(g.every)
		}
		return max(a.commit, p.endAt(now.Add(-g.delta)))
	case Lagging:
		return max(a.commit, p.endAt(now)-g.lagFor(p))
	case Growing, Draining:
		share := 0.5
		if g.behaviour == Draining {
			share = 2
		}
		if g.rate > 0 && sum > 0 {
			share = g.rate / sum
		}
		// A read dated before the anchor (the clock moved on between the two) gives the anchor, never a position back.
		return min(a.commit+int64(p.rate*share*max(0, now.Sub(a.at).Seconds())), max(a.commit, p.endAt(now)))
	default:
		return a.commit
	}
}

// groupRate is the production rate of the topics of g, the base its
// consumption is spread over.
func (c *Cluster) groupRate(g *group) float64 {
	sum := 0.0
	for _, name := range g.topics {
		sum += c.byName[name].rate
	}
	return sum
}

func (g *group) lagFor(p *partition) int64 {
	if g.lag > 0 {
		return g.lag
	}
	return int64(p.rate*groupLagDefaultSecs) + 1
}

// groupsOf lists the groups reading topic name.
func (c *Cluster) groupsOf(name string) []*group {
	var out []*group
	for _, g := range c.groups {
		if slices.Contains(g.topics, name) {
			out = append(out, g)
		}
	}
	return out
}

// noisePeriod and noiseAmplitude shape the deterministic noise of the
// production: time itself wobbles by the amplitude, in seconds, so that the
// rate stays within 5 % of its mean and offsets never go back.
const (
	noisePeriod    = 300.0
	noiseAmplitude = 0.05 * noisePeriod / (2 * math.Pi)
)

// endAt is the end offset at t: the messages present at creation, then the
// rate integrated since, with the noise.
func (p *partition) endAt(t time.Time) int64 {
	return p.generatedAt(t) + p.writtenAt(t)
}

// generatedAt is the end offset at t without the messages written by hand.
func (p *partition) generatedAt(t time.Time) int64 {
	if ph := p.phaseAt(t); ph != nil {
		return ph.end + int64(ph.rate*t.Sub(ph.from).Seconds())
	}
	secs := t.Sub(p.created).Seconds()
	if secs <= 0 {
		return p.base
	}
	if p.burst != nil {
		return p.base + p.burst.messages(secs, p.rate0)
	}
	wobble := math.Sin(2*math.Pi*secs/noisePeriod+p.phase) - math.Sin(p.phase)
	return p.base + int64(p.rate0*(secs+p.wobble*wobble))
}

// sizeLimitsOf reads retention.bytes (0 when none, or when the topic does not delete) and segment.bytes
// (1 GiB when not set) of a topic's configuration.
func sizeLimitsOf(cfg map[string]string) (limit, segment int64) {
	segment = 1 << 30
	if v, err := strconv.ParseInt(cfg["segment.bytes"], 10, 64); err == nil && v > 0 {
		segment = v
	}
	if policy := cfg["cleanup.policy"]; policy != "" && !strings.Contains(policy, "delete") {
		return 0, segment
	}
	if v, err := strconv.ParseInt(cfg["retention.bytes"], 10, 64); err == nil && v > 0 {
		limit = v
	}
	return limit, segment
}

// writtenAt is the number of messages written by hand up to t: they count
// in the end offset from their production on, and in the start offset once
// they are older than the retention.
func (p *partition) writtenAt(t time.Time) int64 {
	if len(p.produced) == 0 {
		return 0
	}
	return int64(sort.Search(len(p.produced), func(i int) bool { return p.produced[i].at.After(t) }))
}

// startAt is the start offset at t: what is older than the retention is
// deleted, then what the size limit pushes out (sizeCut), nothing on a
// compacted topic, and nothing is read below what a purge deleted.
func (tp *topic) startAt(p *partition, t time.Time) int64 {
	start := p.floor
	if tp.retention > 0 {
		if cut := t.Add(-tp.retention); cut.After(p.created) {
			start = max(start, p.endAt(cut))
		}
	}
	return max(start, tp.sizeCut(p, t))
}

// retentionBytes is retention.bytes in force, -1 for no limit (and for a topic that does not delete).
func (tp *topic) retentionBytes() int64 {
	if tp.sizeLimit <= 0 {
		return -1
	}
	return tp.sizeLimit
}

// maxMessageBytes is max.message.bytes in force: the default of Kafka unless the topic sets it.
func (tp *topic) maxMessageBytes() int64 {
	if v, err := strconv.ParseInt(tp.config["max.message.bytes"], 10, 64); err == nil && v > 0 {
		return v
	}
	return 1048588
}

// sizeCut is the first offset that retention.bytes keeps, the way Kafka cuts: segments roll at fixed
// offsets, and the oldest one goes while the log without it is still at or over the limit. The log then
// weighs between the limit and the limit plus one segment. 0 when there is no limit or the log is under it.
func (tp *topic) sizeCut(p *partition, t time.Time) int64 {
	if tp.sizeLimit <= 0 || tp.msgBytes <= 0 {
		return 0
	}
	seg := max(1, tp.segBytes/tp.msgBytes)                  // messages in a segment
	limit := (tp.sizeLimit + tp.msgBytes - 1) / tp.msgBytes // messages the limit holds
	over := p.endAt(t) - limit
	if over < seg {
		return 0
	}
	return over / seg * seg
}

// sizeAt is the bytes of a complete replica of p at t.
func (tp *topic) sizeAt(p *partition, t time.Time) int64 {
	return (p.endAt(t) - tp.startAt(p, t)) * tp.msgBytes
}

// replicaSize is the bytes of the replica of p on b, given a complete one:
// a new replica fills up while it catches up, and one that comes back catches up on what it missed.
func (p *partition) replicaSize(b int32, full int64, now time.Time) int64 {
	for i := range p.catch {
		if cu := &p.catch[i]; cu.broker == b {
			if cu.fresh {
				return int64(float64(full) * cu.shareAt(now))
			}
			// A replica that comes back misses what was written while it was away, and copies it from the leader: its size climbs
			// back toward the complete one.
			return full - int64(float64(cu.total)*(1-cu.shareAt(now)))
		}
	}
	return full
}

// shareAt is the part of its bytes cu has copied at now.
func (cu *catchup) shareAt(now time.Time) float64 {
	switch {
	case cu.paused || !now.After(cu.at):
		return cu.share
	case !now.Before(cu.until):
		return 1
	}
	return cu.share + (1-cu.share)*now.Sub(cu.at).Seconds()/cu.until.Sub(cu.at).Seconds()
}

// run (re)starts cu at now, copying what is left at rate bytes per second.
func (cu *catchup) run(now time.Time, rate int64) {
	cu.share, cu.at, cu.paused = cu.shareAt(now), now, false
	left := time.Duration((1 - cu.share) * float64(cu.total) / float64(rate) * float64(time.Second))
	cu.until = now.Add(max(left, cu.from.Add(defaultMinRejoin).Sub(now)))
}

// pause stops cu at now, keeping what it copied.
func (cu *catchup) pause(now time.Time) {
	if !cu.paused {
		cu.share, cu.at, cu.paused = cu.shareAt(now), now, true
	}
}

// copyRate is the bytes per second a replica on b copies: a new one is held
// by the throttle of its broker, shared between its new replicas being copied.
func (c *Cluster) copyRate(b int32, fresh bool, copies int64) int64 {
	rate := defaultRecovery
	if t := c.byID[b].throttle; fresh && t > 0 {
		rate = min(rate, max(1, t/copies))
	}
	return rate
}

// startCatchup has the replica of p on b copy what it misses: total bytes
// for a new copy, or, for a paused one, what it had not copied and what was
// written while it was paused. Without a leader, the copy waits.
func (c *Cluster) startCatchup(tp *topic, p *partition, b int32, now time.Time, total int64, fresh bool) {
	i := slices.IndexFunc(p.catch, func(cu catchup) bool { return cu.broker == b })
	switch {
	case i < 0:
		p.catch = append(p.catch, catchup{broker: b, at: now, total: total, fresh: fresh, paused: true})
		i = len(p.catch) - 1
	case !p.catch[i].paused || p.leader < 0 || p.catch[i].stalledFrom != 0:
		return
	default:
		cu := &p.catch[i]
		missed := int64(p.rate*now.Sub(cu.at).Seconds()) * tp.msgBytes
		if sum := cu.total + missed; sum > 0 {
			cu.share = cu.share * float64(cu.total) / float64(sum)
			cu.total = sum
		}
	}
	cu := &p.catch[i]
	cu.from = now
	if p.leader >= 0 {
		cu.run(now, c.copyRate(b, cu.fresh, 1)) // shared with the others by rethrottle
	}
}

// joinISR adds b to the ISR, kept in replica order.
func (p *partition) joinISR(b int32) {
	ri := slices.Index(p.replicas, b)
	pos := len(p.isr)
	for i, m := range p.isr {
		if slices.Index(p.replicas, m) > ri {
			pos = i
			break
		}
	}
	p.isr = slices.Insert(p.isr, pos, b)
}

// moveDone says that every target replica of the reassignment is in the ISR.
func (p *partition) moveDone() bool {
	for _, b := range p.move.target {
		if !slices.Contains(p.isr, b) {
			return false
		}
	}
	return true
}

// finishMove settles a reassignment: the leaving replicas disappear, the
// leader is re-elected when it left, the epoch moves.
func (p *partition) finishMove() {
	target := p.move.target
	p.move = nil
	p.replicas = append(p.replicas[:0], target...)
	p.isr = slices.DeleteFunc(p.isr, func(b int32) bool { return !slices.Contains(target, b) })
	p.catch = slices.DeleteFunc(p.catch, func(cu catchup) bool { return !slices.Contains(target, cu.broker) })
	if !slices.Contains(p.isr, p.leader) {
		p.leader = p.isr[0]
	}
	p.epoch++
}

// electAfterShrink gives p a leader from its ISR when its leader left it, or
// takes it offline, every copy paused for want of a source. Called once
// the ISR has lost members.
func (p *partition) electAfterShrink(last []int32, now time.Time) {
	if p.leader >= 0 && slices.Contains(p.isr, p.leader) {
		return
	}
	if len(p.isr) > 0 {
		p.leader = p.isr[0]
		return
	}
	if p.leader >= 0 {
		p.lastISR = last
	}
	p.leader = -1
	for i := range p.catch {
		p.catch[i].pause(now)
	}
}

// newID returns a 22-character URL-safe id, like Kafka cluster and topic ids.
func newID(r *rand.Rand) string {
	var b [16]byte
	for i := range b {
		b[i] = byte(r.UintN(256))
	}
	return base64.RawURLEncoding.EncodeToString(b[:])
}

func hexID(r *rand.Rand) string {
	const digits = "0123456789abcdef"
	var b [32]byte
	for i := range b {
		b[i] = digits[r.IntN(16)]
	}
	return string(b[:])
}
