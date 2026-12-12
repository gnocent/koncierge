//go:build bench

package recette

import (
	"context"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// colPin is a client of the bench that sends everything to the node 1, the controller, and never to the node 2: it is the one that works
// while the node 2 is frozen (docker pause), where a client that picks its broker (the metadata, the controller that the brokers name,
// which in KRaft is any broker that is alive) would one time in two wait for a broker that does not answer.
type colPin struct {
	cl *kgo.Client
	br *kgo.Broker
}

func (b *colBench) pin() (*colPin, error) {
	cl, err := kgo.NewClient(kgo.SeedBrokers(fmt.Sprintf("localhost:%d", colPorts[1].ext)), kgo.ClientID("recette-collect-pin"))
	if err != nil {
		return nil, err
	}
	return &colPin{cl: cl, br: cl.SeedBrokers()[0]}, nil
}

func (p *colPin) close() { p.cl.Close() }

// Request makes colPin a kmsg.Requestor.
func (p *colPin) Request(ctx context.Context, req kmsg.Request) (kmsg.Response, error) {
	return p.br.RetriableRequest(ctx, req)
}

// leaders is leadersOf for the node 1 alone.
func (p *colPin) leaders(topics ...string) (colLeaders, map[string][][]int32, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	resp, err := colMetadata(ctx, p, topics)
	if err != nil {
		return nil, nil, err
	}
	leaders, replicas := colLeaders{}, map[string][][]int32{}
	for _, tp := range resp.Topics {
		if tp.Topic == nil {
			continue
		}
		if err := kerr.ErrorForCode(tp.ErrorCode); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", *tp.Topic, err)
		}
		leaders[*tp.Topic] = make([]int32, len(tp.Partitions))
		replicas[*tp.Topic] = make([][]int32, len(tp.Partitions))
		for _, q := range tp.Partitions {
			leaders[*tp.Topic][q.Partition] = q.Leader
			replicas[*tp.Topic][q.Partition] = q.Replicas
		}
	}
	return leaders, replicas, nil
}

