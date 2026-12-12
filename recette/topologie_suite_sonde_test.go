//go:build bench

package recette

import (
	"context"
	"os/exec"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// Probe of the lot B3b of v32 on a real Kafka. Same bench as the
// probe of v31 (banc-consoles/offsets with b3-sonde.yaml). Writes stay on groups and topics named sonde-*. Facts are logged
// as "fact: ..." lines.
//
//	KC_KAFKA_IMAGE=apache/kafka:3.9.2 go test -tags bench -count=1 -timeout 30m -run TestTopologySuiteProbe ./recette/

func TestTopologySuiteProbe(t *testing.T) {
	b := probeUp(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	st := &probeStream{}
	st.run(ctx, t)
	fact(t, "image %s", b.image)
	b.topic("sonde-t", 4)
	b.produce("sonde-t", 40, 4)

	poll := func(cl *kgo.Client) {
		go func() {
			for ctx.Err() == nil {
				if cl.PollFetches(ctx).IsClientClosed() {
					return
				}
			}
		}()
	}
	member := func(group, client string, extra ...kgo.Opt) *kgo.Client {
		opts := append([]kgo.Opt{kgo.SeedBrokers(offsPlain...), kgo.ClientID(client), kgo.ConsumerGroup(group), kgo.ConsumeTopics("sonde-t")}, extra...)
		cl, err := kgo.NewClient(opts...)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(cl.Close)
		poll(cl)
		return cl
	}

	// A. a partition of __consumer_offsets without a leader: its only replica (broker 4) is stopped.
	const g = "sonde-e"
	part := javaAbsHash(g) % probeOffsetsParts
	member(g, "sonde-e-1")
	time.Sleep(8 * time.Second)
	if err := b.commitAdmin("sonde-e2", "sonde-t", 4, 5); err != nil {
		fact(t, "commit sonde-e2: %v", err)
	}
	res, err := b.adm.AlterPartitionAssignments(ctx, map[string]map[int32][]int32{"__consumer_offsets": {part: {4}}})
	fact(t, "reassign partition %d of __consumer_offsets to broker 4 only: err=%v results=%v", part, err, res)
	for i := 0; i < 60; i++ {
		l := b.offsetsLeaders()
		if l[part] == 4 {
			break
		}
		time.Sleep(2 * time.Second)
	}
	fact(t, "leader of partition %d before the stop: %d; coordinator of %s: %d", part, b.offsetsLeaders()[part], g, b.coordinatorOf(g))
	if out, err := exec.Command("docker", "stop", "kc-offsets-n4").CombinedOutput(); err != nil {
		t.Fatalf("stop: %v %s", err, out)
	}
	time.Sleep(15 * time.Second)
	// the clients go through brokers 1 to 3 only
	cl3, err := kgo.NewClient(kgo.SeedBrokers(offsPlain[:3]...), kgo.ClientID("sonde-admin3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl3.Close)
	adm3 := kadm.NewClient(cl3)
	ts, err := adm3.Metadata(ctx, "__consumer_offsets")
	if err == nil {
		fact(t, "leader of partition %d with broker 4 stopped: %d (-1 = none); brokers in the metadata: %d", part, ts.Topics["__consumer_offsets"].Partitions[part].Leader, len(ts.Brokers))
	}
	gs, err := adm3.ListGroups(ctx)
	_, ok := gs[g]
	fact(t, "ListGroups without the leader: err=%v groups=%d %s listed=%v (no error and not listed would mean a group declared deleted)", err, len(gs), g, ok)
	req := kmsg.NewPtrFindCoordinatorRequest()
	req.CoordinatorKey = g
	req.CoordinatorKeys = []string{g}
	if resp, err := req.RequestWith(ctx, cl3); err != nil {
		fact(t, "FindCoordinator %s: err=%v", g, err)
	} else if len(resp.Coordinators) > 0 {
		fact(t, "FindCoordinator %s: error_code=%d node=%d", g, resp.Coordinators[0].ErrorCode, resp.Coordinators[0].NodeID)
	}
	dg, err := adm3.DescribeGroups(ctx, g)
	if err == nil {
		fact(t, "DescribeGroups %s: %v", g, dg[g].Err)
	}

	// B. the window between the return of the leader and the first list that holds the group.
	t0 := time.Now()
	if out, err := exec.Command("docker", "start", "kc-offsets-n4").CombinedOutput(); err != nil {
		t.Fatalf("start: %v %s", err, out)
	}
	var leaderAt, listedAt time.Time
	for time.Since(t0) < 180*time.Second {
		if leaderAt.IsZero() {
			if l := b.offsetsLeaders(); l[part] == 4 {
				leaderAt = time.Now()
				fact(t, "leader back after %s", time.Since(t0).Round(time.Second))
			}
		}
		gs, err := b.adm.ListGroups(ctx)
		_, ok := gs[g]
		if !leaderAt.IsZero() && listedAt.IsZero() {
			fact(t, "after the leader: +%s ListGroups err=%v groups=%d %s listed=%v", time.Since(leaderAt).Round(100*time.Millisecond), firstLine(errS(err)), len(gs), g, ok)
		}
		if ok && err == nil && !leaderAt.IsZero() {
			listedAt = time.Now()
			fact(t, "FIRST LIST THAT HOLDS %s: %s after the return of the leader", g, listedAt.Sub(leaderAt).Round(100*time.Millisecond))
			break
		}
		time.Sleep(500 * time.Millisecond)
	}

	// C. a static member: closed cleanly (kgo) and killed (container-free: the connection is dropped by closing without leave).
	sm := member("sonde-s", "sonde-s-1", kgo.InstanceID("sonde-s-inst-1"), kgo.SessionTimeout(45*time.Second))
	member("sonde-s", "sonde-s-2", kgo.InstanceID("sonde-s-inst-2"), kgo.SessionTimeout(45*time.Second))
	time.Sleep(15 * time.Second)
	n0 := len(st.of("sonde-s"))
	sm.Close()
	t1 := time.Now()
	fact(t, "static member 1 closed (Close of kgo); the group has %d records so far", n0)
	for time.Since(t1) < 70*time.Second {
		rs := st.of("sonde-s")
		if len(rs) > n0 {
			for _, r := range rs[n0:] {
				if r.metaOK {
					ids := []string{}
					for _, m := range r.meta.Members {
						ids = append(ids, ptrS(m.InstanceID))
					}
					fact(t, "sonde-s metadata +%s after the close: generation %d, members %d instances %v", time.Since(t1).Round(time.Second), r.meta.Generation, len(r.meta.Members), ids)
				}
			}
			n0 = len(rs)
		}
		time.Sleep(time.Second)
	}

	// D. topic deletion: the null values of the offsets of the deleted topic.
	b.topic("sonde-del", 2)
	b.produce("sonde-del", 10, 2)
	if err := b.commitAdmin("sonde-del-g", "sonde-del", 2, 3); err != nil {
		fact(t, "commit sonde-del-g: %v", err)
	}
	if _, err := b.adm.DeleteTopics(ctx, "sonde-del"); err != nil {
		fact(t, "DeleteTopics: %v", err)
	}
	time.Sleep(10 * time.Second)
	for _, r := range st.of("sonde-del-g") {
		fact(t, "sonde-del-g after the topic deletion: key v%d topic=%q p=%d null=%v", r.ver, r.topic, r.p, r.null)
	}

	// E. expiry of a Stable group that is no longer subscribed to the topic it committed on (retention 1 min).
	b.topic("sonde-old", 1)
	b.produce("sonde-old", 5, 1)
	ex := member("sonde-x", "sonde-x-1", kgo.DisableAutoCommit())
	time.Sleep(8 * time.Second)
	ex.CommitOffsetsSync(ctx, map[string]map[int32]kgo.EpochOffset{"sonde-old": {0: {Offset: 3}}}, func(_ *kgo.Client, _ *kmsg.OffsetCommitRequest, resp *kmsg.OffsetCommitResponse, err error) {
		fact(t, "commit of a Stable member on an unsubscribed topic: err=%v", err)
		if resp != nil {
			for _, tp := range resp.Topics {
				for _, p := range tp.Partitions {
					fact(t, "  partition %d error_code=%d", p.Partition, p.ErrorCode)
				}
			}
		}
	})
	t2 := time.Now()
	for time.Since(t2) < 170*time.Second {
		n := 0
		for _, r := range st.of("sonde-x") {
			if r.null && r.ver <= 1 {
				n++
			}
		}
		if n > 0 {
			fact(t, "sonde-x (Stable, one member): %d null offset values after %s (retention 1 min)", n, time.Since(t2).Round(time.Second))
			break
		}
		time.Sleep(2 * time.Second)
	}
	fact(t, "sonde-x records: %d", len(st.of("sonde-x")))
}

func errS(err error) string {
	if err == nil {
		return "nil"
	}
	return err.Error()
}

// TestTopologySuiteEmptyExpiry: a group that commits, stays Stable for 40 s and then becomes empty, with a retention of
// one minute. Counted from the commit, its positions go at about 65 s; counted from the moment the group became empty,
// at about 105 s.
func TestTopologySuiteEmptyExpiry(t *testing.T) {
	b := probeUp(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	st := &probeStream{}
	st.run(ctx, t)
	fact(t, "image %s", b.image)
	b.topic("sonde-em", 1)
	b.produce("sonde-em", 5, 1)
	cl, err := kgo.NewClient(kgo.SeedBrokers(offsPlain...), kgo.ClientID("sonde-em-1"), kgo.ConsumerGroup("sonde-em-g"), kgo.ConsumeTopics("sonde-em"), kgo.DisableAutoCommit())
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for ctx.Err() == nil {
			if cl.PollFetches(ctx).IsClientClosed() {
				return
			}
		}
	}()
	time.Sleep(8 * time.Second)
	t0 := time.Now()
	cl.CommitOffsetsSync(ctx, map[string]map[int32]kgo.EpochOffset{"sonde-em": {0: {Offset: 3}}}, func(_ *kgo.Client, _ *kmsg.OffsetCommitRequest, _ *kmsg.OffsetCommitResponse, err error) {
		fact(t, "commit: err=%v", err)
	})
	time.Sleep(40 * time.Second)
	cl.Close()
	t1 := time.Now()
	fact(t, "commit at +0, the member left (the group is empty) at +%s", t1.Sub(t0).Round(time.Second))
	for time.Since(t0) < 150*time.Second {
		for _, r := range st.of("sonde-em-g") {
			if r.null && r.ver <= 1 {
				fact(t, "null offset value seen at +%s from the commit, +%s from the group becoming empty", r.at.Sub(t0).Round(time.Second), r.at.Sub(t1).Round(time.Second))
				return
			}
		}
		time.Sleep(2 * time.Second)
	}
	fact(t, "no null value within 150 s of the commit")
}
