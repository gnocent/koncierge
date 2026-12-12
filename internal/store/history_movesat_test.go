package store

import (
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

// The moves in progress are read at every capture, but a reading can be lost: the source then
// keeps the list of the reading before. A reassignment found by the next reading happened after
// the last reading that did succeed, not after the capture that only kept its list.

// movesFeed answers ListPartitionReassignments with what the test says.
type movesFeed struct {
	lost   bool // the answer is an error
	moving bool // t/0 is moving to broker 1
}

func (e *kenv) feedMoves() *movesFeed {
	f := &movesFeed{}
	e.fc.ControlKey(int16(kmsg.ListPartitionReassignments), func(req kmsg.Request) (kmsg.Response, error, bool) {
		e.fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.ListPartitionReassignmentsResponse)
		switch {
		case f.lost:
			resp.ErrorCode = kerr.UnknownServerError.Code
		case f.moving:
			t := kmsg.NewListPartitionReassignmentsResponseTopic()
			t.Topic = "t"
			p := kmsg.NewListPartitionReassignmentsResponseTopicPartition()
			p.Partition, p.Replicas, p.AddingReplicas = 0, []int32{0, 1}, []int32{1}
			t.Partitions = append(t.Partitions, p)
			resp.Topics = append(resp.Topics, t)
		}
		return resp, nil, true
	})
	return f
}

// A reading lost on a capture leaves the window of the reassignment open to the last reading
// that succeeded.
func TestReassignmentIsDatedFromTheLastReadingThatSucceeded(t *testing.T) {
	e := newKenv(t, 30*time.Second, kfake.SeedTopics(1, "t"))
	f := e.feedMoves()
	read := e.at(0)
	e.capture()
	f.lost = true
	e.at(30 * time.Second)
	wantEvents(t, e.capture(), EvCapturePartial) // the list of the reading before stands
	f.lost, f.moving = false, true
	seen := e.at(time.Minute)
	ev := onlyEvent(t, e.capture(), EvReassignStarted)
	if ev.Subject != "t/0" || ev.TsLo != read || ev.TsHi != seen {
		t.Errorf("]%d, %d] for a reassignment seen at %d, last read at %d: %+v", ev.TsLo, ev.TsHi, seen, read, ev)
	}
}

// The date of that reading survives a restart.
func TestReassignmentDateOfTheLastReadingSurvivesARestart(t *testing.T) {
	e := newKenv(t, 30*time.Second, kfake.SeedTopics(1, "t"))
	f := e.feedMoves()
	f.moving = true
	read := e.at(0)
	e.capture()
	f.lost = true
	e.at(30 * time.Second)
	wantEvents(t, e.capture(), EvCapturePartial)
	e.reopen()
	f.lost, f.moving = false, false
	seen := e.at(time.Minute)
	ev := onlyEvent(t, e.capture(), EvReassignFinished)
	if ev.TsLo != read || ev.TsHi != seen {
		t.Errorf("]%d, %d] for a reassignment seen at %d, last read at %d: %+v", ev.TsLo, ev.TsHi, seen, read, ev)
	}
}

// restartSource replaces the source by a new one on the same cluster, as a restart of Koncierge
// does: it has read no moves yet.
func (e *kenv) restartSource() {
	e.t.Helper()
	e.k.Close()
	cl, err := kafkaclient.New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: e.fc.ListenAddrs()})
	if err != nil {
		e.t.Fatal(err)
	}
	e.k = source.NewKafka(cl, source.KafkaOptions{Clock: e.clk, ConfigInterval: 30 * time.Second})
	e.t.Cleanup(e.k.Close)
}

// After a restart, as long as no reading of the moves has succeeded, the history keeps the moves
// it knows: the lost reading concludes no end, and the first one that succeeds no start.
func TestNoReassignmentEventWhenTheFirstReadingAfterARestartIsLost(t *testing.T) {
	e := newKenv(t, 30*time.Second, kfake.SeedTopics(1, "t"))
	f := e.feedMoves()
	f.moving = true
	e.at(0)
	e.capture()
	e.reopen()
	e.restartSource()
	f.lost = true
	e.at(30 * time.Second)
	wantEvents(t, e.capture(), EvCapturePartial) // no reassignment_finished
	f.lost = false
	e.at(time.Minute)
	wantEvents(t, e.capture()) // no reassignment_started
	f.moving = false
	e.at(90 * time.Second)
	onlyEvent(t, e.capture(), EvReassignFinished) // the real end is still found
}