// lead makes node the leader of every partition of the topics, asking the node 1 alone: it puts node first among the replicas of the
// partitions where it is not, then elects the preferred leaders. The other replica is not asked to do anything, and may be frozen, as long
// as the controller still counts it in sync.
func (p *colPin) lead(node int32, topics ...string) error {
	_, replicas, err := p.leaders(topics...)
	if err != nil {
		return err
	}
	assign := kmsg.NewPtrAlterPartitionAssignmentsRequest()
	assign.TimeoutMillis = 30000
	elect := kmsg.NewPtrElectLeadersRequest()
	elect.TimeoutMillis = 30000
	want := map[string][][]int32{}
	for _, topic := range topics {
		want[topic] = make([][]int32, len(replicas[topic]))
		at := kmsg.NewAlterPartitionAssignmentsRequestTopic()
		at.Topic = topic
		et := kmsg.NewElectLeadersRequestTopic()
		et.Topic = topic
		for q, rs := range replicas[topic] {
			order := slices.Clone(rs)
			if i := slices.Index(order, node); i > 0 {
				order = slices.Insert(slices.Delete(order, i, i+1), 0, node)
			}
			want[topic][q] = order
			if !slices.Equal(order, rs) {
				ap := kmsg.NewAlterPartitionAssignmentsRequestTopicPartition()
				ap.Partition, ap.Replicas = int32(q), order
				at.Partitions = append(at.Partitions, ap)
			}
			et.Partitions = append(et.Partitions, int32(q))
		}
		if len(at.Partitions) > 0 {
			assign.Topics = append(assign.Topics, at)
		}
		elect.Topics = append(elect.Topics, et)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if len(assign.Topics) > 0 {
		resp, err := assign.RequestWith(ctx, p)
		if err != nil {
			return fmt.Errorf("reorder the replicas: %w", err)
		}
		if err := kerr.ErrorForCode(resp.ErrorCode); err != nil {
			return fmt.Errorf("reorder the replicas: %w", err)
		}
		for _, tr := range resp.Topics {
			for _, pr := range tr.Partitions {
				if err := kerr.ErrorForCode(pr.ErrorCode); err != nil {
					return fmt.Errorf("reorder the replicas of %s/%d: %w", tr.Topic, pr.Partition, err)
				}
			}
		}
	}
	if !colUntil(30*time.Second, func() bool {
		_, now, err := p.leaders(topics...)
		return err == nil && fmt.Sprint(now) == fmt.Sprint(want)
	}) {
		return fmt.Errorf("the replicas are not in the order asked for (%v)", want)
	}
	resp, err := elect.RequestWith(ctx, p)
	if err != nil {
		return fmt.Errorf("elect the leaders: %w", err)
	}
	for _, tr := range resp.Topics {
		for _, pr := range tr.Partitions {
			if err := kerr.ErrorForCode(pr.ErrorCode); err != nil && err != kerr.ElectionNotNeeded {
				return fmt.Errorf("elect the leader of %s/%d: %w", tr.Topic, pr.Partition, err)
			}
		}
	}
	if !colUntil(30*time.Second, func() bool {
		l, _, err := p.leaders(topics...)
		if err != nil {
			return false
		}
		for _, ls := range l {
			for _, n := range ls {
				if n != node {
					return false
				}
			}
		}
		return true
	}) {
		return fmt.Errorf("the broker %d is not the leader of every partition of %v within 30 s", node, topics)
	}
	return nil
}

// listed asks the node 1 for the latest offset of each partition of a topic, as a consumer does: read_committed gives the last stable
// offset. A partition that the broker answers with an error is there with its error, which is what a new leader says (OFFSET_NOT_AVAILABLE)
// until its high watermark has caught up with the start of its epoch (KIP-207).
func (p *colPin) listed(topic string, parts int, committed bool) (map[int32]int64, map[int32]error, error) {
	req := kmsg.NewPtrListOffsetsRequest()
	req.ReplicaID = -1
	if committed {
		req.IsolationLevel = 1
	}
	rt := kmsg.NewListOffsetsRequestTopic()
	rt.Topic = topic
	for q := range parts {
		rp := kmsg.NewListOffsetsRequestTopicPartition()
		rp.Partition, rp.Timestamp, rp.CurrentLeaderEpoch = int32(q), -1, -1
		rt.Partitions = append(rt.Partitions, rp)
	}
	req.Topics = append(req.Topics, rt)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	resp, err := req.RequestWith(ctx, p)
	if err != nil {
		return nil, nil, err
	}
	offs, errs := map[int32]int64{}, map[int32]error{}
	for _, tr := range resp.Topics {
		for _, pr := range tr.Partitions {
			if err := kerr.ErrorForCode(pr.ErrorCode); err != nil {
				errs[pr.Partition] = err
				continue
			}
			offs[pr.Partition] = pr.Offset
		}
	}
	return offs, errs, nil
}

// colFreezeMax is the longest the node 2 stays frozen for one trial: well under the 60 s after which the controller fences it (its
// broker.session.timeout.ms, collect_bench_test.go) and under the 5 minutes (lsoWait) that a replay holds for a last stable offset.
const colFreezeMax = 45 * time.Second

// colHoldMax is how long the node 2 stays frozen once the job was seen to hold: a few polls of the job (every 2 s) and the 10 s of
// replica.lag.time.max.ms that end the wait, when the node 2 is still in sync, by themselves. Past it the node 2 is let go.
const colHoldMax = 15 * time.Second

// colFrozen is what freezeAtElection tells of the trial.
type colFrozen struct {
	at       time.Time     // when the node 2 was frozen
	written  time.Duration // from the freeze to the election of the node 1, as the metadata of Kafka says it
	listed   string        // what the node 1 answered, asked directly, a moment after the election
	frozen   time.Duration // how long the node 2 stayed frozen
	released bool          // the job held, then went on while the node 2 was still frozen (the high watermark caught up without it)
}

// freezeAtElection brings about, on a real Kafka, the case that criterion C4 of the v11 is about (KIP-207): the new leader of a partition
// does not give its last stable offset (ListOffsets answers OFFSET_NOT_AVAILABLE) until its high watermark has caught up with the start of
// its epoch, which it does when the replica that led before comes to fetch from it, or leaves the in-sync replicas.
//
// A follower learns the high watermark of the leader with the next response to its fetch, which also carries the data written since: it
// is always one round behind while messages are written (and up to 500 ms, replica.fetch.wait.max.ms, after the last one when nothing
// else flows between the two brokers; the traffic of the bench makes it ~100 ms). So the node 2 leads the source (every partition),
// messages are written to it without a pause (stream), and the node 2 is frozen (docker pause) while they are: the node 1 holds data that
// its high watermark does not cover yet. It is elected leader of the source while the node 2 cannot answer: its high watermark stays
// behind the start of its epoch (its log end) until the node 2 is out of the in-sync replicas (replica.lag.time.max.ms, 10 s on the bench,
// 13 s seen on both versions) or fetches again. The controller (the node 1) alone does the election, the node 2 being asked nothing; it
// still counts it in sync for 10 s, which an election of the preferred replica asks. A batch written then frozen after its
// acknowledgment is not enough: with the traffic of the bench the node 1 already knows the high watermark 100 ms later (seen).
//
// The job is paused by an operator while this is set up, so that no lot is in flight to the node that is frozen, and resumed once the
// node 1 leads: the job then finds the stable offset of its partition not given, and holds. Its client must have the node 1 as the
// leader of the source in its cache for that (the caller made it so, before the pause: the node 1 led the source when the job last
// read it): a request for the start offsets sent to the node 2, which is frozen and takes anything, waits for the 15 s of a step and
// the wait is over (seen). The node 2 is unpaused once the job went on
// (the high watermark having caught up with the node 2 still frozen), or colHoldMax after the first hold seen, or after colFreezeMax. The target is led by the node 1 all along:
// the replay needs the node 2 for nothing that it writes.
func (r *colRun) freezeAtElection(run *ecoRun, id int64, watch *colReplayJob, stream func(stop <-chan struct{})) colFrozen {
	t, b := r.t, r.b
	t.Helper()
	var res colFrozen
	pin, err := b.pin()
	if err != nil {
		t.Fatalf("a client of the node 1: %v", err)
	}
	defer pin.close()
	t.Cleanup(func() { exec.Command("docker", "unpause", colName(2)).Run() })
	command := func(verb, state string) {
		t.Helper()
		if status, raw := run.c.do("POST", run.path(fmt.Sprintf("/replays/%d/%s", id, verb)), nil); status/100 != 2 {
			t.Fatalf("%s the replay: %d %s", verb, status, raw)
		}
		waitFor(t, "the replay to be "+state, 30*time.Second, func() bool { return run.job(id).State == state })
	}
	watch.stage(true)
	command("pause", "paused")
	if err := pin.lead(2, colReplaySource); err != nil {
		t.Fatalf("the node 2 leader of the source: %v", err)
	}
	if err := pin.lead(1, colReplayTarget); err != nil {
		t.Fatalf("the node 1 leader of the target: %v", err)
	}
	waitFor(t, "every partition to be in sync", 120*time.Second, func() bool {
		ok, _ := b.settled(false)
		return ok
	})
	stop, ended := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ended)
		stream(stop)
	}()
	time.Sleep(500 * time.Millisecond)
	t0 := time.Now()
	res.at = t0
	out, err := exec.Command("docker", "pause", colName(2)).CombinedOutput()
	close(stop)
	<-ended
	if err != nil {
		t.Fatalf("freeze the node 2: %v\n%s", err, out)
	}
	if err := pin.lead(1, colReplaySource); err != nil {
		t.Fatalf("the node 1 leader of the source, the node 2 being frozen: %v", err)
	}
	res.written = time.Since(t0)
	offs, errs, err := pin.listed(colReplaySource, colReplayParts, true)
	var told []string
	for p := range int32(colReplayParts) {
		switch {
		case err != nil:
			told = append(told, fmt.Sprintf("%d: %v", p, err))
		case errs[p] != nil:
			told = append(told, fmt.Sprintf("%d: %v", p, strings.SplitN(errs[p].Error(), ":", 2)[0]))
		default:
			told = append(told, fmt.Sprintf("%d: offset %d", p, offs[p]))
		}
	}
	res.listed = strings.Join(told, ", ")
	command("resume", "running")
	watch.stage(false)
	for time.Since(t0) < colFreezeMax {
		j := run.job(id)
		if j.State != "running" {
			break
		}
		if watch.held() > 0 && j.Reason == "" {
			res.released = true
			break
		}
		if watch.heldFor() >= colHoldMax {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if out, err := exec.Command("docker", "unpause", colName(2)).CombinedOutput(); err != nil {
		t.Fatalf("unpause the node 2: %v\n%s", err, out)
	}
	res.frozen = time.Since(t0)
	return res
}
