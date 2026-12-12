package sim

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"slices"
	"time"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

// The runs of the brokers (Spec.Runs). A real cluster tells them in the log of metadata: the registration of an
// incarnation (with the epoch of its session and its log directories), the request of a controlled shutdown, the
// isolement of the broker; and the quorum tells when each broker fetched last. The simulator has no log, so it tells
// the same facts itself (source.BrokerRunner) from the three gestures StopBroker, KillBroker and StartBroker. The
// gaps are those of the bench of 29/11 (3.9.2 and 4.4.0): a stop asked leaves 0.5 s after the shutdown was asked and
// its last fetch comes 0.3 s after the isolement; a process killed is isolated 9 s after, its last fetch is the
// instant it died. Kafka 4.4 isolates a stopped broker twice in the same epoch: so does the simulator.
const (
	stopAskedMs   = 500   // between the request of the shutdown and the isolement of a clean stop
	stopFetchMs   = 300   // the last fetch of a clean stop, after its isolement
	killSessionMs = 9_000 // the isolement of a killed broker, after its death
)

// DirChange is what a broker finds of its second log directory when it starts again.
type DirChange int

const (
	DirsSame DirChange = iota // the same two directories
	DirsLost                  // the second is gone (a disk that does not come back): the broker starts with one
	DirsNew                   // the second is a new one (a disk that was replaced): another UUID
)

type brokerRuns struct {
	all   []source.BrokerRun
	state map[int32]*runState
	epoch int64
}

type runState struct {
	gen       int   // incarnations so far
	dirGen    int   // generation of the UUID of the second directory
	lastFetch int64 // ms, of the broker that is down; 0: still fetching or never
}

func (c *Cluster) initRuns(now time.Time, shared []int32) {
	c.runs = &brokerRuns{state: map[int32]*runState{}, epoch: 1000}
	for _, b := range c.brokers {
		b.sharedDisk = slices.Contains(shared, b.id)
		c.runs.state[b.id] = &runState{}
		c.register(b, now.UnixMilli(), false)
	}
}

// uuid is a stable identifier of a thing of the broker: Kafka's text form.
func uuid(parts ...any) string {
	h := sha256.Sum256([]byte(fmt.Sprint(parts...)))
	var id [16]byte
	copy(id[:], h[:16])
	binary.BigEndian.PutUint16(id[:2], binary.BigEndian.Uint16(id[:2])|1) // never the zero id
	return kafkaclient.TopicIDString(id)
}

// register tells the registration of a new incarnation of the broker. Called with mu held.
func (c *Cluster) register(b *broker, at int64, lostDir bool) {
	st := c.runs.state[b.id]
	st.gen++
	st.lastFetch = 0
	c.runs.epoch += 10
	dirs := []string{uuid("dir", b.id, 1)}
	if b.dir2 != "" && !lostDir {
		dirs = append(dirs, uuid("dir", b.id, 2, st.dirGen))
	}
	c.runs.all = append(c.runs.all, source.BrokerRun{Broker: b.id, At: at, Epoch: c.runs.epoch, Kind: source.BrokerRunRegistered,
		Incarnation: uuid("inc", b.id, st.gen), Dirs: dirs})
}

func (c *Cluster) epochOf(b *broker) int64 {
	for i := len(c.runs.all) - 1; i >= 0; i-- {
		if r := c.runs.all[i]; r.Broker == b.id && r.Kind == source.BrokerRunRegistered {
			return r.Epoch
		}
	}
	return 0
}

// StopBroker stops a broker as an operator does: the controlled shutdown is asked, the broker is isolated, then it
// stops. The isolement is told twice, as Kafka 4.4 does.
func (c *Cluster) StopBroker(id int32) error {
	return c.leave(id, func(b *broker, now int64) {
		ep := c.epochOf(b)
		c.runs.all = append(c.runs.all,
			source.BrokerRun{Broker: id, At: now - stopAskedMs, Epoch: ep, Kind: source.BrokerRunShutdown},
			source.BrokerRun{Broker: id, At: now, Epoch: ep, Kind: source.BrokerRunFenced},
			source.BrokerRun{Broker: id, At: now + 20, Epoch: ep, Kind: source.BrokerRunFenced})
		c.runs.state[id].lastFetch = now + stopFetchMs
	})
}

// KillBroker kills the process: nothing is asked, the controller isolates the broker when its session ends.
func (c *Cluster) KillBroker(id int32) error {
	return c.leave(id, func(b *broker, now int64) {
		ep := c.epochOf(b)
		c.runs.all = append(c.runs.all, source.BrokerRun{Broker: id, At: now + killSessionMs, Epoch: ep, Kind: source.BrokerRunFenced})
		c.runs.state[id].lastFetch = now
	})
}

func (c *Cluster) leave(id int32, tell func(*broker, int64)) error {
	c.sync()
	c.mu.Lock()
	b := c.byID[id]
	switch {
	case b == nil:
		c.mu.Unlock()
		return fmt.Errorf("sim: unknown broker %d", id)
	case c.runs == nil:
		c.mu.Unlock()
		return fmt.Errorf("sim: the cluster does not tell the runs of its brokers (Spec.Runs)")
	case b.up:
		tell(b, c.now().UnixMilli())
	}
	c.mu.Unlock()
	return c.BrokerDown(id)
}

