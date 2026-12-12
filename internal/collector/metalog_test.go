package collector

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/metalog"
	"koncierge/internal/metalog/metalogtest"
	"koncierge/internal/sim"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// The delays of the reader in the tests: the real ones are a second of wait for a fetch, 15 s for a step,
// 5 s and a minute between two tries (the reader waits in real time, whatever the clock of the collector).
var metaDelays = metalog.Options{Step: 400 * time.Millisecond, MaxWait: 40 * time.Millisecond, ErrorRetry: 40 * time.Millisecond, DeniedRetry: 120 * time.Millisecond}

// metaRig is a collector whose cluster declares the controllers of a fake controller that holds a bench log.
type metaRig struct {
	*rig
	ctl *metalogtest.Controller
}

func newMetaRig(t *testing.T) *metaRig {
	t.Helper()
	ctl := metalogtest.New(t, metalogtest.Config{User: "reader", Password: "secret"})
	if err := ctl.Log().LoadCapture("../metalog/testdata/3.9.2/topic_create.batches"); err != nil {
		t.Fatal(err)
	}
	r := newRig(t)
	r.cfg.Controller = &config.Controller{Addresses: []string{ctl.Addr()}, SASL: config.SASL{Mechanism: "PLAIN", Username: "reader", Password: "secret"}}
	r.coll = New(r.cfg, r.sim, r.hist, Options{Clock: r.clk, MetaLog: metaDelays})
	return &metaRig{rig: r, ctl: ctl}
}

