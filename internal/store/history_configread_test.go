package store

import (
	"cmp"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

// The configurations are read at their own pace and kept between two readings: a change found
// by a reading happened after the last time that configuration was really read, which is not
// always the capture before. These tests read a fake Kafka with a real source, on the manual
// clock of the history: the dates are those of the clock, which moves when the test says so.

// kenv is a fake Kafka, the source that reads it and an admin client standing for another tool.
type kenv struct {
	*henv
	fc    *kfake.Cluster
	k     *source.Kafka
	other *kadm.Client
}

func newKenv(t *testing.T, every time.Duration, opts ...kfake.Opt) *kenv {
	t.Helper()
	e := newHEnv(t)
	fc, err := kfake.NewCluster(append([]kfake.Opt{kfake.NumBrokers(1)}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	cl, err := kafkaclient.New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	k := source.NewKafka(cl, source.KafkaOptions{Clock: e.clk, ConfigInterval: every})
	t.Cleanup(k.Close)
	raw, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(raw.Close)
	return &kenv{henv: e, fc: fc, k: k, other: kadm.NewClient(raw)}
}

// capture reads the cluster at the date of the clock and ingests what it says.
func (e *kenv) capture() []Event {
	e.t.Helper()
	topo, err := e.k.Topology(e.ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	status := CaptureOK
	if len(topo.Errors) > 0 {
		status = CapturePartial
	}
	_, evs := e.ingest(topo, status)
	return evs
}

// at moves the clock to d after the start.
func (e *kenv) at(d time.Duration) int64 {
	e.t.Helper()
	e.clk.Set(hist0.Add(d))
	return e.clk.Now().UnixMilli()
}

func (e *kenv) setTopic(topic, key, value string) {
	e.t.Helper()
	rs, err := e.other.AlterTopicConfigs(e.ctx, []kadm.AlterConfig{{Op: kadm.SetConfig, Name: key, Value: &value}}, topic)
	e.altered(rs, err)
}

func (e *kenv) setBroker(id int32, key, value string) {
	e.t.Helper()
	rs, err := e.other.AlterBrokerConfigs(e.ctx, []kadm.AlterConfig{{Op: kadm.SetConfig, Name: key, Value: &value}}, id)
	e.altered(rs, err)
}

func (e *kenv) altered(rs kadm.AlterConfigsResponses, err error) {
	e.t.Helper()
	for _, r := range rs {
		err = cmp.Or(err, r.Err)
	}
	if err != nil {
		e.t.Fatal(err)
	}
}

// onlyEvent returns the one event of a type, and fails when there are none or several.
func onlyEvent(t *testing.T, evs []Event, typ string) Event {
	t.Helper()
	var found []Event
	for _, ev := range evs {
		if ev.Type == typ {
			found = append(found, ev)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%d %s in %v", len(found), typ, eventTypes(evs))
	}
	return found[0]
}

// A change made by another tool, seen by the next full reading several captures later, is dated
// from the reading before that one, not from the capture before.
func TestConfigChangeOfAnotherToolIsDatedFromTheReadingBefore(t *testing.T) {
	e := newKenv(t, 5*time.Minute, kfake.SeedTopics(1, "t"))
	read := e.at(0)
	e.capture()
	e.at(30 * time.Second)
	e.capture() // the configurations come from the cache
	acted := e.at(45 * time.Second)
	e.setTopic("t", "retention.ms", "86400000")
	e.at(time.Minute)
	if evs := e.capture(); len(evs) != 0 {
		t.Fatalf("seen before it is read: %v", eventTypes(evs))
	}
	seen := e.at(5 * time.Minute)
	ev := onlyEvent(t, e.capture(), EvTopicConfigChanged)
	if ev.Subject != "t" || ev.TsLo != read || ev.TsLo > acted || ev.TsHi != seen {
		t.Errorf("]%d, %d] for a change at %d, last read at %d: %+v", ev.TsLo, ev.TsHi, acted, read, ev)
	}
}

// A topic whose configuration was refused at one reading was not read at it: the change found
// at the next one goes back to the reading that did read it.
func TestConfigRefusedThenReadIsDatedFromItsLastReading(t *testing.T) {
	e := newKenv(t, 30*time.Second, kfake.SeedTopics(1, "t"))
	read := e.at(0)
	e.capture()
	acted := e.at(10 * time.Second)
	e.setTopic("t", "retention.ms", "86400000")

	refuse := true
	e.fc.ControlKey(int16(kmsg.DescribeConfigs), func(req kmsg.Request) (kmsg.Response, error, bool) {
		e.fc.KeepControl()
		resources := req.(*kmsg.DescribeConfigsRequest).Resources
		if !refuse || resources[0].ResourceType != kmsg.ConfigResourceTypeTopic {
			return nil, nil, false
		}
		resp := req.ResponseKind().(*kmsg.DescribeConfigsResponse)
		for _, r := range resources {
			res := kmsg.NewDescribeConfigsResponseResource()
			res.ResourceType, res.ResourceName, res.ErrorCode = r.ResourceType, r.ResourceName, kerr.TopicAuthorizationFailed.Code
			resp.Resources = append(resp.Resources, res)
		}
		return resp, nil, true
	})
	e.at(30 * time.Second)
	wantEvents(t, e.capture(), EvCapturePartial) // refused: nothing is read of t
	refuse = false
	seen := e.at(time.Minute)
	ev := onlyEvent(t, e.capture(), EvTopicConfigChanged)
	if ev.TsLo != read || ev.TsLo > acted || ev.TsHi != seen {
		t.Errorf("]%d, %d] for a change at %d, last read at %d: %+v", ev.TsLo, ev.TsHi, acted, read, ev)
	}
}

// The brokers are read on their own date: a throttle makes the next reading take them again,
// alone, and the full reading of the topics that comes next is not a reading of the brokers.
func TestBrokerConfigChangeIsDatedFromItsOwnReading(t *testing.T) {
	e := newKenv(t, 30*time.Second, kfake.SeedTopics(1, "t"), kfake.BrokerConfigs(map[string]string{"log.retention.ms": "1000"}))
	e.at(0)
	e.capture()
	e.at(20 * time.Second)
	if err := e.k.ThrottleBrokers(e.ctx, []int32{0}, 1_000_000); err != nil { // the brokers only, read at the next capture
		t.Fatal(err)
	}
	read := e.at(21 * time.Second)
	onlyEvent(t, e.capture(), EvBrokerConfigChanged) // the throttle itself
	acted := e.at(25 * time.Second)
	e.setBroker(0, "log.retention.ms", "2000")
	e.at(35 * time.Second) // the topics are read again, not the brokers
	if evs := e.capture(); len(evs) != 0 {
		t.Fatalf("topics only: %v", eventTypes(evs))
	}
	seen := e.at(55 * time.Second)
	ev := onlyEvent(t, e.capture(), EvBrokerConfigChanged)
	if ev.Subject != "0" || ev.TsLo != read || ev.TsLo > acted || ev.TsHi != seen {
		t.Errorf("]%d, %d] for a change at %d, last read at %d: %+v", ev.TsLo, ev.TsHi, acted, read, ev)
	}
}

// dated says that the configurations of the topics and brokers named were read at a date, as a
// source says it of a configuration it keeps between two readings. The test helpers copy a
// topology through JSON, which leaves these dates out: they are set after the copy.
func dated(topo *source.Topology, at int64, topics []string, brokers ...int32) {
	for _, name := range topics {
		topo.Topic(name).ConfigAt = at
	}
	for _, id := range brokers {
		topo.Broker(id).ConfigAt = at
	}
}

// Each configuration goes back to its own last reading: they are not read together.
func TestConfigChangeDatesFromTheReadingOfEachConfig(t *testing.T) {
	e := newHEnv(t)
	t0 := hist0.UnixMilli()
	cur := baseTopo(t0)
	dated(cur, t0, []string{"clickstream"}, 1)
	dated(cur, t0+20_000, []string{"orders"}, 2)
	e.ingest(cur, CaptureOK)

	changed := next(cur, time.Minute)
	dated(changed, t0, []string{"clickstream"}, 1)
	dated(changed, t0+20_000, []string{"orders"}, 2)
	changed.Topic("clickstream").Config["retention.ms"] = "1"
	changed.Topic("orders").Config = map[string]string{"retention.ms": "2"}
	changed.Brokers[0].Config["log.dirs"] = "/one"
	changed.Brokers[1].Config["log.dirs"] = "/two"
	_, evs := e.ingest(changed, CaptureOK)
	if len(evs) != 4 {
		t.Fatalf("events: %+v", evs)
	}
	want := map[string]int64{"clickstream": t0, "orders": t0 + 20_000, "1": t0, "2": t0 + 20_000}
	for _, ev := range evs {
		if ev.TsLo != want[ev.Subject] || ev.TsHi != changed.At {
			t.Errorf("%s of %s from %d to %d, want from %d", ev.Type, ev.Subject, ev.TsLo, ev.TsHi, want[ev.Subject])
		}
	}
}

// After a restart the first change is open on the left, and the ones after it go back to the
// reading that saw the configuration before them.
func TestConfigChangeAfterARestartThenDated(t *testing.T) {
	e := newHEnv(t)
	t0 := hist0.UnixMilli()
	cur := baseTopo(t0)
	dated(cur, t0, []string{"clickstream"}, 1)
	e.ingest(cur, CaptureOK)
	e.reopen()

	read := next(cur, 30*time.Second) // the first capture after the restart reads everything
	dated(read, read.At, []string{"clickstream"}, 1)
	if _, evs := e.ingest(read, CaptureOK); len(evs) != 0 {
		t.Fatalf("nothing changed: %+v", evs)
	}
	e.ingest(func() *source.Topology { // a capture that reads nothing
		kept := next(cur, 45*time.Second)
		dated(kept, read.At, []string{"clickstream"}, 1)
		return kept
	}(), CaptureOK)
	changed := next(cur, time.Minute)
	dated(changed, changed.At, []string{"clickstream"}, 1)
	changed.Topic("clickstream").Config["retention.ms"] = "1"
	changed.Brokers[0].Config["log.dirs"] = "/other"
	_, evs := e.ingest(changed, CaptureOK)
	if len(evs) != 2 {
		t.Fatalf("events: %+v", evs)
	}
	for _, ev := range evs {
		if ev.TsLo != read.At {
			t.Errorf("%s from %d, read at %d", ev.Type, ev.TsLo, read.At)
		}
	}
}

// The date of the last reading does not survive a restart: a change found by the first capture
// after it may be older than the last capture, up to the whole period of the configurations. Its
// window starts with the row of the old configuration, which began with a reading: never after the
// change, and never 0, which the journal reads as an exact date.
func TestConfigChangeAfterARestartIsDatedFromItsRow(t *testing.T) {
	e := newHEnv(t)
	cur := baseTopo(hist0.UnixMilli())
	cur.Config.At = cur.At
	e.ingest(cur, CaptureOK)
	e.ingest(next(cur, 30*time.Second), CaptureOK) // the configurations come from the cache
	e.reopen()
	changed := next(cur, time.Minute)
	changed.Config.At = changed.At
	changed.Topic("clickstream").Config["retention.ms"] = "1"
	changed.Brokers[0].Config["log.dirs"] = "/other"
	_, evs := e.ingest(changed, CaptureOK)
	if len(evs) != 2 {
		t.Fatalf("events: %+v", evs)
	}
	for _, ev := range evs {
		if ev.TsLo <= 0 || ev.TsLo > cur.At {
			t.Errorf("%s from %d, read at %d: the window must start with the row, after 0 and not after the reading that the restart forgot", ev.Type, ev.TsLo, cur.At)
		}
	}
}