// StartBroker starts the broker again, as a new incarnation, its second directory as dirs says.
func (c *Cluster) StartBroker(id int32, dirs DirChange) error {
	c.sync()
	c.mu.Lock()
	b := c.byID[id]
	if b == nil || c.runs == nil {
		c.mu.Unlock()
		return fmt.Errorf("sim: broker %d unknown, or the cluster does not tell the runs of its brokers (Spec.Runs)", id)
	}
	if dirs == DirsNew {
		c.runs.state[id].dirGen++
	}
	if !b.up {
		c.register(b, c.now().UnixMilli(), dirs == DirsLost)
	}
	c.mu.Unlock()
	if err := c.BrokerUp(id); err != nil {
		return err
	}
	if dirs == DirsLost && b.dir2 != "" {
		return c.SetLogDirOffline(id)
	}
	return c.SetLogDirOnlineIfOff(id, dirs != DirsLost)
}

// SetLogDirOnlineIfOff brings the second directory back when it was off and want says so (a broker that starts with
// its two directories finds the failed one again).
func (c *Cluster) SetLogDirOnlineIfOff(id int32, want bool) error {
	c.mu.Lock()
	b := c.byID[id]
	off := b != nil && b.dir2 != "" && b.dir2Off
	c.mu.Unlock()
	if !want || !off {
		return nil
	}
	return c.SetLogDirOnline(id)
}

// BrokerRuns tells the facts dated after since, up to until (ms), in the order of their dates.
func (c *Cluster) BrokerRuns(since, until int64) []source.BrokerRun {
	c.sync()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.runs == nil {
		return nil
	}
	var out []source.BrokerRun
	for _, r := range c.runs.all {
		if r.At > since && r.At <= until {
			out = append(out, r)
		}
	}
	slices.SortStableFunc(out, func(a, b source.BrokerRun) int { return int(a.At - b.At) })
	return out
}

var _ source.BrokerRunner = (*Cluster)(nil)

// TellsRuns says whether the cluster tells the runs of its brokers (Spec.Runs): without it BrokerRuns is mute, and
// the collector must not take its silence for "no restart" (source.RunnerOf).
func (c *Cluster) TellsRuns() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.runs != nil
}

// fetchesOfRuns completes the quorum with the fetches of the brokers: the brokers up fetch now, those that left
// kept the date of their last fetch. Called with mu held, by quorum.
func (c *Cluster) fetchesOfRuns(q *source.Quorum, at int64) {
	if c.runs == nil {
		return
	}
	if q.LastFetch == nil {
		q.LastFetch = map[int32]int64{}
	}
	for _, b := range c.brokers {
		switch {
		case b.up && b.id != q.LeaderID:
			q.LastFetch[b.id] = at
		case !b.up && c.runs.state[b.id].lastFetch > 0:
			q.LastFetch[b.id] = c.runs.state[b.id].lastFetch
		}
	}
}

// jbodSpec is a cluster of six brokers (three racks) with two log directories each and the runs of the brokers told
// (lot A2b of v32): the broker 2 restarts five times, alternately asked and killed; the 4 leaves cleanly and stays
// away; the 5 restarts once, then is killed and returns with its second directory gone; the 3 and the 6 have their two directories on
// one disk.
func jbodSpec() Spec {
	s := Spec{
		Seed:              32,
		MachinesPerRack:   1,
		BrokersPerMachine: 2,
		SecondLogDir:      true,
		Runs:              true,
		SharedDisk:        []int32{3, 6},
		SmallSecondDir:    true,
		Topics: []TopicSpec{
			{Name: "__consumer_offsets", Partitions: 12, RF: 3, Compact: true, Internal: true},
			{Name: "orders", Partitions: 12, RF: 3, RateMsgsPerSec: 40, MsgBytes: 512},
			{Name: "clickstream", Partitions: 12, RF: 3, RateMsgsPerSec: 60},
			{Name: "payments", Partitions: 6, RF: 3, Messages: 600},
		},
		Groups: []GroupSpec{{Name: "billing", Topics: []string{"orders"}, Members: 2}},
	}
	for k := range 5 {
		down := 10*time.Second + time.Duration(k)*40*time.Second
		stop := func(c *Cluster) { _ = c.StopBroker(2) }
		if k%2 == 1 {
			stop = func(c *Cluster) { _ = c.KillBroker(2) }
		}
		s.Script = append(s.Script, Step{After: down, Do: stop},
			Step{After: down + 20*time.Second, Do: func(c *Cluster) { _ = c.StartBroker(2, DirsSame) }})
	}
	// The 5 is seen once with its two directories (the first registration a capture sees only notes the incarnation), so that the
	// directory it loses at its return can be compared.
	s.Script = append(s.Script,
		Step{After: 15 * time.Second, Do: func(c *Cluster) { _ = c.StopBroker(5) }},
		Step{After: 35 * time.Second, Do: func(c *Cluster) { _ = c.StartBroker(5, DirsSame) }},
		Step{After: 60 * time.Second, Do: func(c *Cluster) { _ = c.StopBroker(4) }},
		Step{After: 100 * time.Second, Do: func(c *Cluster) { _ = c.KillBroker(5) }},
		Step{After: 130 * time.Second, Do: func(c *Cluster) { _ = c.StartBroker(5, DirsLost) }})
	return s
}