// until waits for cond, for a long time: the cores of the VM are slow.
func (r *metaRig) until(what string, cond func(h *MetaLogHealth) bool) *MetaLogHealth {
	r.t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		if h := r.coll.Health().MetaLog; h != nil && cond(h) {
			return h
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("waited for %s: %+v", what, r.coll.Health().MetaLog)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// run collects in a goroutine until the end of the test, as the registry does.
func (r *metaRig) run() (stop func()) {
	ctx, cancel := context.WithCancel(r.ctx)
	done := make(chan struct{})
	go func() { defer close(done); r.coll.Run(ctx) }()
	stopped := false
	stop = func() {
		if !stopped {
			stopped = true
			cancel()
			<-done
		}
	}
	r.t.Cleanup(stop)
	return stop
}

// Without a controller section there is no reader and no field: the state of the collection reads as in the v10.
func TestWithoutAControllerSectionThereIsNoMetaLog(t *testing.T) {
	r := &metaRig{rig: newRig(t)}
	stop := r.run()
	time.Sleep(200 * time.Millisecond)
	if h := r.coll.Health(); h.MetaLog != nil {
		t.Errorf("a reader without a section: %+v", h.MetaLog)
	}
	stop()
	raw, err := json.Marshal(r.coll.Health())
	if err != nil {
		t.Fatal(err)
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(raw, &keys); err != nil {
		t.Fatal(err)
	}
	for k := range keys {
		if strings.Contains(k, "metadata") || strings.Contains(k, "meta_log") {
			t.Errorf("the state of the collection says %q without a section: %s", k, raw)
		}
	}
}

// A controller that can be read is live, and says where the reader stands in its log; the reader is closed
// with the collection.
func TestAReadableControllerIsLiveAndClosesWithTheCollection(t *testing.T) {
	r := newMetaRig(t)
	stop := r.run()
	hw := r.ctl.Log().HighWatermark()
	h := r.until("a live reader at the high watermark", func(h *MetaLogHealth) bool { return h.State == "live" && h.Offset == hw })
	if h.HighWatermark != hw || h.CaughtUpAt == 0 || h.StartedAt == 0 || h.Error != "" || h.Right != "" || h.Gaps != 0 {
		t.Errorf("health: %+v (high watermark %d)", h, hw)
	}
	// What follows is read, and what the decoder sets aside is counted.
	r.ctl.Log().Append(start.UnixMilli(), metalogtest.UnknownRecord(250, 0), metalogtest.TopicRecord("later", [16]byte{9}))
	end := r.ctl.Log().HighWatermark()
	h = r.until("the new records", func(h *MetaLogHealth) bool { return h.Offset == end })
	if len(h.Records) != 1 || h.Records[0].Type != 250 || h.Records[0].N != 1 || h.Records[0].Reason != metalog.UnknownType {
		t.Errorf("counts: %+v", h.Records)
	}

	stop()
	if r.coll.Health().MetaLog != nil {
		t.Errorf("a reader stays after the collection: %+v", r.coll.Health().MetaLog)
	}
	fetches := r.ctl.Count(kmsg.Fetch)
	time.Sleep(250 * time.Millisecond)
	if n := r.ctl.Count(kmsg.Fetch); n != fetches {
		t.Errorf("the reader still fetches after the collection: %d then %d", fetches, n)
	}
}

// A refusal is told with the right the controller wants, a controller that does not answer is told as failing,
// and the reader comes back to live once it can read, with no restart.
func TestARefusedControllerIsDeniedWithItsRightAndComesBack(t *testing.T) {
	r := newMetaRig(t)
	r.ctl.Refuse(true, false)
	r.run()
	h := r.until("a denied reader", func(h *MetaLogHealth) bool { return h.State == "denied" })
	if h.Right != metalog.RightFetch || !strings.Contains(h.Error, "CLUSTER_AUTHORIZATION_FAILED") || h.ErrorAt == 0 {
		t.Errorf("denied on the fetch: %+v", h)
	}
	r.ctl.Refuse(false, true)
	h = r.until("the right of DescribeQuorum", func(h *MetaLogHealth) bool { return h.State == "denied" && h.Right == metalog.RightDescribe })
	if !strings.Contains(h.Error, "describe quorum") {
		t.Errorf("denied on DescribeQuorum: %+v", h)
	}
	r.ctl.Mute(true)
	r.ctl.Refuse(false, false)
	h = r.until("a failing reader", func(h *MetaLogHealth) bool { return h.State == "failing" })
	if h.Right != "" || h.Error == "" {
		t.Errorf("failing: %+v", h)
	}
	r.ctl.Mute(false)
	h = r.until("a live reader", func(h *MetaLogHealth) bool { return h.State == "live" })
	if h.Right != "" || h.Error == "" {
		t.Errorf("live again keeps the last error, not the right: %+v", h)
	}
}

// Whether the reader cannot be read is for the problem to say, and the state of the reader is not that of the
// record: Unreadable is true for a refusal and a failure only, not while the reader starts.
func TestMetaLogHealthSaysWhenTheLogCannotBeRead(t *testing.T) {
	for state, want := range map[string]bool{"starting": false, "live": false, "closed": false, "denied": true, "failing": true} {
		if got := (&MetaLogHealth{State: state}).Unreadable(); got != want {
			t.Errorf("%s: %v", state, got)
		}
	}
	if (*MetaLogHealth)(nil).Unreadable() {
		t.Error("no reader is not an unreadable log")
	}
}

// A section whose connection cannot be built (a certificate file that is gone) is a reader that fails, not a
// collection that stops: the problem says why.
func TestAControllerWhoseConnectionCannotBeBuiltIsFailing(t *testing.T) {
	r := newRig(t)
	r.cfg.Controller = &config.Controller{Addresses: []string{"127.0.0.1:1"}, TLS: config.TLS{Enabled: true, CAFile: "/nonexistent/koncierge-ca.pem"}}
	r.coll = New(r.cfg, r.sim, r.hist, Options{Clock: r.clk, MetaLog: metaDelays})
	mr := &metaRig{rig: r}
	mr.run()
	h := mr.until("a failing reader", func(h *MetaLogHealth) bool { return h.State == "failing" })
	if h.Error == "" || !h.Unreadable() {
		t.Errorf("health: %+v", h)
	}
}

// ---------------------------------------------------------------- the dates of the log (step 8)

// scripted is a source whose topologies are those of the simulator after a hook, and that is told
// when the log of the metadata records a configuration (the methods of the source that read Kafka).
type scripted struct {
	source.Source
	mu      sync.Mutex
	hook    func(*source.Topology)
	topics  []string
	brokers int
	asked   map[string]bool
}

func (s *scripted) Topology(ctx context.Context) (*source.Topology, error) {
	topo, err := s.Source.Topology(ctx)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	hook := s.hook
	s.mu.Unlock()
	if hook != nil {
		hook(topo)
	}
	return topo, nil
}

func (s *scripted) set(hook func(*source.Topology)) {
	s.mu.Lock()
	s.hook = hook
	s.mu.Unlock()
}

func (s *scripted) AskConfig(topic string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.topics = append(s.topics, topic)
	if s.asked == nil {
		s.asked = map[string]bool{}
	}
	s.asked[topic] = true
}

func (s *scripted) AskBrokerConfigs() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.brokers++
}

// take says whether the topic was asked since the last time, and forgets it.
func (s *scripted) take(topic string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	was := s.asked[topic]
	delete(s.asked, topic)
	return was
}

func (s *scripted) calls() ([]string, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.topics), s.brokers
}

// metaWorld is a collector of the simulator that reads a fake controller, whose captures are made by hand.
type metaWorld struct {
	*metaRig
	src *scripted
	// log is the logger of the collector that a restart makes (nil: the default one).
	log *slog.Logger
}

// newMetaWorld opens the reader at once; muted leaves the controller silent until it is told otherwise.
func newMetaWorld(t *testing.T, delays metalog.Options, muted bool) *metaWorld {
	t.Helper()
	ctl := metalogtest.New(t, metalogtest.Config{User: "reader", Password: "secret"})
	if err := ctl.Log().LoadCapture("../metalog/testdata/3.9.2/topic_create.batches"); err != nil {
		t.Fatal(err)
	}
	ctl.Mute(muted)
	r := newRig(t)
	src := &scripted{Source: r.sim}
	r.cfg.Controller = &config.Controller{Addresses: []string{ctl.Addr()}, SASL: config.SASL{Mechanism: "PLAIN", Username: "reader", Password: "secret"}}
	r.coll = New(r.cfg, src, r.hist, Options{Clock: r.clk, MetaLog: delays})
	ctx, cancel := context.WithCancel(r.ctx)
	t.Cleanup(func() { cancel(); r.coll.stopMetaLog() })
	r.coll.StartMetaLog(ctx)
	return &metaWorld{metaRig: &metaRig{rig: r, ctl: ctl}, src: src}
}

// ready waits until the reader is live and has read the whole log.
func (w *metaWorld) ready() {
	w.t.Helper()
	w.until("a live reader at the high watermark", func(h *MetaLogHealth) bool {
		return h.State == "live" && h.Offset == w.ctl.Log().HighWatermark() && h.CaughtUpAt != 0
	})
}

// settle waits until the reader has handed over everything the log holds to the collector: it has read to the
// high watermark, and asked for more after that.
func (w *metaWorld) settle() {
	w.t.Helper()
	w.ready()
	from := w.ctl.Count(kmsg.Fetch)
	deadline := time.Now().Add(15 * time.Second)
	for w.ctl.Count(kmsg.Fetch) < from+2 {
		if time.Now().After(deadline) {
			w.t.Fatal("the reader does not fetch")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// record writes records in the log, dated at, and waits for the reader to hand them over.
func (w *metaWorld) record(at time.Time, values ...[]byte) {
	w.t.Helper()
	w.ctl.Log().Append(at.UnixMilli(), values...)
	w.settle()
}

// peek reads the topology the next capture will read.
func (w *metaWorld) peek() *source.Topology {
	w.t.Helper()
	topo, err := w.src.Topology(w.ctx)
	if err != nil {
		w.t.Fatal(err)
	}
	return topo
}

func idOf(t *testing.T, topo *source.Topology, name string) [16]byte {
	t.Helper()
	tp := topo.Topic(name)
	if tp == nil {
		t.Fatalf("no topic %s", name)
	}
	raw, err := base64.RawURLEncoding.DecodeString(tp.ID)
	if err != nil || len(raw) != 16 {
		t.Fatalf("id of %s: %q %v", name, tp.ID, err)
	}
	return [16]byte(raw)
}

func partOf(topo *source.Topology, topic string, id int32) *source.Partition {
	return &topo.Topic(topic).Partitions[id]
}

func sp(s string) *string { return &s }

// inTopic runs f on the topic of a topology, with a configuration of its own (the simulator shares its maps).
func inTopic(name string, f func(tp *source.Topic)) func(*source.Topology) {
	return func(t *source.Topology) { f(t.Topic(name)) }
}

// metaGenre is one line of the table of the genres the log dates: how the cluster changes, and the records of
// the log that tell it with the value the capture reads (same) or with another (other).
type metaGenre struct {
	name, typ, subject string
	// prep and mutate act on the cluster before the first capture and between the two captures.
	prep, mutate func(w *metaWorld)
	same, other  func(t *testing.T, first, second *source.Topology) [][]byte
}

func hook(f func(*source.Topology)) func(w *metaWorld) { return func(w *metaWorld) { w.src.set(f) } }

func metaGenres() []metaGenre {
	leaderTo := func(f func(p *source.Partition)) func(w *metaWorld) {
		return hook(func(t *source.Topology) { f(partOf(t, "orders", 0)) })
	}
	one := func(v []byte) [][]byte { return [][]byte{v} }
	orders := func(t *testing.T, topo *source.Topology) [16]byte { return idOf(t, topo, "orders") }
	return []metaGenre{
		{name: "topic created", typ: store.EvTopicCreated, subject: "fresh",
			mutate: func(w *metaWorld) {
				if err := w.sim.CreateTopic(sim.TopicSpec{Name: "fresh", Partitions: 2, RF: 3}); err != nil {
					w.t.Fatal(err)
				}
			},
			same: func(t *testing.T, _, s *source.Topology) [][]byte {
				return one(metalogtest.TopicRecord("fresh", idOf(t, s, "fresh")))
			},
			other: func(t *testing.T, _, s *source.Topology) [][]byte {
				return one(metalogtest.TopicRecord("fresh", [16]byte{7}))
			}},
		{name: "topic deleted found by its id", typ: store.EvTopicDeleted, subject: "payments",
			mutate: func(w *metaWorld) {
				if err := w.sim.DeleteTopic("payments"); err != nil {
					w.t.Fatal(err)
				}
			},
			same: func(t *testing.T, f, _ *source.Topology) [][]byte {
				return one(metalogtest.RemoveTopicRecord(idOf(t, f, "payments")))
			},
			other: func(t *testing.T, f, _ *source.Topology) [][]byte {
				return one(metalogtest.RemoveTopicRecord([16]byte{7}))
			}},
		{name: "topic configuration set", typ: store.EvTopicConfigChanged, subject: "clickstream",
			mutate: hook(inTopic("clickstream", func(tp *source.Topic) { tp.Config = map[string]string{"retention.ms": "7200000"} })),
			same: func(t *testing.T, _, _ *source.Topology) [][]byte {
				return one(metalogtest.ConfigRecord(2, "clickstream", "retention.ms", sp("7200000")))
			},
			other: func(t *testing.T, _, _ *source.Topology) [][]byte {
				return one(metalogtest.ConfigRecord(2, "clickstream", "retention.ms", sp("1000")))
			}},
		{name: "topic configuration removed", typ: store.EvTopicConfigChanged, subject: "clickstream",
			prep:   hook(inTopic("clickstream", func(tp *source.Topic) { tp.Config = map[string]string{"retention.ms": "7200000"} })),
			mutate: hook(inTopic("clickstream", func(tp *source.Topic) { tp.Config = nil })),
			same: func(t *testing.T, _, _ *source.Topology) [][]byte {
				return one(metalogtest.ConfigRecord(2, "clickstream", "retention.ms", nil))
			},
			other: func(t *testing.T, _, _ *source.Topology) [][]byte {
				return one(metalogtest.ConfigRecord(2, "clickstream", "retention.ms", sp("1000")))
			}},
		{name: "broker configuration", typ: store.EvBrokerConfigChanged, subject: "3",
			prep: hook(func(t *source.Topology) { t.Broker(3).Config = map[string]string{"log.dirs": "/data"} }),
			mutate: hook(func(t *source.Topology) {
				t.Broker(3).Config = map[string]string{"log.dirs": "/data2"}
			}),
			same: func(t *testing.T, _, _ *source.Topology) [][]byte {
				return one(metalogtest.ConfigRecord(4, "3", "log.dirs", sp("/data2")))
			},
			other: func(t *testing.T, _, _ *source.Topology) [][]byte {
				return one(metalogtest.ConfigRecord(4, "3", "log.dirs", sp("/other")))
			}},
		{name: "broker joined by an unfencing", typ: store.EvBrokerJoined, subject: "3",
			prep:   func(w *metaWorld) { _ = w.sim.BrokerDown(3) },
			mutate: func(w *metaWorld) { _ = w.sim.BrokerUp(3) },
			same: func(*testing.T, *source.Topology, *source.Topology) [][]byte {
				return one(metalogtest.BrokerRegistrationChangeRecord(3, -1))
			},
			other: func(*testing.T, *source.Topology, *source.Topology) [][]byte {
				return [][]byte{metalogtest.BrokerRegistrationChangeRecord(3, 1), metalogtest.BrokerRegistrationChangeRecord(4, -1)}
			}},
		{name: "broker joined by a registration", typ: store.EvBrokerJoined, subject: "3",
			prep:   func(w *metaWorld) { _ = w.sim.BrokerDown(3) },
			mutate: func(w *metaWorld) { _ = w.sim.BrokerUp(3) },
			same: func(*testing.T, *source.Topology, *source.Topology) [][]byte {
				return one(metalogtest.RegisterBrokerRecord(3))
			},
			other: func(*testing.T, *source.Topology, *source.Topology) [][]byte {
				return one(metalogtest.RegisterBrokerRecord(5))
			}},
		{name: "broker left by a fencing", typ: store.EvBrokerLeft, subject: "3",
			mutate: func(w *metaWorld) { _ = w.sim.BrokerDown(3) },
			same: func(*testing.T, *source.Topology, *source.Topology) [][]byte {
				return one(metalogtest.BrokerRegistrationChangeRecord(3, 1))
			},
			other: func(*testing.T, *source.Topology, *source.Topology) [][]byte {
				return one(metalogtest.BrokerRegistrationChangeRecord(3, -1))
			}},
		{name: "broker left by an unregistration", typ: store.EvBrokerLeft, subject: "3",
			mutate: func(w *metaWorld) { _ = w.sim.BrokerDown(3) },
			same: func(*testing.T, *source.Topology, *source.Topology) [][]byte {
				return one(metalogtest.UnregisterBrokerRecord(3))
			},
			other: func(*testing.T, *source.Topology, *source.Topology) [][]byte {
				return one(metalogtest.UnregisterBrokerRecord(5))
			}},
		{name: "leader changed", typ: store.EvLeaderChanged, subject: "orders/0",
			mutate: leaderTo(func(p *source.Partition) { p.Leader, p.LeaderEpoch = otherOf(p.Replicas, p.Leader), p.LeaderEpoch+1 }),
			same: func(t *testing.T, f, s *source.Topology) [][]byte {
				return one(metalogtest.PartitionChangeRecord(orders(t, s), 0, metalogtest.PartitionChange{Leader: metalogtest.Leader(partOf(s, "orders", 0).Leader)}))
			},
			other: func(t *testing.T, f, s *source.Topology) [][]byte {
				return one(metalogtest.PartitionChangeRecord(orders(t, s), 0, metalogtest.PartitionChange{Leader: metalogtest.Leader(partOf(f, "orders", 0).Leader)}))
			}},
		{name: "partition offline", typ: store.EvPartitionOffline, subject: "orders/0",
			mutate: leaderTo(func(p *source.Partition) { p.Leader, p.LeaderEpoch, p.ISR = -1, p.LeaderEpoch+1, nil }),
			same: func(t *testing.T, f, s *source.Topology) [][]byte {
				return one(metalogtest.PartitionChangeRecord(orders(t, s), 0, metalogtest.PartitionChange{Leader: metalogtest.Leader(-1)}))
			},
			other: func(t *testing.T, f, s *source.Topology) [][]byte {
				return one(metalogtest.PartitionChangeRecord(orders(t, s), 0, metalogtest.PartitionChange{Leader: metalogtest.Leader(2)}))
			}},
		{name: "partition online", typ: store.EvPartitionOnline, subject: "orders/0",
			prep:   leaderTo(func(p *source.Partition) { p.Leader, p.ISR = -1, nil }),
			mutate: leaderTo(func(p *source.Partition) { p.LeaderEpoch++ }),
			same: func(t *testing.T, f, s *source.Topology) [][]byte {
				return one(metalogtest.PartitionChangeRecord(orders(t, s), 0, metalogtest.PartitionChange{Leader: metalogtest.Leader(partOf(s, "orders", 0).Leader)}))
			},
			other: func(t *testing.T, f, s *source.Topology) [][]byte {
				return one(metalogtest.PartitionChangeRecord(orders(t, s), 0, metalogtest.PartitionChange{Leader: metalogtest.Leader(-1)}))
			}},
		{name: "isr shrunk", typ: store.EvISRShrunk, subject: "orders/0",
			mutate: leaderTo(func(p *source.Partition) { p.ISR = []int32{p.Replicas[0], p.Replicas[2]} }),
			same: func(t *testing.T, f, s *source.Topology) [][]byte {
				p := partOf(f, "orders", 0)
				return one(metalogtest.PartitionChangeRecord(orders(t, s), 0, metalogtest.PartitionChange{ISR: []int32{p.Replicas[2], p.Replicas[0]}})) // a set, not a list
			},
			other: func(t *testing.T, f, s *source.Topology) [][]byte {
				p := partOf(f, "orders", 0)
				return one(metalogtest.PartitionChangeRecord(orders(t, s), 0, metalogtest.PartitionChange{ISR: []int32{p.Replicas[0], p.Replicas[1]}}))
			}},
		{name: "isr expanded", typ: store.EvISRExpanded, subject: "orders/0",
			prep:   leaderTo(func(p *source.Partition) { p.ISR = []int32{p.Replicas[0]} }),
			mutate: leaderTo(func(p *source.Partition) { p.ISR = []int32{p.Replicas[0], p.Replicas[1]} }),
			same: func(t *testing.T, f, s *source.Topology) [][]byte {
				p := partOf(s, "orders", 0)
				return one(metalogtest.PartitionChangeRecord(orders(t, s), 0, metalogtest.PartitionChange{ISR: p.ISR}))
			},
			other: func(t *testing.T, f, s *source.Topology) [][]byte {
				p := partOf(s, "orders", 0)
				return one(metalogtest.PartitionChangeRecord(orders(t, s), 0, metalogtest.PartitionChange{ISR: []int32{p.Replicas[0], p.Replicas[2]}}))
			}},
		{name: "reassignment started", typ: store.EvReassignStarted, subject: "orders/0",
			mutate: leaderTo(func(p *source.Partition) { p.Adding, p.Removing = []int32{9}, []int32{p.Replicas[2]} }),
			same: func(t *testing.T, f, s *source.Topology) [][]byte {
				p := partOf(s, "orders", 0)
				return one(metalogtest.PartitionChangeRecord(orders(t, s), 0, metalogtest.PartitionChange{Replicas: p.Replicas, Adding: []int32{9}, Removing: p.Removing}))
			},
			other: func(t *testing.T, f, s *source.Topology) [][]byte {
				p := partOf(s, "orders", 0)
				return one(metalogtest.PartitionChangeRecord(orders(t, s), 0, metalogtest.PartitionChange{Replicas: p.Replicas, Adding: []int32{8}, Removing: p.Removing}))
			}},
		{name: "reassignment finished", typ: store.EvReassignFinished, subject: "orders/0",
			prep:   leaderTo(func(p *source.Partition) { p.Adding, p.Removing = []int32{9}, []int32{p.Replicas[2]} }),
			mutate: leaderTo(func(p *source.Partition) { p.Adding, p.Removing = nil, nil }),
			same: func(t *testing.T, f, s *source.Topology) [][]byte {
				return one(metalogtest.PartitionChangeRecord(orders(t, s), 0, metalogtest.PartitionChange{Adding: []int32{}, Removing: []int32{}}))
			},
			other: func(t *testing.T, f, s *source.Topology) [][]byte {
				return one(metalogtest.PartitionChangeRecord(orders(t, s), 0, metalogtest.PartitionChange{Adding: []int32{9}, Removing: []int32{partOf(f, "orders", 0).Replicas[2]}}))
			}},
		{name: "replicas changed", typ: store.EvReplicasChanged, subject: "orders/0",
			mutate: leaderTo(func(p *source.Partition) { p.Replicas = []int32{p.Replicas[0], p.Replicas[1], 9} }),
			same: func(t *testing.T, f, s *source.Topology) [][]byte {
				return one(metalogtest.PartitionChangeRecord(orders(t, s), 0, metalogtest.PartitionChange{Replicas: partOf(s, "orders", 0).Replicas}))
			},
			other: func(t *testing.T, f, s *source.Topology) [][]byte {
				return one(metalogtest.PartitionChangeRecord(orders(t, s), 0, metalogtest.PartitionChange{Replicas: []int32{partOf(s, "orders", 0).Replicas[0], 8, 9}}))
			}},
	}
}

// otherOf is a replica other than the given one.
func otherOf(replicas []int32, not int32) int32 {
	for _, r := range replicas {
		if r != not {
			return r
		}
	}
	return not
}

// Every genre of the table: an event that the capture deduces takes the date of the record of the log that
// tells the value it read, as ts_lo = ts_hi, and keeps the bounds of the capture when the record tells another.
func TestEveryGenreTakesItsDateFromTheRecordThatTellsTheValueRead(t *testing.T) {
	for _, g := range metaGenres() {
		for _, same := range []bool{true, false} {
			name := g.name + "/other value"
			if same {
				name = g.name + "/same value"
			}
			t.Run(name, func(t *testing.T) {
				w := newMetaWorld(t, metaDelays, false)
				w.ready()
				if g.prep != nil {
					g.prep(w)
				}
				first := w.capture()
				firstTopo := w.coll.Latest().Topology
				g.mutate(w)
				secondTopo := w.peek()
				records := g.other
				if same {
					records = g.same
				}
				at := w.clk.Now().Add(-20 * time.Second) // between the two captures
				w.record(at, records(t, firstTopo, secondTopo)...)
				second := w.capture()
				evs := about(w.journal(g.typ), g.subject)
				if len(evs) != 1 {
					t.Fatalf("%d events %s about %s: %+v", len(evs), g.typ, g.subject, evs)
				}
				ev := evs[0]
				if same && (ev.TsLo != at.UnixMilli() || ev.TsHi != at.UnixMilli()) {
					t.Errorf("event %+v, want it dated %d (ts_lo = ts_hi)", ev, at.UnixMilli())
				}
				if !same && (ev.TsHi != second || ev.TsLo >= ev.TsHi || ev.TsLo > first) {
					t.Errorf("event %+v, want the bounds of the capture ]%d, %d]", ev, first, second)
				}
			})
		}
	}
}

// Without the section of the controllers nothing is dated and nothing is kept: the events are those of the v10.
func TestWithoutAControllerSectionTheEventsKeepTheBoundsOfTheCapture(t *testing.T) {
	r := newRig(t)
	first := r.capture()
	if ex, _ := r.coll.exactFor(r.coll.Latest().Topology); ex != nil {
		t.Errorf("an exact without a stream and without a controller section: %+v", ex)
	}
	if err := r.sim.BrokerDown(3); err != nil {
		t.Fatal(err)
	}
	second := r.capture()
	evs := about(r.journal(store.EvBrokerLeft), "3")
	if len(evs) != 1 || evs[0].TsLo != first || evs[0].TsHi != second {
		t.Errorf("events %+v, want the bounds ]%d, %d]", evs, first, second)
	}
}

// A change is dated only when the log covered the whole window: the reader live at this capture and at the one
// before, and no loss of data between them.
func TestAWindowTheLogDidNotCoverDatesNothing(t *testing.T) {
	leader := func(w *metaWorld, to int32) {
		w.src.set(func(t *source.Topology) { partOf(t, "orders", 0).Leader = to })
	}
	wantBounds := func(t *testing.T, w *metaWorld, from, to int64) {
		t.Helper()
		evs := about(w.journal(store.EvLeaderChanged), "orders/0")
		if ev := evs[len(evs)-1]; ev.TsLo == ev.TsHi || ev.TsHi != to {
			t.Errorf("event %+v, want the bounds of the capture ]%d, %d]", ev, from, to)
		}
	}
	wantDated := func(t *testing.T, w *metaWorld, at time.Time) {
		t.Helper()
		evs := about(w.journal(store.EvLeaderChanged), "orders/0")
		if ev := evs[len(evs)-1]; ev.TsLo != at.UnixMilli() || ev.TsHi != at.UnixMilli() {
			t.Errorf("event %+v, want it dated %d", ev, at.UnixMilli())
		}
	}
	change := func(w *metaWorld, to int32) [][]byte {
		topo := w.peek()
		return [][]byte{metalogtest.PartitionChangeRecord(idOf(w.t, topo, "orders"), 0, metalogtest.PartitionChange{Leader: metalogtest.Leader(to)})}
	}
	t.Run("a reader that was not live at the capture before", func(t *testing.T) {
		w := newMetaWorld(t, metaDelays, true) // silent: starting, then failing
		first := w.capture()
		w.ctl.Mute(false)
		w.ready()
		leader(w, 2)
		w.record(w.clk.Now().Add(-20*time.Second), change(w, 2)...)
		second := w.capture()
		wantBounds(t, w, first, second)
		// The reader was live at this one: the next change is dated.
		leader(w, 3)
		at := w.clk.Now().Add(-20 * time.Second)
		w.record(at, change(w, 3)...)
		w.capture()
		wantDated(t, w, at)
	})
	t.Run("a loss of data between the two captures", func(t *testing.T) {
		d := metaDelays
		d.Step = 2 * time.Second
		w := newMetaWorld(t, d, false)
		w.ready()
		w.capture()
		w.ctl.Mute(true)
		w.until("a failing reader", func(h *MetaLogHealth) bool { return h.State == "failing" })
		w.ctl.Log().Append(w.clk.Now().UnixMilli(), metalogtest.TopicRecord("lost", [16]byte{3}))
		w.ctl.Log().TrimBefore(w.ctl.Log().End())
		w.ctl.Mute(false)
		w.until("the gap", func(h *MetaLogHealth) bool { return h.Gaps == 1 && h.State == "live" })
		w.settle()
		leader(w, 2)
		at := w.clk.Now().Add(-20 * time.Second)
		w.record(at, change(w, 2)...)
		w.capture()
		wantBounds(t, w, 0, w.coll.Latest().Topology.At)
		// Nothing was lost since that capture: the next change is dated.
		leader(w, 3)
		at = w.clk.Now().Add(-20 * time.Second)
		w.record(at, change(w, 3)...)
		w.capture()
		wantDated(t, w, at)
	})
	t.Run("a reader that is live but behind the capture", func(t *testing.T) {
		d := metaDelays
		d.Step = 3 * time.Second
		w := newMetaWorld(t, d, false)
		w.ready()
		w.capture()
		leader(w, 2)
		at := w.clk.Now().Add(-20 * time.Second)
		w.record(at, change(w, 2)...) // the record is there, and the reader up to date at this instant of the clock
		w.ctl.Mute(true)
		time.Sleep(10 * metaDelays.MaxWait) // what it was answering has been answered and counted
		w.clk.Advance(5 * time.Second)      // the capture is later than the last time the reader was up to date
		started := time.Now()
		second := w.capture()
		if waited := time.Since(started); waited > time.Second {
			t.Errorf("the capture waited %v for a reader that is behind: at most the wait of a fetch", waited)
		}
		if h := w.coll.Health().MetaLog; h == nil || h.State != "live" {
			t.Fatalf("the reader should still be live: %+v", h)
		}
		wantBounds(t, w, 0, second)
	})
}

// A reader a few hundred ms late (the controller writes a no-op record every 500 ms) is waited for, one wait of
// a fetch at most; a record that comes after the date of the capture stays for the next one, which dates it.
func TestARecordAfterTheCaptureStaysForTheNextOne(t *testing.T) {
	w := newMetaWorld(t, metaDelays, false)
	w.ready()
	w.capture() // 12:00:00, the clock then goes to 12:00:30
	change := func(to int32) [][]byte {
		return [][]byte{metalogtest.PartitionChangeRecord(idOf(t, w.peek(), "orders"), 0, metalogtest.PartitionChange{Leader: metalogtest.Leader(to)})}
	}
	// The cluster changes at 12:00:40, after the date of the second capture (12:00:30) and before the third: the
	// record comes to the collector in the middle of the second one, which does not take it.
	later := w.clk.Now().Add(10 * time.Second)
	arrived := false
	w.src.set(func(*source.Topology) { // the topology is read at 12:00:30; the record comes then
		if !arrived {
			arrived = true
			w.clk.Advance(10 * time.Second)
			w.record(later, change(2)...)
		}
	})
	w.capture() // the second capture: it does not see the change
	w.src.set(nil)
	if evs := about(w.journal(store.EvLeaderChanged), "orders/0"); len(evs) != 0 {
		t.Fatalf("a change the capture could not see: %+v", evs)
	}
	w.src.set(func(t *source.Topology) { partOf(t, "orders", 0).Leader = 2 })
	w.capture() // the third, at 12:01:10
	evs := about(w.journal(store.EvLeaderChanged), "orders/0")
	if len(evs) != 1 || evs[0].TsLo != later.UnixMilli() || evs[0].TsHi != later.UnixMilli() {
		t.Errorf("events %+v, want one dated %d", evs, later.UnixMilli())
	}
}

// A record of the log that sets a configuration has the source read it again at the next capture, and the
// capture that reads it dates it exactly: a configuration the source keeps would otherwise not be seen for
// minutes. The default configuration of the cluster, and the resources that are neither a topic nor a broker, ask nothing.
func TestAConfigurationRecordHasTheNextCaptureReadItAndDateIt(t *testing.T) {
	w := newMetaWorld(t, metaDelays, false)
	// The source keeps the configuration it read until it is asked again.
	real, shown := "3600000", "3600000"
	w.src.set(func(tp *source.Topology) {
		if w.src.take("clickstream") {
			shown = real
		}
		tp.Topic("clickstream").Config = map[string]string{"retention.ms": shown}
	})
	w.ready()
	w.capture()
	real = "7200000"
	at := w.clk.Now().Add(-20 * time.Second)
	w.record(at, metalogtest.ConfigRecord(2, "clickstream", "retention.ms", sp(real)))
	if topics, brokers := w.src.calls(); !slices.Equal(topics, []string{"clickstream"}) || brokers != 0 {
		t.Fatalf("asked for the topics %v and %d times for the brokers", topics, brokers)
	}
	w.capture()
	evs := about(w.journal(store.EvTopicConfigChanged), "clickstream")
	if len(evs) != 1 || evs[0].TsLo != at.UnixMilli() || evs[0].TsHi != at.UnixMilli() {
		t.Errorf("events %+v, want one dated %d", evs, at.UnixMilli())
	}
	if !strings.Contains(string(evs[0].Details), "7200000") {
		t.Errorf("the capture keeps the content of the event: %s", evs[0].Details)
	}

	// A broker asks for the configurations of the brokers, once for all the records of a fetch.
	w.record(w.clk.Now(),
		metalogtest.ConfigRecord(4, "1", "log.dirs", sp("/a")), metalogtest.ConfigRecord(4, "2", "log.dirs", sp("/a")),
		metalogtest.ConfigRecord(4, "", "log.dirs", sp("/default")),    // the default of the cluster
		metalogtest.ConfigRecord(8, "kafka.log", "level", sp("DEBUG")), // a logger
		metalogtest.ConfigRecord(2, "", "retention.ms", sp("1")))
	topics, brokers := w.src.calls()
	if !slices.Equal(topics, []string{"clickstream"}) || brokers != 1 {
		t.Errorf("asked for the topics %v and %d times for the brokers", topics, brokers)
	}
}

// ---------------------------------------------------------------- what only the log sees (steps 9, 10 and 12)

// details decodes the details of an event.
func details(t *testing.T, ev store.Event) map[string]any {
	t.Helper()
	var d map[string]any
	if err := json.Unmarshal(ev.Details, &d); err != nil {
		t.Fatalf("details %s: %v", ev.Details, err)
	}
	return d
}

// ready0 gives a world whose first capture is made, with the topology that capture read and the partition
// orders/0 of it (three replicas, all in sync).
func ready0(t *testing.T) (w *metaWorld, first *source.Topology, p source.Partition, id [16]byte) {
	t.Helper()
	w = newMetaWorld(t, metaDelays, false)
	w.ready()
	w.capture()
	first = w.coll.Latest().Topology
	p = *partOf(first, "orders", 0)
	if len(p.Replicas) < 3 || len(p.ISR) != len(p.Replicas) {
		t.Fatalf("orders/0: %+v", p)
	}
	return w, first, p, idOf(t, first, "orders")
}

func isrRecord(id [16]byte, isr []int32) []byte {
	return metalogtest.PartitionChangeRecord(id, 0, metalogtest.PartitionChange{ISR: isr})
}

func leaderRecord(id [16]byte, leader int32) []byte {
	return metalogtest.PartitionChangeRecord(id, 0, metalogtest.PartitionChange{Leader: metalogtest.Leader(leader)})
}

// A replica that leaves the ISR and returns 4 s later, between two captures that see nothing change, is one
// isr_shrunk at the date of its exit with the time it stayed out; the capture adds nothing.
func TestAFlapOfTheISRBetweenTwoCapturesIsOneExactLine(t *testing.T) {
	w, _, p, id := ready0(t)
	a, b, c := p.ISR[0], p.ISR[1], p.ISR[2]
	out := w.clk.Now().Add(-25 * time.Second)
	w.record(out, isrRecord(id, []int32{a, c}))
	w.record(out.Add(4*time.Second), isrRecord(id, []int32{a, b, c}))
	w.capture()
	evs := about(w.journal(store.EvISRShrunk, store.EvISRExpanded), "orders/0")
	if len(evs) != 1 {
		t.Fatalf("events %+v, want one", evs)
	}
	ev := evs[0]
	if ev.Type != store.EvISRShrunk || ev.TsLo != out.UnixMilli() || ev.TsHi != out.UnixMilli() {
		t.Errorf("event %+v, want an isr_shrunk dated %d (ts_lo = ts_hi)", ev, out.UnixMilli())
	}
	d := details(t, ev)
	if d["returned_after_ms"] != float64(4000) || !slices.Equal(anyInts(d["removed"]), []int32{b}) || !slices.Equal(anyInts(d["isr"]), []int32{a, c}) {
		t.Errorf("details %s", ev.Details)
	}
	// Once told it is not told again.
	w.capture()
	if evs := about(w.journal(store.EvISRShrunk), "orders/0"); len(evs) != 1 {
		t.Errorf("events %+v after the next capture", evs)
	}
}

func anyInts(v any) []int32 {
	var out []int32
	list, _ := v.([]any)
	for _, x := range list {
		out = append(out, int32(x.(float64)))
	}
	return out
}

// A replica out of the ISR for good is no flap: the capture says it (isr_shrunk, dated by the log), and a flap
// of another replica of the same partition is told besides. A replica that left and came back twice is told twice.
func TestAnISRThatChangedForGoodIsNoFlap(t *testing.T) {
	w, _, p, id := ready0(t)
	a, b, c := p.ISR[0], p.ISR[1], p.ISR[2]
	w.src.set(func(tp *source.Topology) { partOf(tp, "orders", 0).ISR = []int32{a, b} }) // c is out for good
	at := w.clk.Now().Add(-27 * time.Second)
	w.record(at, isrRecord(id, []int32{a, c}))                        // b out
	w.record(at.Add(2*time.Second), isrRecord(id, []int32{a, b, c}))  // b back
	w.record(at.Add(10*time.Second), isrRecord(id, []int32{a, c}))    // b out again
	w.record(at.Add(11*time.Second), isrRecord(id, []int32{a, b, c})) // b back again
	w.record(at.Add(12*time.Second), isrRecord(id, []int32{a, b}))    // c out
	w.record(at.Add(13*time.Second), isrRecord(id, []int32{a, b, c})) // c back: but it leaves for good
	w.record(at.Add(15*time.Second), isrRecord(id, []int32{a, b}))    // c out for good
	w.capture()
	evs := about(w.journal(store.EvISRShrunk), "orders/0")
	if len(evs) != 3 {
		t.Fatalf("events %+v, want the captured shrink and two flaps of b", evs)
	}
	var flaps, plain int
	for _, ev := range evs {
		d := details(t, ev)
		if ev.TsLo != ev.TsHi {
			t.Errorf("event %+v is not exact", ev)
		}
		if _, flap := d["returned_after_ms"]; flap {
			flaps++
			if !slices.Equal(anyInts(d["removed"]), []int32{b}) {
				t.Errorf("flap of %s", ev.Details)
			}
			continue
		}
		plain++
		if !slices.Equal(anyInts(d["removed"]), []int32{c}) || ev.TsHi != at.Add(15*time.Second).UnixMilli() {
			t.Errorf("captured shrink %+v", ev)
		}
	}
	if flaps != 2 || plain != 1 {
		t.Errorf("%d flaps and %d captured shrinks", flaps, plain)
	}
	if evs := about(w.journal(store.EvISRExpanded), "orders/0"); len(evs) != 0 {
		t.Errorf("expansions %+v", evs)
	}
}

// A window the log did not cover gives no flap, as it dates nothing.
func TestAFlapInAWindowTheLogDidNotCoverIsNotTold(t *testing.T) {
	w := newMetaWorld(t, metaDelays, true) // silent: the reader is not live at the first capture
	w.capture()
	first := w.coll.Latest().Topology
	p := *partOf(first, "orders", 0)
	id := idOf(t, first, "orders")
	w.ctl.Mute(false)
	w.ready()
	out := w.clk.Now().Add(-25 * time.Second)
	w.record(out, isrRecord(id, []int32{p.ISR[0], p.ISR[2]}))
	w.record(out.Add(4*time.Second), isrRecord(id, p.ISR))
	w.capture()
	if evs := about(w.journal(store.EvISRShrunk, store.EvISRExpanded), "orders/0"); len(evs) != 0 {
		t.Errorf("events %+v from a window that was not covered", evs)
	}
}

// A stretch of the log that was gone is written once, by the capture that follows the resume, whether or not the
// capture is covered; a cut that the reader resumes at its own offset is no gap.
func TestAGapOfTheLogIsWrittenOnce(t *testing.T) {
	d := metaDelays
	d.Step = 2 * time.Second
	cut := func(w *metaWorld) {
		w.ctl.Mute(true)
		w.until("a failing reader", func(h *MetaLogHealth) bool { return h.State == "failing" })
	}
	t.Run("an offset that is gone", func(t *testing.T) {
		w := newMetaWorld(t, d, false)
		w.ready()
		w.capture()
		cut(w)
		w.ctl.Log().Append(w.clk.Now().UnixMilli(), metalogtest.TopicRecord("lost", [16]byte{3}))
		w.ctl.Log().TrimBefore(w.ctl.Log().End())
		w.ctl.Mute(false)
		h := w.until("the gap", func(h *MetaLogHealth) bool { return h.Gaps == 1 && h.State == "live" })
		w.settle()
		gap := w.coll.metaLog.Status().LastGap
		if gap.FromOffset >= gap.ToOffset {
			t.Fatalf("gap %+v (health %+v)", gap, h)
		}
		if evs := w.journal(store.EvMetadataLogGap); len(evs) != 0 {
			t.Fatalf("a gap before the capture: %+v", evs)
		}
		w.capture()
		evs := w.journal(store.EvMetadataLogGap)
		if len(evs) != 1 || evs[0].Subject != store.MetaLogSubject {
			t.Fatalf("events %+v, want one gap", evs)
		}
		if dd := details(t, evs[0]); dd["from_offset"] != float64(gap.FromOffset) || dd["to_offset"] != float64(gap.ToOffset) {
			t.Errorf("details %s, gap %+v", evs[0].Details, gap)
		}
		w.capture()
		w.capture()
		if evs := w.journal(store.EvMetadataLogGap); len(evs) != 1 {
			t.Errorf("the gap is told again: %+v", evs)
		}
	})
	t.Run("a cut resumed at its offset", func(t *testing.T) {
		w := newMetaWorld(t, d, false)
		w.ready()
		w.capture()
		cut(w)
		w.ctl.Mute(false)
		w.until("a live reader", func(h *MetaLogHealth) bool { return h.State == "live" })
		w.settle()
		w.capture()
		w.capture()
		if evs := w.journal(store.EvMetadataLogGap); len(evs) != 0 {
			t.Errorf("a gap for a cut: %+v", evs)
		}
	})
}

// Several gaps between two captures: the last one is known, and it is told once.
func TestSeveralGapsBetweenTwoCapturesTellTheLastOne(t *testing.T) {
	d := metaDelays
	d.Step = 2 * time.Second
	w := newMetaWorld(t, d, false)
	w.ready()
	w.capture()
	var last int64
	for i := 1; i <= 2; i++ {
		w.ctl.Mute(true)
		w.until("a failing reader", func(h *MetaLogHealth) bool { return h.State == "failing" })
		w.ctl.Log().Append(w.clk.Now().UnixMilli(), metalogtest.TopicRecord("lost", [16]byte{byte(i)}))
		last = w.ctl.Log().End()
		w.ctl.Log().TrimBefore(last)
		w.ctl.Mute(false)
		w.until("the gap", func(h *MetaLogHealth) bool { return h.Gaps == uint64(i) && h.State == "live" })
	}
	w.settle()
	w.capture()
	evs := w.journal(store.EvMetadataLogGap)
	if len(evs) != 1 || details(t, evs[0])["to_offset"] != float64(w.coll.metaLog.Status().LastGap.ToOffset) {
		t.Errorf("events %+v, want the last gap", evs)
	}
	w.capture()
	if evs := w.journal(store.EvMetadataLogGap); len(evs) != 1 {
		t.Errorf("events %+v after the next capture", evs)
	}
}

// A topic created and deleted between two captures is in neither, and only the log knows it: both lines, exact,
// under the name of its TopicRecord. A topic a capture does hold is not told twice.
func TestATopicCreatedThenDeletedBetweenTwoCapturesIsTwoExactLines(t *testing.T) {
	w, _, _, _ := ready0(t)
	gone := [16]byte{0xAB, 1, 2, 3}
	created := w.clk.Now().Add(-25 * time.Second)
	w.record(created, metalogtest.TopicRecord("blip", gone))
	w.record(created.Add(3*time.Second), metalogtest.RemoveTopicRecord(gone))
	w.capture()
	if evs := w.journal(store.EvTopicCreated, store.EvTopicDeleted); len(evs) != 2 {
		t.Fatalf("events %+v, want two", evs)
	}
	c, d := about(w.journal(store.EvTopicCreated), "blip"), about(w.journal(store.EvTopicDeleted), "blip")
	if len(c) != 1 || len(d) != 1 || c[0].TsLo != c[0].TsHi || c[0].TsHi != created.UnixMilli() ||
		d[0].TsLo != d[0].TsHi || d[0].TsHi != created.Add(3*time.Second).UnixMilli() {
		t.Fatalf("created %+v deleted %+v", c, d)
	}
	id := base64.RawURLEncoding.EncodeToString(gone[:])
	if details(t, c[0])["id"] != id || details(t, d[0])["id"] != id {
		t.Errorf("details %s %s, want the id %s", c[0].Details, d[0].Details, id)
	}
	w.capture()
	if evs := w.journal(store.EvTopicCreated, store.EvTopicDeleted); len(evs) != 2 {
		t.Errorf("events %+v after the next capture", evs)
	}
}

// What a capture holds is its own: a topic created in the window and still there, a topic that was there
// before and is removed, are dated (step 8) and not told as round trips.
func TestATopicTheCapturesHoldIsNoRoundTrip(t *testing.T) {
	w, first, _, _ := ready0(t)
	if err := w.sim.CreateTopic(sim.TopicSpec{Name: "fresh", Partitions: 2, RF: 3}); err != nil {
		t.Fatal(err)
	}
	if err := w.sim.DeleteTopic("payments"); err != nil {
		t.Fatal(err)
	}
	fresh := idOf(t, w.peek(), "fresh")
	payments := idOf(t, first, "payments")
	at := w.clk.Now().Add(-25 * time.Second)
	w.record(at, metalogtest.TopicRecord("fresh", fresh))
	w.record(at.Add(time.Second), metalogtest.RemoveTopicRecord(payments))
	w.record(at.Add(2*time.Second), metalogtest.TopicRecord("payments", payments), metalogtest.RemoveTopicRecord(payments)) // a record that holds in neither
	w.capture()
	if evs := about(w.journal(store.EvTopicCreated), "fresh"); len(evs) != 1 || evs[0].TsLo != at.UnixMilli() {
		t.Errorf("fresh: %+v", evs)
	}
	if evs := about(w.journal(store.EvTopicDeleted), "payments"); len(evs) != 1 {
		t.Errorf("payments: %+v", evs)
	}
}

// A leader that went to another broker and came back between two captures is two leader_changed, exact. A
// leader that was offline in between, or that went through a third broker, is not told.
func TestALeaderThatLeftAndCameBackIsTwoExactLines(t *testing.T) {
	t.Run("through another broker", func(t *testing.T) {
		w, _, p, id := ready0(t)
		via := otherOf(p.Replicas, p.Leader)
		left := w.clk.Now().Add(-25 * time.Second)
		w.record(left, leaderRecord(id, via))
		w.record(left.Add(5*time.Second), leaderRecord(id, p.Leader))
		w.capture()
		evs := about(w.journal(store.EvLeaderChanged), "orders/0")
		if len(evs) != 2 {
			t.Fatalf("events %+v, want two", evs)
		}
		if evs[0].TsLo != left.UnixMilli() || evs[0].TsHi != left.UnixMilli() || evs[1].TsLo != left.Add(5*time.Second).UnixMilli() || evs[1].TsHi != evs[1].TsLo {
			t.Errorf("dates %+v", evs)
		}
		if d := details(t, evs[0]); d["from"] != float64(p.Leader) || d["to"] != float64(via) {
			t.Errorf("first %s", evs[0].Details)
		}
		if d := details(t, evs[1]); d["from"] != float64(via) || d["to"] != float64(p.Leader) {
			t.Errorf("second %s", evs[1].Details)
		}
		w.capture()
		if evs := about(w.journal(store.EvLeaderChanged), "orders/0"); len(evs) != 2 {
			t.Errorf("events %+v after the next capture", evs)
		}
	})
	t.Run("through no leader", func(t *testing.T) {
		w, _, p, id := ready0(t)
		at := w.clk.Now().Add(-25 * time.Second)
		w.record(at, leaderRecord(id, -1))
		w.record(at.Add(5*time.Second), leaderRecord(id, p.Leader))
		w.capture()
		if evs := w.journal(store.EvLeaderChanged, store.EvPartitionOffline, store.EvPartitionOnline); len(evs) != 0 {
			t.Errorf("events %+v", evs)
		}
	})
	t.Run("through two other brokers", func(t *testing.T) {
		w, _, p, id := ready0(t)
		var others []int32
		for _, r := range p.Replicas {
			if r != p.Leader {
				others = append(others, r)
			}
		}
		at := w.clk.Now().Add(-25 * time.Second)
		w.record(at, leaderRecord(id, others[0]))
		w.record(at.Add(2*time.Second), leaderRecord(id, others[1]))
		w.record(at.Add(4*time.Second), leaderRecord(id, p.Leader))
		w.capture()
		if evs := w.journal(store.EvLeaderChanged); len(evs) != 0 {
			t.Errorf("events %+v", evs)
		}
	})
	t.Run("a leader that changed for good is the capture's", func(t *testing.T) {
		w, _, p, id := ready0(t)
		via := otherOf(p.Replicas, p.Leader)
		w.src.set(func(tp *source.Topology) { partOf(tp, "orders", 0).Leader = via })
		at := w.clk.Now().Add(-25 * time.Second)
		w.record(at, leaderRecord(id, via))
		w.record(at.Add(2*time.Second), leaderRecord(id, p.Leader))
		w.record(at.Add(4*time.Second), leaderRecord(id, via))
		w.capture()
		evs := about(w.journal(store.EvLeaderChanged), "orders/0")
		if len(evs) != 1 || evs[0].TsHi != at.Add(4*time.Second).UnixMilli() {
			t.Errorf("events %+v, want the one the capture deduces, dated by the last record", evs)
		}
	})
}

// ---------------------------------------------------------------- the start of the run that tells the value read

// atOf dates an event with the records of a buffer taken whole, against the topology the capture read.
func atOf(t *testing.T, recs []metalog.Change, topo *source.Topology, typ, subject string) (int64, bool) {
	t.Helper()
	b := newMetaBuffer()
	b.add(recs, 0)
	got, lost := b.take(1<<40, 1<<40)
	if lost {
		t.Fatal("lost")
	}
	return newMetaDates(got, topo, nil).At(typ, subject, 0, 1<<40, nil)
}

func ordersTopo(id [16]byte, isr []int32) *source.Topology {
	return &source.Topology{Topics: []source.Topic{{Name: "orders", ID: kafkaclient.TopicIDString(id),
		Partitions: []source.Partition{{ID: 0, Leader: isr[0], Replicas: []int32{1, 2, 3}, ISR: isr}}}}}
}

// Kafka 4.4 fences a broker twice for one epoch (Metadata drops it at the first, the session expires at the second): the
// event is dated at the first, whatever the capture that tells it comes at.
func TestABrokerFencedTwiceIsDatedAtTheFirstFencing(t *testing.T) {
	fenced := func(at int64) metalog.Change {
		return metalog.Change{Type: metalog.TypeBrokerRegistrationChange, BrokerID: 4, TimeMs: at, Fenced: 1}
	}
	topo := &source.Topology{Brokers: []source.Broker{{ID: 1}, {ID: 2}}}
	if at, ok := atOf(t, []metalog.Change{fenced(1128), fenced(10490)}, topo, store.EvBrokerLeft, "4"); !ok || at != 1128 {
		t.Errorf("broker_left dated %d (%v), want the first fencing, 1128", at, ok)
	}
}

// The date is where the value became the one read: the first of the last run of the records that tell it.
func TestTheISRIsDatedWhereItBecameTheOneRead(t *testing.T) {
	id := [16]byte{9}
	rec := func(at int64, isr ...int32) metalog.Change {
		return partChange(id, 0, at, metalog.LeaderUnchanged, isr)
	}
	for _, tc := range []struct {
		name string
		recs []metalog.Change
		want int64
	}{
		{"the same ISR told twice", []metalog.Change{rec(1000, 1, 2), rec(2000, 1, 2)}, 1000},
		{"a run that ends the list", []metalog.Change{rec(500, 1, 2, 3), rec(1000, 1, 2), rec(2000, 2, 1), rec(3000, 1, 2)}, 1000},
		{"away and back", []metalog.Change{rec(1000, 1, 2), rec(2000, 1, 2, 3), rec(3000, 1, 2)}, 3000},
		{"a record that sets no ISR does not interrupt", []metalog.Change{rec(1000, 1, 2),
			{Type: metalog.TypePartitionChange, TopicID: id, TimeMs: 1500, Leader: 1}, rec(2000, 1, 2)}, 1000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			at, ok := atOf(t, tc.recs, ordersTopo(id, []int32{1, 2}), store.EvISRShrunk, "orders/0")
			if !ok || at != tc.want {
				t.Errorf("dated %d (%v), want %d", at, ok, tc.want)
			}
		})
	}
}

// A run that reaches the beginning of a list that was cut began before it: its date is not known, and no date is given.
func TestARunThatReachesTheStartOfACutListIsNotDated(t *testing.T) {
	id := [16]byte{10}
	topo := ordersTopo(id, []int32{1, 2})
	var recs []metalog.Change
	for i := range metaKeepRun + 4 {
		recs = append(recs, partChange(id, 0, int64(1000+i), metalog.LeaderUnchanged, []int32{1, 2}))
	}
	if at, ok := atOf(t, recs, topo, store.EvISRShrunk, "orders/0"); ok {
		t.Errorf("dated %d, but the run began before the list", at)
	}
	// The same list, with another ISR in the middle, has a run that begins inside it.
	recs[metaKeepRun/2] = partChange(id, 0, recs[metaKeepRun/2].TimeMs, metalog.LeaderUnchanged, []int32{1, 2, 3})
	want := recs[metaKeepRun/2+1].TimeMs
	if at, ok := atOf(t, recs, topo, store.EvISRShrunk, "orders/0"); !ok || at != want {
		t.Errorf("dated %d (%v), want %d", at, ok, want)
	}
	// A list that holds the whole story begins at its first record.
	whole := []metalog.Change{partChange(id, 0, 700, metalog.LeaderUnchanged, []int32{1, 2}), partChange(id, 0, 800, metalog.LeaderUnchanged, []int32{1, 2})}
	if at, ok := atOf(t, whole, topo, store.EvISRShrunk, "orders/0"); !ok || at != 700 {
		t.Errorf("whole list dated %d (%v), want 700", at, ok)
	}
}

// ---------------------------------------------------------------- one transition, or no date

// isBounded says that an event kept the bounds of its capture: it is not dated.
func isBounded(ev store.Event) bool { return ev.TsLo < ev.TsHi }

// exact says that an event is dated at ms.
func exact(ev store.Event, ms int64) bool { return ev.TsLo == ms && ev.TsHi == ms }

// An event is dated only where the records of its window show the value of the capture before, then the value of
// the capture, and no other: a third value in between (a replica that leaves while another one does, a leader that
// goes through a second broker) makes several transitions, and the capture's bounds stand. What the log tells besides
// stays exact: the flap of the replica that came back.
func TestAnEventIsDatedOnlyWhenTheLogTellsOneTransition(t *testing.T) {
	t.Run("an ISR that went through another one", func(t *testing.T) {
		w, _, p, id := ready0(t)
		a, b, c := p.ISR[0], p.ISR[1], p.ISR[2]
		w.src.set(func(tp *source.Topology) { partOf(tp, "orders", 0).ISR = []int32{a, b} }) // c is out for good
		at := w.clk.Now().Add(-27 * time.Second)
		w.record(at, isrRecord(id, []int32{a, b}))                    // c out
		w.record(at.Add(4*time.Second), isrRecord(id, []int32{a}))    // b out
		w.record(at.Add(8*time.Second), isrRecord(id, []int32{a, b})) // b back
		second := w.capture()
		evs := about(w.journal(store.EvISRShrunk), "orders/0")
		if len(evs) != 2 {
			t.Fatalf("events %+v, want the shrink of c and the flap of b", evs)
		}
		for _, ev := range evs {
			d := details(t, ev)
			if _, flap := d["returned_after_ms"]; flap {
				if !exact(ev, at.Add(4*time.Second).UnixMilli()) || !slices.Equal(anyInts(d["removed"]), []int32{b}) || d["returned_after_ms"] != float64(4000) {
					t.Errorf("the flap of b: %+v", ev)
				}
				continue
			}
			if !slices.Equal(anyInts(d["removed"]), []int32{c}) || !isBounded(ev) || ev.TsHi != second {
				t.Errorf("the shrink of c is dated %d..%d, want the bounds of the capture", ev.TsLo, ev.TsHi)
			}
		}
	})
	t.Run("a leader that went through two brokers", func(t *testing.T) {
		w, _, p, id := ready0(t)
		var others []int32
		for _, r := range p.Replicas {
			if r != p.Leader {
				others = append(others, r)
			}
		}
		w.src.set(func(tp *source.Topology) { partOf(tp, "orders", 0).Leader = others[1] })
		at := w.clk.Now().Add(-25 * time.Second)
		w.record(at, leaderRecord(id, others[0]))
		w.record(at.Add(3*time.Second), leaderRecord(id, others[1]))
		second := w.capture()
		evs := about(w.journal(store.EvLeaderChanged), "orders/0")
		if len(evs) != 1 || !isBounded(evs[0]) || evs[0].TsHi != second {
			t.Errorf("events %+v, want one with the bounds of the capture", evs)
		}
	})
	t.Run("a replica out before another comes in", func(t *testing.T) {
		w, _, p, id := ready0(t)
		a, b := p.ISR[0], p.ISR[1]
		w.src.set(func(tp *source.Topology) { partOf(tp, "orders", 0).ISR = []int32{a, b, 99} }) // c replaced by 99
		at := w.clk.Now().Add(-25 * time.Second)
		w.record(at, isrRecord(id, []int32{a, b}))
		w.record(at.Add(3*time.Second), isrRecord(id, []int32{a, b, 99}))
		w.capture()
		for _, typ := range []string{store.EvISRShrunk, store.EvISRExpanded} {
			if evs := about(w.journal(typ), "orders/0"); len(evs) != 1 || !isBounded(evs[0]) {
				t.Errorf("%s: %+v, want one with the bounds of the capture", typ, evs)
			}
		}
	})
	t.Run("a configuration whose keys changed at different times", func(t *testing.T) {
		w, _, _, _ := ready0(t)
		w.src.set(inTopic("clickstream", func(tp *source.Topic) {
			tp.Config = map[string]string{"retention.ms": "7200000", "segment.bytes": "1000"}
		}))
		at := w.clk.Now().Add(-25 * time.Second)
		w.record(at, metalogtest.ConfigRecord(2, "clickstream", "retention.ms", sp("7200000")))
		w.record(at.Add(5*time.Second), metalogtest.ConfigRecord(2, "clickstream", "segment.bytes", sp("1000")))
		w.capture()
		if evs := about(w.journal(store.EvTopicConfigChanged), "clickstream"); len(evs) != 1 || !isBounded(evs[0]) {
			t.Errorf("events %+v, want one with the bounds of the capture", evs)
		}
	})
	t.Run("a configuration whose keys were written together", func(t *testing.T) {
		w, _, _, _ := ready0(t)
		w.src.set(inTopic("clickstream", func(tp *source.Topic) {
			tp.Config = map[string]string{"retention.ms": "7200000", "segment.bytes": "1000"}
		}))
		at := w.clk.Now().Add(-25 * time.Second)
		w.record(at, metalogtest.ConfigRecord(2, "clickstream", "retention.ms", sp("7200000")), metalogtest.ConfigRecord(2, "clickstream", "segment.bytes", sp("1000")))
		w.capture()
		if evs := about(w.journal(store.EvTopicConfigChanged), "clickstream"); len(evs) != 1 || !exact(evs[0], at.UnixMilli()) {
			t.Errorf("events %+v, want one dated %d", evs, at.UnixMilli())
		}
	})
}

// ---------------------------------------------------------------- the context from before the window

// What an earlier capture has taken is the context of the next one: the value of the subject before its window. A
// capture whose broker had not applied the log yet leaves the change to the capture after it, and a record that
// tells the value again (Kafka 4.4 fences a stopped broker twice, a new epoch keeps the leader) is not its date.
func TestWhatAnEarlierCaptureTookIsTheContextOfTheNextOne(t *testing.T) {
	t.Run("a broker fenced twice, the first fencing read by a capture that still lists it", func(t *testing.T) {
		w, _, _, _ := ready0(t)
		w.record(w.clk.Now().Add(-25*time.Second), metalogtest.BrokerRegistrationChangeRecord(3, 1))
		w.capture() // the broker that answers has not applied it: broker 3 is listed
		if err := w.sim.BrokerDown(3); err != nil {
			t.Fatal(err)
		}
		w.record(w.clk.Now().Add(-20*time.Second), metalogtest.BrokerRegistrationChangeRecord(3, 1))
		second := w.capture()
		evs := about(w.journal(store.EvBrokerLeft), "3")
		if len(evs) != 1 || !isBounded(evs[0]) || evs[0].TsHi != second {
			t.Errorf("events %+v, want one with the bounds of the capture: the fencing it tells again is not its date", evs)
		}
	})
	t.Run("a leader told again by a new epoch", func(t *testing.T) {
		w, _, p, id := ready0(t)
		to := otherOf(p.Replicas, p.Leader)
		w.record(w.clk.Now().Add(-25*time.Second), leaderRecord(id, to))
		w.capture() // still the old leader
		w.src.set(func(tp *source.Topology) { partOf(tp, "orders", 0).Leader, partOf(tp, "orders", 0).LeaderEpoch = to, 5 })
		w.record(w.clk.Now().Add(-20*time.Second), leaderRecord(id, to))
		second := w.capture()
		evs := about(w.journal(store.EvLeaderChanged), "orders/0")
		if len(evs) != 1 || !isBounded(evs[0]) || evs[0].TsHi != second {
			t.Errorf("events %+v, want one with the bounds of the capture", evs)
		}
	})
	t.Run("a flap does not begin at a record that left the replica out before", func(t *testing.T) {
		w, _, p, id := ready0(t)
		a, b, c := p.ISR[0], p.ISR[1], p.ISR[2]
		w.record(w.clk.Now().Add(-27*time.Second), isrRecord(id, []int32{a, c})) // b out
		w.capture()                                                              // its ISR is still whole
		out := w.clk.Now().Add(-25 * time.Second)
		w.record(out, isrRecord(id, []int32{a}))                          // c out too
		w.record(out.Add(4*time.Second), isrRecord(id, []int32{a, b, c})) // both back
		w.capture()
		evs := about(w.journal(store.EvISRShrunk), "orders/0")
		if len(evs) != 1 || !exact(evs[0], out.UnixMilli()) || !slices.Equal(anyInts(details(t, evs[0])["removed"]), []int32{c}) {
			t.Errorf("events %+v, want the flap of c only, out at %d", evs, out.UnixMilli())
		}
	})
	t.Run("a subject that changes again is dated", func(t *testing.T) {
		w, _, p, id := ready0(t)
		a, b, c := p.ISR[0], p.ISR[1], p.ISR[2]
		w.src.set(func(tp *source.Topology) { partOf(tp, "orders", 0).ISR = []int32{a, b} })
		first := w.clk.Now().Add(-25 * time.Second)
		w.record(first, isrRecord(id, []int32{a, b}))
		w.capture()
		w.src.set(func(tp *source.Topology) { partOf(tp, "orders", 0).ISR = []int32{a, b, c} })
		second := w.clk.Now().Add(-20 * time.Second)
		w.record(second, isrRecord(id, []int32{a, b, c}))
		w.capture()
		if evs := about(w.journal(store.EvISRShrunk), "orders/0"); len(evs) != 1 || !exact(evs[0], first.UnixMilli()) {
			t.Errorf("shrunk %+v, want one dated %d", evs, first.UnixMilli())
		}
		if evs := about(w.journal(store.EvISRExpanded), "orders/0"); len(evs) != 1 || !exact(evs[0], second.UnixMilli()) {
			t.Errorf("expanded %+v, want one dated %d", evs, second.UnixMilli())
		}
	})
}

// ---------------------------------------------------------------- a capture that is not stored

// A capture whose ingestion failed has taken records of the log that nothing else holds: the capture after it has lost
// part of its window, and dates nothing, as one the log did not cover. The one after that is covered again.
func TestACaptureThatWasNotStoredLeavesTheNextOneUncovered(t *testing.T) {
	w, _, p, id := ready0(t)
	a, b := p.ISR[0], p.ISR[1]
	before, err := w.hist.LastCapture(w.ctx)
	if err != nil || before == nil {
		t.Fatalf("last capture %+v: %v", before, err)
	}
	w.record(w.clk.Now().Add(-27*time.Second), isrRecord(id, []int32{a, b})) // c out: the window of the capture that fails
	ctx, cancel := context.WithCancel(w.ctx)
	w.src.set(func(*source.Topology) { cancel() }) // the topology is read, the ingestion then fails
	w.coll.CollectTopology(ctx)
	w.clk.Advance(30 * time.Second)
	if last, err := w.hist.LastCapture(w.ctx); err != nil || last.TS != before.TS {
		t.Fatalf("the capture was stored: %+v (before it %d): %v", last, before.TS, err)
	}
	w.src.set(func(tp *source.Topology) { partOf(tp, "orders", 0).ISR = []int32{a} })
	w.record(w.clk.Now().Add(-20*time.Second), isrRecord(id, []int32{a})) // b out too
	second := w.capture()
	evs := about(w.journal(store.EvISRShrunk), "orders/0")
	if len(evs) != 1 || !isBounded(evs[0]) || evs[0].TsHi != second {
		t.Fatalf("events %+v, want one with the bounds of the capture: its window lost the record of c", evs)
	}
	w.src.set(func(tp *source.Topology) { partOf(tp, "orders", 0).ISR = []int32{a, b} })
	at := w.clk.Now().Add(-20 * time.Second)
	w.record(at, isrRecord(id, []int32{a, b}))
	w.capture()
	if evs := about(w.journal(store.EvISRExpanded), "orders/0"); len(evs) != 1 || !exact(evs[0], at.UnixMilli()) {
		t.Errorf("the capture after the uncovered one: %+v, want it dated %d", evs, at.UnixMilli())
	}
}

// A leader that goes from A to B and then to C: a capture that reads only B (the record of C comes after its date)
// dates A to B at the record of B, and the capture after it, which reads C, dates B to C at the record of C. B is
// never dated at the time of C. A capture that reads C after A, B and C in its own window cannot tell where C began
// from A: what comes right before C is B, not the leader it read before. (The second case is the subtest
// "a leader that went through two brokers" of TestAnEventIsDatedOnlyWhenTheLogTellsOneTransition.)
func TestALeaderThatMovedTwiceIsDatedAtItsOwnRecordInEachCapture(t *testing.T) {
	w, _, p, id := ready0(t)
	var others []int32
	for _, r := range p.Replicas {
		if r != p.Leader {
			others = append(others, r)
		}
	}
	a, b, c := p.Leader, others[0], others[1]
	toB := w.clk.Now().Add(-20 * time.Second)
	w.record(toB, leaderRecord(id, b))
	toC := w.clk.Now().Add(5 * time.Second)
	arrived := false
	w.src.set(func(tp *source.Topology) { // read at the date of the capture, which sees B
		partOf(tp, "orders", 0).Leader = b
		if !arrived {
			arrived = true
			w.clk.Advance(5 * time.Second)
			w.record(toC, leaderRecord(id, c)) // it comes after the capture's date
		}
	})
	w.capture()
	evs := about(w.journal(store.EvLeaderChanged), "orders/0")
	if len(evs) != 1 || !exact(evs[0], toB.UnixMilli()) || details(t, evs[0])["from"] != float64(a) || details(t, evs[0])["to"] != float64(b) {
		t.Fatalf("the capture that reads B: %+v, want %d to %d dated %d", evs, a, b, toB.UnixMilli())
	}
	w.src.set(func(tp *source.Topology) { partOf(tp, "orders", 0).Leader = c })
	w.capture()
	evs = about(w.journal(store.EvLeaderChanged), "orders/0")
	if len(evs) != 2 || !exact(evs[1], toC.UnixMilli()) || details(t, evs[1])["from"] != float64(b) || details(t, evs[1])["to"] != float64(c) {
		t.Fatalf("the capture that reads C: %+v, want %d to %d dated %d", evs, b, c, toC.UnixMilli())
	}
	if evs[0].TsLo == toC.UnixMilli() || evs[0].TsHi == toC.UnixMilli() {
		t.Errorf("B is dated at the time of C: %+v", evs[0])
	}
}

// A capture whose ingestion failed, a cut run list and a stop of Koncierge with no position kept lose records the
// restarts cannot count: each is told as a gap of the log (the count is then "at least").
func TestALossOfTheLogOtherThanTheReaderIsToldAsAGap(t *testing.T) {
	t.Run("ingest in error", func(t *testing.T) {
		w, _, _, _ := ready0(t)
		w.hist.Suspend() // the topology is read, the ingestion then fails
		w.coll.CollectTopology(w.ctx)
		w.hist.Resume()
		w.clk.Advance(30 * time.Second)
		w.capture()
		if g := w.journal(store.EvMetadataLogGap); len(g) != 1 {
			t.Errorf("gap events %+v, want one for the capture that was not stored", g)
		}
	})
	t.Run("stop with no position", func(t *testing.T) {
		w, _, _, _ := ready0(t)
		w.coll.stopMetaLog()
		w.clk.Advance(30 * time.Second)
		w.capture() // no reader: this capture keeps no position
		w.clk.Advance(3 * time.Minute)
		w.restart()
		w.ready()
		w.capture()
		if g := w.journal(store.EvMetadataLogGap); len(g) != 1 {
			t.Errorf("gap events %+v, want one for the stop with no position", g)
		}
	})
}
