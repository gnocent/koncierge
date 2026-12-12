//go:build bench

package recette

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/collector"
)

// --- criterion 6: a cluster that has no group yet ----------------------------------------

// fresh: Koncierge is started on a cluster where no group has ever existed (the internal topic is
// not there: Kafka makes it for the first group), then the first group commits. The stream must
// not stay out of service for ever, and must read what is written after.
func (r *offsRun) fresh(t *testing.T) {
	b := r.b
	s := offsKoncierge(t, offsCluster("fresh", offsPlain, offsFast, ""))
	defer func() { s.cmd.Process.Kill(); s.cmd.Wait() }()
	c := s.client()
	waitFor(t, "the first reading", 90*time.Second, func() bool { return captureAt(c, "fresh") != 0 })
	time.Sleep(10 * time.Second)
	st := offsStream(c, "fresh")
	t.Logf("fact: a cluster without any group (no __consumer_offsets): the stream is %q, error %q", st.State, st.Error)

	b.topic("fresh-t", 1)
	began := time.Now()
	if err := b.commitAdmin("fresh-g", "fresh-t", 1, 1); err != nil { // makes the internal topic
		t.Fatal(err)
	}
	waitFor(t, "the stream to be live after the first group", 150*time.Second, func() bool { return offsStream(c, "fresh").State == "live" })
	t.Logf("fact: the stream was live %s after the first group committed", time.Since(began).Round(time.Second))
	for i := int64(2); i <= 11; i++ {
		if err := b.commitAdmin("fresh-g", "fresh-t", 1, i); err != nil {
			t.Fatal(err)
		}
	}
	var gc collector.GroupCommits
	waitFor(t, "the commits of the first group", 30*time.Second, func() bool {
		gc, _ = offsCommits(c, "fresh", "fresh-g", 10)
		return gc.Source == collector.CommitsFromStream && gc.CommitsTotal >= 10
	})
	t.Logf("fact: fresh-g: %d of the 11 commits counted, source %s", gc.CommitsTotal, gc.Source)
}

// --- criterion 6: the account that may not read the topic ------------------------------

// denied: an account without Read on __consumer_offsets goes on with the captures, says so at the
// API and in `koncierge check` (which still exits 0), and gets the right later.
func (r *offsRun) denied(t *testing.T) {
	b, c := r.b, r.c
	b.topic("den-t", 2)
	// A group that commits before the right is given: tools commit it without a member.
	for i := int64(1); i <= 20; i++ {
		if err := b.commitAdmin("den-g", "den-t", 2, i); err != nil {
			t.Fatal(err)
		}
	}
	r.deniedCommitsAt = time.Now()

	waitFor(t, "the stream of limited to be denied", 120*time.Second, func() bool { return offsStream(c, "limited").State == "denied" })
	st := offsStream(c, "limited")
	t.Logf("fact: limited, the stream is %s: %s", st.State, st.Error)
	if !strings.Contains(strings.ToLower(st.Error), "authorization") {
		t.Errorf("the error of the denied stream does not say authorization: %q", st.Error)
	}
	var gc collector.GroupCommits
	waitFor(t, "limited to list the group den-g", 60*time.Second, func() bool {
		var status int
		gc, status = offsCommits(c, "limited", "den-g", 10)
		return status == 200
	})
	t.Logf("fact: limited, the commits of den-g come from %q (stream %q, error %q, commits_total %d)", gc.Source, gc.Stream, gc.Error, gc.CommitsTotal)
	if gc.Source != collector.CommitsFromCaptures || gc.Stream != "denied" || gc.Error == "" {
		t.Errorf("limited, commits of den-g: %+v, want the captures, denied, with the reason", gc)
	}
	// The cluster that may read is not affected.
	if gc, status := offsCommits(c, "main", "den-g", 10); status != 200 || gc.Source != collector.CommitsFromStream {
		t.Errorf("main, commits of den-g: %d %+v, want the stream", status, gc)
	}

	// koncierge check: the line says the fallback, and the exit status is 0 (the right is optional).
	out, code := offsCheck(t, offsCluster("limited", offsSASL, offsFast, offsLimitedSASL))
	t.Logf("koncierge check as limited (exit %d):\n%s", code, out)
	if !regexp.MustCompile(`denied +__consumer_offsets +fallback to the captures \(Read on the topic __consumer_offsets is missing\)`).MatchString(out) {
		t.Errorf("check as limited: no line that says the fallback to the captures")
	}
	if code != 0 {
		t.Errorf("check as limited: exit status %d, want 0 (the right is optional)", code)
	}
	if !strings.Contains(out, "Read on the topic __consumer_offsets (optional") {
		t.Errorf("check as limited: the right is not listed among the optional ones")
	}
	t.Logf("fact: koncierge check as limited: exit %d, the line says the fallback to the captures", code)
	out, code = offsCheck(t, offsCluster("main", offsPlain, offsFast, ""))
	if code != 0 || !regexp.MustCompile(`ok +__consumer_offsets +readable`).MatchString(out) {
		t.Errorf("check as the super user (exit %d):\n%s", code, out)
	}

	// Kafka itself says the account cannot read the topic yet.
	if err := b.limitedReads(); err == nil {
		t.Errorf("limited reads __consumer_offsets before it was given the right")
	}
	out = b.tool("kafka-acls.sh", "--add", "--allow-principal", "User:limited", "--operation", "Read", "--topic", "__consumer_offsets")
	r.grant = time.Now()
	t.Logf("kafka-acls.sh:\n%s", out)
	// And that it can now: the oracle of the retry. Kafka 3.9 applies a new ACL on each broker when it
	// reads it from the metadata log, a moment after kafka-acls.sh returned: the oracle waits for it.
	for deadline := time.Now().Add(30 * time.Second); ; {
		err := b.limitedReads()
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Errorf("limited does not read __consumer_offsets 30 s after it was given Read: %v", err)
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Logf("fact: Kafka lets limited fetch from __consumer_offsets %s after Read was given", time.Since(r.grant).Round(time.Second))
}

// live: the right is given, and the stream reads again within 5 minutes (the retry of a refusal).
func (r *offsRun) live(t *testing.T) {
	b, c := r.b, r.c
	if r.grant.IsZero() {
		t.Fatal("the right was not given: the scenario denied did not run, so this step proved nothing")
	}
	// 5 minutes from the right given, and a margin for the probe.
	waitDump(t, "the stream of limited to be live", max(5*time.Minute+45*time.Second-time.Since(r.grant), 30*time.Second),
		func() bool { return offsStream(c, "limited").State == "live" }, offsDump(c, "limited", "den-g"))
	back := time.Since(r.grant)
	t.Logf("fact: limited, the stream was live %s after Read was given on __consumer_offsets (it asks again every 5 minutes)", back.Round(time.Second))
	if back > 5*time.Minute+15*time.Second {
		t.Errorf("limited: live %s after the right was given, want 5 minutes at most", back)
	}
	st := offsStream(c, "limited")
	t.Logf("fact: limited, once live: started_at %s, error %q kept (error_at %d)", time.UnixMilli(st.StartedAt).Format("15:04:05"), st.Error, st.ErrorAt)

	// The commits written now are read. What is counted is what was written since "since": the 40
	// written while the stream was denied are in the count when it says it began before them (it
	// took its position at the end of the topic when it started, and the log kept them), and are
	// not when it says it began after.
	for i := int64(21); i <= 30; i++ {
		if err := b.commitAdmin("den-g", "den-t", 2, i); err != nil {
			t.Fatal(err)
		}
	}
	var gc collector.GroupCommits
	waitFor(t, "the stream of limited to read the commits of den-g", 30*time.Second, func() bool {
		gc, _ = offsCommits(c, "limited", "den-g", 10)
		return gc.Source == collector.CommitsFromStream && gc.CommitsTotal >= 20
	})
	time.Sleep(4 * time.Second) // a commit counted twice would be there
	gc, _ = offsCommits(c, "limited", "den-g", 10)
	want := uint64(60)
	if gc.Since > r.deniedCommitsAt.UnixMilli() {
		want = 20
	}
	t.Logf("fact: limited, den-g once live: %d commits counted of the 60 written (40 while the stream was denied, 20 after), since %s (the 40 were written at %s)",
		gc.CommitsTotal, time.UnixMilli(gc.Since).Format("15:04:05.000"), r.deniedCommitsAt.Format("15:04:05.000"))
	if gc.CommitsTotal != want {
		t.Errorf("den-g: %d commits counted since %s, but %d were written since", gc.CommitsTotal, time.UnixMilli(gc.Since).Format("15:04:05.000"), want)
	}
}

// --- criterion 6: the rebalances ---------------------------------------------------------

type offsRebalance struct {
	gen     int32
	joined  []string
	left    []string
	members int
	stable  time.Time // when Kafka (DescribeGroups, every 250 ms) first showed the group stable at it
}

// rebalance: a classic group rebalances three times (a first member, a second one that arrives while
// the first is slow to give its partitions up, the second that leaves). The events say the
// generation, the members that came and went and the duration like Kafka does, at their date, once.
func (r *offsRun) rebalance(t *testing.T) {
	b, c := r.b, r.c
	const group, topic = "reb-g", "reb-t"
	b.topic(topic, 6)
	b.produce(topic, 60, 6)
	// The stream tells a capture only when it was live at the capture before: a cluster collected
	// every 30 s needs two captures with a live stream (a rebalance in the first minute after the
	// start is deduced by the captures, which the scenario "restart" shows).
	offsCaptures(t, c, "dflt", 2, 3*time.Minute)
	w := b.watch(group)
	defer w.cancel()
	begin := time.Now()

	a := b.member(group, topic, "reb-a")
	defer a.close()
	var s1, s2, s3 offsSample
	waitFor(t, "a stable group of one", 60*time.Second, func() bool {
		var ok bool
		s1, ok = w.stableWith(begin, 1)
		return ok
	})
	idA, gen1 := a.meta()
	// The captures have seen the first generation and settled it, so that nothing masks what they see
	// of the second one while it lasts (a capture in the middle of it must deduce nothing).
	waitFor(t, "Koncierge to show the group with one member", 30*time.Second, func() bool {
		g, status := offsGroup(c, "main", group)
		return status == 200 && len(g.Group.Members) == 1
	})
	time.Sleep(5 * time.Second)

	a.delay.Store(int64(6 * time.Second))
	t2 := time.Now()
	bm := b.member(group, topic, "reb-b")
	defer bm.close()
	waitFor(t, "a stable group of two", 90*time.Second, func() bool {
		var ok bool
		s2, ok = w.stableWith(t2, 2)
		return ok
	})
	idB, gen2 := bm.meta()
	if _, g := a.meta(); g != gen2 || gen2 != gen1+1 {
		t.Fatalf("generations: first %d, then %d for B and %d for A", gen1, gen2, g)
	}
	prep2, stable2, ok := w.rebalancing(t2)
	if !ok {
		t.Fatalf("DescribeGroups never showed the second rebalance in progress")
	}
	real2 := stable2.Sub(prep2)

	a.delay.Store(0)
	t3 := time.Now()
	bm.close()
	waitFor(t, "a stable group of one again", 90*time.Second, func() bool {
		var ok bool
		s3, ok = w.stableWith(t3, 1)
		return ok
	})
	_, gen3 := a.meta()
	if gen3 != gen2+1 {
		t.Fatalf("generation after B left: %d, want %d", gen3, gen2+1)
	}
	t.Logf("fact: Kafka, group %s: generation %d (A %s), %d (A and B %s, DescribeGroups saw it rebalancing for %s), %d (B left)",
		group, gen1, idA, gen2, idB, real2.Round(100*time.Millisecond), gen3)
	want := []offsRebalance{
		{gen1, []string{idA}, nil, 1, s1.at},
		{gen2, []string{idB}, nil, 2, s2.at},
		{gen3, nil, []string{idB}, 1, s3.at},
	}

	for _, cl := range []struct {
		id   string
		wait time.Duration
	}{{"main", 60 * time.Second}, {"dflt", 150 * time.Second}} {
		var got []offsEvent
		waitDump(t, "the three rebalances in the journal of "+cl.id, cl.wait, func() bool {
			got = offsEvents(c, cl.id, group, "group_rebalanced")
			return len(got) >= 3
		}, offsDump(c, cl.id, group))
		if cl.id == "dflt" {
			time.Sleep(35 * time.Second) // a capture more: a second telling would be there
		} else {
			time.Sleep(6 * time.Second)
		}
		got = offsEvents(c, cl.id, group, "group_rebalanced")
		for _, e := range got {
			t.Logf("fact: %s: %s", cl.id, e)
		}
		if len(got) != len(want) {
			t.Errorf("%s: %d group_rebalanced events, want %d (one by generation)", cl.id, len(got), len(want))
		}
		for _, wr := range want {
			var ev []offsEvent
			for _, e := range got {
				if e.num("generation") == int64(wr.gen) {
					ev = append(ev, e)
				}
			}
			if len(ev) != 1 {
				t.Errorf("%s: generation %d is told %d times, want once", cl.id, wr.gen, len(ev))
				continue
			}
			e := ev[0]
			if !slices.Equal(sorted(e.strs("joined")), sorted(wr.joined)) || !slices.Equal(sorted(e.strs("left")), sorted(wr.left)) || int(e.num("members")) != wr.members {
				t.Errorf("%s: generation %d: joined %v left %v members %d, Kafka says joined %v left %v members %d",
					cl.id, wr.gen, e.strs("joined"), e.strs("left"), e.num("members"), wr.joined, wr.left, wr.members)
			}
			delta := time.UnixMilli(e.TsHi).Sub(wr.stable)
			t.Logf("fact: %s, generation %d: dated %s from what DescribeGroups first showed (ts_lo %d)", cl.id, wr.gen, delta.Round(10*time.Millisecond), e.TsLo)
			if delta.Abs() > 1250*time.Millisecond { // a second, and the poll of 250 ms
				t.Errorf("%s: generation %d is dated %s from the time Kafka shows it", cl.id, wr.gen, delta)
			}
			if e.TsLo != 0 {
				t.Errorf("%s: generation %d has ts_lo %d, want 0 (its date is exact)", cl.id, wr.gen, e.TsLo)
			}
		}
		// The duration of the slow one is a lower bound of what Kafka shows.
		for _, e := range got {
			if e.num("generation") != int64(gen2) {
				continue
			}
			d := time.Duration(e.num("duration_ms")) * time.Millisecond
			t.Logf("fact: %s, generation %d: duration %s, Kafka showed the group rebalancing for %s", cl.id, gen2, d, real2.Round(100*time.Millisecond))
			if d > real2+700*time.Millisecond {
				t.Errorf("%s: duration %s is more than what Kafka showed (%s)", cl.id, d, real2)
			}
			if cl.id == "main" && d < real2-4*time.Second {
				t.Errorf("%s: duration %s is far under what Kafka showed (%s)", cl.id, d, real2)
			}
		}
		// None of what the captures deduce for the same changes.
		other := offsEvents(c, cl.id, group, "group_state_changed", "group_members_changed")
		for _, e := range other {
			t.Logf("fact: %s, also in the journal of the group: %s", cl.id, e)
		}
		if len(other) > 0 {
			t.Errorf("%s: %d group_state_changed or group_members_changed events for the group whose rebalances the stream tells", cl.id, len(other))
		}
	}
	// The group as Koncierge shows it ends like Kafka's.
	if g, status := offsGroup(c, "main", group); status != 200 || g.Group.State != "Stable" || len(g.Group.Members) != 1 || g.Group.Members[0].ID != idA {
		t.Errorf("the group at the end: %d %+v, want Stable with %s", status, g, idA)
	}
}

func sorted(s []string) []string {
	out := slices.Clone(s)
	slices.Sort(out)
	return out
}

// --- criterion 6: the commits -------------------------------------------------------------

// commits: 500 commits of a consumer, one by record, are counted 500, and the last one of each
// partition is the offset that Kafka holds, at its time.
func (r *offsRun) commits(t *testing.T) {
	b, c := r.b, r.c
	const group, topic, n = "cm-g", "cm-t", 500
	b.topic(topic, 3)
	b.produce(topic, 600, 3)
	cl, err := kgo.NewClient(kgo.SeedBrokers(offsPlain...), kgo.ClientID("cm-c"), kgo.ConsumerGroup(group), kgo.ConsumeTopics(topic), kgo.DisableAutoCommit())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	lastAt := map[int32]time.Time{}
	var first, last time.Time
	done := 0
	for done < n {
		fetches := cl.PollFetches(ctx)
		if err := fetches.Err0(); err != nil {
			t.Fatalf("poll: %v", err)
		}
		fetches.EachRecord(func(rec *kgo.Record) {
			if done >= n {
				return
			}
			if first.IsZero() {
				first = time.Now()
			}
			if err := cl.CommitRecords(ctx, rec); err != nil {
				t.Fatalf("commit %d: %v", done, err)
			}
			last = time.Now()
			lastAt[rec.Partition] = last
			done++
		})
	}
	cl.Close() // leaves the group; the auto commit is off, so nothing more is committed
	t.Logf("fact: %d commits of one record each in %s", n, last.Sub(first).Round(10*time.Millisecond))
	held := b.committed(group)[topic]

	for _, id := range []string{"main", "dflt"} {
		var gc collector.GroupCommits
		waitFor(t, "the commits of "+id, 30*time.Second, func() bool {
			gc, _ = offsCommits(c, id, group, 100)
			return gc.CommitsTotal >= n
		})
		time.Sleep(4 * time.Second) // a commit counted twice would be there
		gc, _ = offsCommits(c, id, group, 100)
		var sum uint32
		for _, m := range gc.PerMinute {
			sum += m
		}
		t.Logf("fact: %s, %d commits counted (per minute %v), last commit %s from the last of the test, source %s", id, gc.CommitsTotal, gc.PerMinute,
			time.UnixMilli(gc.LastCommit).Sub(last).Round(10*time.Millisecond), gc.Source)
		if gc.Source != collector.CommitsFromStream || gc.Stream != "live" {
			t.Errorf("%s: commits come from %q (stream %q)", id, gc.Source, gc.Stream)
		}
		if gc.CommitsTotal != n || int(sum) != n {
			t.Errorf("%s: %d commits counted, %d in the minutes, want %d", id, gc.CommitsTotal, sum, n)
		}
		if d := time.UnixMilli(gc.LastCommit).Sub(last).Abs(); d > time.Second {
			t.Errorf("%s: last commit %s from the last of the test", id, d)
		}
		if gc.PartitionsTotal != 3 || len(gc.Partitions) != 3 {
			t.Errorf("%s: %d partitions with a commit, want 3", id, gc.PartitionsTotal)
		}
		for _, p := range gc.Partitions {
			if p.Topic != topic || p.Offset != held[p.Partition] {
				t.Errorf("%s: partition %d: offset %d, Kafka holds %d", id, p.Partition, p.Offset, held[p.Partition])
			}
			if d := time.UnixMilli(p.At).Sub(lastAt[p.Partition]).Abs(); d > time.Second {
				t.Errorf("%s: partition %d: commit dated %s from the last of the test", id, p.Partition, d)
			}
		}
	}
}

// --- criterion 6: the consumer protocol of KIP-848 -------------------------------------

// kip848: a group of the new protocol is not told by the stream (its metadata are other records):
// it stays deduced, and nothing is made up. What Koncierge shows is logged.
func (r *offsRun) kip848(t *testing.T) {
	if !strings.Contains(r.b.image, ":4.") {
		t.Skip("the consumer protocol of KIP-848 is in Kafka 4")
	}
	b, c := r.b, r.c
	const group, topic = "k848-g", "k848-t"
	b.topic(topic, 3)
	b.produce(topic, 30, 3)
	// The consoles commit every second whatever they read: they must not outlive the scenario.
	defer exec.Command("docker", "rm", "-f", "kc-offsets-c-k848-a", "kc-offsets-c-k848-b").Run()
	consumer := func(name string) {
		out, err := exec.Command("docker", "run", "-d", "--pull", "never", "--name", "kc-offsets-c-"+name, "--network", "kc-offsets_default", "-e", "KAFKA_HEAP_OPTS=-Xmx128m",
			b.image, "/opt/kafka/bin/kafka-console-consumer.sh", "--bootstrap-server", "kc-offsets-n1:9092", "--topic", topic, "--group", group, "--from-beginning",
			"--consumer-property", "group.protocol=consumer", "--consumer-property", "client.id="+name, "--consumer-property", "auto.commit.interval.ms=1000").CombinedOutput()
		if err != nil {
			t.Fatalf("consumer %s: %v\n%s", name, err, out)
		}
	}
	shown := func(members int) bool {
		g, status := offsGroup(c, "main", group)
		return status == 200 && len(g.Group.Members) == members
	}
	// What Kafka and the consumers say, when Koncierge does not show what is expected.
	dump := func() {
		offsDump(c, "main", group)()
		out, _ := exec.Command("docker", "ps", "-a", "--filter", "name=^kc-offsets-c", "--format", "{{.Names}} {{.Status}}").CombinedOutput()
		t.Logf("dump: containers of the consumers:\n%s", out)
		for _, name := range []string{"kc-offsets-c-k848-a", "kc-offsets-c-k848-b"} {
			out, _ := exec.Command("docker", "logs", "--tail", "8", name).CombinedOutput()
			t.Logf("dump: docker logs %s:\n%s", name, out)
		}
		gs, err := b.adm.DescribeGroups(context.Background(), group)
		t.Logf("dump: DescribeGroups %s: %+v %v", group, gs[group], err)
	}
	begin := time.Now()
	consumer("k848-a")
	waitDump(t, "Koncierge to show the group with one member", 90*time.Second, func() bool { return shown(1) }, dump)
	g, _ := offsGroup(c, "main", group)
	t.Logf("fact: KIP-848, Koncierge shows the group as type %q, state %s, %d member", g.Group.Type, g.Group.State, len(g.Group.Members))
	if g.Group.Type != "consumer" {
		t.Errorf("the type of the group is %q, want consumer", g.Group.Type)
	}
	consumer("k848-b")
	waitDump(t, "Koncierge to show the group with two members", 90*time.Second, func() bool { return shown(2) }, dump)
	b.produce(topic, 30, 3) // both consume, and commit
	time.Sleep(4 * time.Second)
	if out, err := exec.Command("docker", "stop", "-t", "5", "kc-offsets-c-k848-b").CombinedOutput(); err != nil {
		t.Fatalf("stop: %v\n%s", err, out)
	}
	waitDump(t, "Koncierge to show the group with one member again", 90*time.Second, func() bool { return shown(1) }, dump)
	time.Sleep(6 * time.Second) // the last commits, and the captures

	for _, id := range []string{"main", "dflt"} {
		if id == "dflt" {
			time.Sleep(35 * time.Second)
		}
		for _, e := range offsEvents(c, id, group, "group_created", "group_state_changed", "group_members_changed", "group_rebalanced") {
			t.Logf("fact: KIP-848, %s: %s", id, e)
		}
		if told := offsEvents(c, id, group, "group_rebalanced"); len(told) > 0 {
			t.Errorf("%s: %d group_rebalanced events for a group of the consumer protocol, whose rebalances the stream does not read", id, len(told))
		}
	}
	if changes := offsEvents(c, "main", group, "group_members_changed"); len(changes) < 2 {
		t.Errorf("main: %d group_members_changed events for a member that came and one that went, want 2 (deduced by the captures)", len(changes))
	}
	st := offsStream(c, "main")
	t.Logf("fact: KIP-848, the stream: unknown keys %v, %d records read, %d commits", st.UnknownKeys, st.Records, st.Commits)

	// The commits are the same records as the classic ones: the stream holds them.
	held := b.committed(group)[topic]
	var gc collector.GroupCommits
	waitFor(t, "the commits of the group in the stream", 30*time.Second, func() bool {
		gc, _ = offsCommits(c, "main", group, 100)
		if gc.Source != collector.CommitsFromStream || len(gc.Partitions) != len(held) {
			return false
		}
		for _, p := range gc.Partitions {
			if p.Offset != held[p.Partition] {
				return false
			}
		}
		return true
	})
	t.Logf("fact: KIP-848, commits: source %s, %d commits counted, %d partitions, offsets as Kafka holds them (%v), since the start of the scenario %s",
		gc.Source, gc.CommitsTotal, gc.PartitionsTotal, held, time.UnixMilli(gc.LastCommit).Sub(begin).Round(time.Second))
}

// --- criterion 6: Koncierge restarted while the group lives ----------------------------------

// restart: Koncierge is killed, a rebalance happens while it is down, it is started again on its data,
// and a rebalance happens after. What it told before is not told again; the rebalance of the
// downtime is not lost (the captures deduce it, the stream starts at the end of the topic); the
// first rebalance after the resumption is told.
func (r *offsRun) restart(t *testing.T) {
	b := r.b
	const group, topic = "rs-g", "rs-t"
	b.topic(topic, 4)
	b.produce(topic, 40, 4)
	s := offsKoncierge(t, offsCluster("main", offsPlain, offsFast, ""))
	c := s.client()
	waitFor(t, "the first reading", 90*time.Second, func() bool { return offsStream(c, "main").State == "live" })
	// Two captures with a live stream, so that it covers the next ones (see the scenario rebalance).
	offsCaptures(t, c, "main", 3, time.Minute)
	w := b.watch(group)
	defer w.cancel()
	begin := time.Now()

	a := b.member(group, topic, "rs-a")
	defer a.close()
	waitFor(t, "a stable group of one", 60*time.Second, func() bool { _, ok := w.stableWith(begin, 1); return ok })
	_, gen1 := a.meta()
	// Koncierge has seen the group with its first member before the second arrives.
	waitDump(t, "Koncierge to show the group with one member", 30*time.Second, func() bool {
		g, status := offsGroup(c, "main", group)
		return status == 200 && len(g.Group.Members) == 1
	}, offsDump(c, "main", group))
	t2 := time.Now()
	bm := b.member(group, topic, "rs-b")
	defer bm.close()
	waitFor(t, "a stable group of two", 60*time.Second, func() bool { _, ok := w.stableWith(t2, 2); return ok })
	idB, gen2 := bm.meta()
	waitDump(t, "the two rebalances in the journal", 30*time.Second, func() bool {
		return len(offsEvents(c, "main", group, "group_rebalanced")) >= 2
	}, offsDump(c, "main", group))

	// The crash, and a third member that arrives while Koncierge is down.
	s.cmd.Process.Kill()
	s.cmd.Wait()
	down := time.Now()
	t3 := time.Now()
	cm := b.member(group, topic, "rs-c")
	defer cm.close()
	waitFor(t, "a stable group of three", 60*time.Second, func() bool { _, ok := w.stableWith(t3, 3); return ok })
	idC, gen3 := cm.meta()
	time.Sleep(5 * time.Second)

	s2 := launch(t, s.path, s.addr, s.dataDir)
	c2 := s2.client()
	up := time.Now()
	waitFor(t, "the stream to be live again", 90*time.Second, func() bool { return offsStream(c2, "main").State == "live" })
	// Two captures: the seed of the group stands.
	var at int64
	waitFor(t, "two captures after the restart", 60*time.Second, func() bool {
		var sum struct {
			At int64 `json:"at"`
		}
		c2.get("/api/v1/clusters/main/summary", &sum)
		if at == 0 && sum.At > up.UnixMilli() {
			at = sum.At
		}
		return at != 0 && sum.At > at
	})

	// The first rebalance after the resumption.
	t4 := time.Now()
	bm.close()
	waitFor(t, "a stable group of two again", 60*time.Second, func() bool { _, ok := w.stableWith(t4, 2); return ok })
	_, gen4 := cm.meta()
	t.Logf("fact: Kafka, group %s: generation %d (A), %d (A and B), %d (C came while Koncierge was down for %s), %d (B left after the restart)",
		group, gen1, gen2, gen3, up.Sub(down).Round(time.Second), gen4)
	waitFor(t, "the rebalance after the restart in the journal", 60*time.Second, func() bool {
		for _, e := range offsEvents(c2, "main", group, "group_rebalanced") {
			if e.num("generation") == int64(gen4) {
				return true
			}
		}
		return false
	})
	time.Sleep(6 * time.Second)

	all := offsEvents(c2, "main", group, "group_created", "group_state_changed", "group_members_changed", "group_rebalanced")
	for _, e := range all {
		t.Logf("fact: restart: %s", e)
	}
	told := map[int64]int{}
	for _, e := range all {
		if e.Type == "group_rebalanced" {
			told[e.num("generation")]++
		}
	}
	for _, gen := range []int32{gen1, gen2, gen4} {
		if told[int64(gen)] != 1 {
			t.Errorf("generation %d is told %d times, want once", gen, told[int64(gen)])
		}
	}
	if told[int64(gen3)] > 1 {
		t.Errorf("the generation %d, of the downtime, is told %d times", gen3, told[int64(gen3)])
	}
	// The member that came during the downtime is told once, by one way or the other.
	count := 0
	for _, e := range all {
		if slices.Contains(e.strs("joined"), idC) {
			count++
			t.Logf("fact: restart, C (who came during the downtime) is told by a %s dated %d (ts_lo %d)", e.Type, e.TsHi, e.TsLo)
		}
	}
	if count != 1 {
		t.Errorf("the member that came while Koncierge was down is told %d times, want once", count)
	}
	// And B, who left after.
	count = 0
	for _, e := range all {
		if slices.Contains(e.strs("left"), idB) {
			count++
		}
	}
	if count != 1 {
		t.Errorf("the member that left after the restart is told %d times, want once", count)
	}
	for _, e := range all {
		if e.Type == "group_rebalanced" && e.num("generation") == int64(gen4) {
			t.Logf("fact: restart, the first rebalance after the resumption is told: generation %d, baseline %v, previous generation %v", gen4, e.Details["baseline"], e.Details["previous_generation"])
		}
	}
}

// --- criterion 7: the controller ----------------------------------------------------------

// controller: a topic created, a configuration changed and a broker stopped. The two first come out
// of the captures, at the time of the capture; the departure of a broker is dated by the last
// fetch that the quorum of the controllers knows of it. The quorum keeps an observer for five
// minutes after its last fetch, a voter for ever.
func (r *offsRun) controller(t *testing.T) {
	b := r.b
	s := offsKoncierge(t, offsCluster("main", offsPlain, offsFast, ""), offsCluster("dflt", offsPlain, offsDefaults, ""))
	c := s.client()
	for _, id := range []string{"main", "dflt"} {
		waitFor(t, "the first reading of "+id, 90*time.Second, func() bool { return captureAt(c, id) != 0 })
	}
	q, err := b.quorum()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("fact: the quorum: leader %d, voters %v, observers %v", q.Leader, keys(q.Voters), keys(q.Observers))
	if len(q.Voters) != 3 || len(q.Observers) != 1 {
		t.Fatalf("the quorum has %d voters and %d observers, want 3 and 1", len(q.Voters), len(q.Observers))
	}
	voter := int32(0)
	for _, id := range keys(q.Voters) {
		if id != q.Leader {
			voter = id
		}
	}
	const observer = int32(4)

	// A creation and a change of configuration are not told by anything but the captures.
	before := time.Now()
	b.topic("ctl-t", 3)
	created := time.Now()
	waitFor(t, "ctl-t in the journal", 90*time.Second, func() bool {
		return len(offsEvents(c, "dflt", "ctl-t", "topic_created")) > 0 && len(offsEvents(c, "main", "ctl-t", "topic_created")) > 0
	})
	changeAt := time.Now()
	retention := "86400000"
	if _, err := b.adm.AlterTopicConfigs(context.Background(), []kadm.AlterConfig{{Op: kadm.SetConfig, Name: "retention.ms", Value: &retention}}, "ctl-t"); err != nil {
		t.Fatal(err)
	}
	// The change is done when every broker shows it: Kafka 3.9 answers AlterConfigs before each broker
	// has applied the metadata log (a broker gave the old value 118 ms after the answer), and Koncierge
	// dates what Kafka shows.
	waitFor(t, "every broker to show the new retention of ctl-t", 30*time.Second, func() bool {
		for id := int32(1); id <= 4; id++ {
			req := kmsg.NewPtrDescribeConfigsRequest()
			res := kmsg.NewDescribeConfigsRequestResource()
			res.ResourceType, res.ResourceName, res.ConfigNames = kmsg.ConfigResourceTypeTopic, "ctl-t", []string{"retention.ms"}
			req.Resources = append(req.Resources, res)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			resp, err := req.RequestWith(ctx, b.prod.Broker(int(id)))
			cancel()
			if err != nil || len(resp.Resources) != 1 || len(resp.Resources[0].Configs) != 1 ||
				resp.Resources[0].Configs[0].Value == nil || *resp.Resources[0].Configs[0].Value != retention {
				return false
			}
		}
		return true
	})
	changed := time.Now()
	waitFor(t, "the configuration of ctl-t in the journal", 90*time.Second, func() bool {
		return len(offsEvents(c, "dflt", "ctl-t", "topic_config_changed")) > 0 && len(offsEvents(c, "main", "ctl-t", "topic_config_changed")) > 0
	})
	for _, id := range []string{"main", "dflt"} {
		for _, typ := range []string{"topic_created", "topic_config_changed"} {
			e := offsEvents(c, id, "ctl-t", typ)[0]
			act, done := before, created
			if typ == "topic_config_changed" {
				act, done = changeAt, changed
			}
			t.Logf("fact: %s, %s: dated %s after the end of the action, the window of the capture is %s (ts_lo %s, ts_hi %s)", id, typ,
				time.UnixMilli(e.TsHi).Sub(done).Round(100*time.Millisecond), time.Duration(e.TsHi-e.TsLo)*time.Millisecond,
				time.UnixMilli(e.TsLo).Format("15:04:05.000"), time.UnixMilli(e.TsHi).Format("15:04:05.000"))
			if e.TsLo > done.UnixMilli() || e.TsHi < act.UnixMilli() {
				t.Errorf("%s, %s: ]%d, %d] does not hold the time of the action [%d, %d]", id, typ, e.TsLo, e.TsHi, act.UnixMilli(), done.UnixMilli())
			}
		}
	}
	t.Logf("fact: topic creation and configuration change are not read from the controller: they come out of the captures, dated by the capture that sees them (the window ]ts_lo, ts_hi] holds the action)")

	// The quorum, polled while the brokers stop.
	type seen struct {
		at    time.Time
		epoch int32 // the leader epoch of the quorum when it answered
		fetch int64
		in    bool
	}
	var mu sync.Mutex
	var obsSeen, votSeen []seen
	ctx, stopPoll := context.WithCancel(context.Background())
	defer stopPoll()
	go func() {
		for tick := time.NewTicker(2 * time.Second); ; <-tick.C {
			if ctx.Err() != nil {
				return
			}
			if q, err := b.quorum(); err == nil {
				now := time.Now()
				mu.Lock()
				f, in := q.Observers[observer]
				obsSeen = append(obsSeen, seen{now, q.Epoch, f, in})
				f, in = q.Voters[voter]
				votSeen = append(votSeen, seen{now, q.Epoch, f, in})
				mu.Unlock()
			}
		}
	}()

	// Stops are timed on the captures of dflt, so that the last capture that lists the broker comes
	// before it: the departure is then dated by the last fetch.
	nextCapture := func() {
		prev := captureAt(c, "dflt")
		for captureAt(c, "dflt") == prev {
			time.Sleep(300 * time.Millisecond)
		}
		time.Sleep(3 * time.Second)
	}
	nextCapture()
	killBegin := time.Now()
	// The leader of the quorum keeps the last fetch of each replica in its memory only: after an
	// election the new leader knows nothing of what the old one saw (an observer dropped after 2 min
	// 32 instead of 5 min, a voter at fetch 0). The measures below are the ones of the epoch the kill
	// began in; a reading of another epoch says nothing of them.
	mu.Lock()
	killEpoch := q.Epoch
	if n := len(obsSeen); n > 0 {
		killEpoch = obsSeen[n-1].epoch
	}
	mu.Unlock()
	shifted := func() (seen, bool) { // the first reading of another epoch since the kill began
		mu.Lock()
		defer mu.Unlock()
		for _, s := range obsSeen {
			if s.at.After(killBegin) && s.epoch != killEpoch {
				return s, true
			}
		}
		return seen{}, false
	}
	skipElected := func(what string) {
		s, _ := shifted()
		t.Skipf("the quorum of the controllers was elected again %s after the kill (leader epoch %d, then %d): the leader that answers no longer knows the fetches of the old one, so %s cannot be measured on this run (T16.69)",
			s.at.Sub(killBegin).Round(time.Second), killEpoch, s.epoch, what)
	}
	if out, err := exec.Command("docker", "kill", "kc-offsets-n4").CombinedOutput(); err != nil {
		t.Fatalf("kill: %v\n%s", err, out)
	}
	killEnd := time.Now()
	nextCapture()
	stopBegin := time.Now()
	if out, err := exec.Command("docker", "stop", "-t", "30", fmt.Sprintf("kc-offsets-n%d", voter)).CombinedOutput(); err != nil {
		t.Fatalf("stop: %v\n%s", err, out)
	}
	stopEnd := time.Now()

	frozen := func(list []seen, after time.Time) int64 { // the last fetch the quorum reports well after the stop
		mu.Lock()
		defer mu.Unlock()
		for i := len(list) - 1; i >= 0; i-- {
			if list[i].in && list[i].at.After(after) && list[i].epoch == killEpoch {
				return list[i].fetch
			}
		}
		return 0
	}
	waitFor(t, "the departures in the journal", 120*time.Second, func() bool {
		return len(offsEvents(c, "main", "4", "broker_left")) > 0 && len(offsEvents(c, "dflt", "4", "broker_left")) > 0 &&
			len(offsEvents(c, "main", fmt.Sprint(voter), "broker_left")) > 0 && len(offsEvents(c, "dflt", fmt.Sprint(voter), "broker_left")) > 0
	})
	time.Sleep(time.Until(stopEnd.Add(12 * time.Second))) // the quorum has been polled well after the stops
	obsFetch := frozen(obsSeen, killEnd.Add(10*time.Second))
	votFetch := frozen(votSeen, stopEnd.Add(10*time.Second))
	// When the quorum was elected again, what it reports of the fetches is no longer a measure: only the
	// checks that compare the product to it are left out (the events of the journal are still checked),
	// and the run is skipped once all the others have been played.
	_, elected := shifted()
	for _, d := range []struct {
		node         int32
		kind         string
		fetch        int64
		begin, end   time.Time
		gracefulStop bool
	}{{observer, "observer, killed", obsFetch, killBegin, killEnd, false}, {voter, "voter, stopped", votFetch, stopBegin, stopEnd, true}} {
		if !elected {
			t.Logf("fact: node %d (%s): the quorum reports its last fetch %s before the command began and %s before it ended", d.node, d.kind,
				d.begin.Sub(time.UnixMilli(d.fetch)).Round(10*time.Millisecond), d.end.Sub(time.UnixMilli(d.fetch)).Round(10*time.Millisecond))
			if d.fetch == 0 || time.UnixMilli(d.fetch).After(d.end.Add(500*time.Millisecond)) || d.begin.Sub(time.UnixMilli(d.fetch)) > 5*time.Second {
				t.Errorf("node %d: last fetch %d is not around the stop [%d, %d]", d.node, d.fetch, d.begin.UnixMilli(), d.end.UnixMilli())
			}
		}
		for _, id := range []string{"main", "dflt"} {
			e := offsEvents(c, id, fmt.Sprint(d.node), "broker_left")[0]
			t.Logf("fact: %s, broker_left of node %d: %s", id, d.node, e)
			// A broker that is killed stops fetching at once: the capture that sees it gone reads its last
			// fetch. One that is stopped by the book leaves the cluster (it is unregistered) a moment
			// before its process ends, and the capture may read its last fetch of that moment.
			got := e.num("last_fetch")
			if late := d.fetch - got; !elected && (late < 0 || late > 0 && !d.gracefulStop || late > 3000) {
				t.Errorf("%s, node %d: last_fetch %d in the details, the quorum says %d", id, d.node, got, d.fetch)
			}
			fromStop := time.UnixMilli(e.TsHi).Sub(d.begin)
			t.Logf("fact: %s, node %d (%s): the event is dated %s from the beginning of the command, ts_lo %d (%s)", id, d.node, d.kind, fromStop.Round(10*time.Millisecond), e.TsLo,
				map[bool]string{true: "exact: the date of the last fetch", false: "the dates of the two captures"}[e.TsHi == got])
			if id == "dflt" && e.TsHi != got {
				t.Errorf("dflt, node %d: dated %d, want the last fetch %d (no capture listed the broker after it)", d.node, e.TsHi, got)
			}
		}
	}

	// The observer is listed for five minutes after its last fetch; the voter is never dropped.
	waitFor(t, "the observer to leave the quorum, in the epoch of the kill", 7*time.Minute, func() bool {
		if _, moved := shifted(); moved {
			return true // checked below: this wait cannot tell any more
		}
		mu.Lock()
		defer mu.Unlock()
		return len(obsSeen) > 0 && !obsSeen[len(obsSeen)-1].in
	})
	if e := offsEvents(c, "main", "4", "broker_left"); len(e) != 1 {
		t.Errorf("main: %d broker_left events for the observer, want 1", len(e))
	}
	if elected {
		skipElected(fmt.Sprintf("the last fetch of the observer %d and of the voter %d as the quorum reports them, how long the observer stays listed and whether the voter stays listed with its last fetch", observer, voter))
	}
	mu.Lock()
	var gone time.Time
	for i := len(obsSeen) - 1; i >= 0 && !obsSeen[i].in; i-- {
		gone = obsSeen[i].at
	}
	votStill := votSeen[len(votSeen)-1]
	mu.Unlock()
	listed := gone.Sub(time.UnixMilli(obsFetch))
	t.Logf("fact: the observer is listed by DescribeQuorum until %s after its last fetch (about 300 s), the voter %d is still listed %s after its last fetch (in the quorum: %v, last fetch %d)",
		listed.Round(time.Second), voter, votStill.at.Sub(time.UnixMilli(votFetch)).Round(time.Second), votStill.in, votStill.fetch)
	if listed < 280*time.Second || listed > 340*time.Second {
		t.Errorf("the observer was listed for %s after its last fetch, want about 300 s", listed)
	}
	if !votStill.in || votStill.fetch != votFetch {
		t.Errorf("the voter %d: in the quorum %v, last fetch %d (was %d)", voter, votStill.in, votStill.fetch, votFetch)
	}
}

func keys(m map[int32]int64) []int32 {
	out := make([]int32, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// offsCaptures waits for n captures of a cluster from now.
func offsCaptures(t *testing.T, c *client, cluster string, n int, timeout time.Duration) {
	t.Helper()
	last, seen := captureAt(c, cluster), 0
	waitFor(t, fmt.Sprintf("%d captures of %s", n, cluster), timeout, func() bool {
		if at := captureAt(c, cluster); at != last {
			last = at
			seen++
		}
		return seen >= n
	})
}

// captureAt is the date (ms) of the last capture of a cluster, 0 before the first.
func captureAt(c *client, cluster string) int64 {
	var sum struct {
		At int64 `json:"at"`
	}
	if c.get("/api/v1/clusters/"+cluster+"/summary", &sum) != 200 {
		return 0
	}
	return sum.At
}

// --- criterion 6: the cost of reading every commit ----------------------------------------------

// commitLoad commits `parts` partitions for groups in turn, from several workers, at about `rate`
// commits a second, for d. It gives the commits that Kafka took and the ones it refused.
func (b *offsBench) commitLoad(tag, topic string, parts, groups, workers, rate int, d time.Duration) (ok, failed int64) {
	var okN, failN atomic.Int64
	period := time.Duration(float64(time.Second) * float64(workers*parts) / float64(rate))
	var wg sync.WaitGroup
	deadline := time.Now().Add(d)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			next := time.Now()
			for i := int64(1); time.Now().Before(deadline); i++ {
				g := fmt.Sprintf("cpu-%s-g%02d", tag, (int(i)*workers+w)%groups)
				if err := b.commitAdmin(g, topic, parts, i); err != nil {
					failN.Add(int64(parts))
				} else {
					okN.Add(int64(parts))
				}
				if next = next.Add(period); time.Until(next) > 0 {
					time.Sleep(time.Until(next))
				} else {
					next = time.Now()
				}
			}
		}()
	}
	wg.Wait()
	return okN.Load(), failN.Load()
}

// cpu: the process of Koncierge, reading a stream of commits of about 4,000 a second for two
// minutes, uses a mean CPU that is written down (the figure at a large estate is for the heavy
// pass). The commits read are the commits written, to the unit.
func (r *offsRun) cpu(t *testing.T) {
	b := r.b
	const topic, parts, groups, workers, rate = "cpu-t", 50, 20, 8, 4000
	b.topic(topic, parts)

	run := func(tag, collect string, window time.Duration) (cpuLoad, cpuIdle time.Duration, wrote, failed, read int64) {
		s := offsKoncierge(t, offsCluster("main", offsPlain, collect, ""))
		defer func() { s.cmd.Process.Kill(); s.cmd.Wait() }()
		c := s.client()
		waitFor(t, "the first reading", 90*time.Second, func() bool { return captureAt(c, "main") != 0 })
		if collect != offsFastNoStream {
			offsLive(t, c, "main")
		}
		pid := s.cmd.Process.Pid
		time.Sleep(20 * time.Second) // starts, caches, first captures
		c0, err := procCPU(pid)
		if err != nil {
			t.Skipf("no /proc: %v", err)
		}
		time.Sleep(30 * time.Second)
		c1, _ := procCPU(pid)
		cpuIdle = c1 - c0

		before := offsStream(c, "main").Commits
		began := time.Now()
		c2, _ := procCPU(pid)
		// The lag of the stream, every 10 s of the load.
		var lags []string
		stopLag := make(chan struct{})
		lagDone := make(chan struct{})
		go func() {
			defer close(lagDone)
			for tick := time.NewTicker(10 * time.Second); ; {
				select {
				case <-stopLag:
					return
				case <-tick.C:
					st := offsStream(c, "main")
					lags = append(lags, fmt.Sprintf("%d", st.Lag))
				}
			}
		}()
		ok, failed := b.commitLoad(tag, topic, parts, groups, workers, rate, window)
		close(stopLag)
		<-lagDone
		took := time.Since(began)
		c3, _ := procCPU(pid)
		cpuLoad = c3 - c2
		t.Logf("fact: %s: %d commits written in %s (%.0f a second), %d refused by Kafka", tag, ok, took.Round(time.Second), float64(ok)/took.Seconds(), failed)
		if collect != offsFastNoStream {
			t.Logf("fact: %s: the records waiting in the topic, as the stream sees them, every 10 s of the load: %s", tag, strings.Join(lags, " "))
			// Let the stream catch up.
			var last uint64
			waitDump(t, "the stream to catch up", 120*time.Second, func() bool {
				st := offsStream(c, "main")
				done := st.Lag == 0 && st.Commits == last && st.Commits > before
				last = st.Commits
				if !done {
					time.Sleep(2 * time.Second)
				}
				return done
			}, func() {
				st := offsStream(c, "main")
				t.Logf("dump: %d commits written, %d before the load, stream: state %s, lag %d, commits %d, records %d, error %q", ok, before, st.State, st.Lag, st.Commits, st.Records, st.Error)
			})
			read = int64(offsStream(c, "main").Commits - before)
		}
		rss, peak := procMemory(pid)
		window = took
		t.Logf("fact: %s: CPU of Koncierge %.1f%% of a core over the %s of the load (%.1f%% when idle over 30 s), memory %d MiB (peak %d MiB)",
			tag, 100*cpuLoad.Seconds()/window.Seconds(), window.Round(time.Second), 100*cpuIdle.Seconds()/30, rss, peak)
		return cpuLoad, cpuIdle, ok, failed, read
	}

	load, idle, wrote, failed, read := run("stream", offsFast, 120*time.Second)
	if wrote < 100_000 {
		t.Errorf("only %d commits written in two minutes: the load is not what is announced", wrote)
	}
	t.Logf("fact: the stream read %d commits for the %d written (%d more or less)", read, wrote, read-wrote)
	if read < wrote || read > wrote+failed { // a request that failed may have been written all the same
		t.Errorf("the stream read %d commits, %d were written and %d failed", read, wrote, failed)
	}
	// The same load without the stream: what the captures alone cost.
	loadNo, _, _, _, _ := run("nostream", offsFastNoStream, 45*time.Second)
	t.Logf("fact: CPU of Koncierge at about %d commits a second: %.1f%% of a core with the stream (%.1f%% idle), %.1f%% without it (the captures alone, over 45 s)",
		rate, 100*load.Seconds()/120, 100*idle.Seconds()/30, 100*loadNo.Seconds()/45)
}

// --- the v15, C3: Koncierge stopped during an incident -------------------------------------------

// downtimeMember is a consumer of a classic group that commits what it read, a record at a time.
type downtimeMember struct {
	cl   *kgo.Client
	stop context.CancelFunc
}

func (b *offsBench) committingMember(group, topic, client string) *downtimeMember {
	b.t.Helper()
	cl, err := kgo.NewClient(kgo.SeedBrokers(offsPlain...), kgo.ClientID(client), kgo.ConsumerGroup(group), kgo.ConsumeTopics(topic),
		kgo.Balancers(kgo.RangeBalancer()), kgo.DisableAutoCommit(), kgo.HeartbeatInterval(time.Second), kgo.FetchMaxWait(250*time.Millisecond),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()))
	if err != nil {
		b.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	m := &downtimeMember{cl: cl, stop: cancel}
	go func() {
		for ctx.Err() == nil {
			f := cl.PollFetches(ctx)
			if f.IsClientClosed() {
				return
			}
			f.EachRecord(func(r *kgo.Record) { cl.CommitRecords(ctx, r) })
		}
	}()
	b.t.Cleanup(m.close)
	return m
}

func (m *downtimeMember) close() {
	m.stop()
	m.cl.Close()
}

// TestKonciergeStoppedDuringAnIncident (recette/pass-offsets.sh downtime): Koncierge is killed; while
// it is down a group stops (its member leaves, the production goes on), a broker stops, a topic is
// created and another changed; it is started again on its data. What it finds is checked against the
// oracles (the time of each gesture, Kafka itself), and what it does not find is written down:
//   - the problems: broker_lost of the broker and stopped_with_lag of the group, as soon as it reads;
//   - the events of the downtime: each one brackets its gesture (ts_lo before it, ts_hi after it), the
//     bounds being the last capture before the stop and the first after the resumption (told, with their width);
//   - the lag of the group is the one Kafka computes (end offsets minus its commits);
//   - what the views and the journal declare of the stop itself: a collection_gap between the last capture
//     before and the first after, and the buckets of the timeline that say "unknown" over the stop (C4: it
//     was declared nowhere before; the first run of this test, on 4.4.0, found 0 s of the 61 s unknown and
//     no event).
func TestKonciergeStoppedDuringAnIncident(t *testing.T) {
	b := offsUp(t)
	ver := metaVersion(b.image)
	fact := func(format string, args ...any) { t.Logf("fact: %s downtime: %s", ver, fmt.Sprintf(format, args...)) }
	const group, topic, other = "dt-g", "dt-t", "dt-new"
	b.topic(topic, 3)
	b.produce(topic, 60, 3)

	// The group commits before Koncierge starts: the internal topic exists once a group has committed.
	m := b.committingMember(group, topic, "dt-a")
	var prodStop atomic.Bool
	prodDone := make(chan struct{})
	go func() { // the production goes on
		defer close(prodDone)
		for i := 0; !prodStop.Load(); i++ {
			rec := &kgo.Record{Topic: topic, Partition: int32(i % 3), Value: []byte("live")}
			b.prod.ProduceSync(context.Background(), rec)
			time.Sleep(100 * time.Millisecond)
		}
	}()
	t.Cleanup(func() { prodStop.Store(true) })
	waitFor(t, "the group to have committed", 60*time.Second, func() bool {
		rs, err := b.adm.FetchOffsets(context.Background(), group)
		n := 0
		if err == nil {
			rs.Each(func(o kadm.OffsetResponse) {
				if o.Err == nil && o.Topic == topic && o.At > 0 {
					n++
				}
			})
		}
		return n == 3
	})

	s := offsKoncierge(t, offsCluster("main", offsPlain, offsFast, ""))
	c := s.client()
	waitFor(t, "the first reading", 90*time.Second, func() bool { return offsStream(c, "main").State == "live" })
	offsCaptures(t, c, "main", 3, time.Minute)
	waitFor(t, "Koncierge to show the group stable", 60*time.Second, func() bool {
		g, status := offsGroup(c, "main", group)
		return status == 200 && g.Group.State == "Stable"
	})
	offsCaptures(t, c, "main", 2, time.Minute)
	lastBefore := captureAt(c, "main")
	if p := issueKinds(c, "main"); hasKind(p, "broker_lost") || hasKind(p, "stopped_with_lag") {
		t.Fatalf("problems before the incident: %v", p)
	}

	// The stop of Koncierge, and the incident that follows.
	s.cmd.Process.Kill()
	s.cmd.Wait()
	tKill := time.Now()
	time.Sleep(5 * time.Second)
	gMember0 := time.Now()
	m.close() // the member leaves: the group is Empty, its commits frozen
	gMember1 := time.Now()
	time.Sleep(5 * time.Second)
	gBroker0 := time.Now()
	if out, err := exec.Command("docker", "stop", "-t", "20", "kc-offsets-n4").CombinedOutput(); err != nil {
		t.Fatalf("docker stop kc-offsets-n4: %v\n%s", err, out)
	}
	gBroker1 := time.Now()
	t.Cleanup(func() { exec.Command("docker", "start", "kc-offsets-n4").Run() })
	time.Sleep(3 * time.Second)
	gCreate0 := time.Now()
	b.topic(other, 2)
	gCreate1 := time.Now()
	gConfig0 := time.Now()
	if err := alterErr(b.adm.AlterTopicConfigs(context.Background(), []kadm.AlterConfig{{Op: kadm.SetConfig, Name: "retention.ms", Value: kadm.StringPtr("7200000")}}, topic)); err != nil {
		t.Fatal(err)
	}
	gConfig1 := time.Now()
	time.Sleep(25 * time.Second) // the production goes on: the group is further behind
	prodStop.Store(true)
	<-prodDone
	time.Sleep(15 * time.Second)

	s2 := launch(t, s.path, s.addr, s.dataDir)
	c2 := s2.client()
	up := time.Now()
	downFor := up.Sub(tKill) - 10*time.Second // the first capture after the resumption comes within seconds of the start
	fact("Koncierge killed at %s, started again %s later; gestures: member left %s, broker 4 stopped %s, topic %s created %s, topic %s altered %s",
		tKill.Format("15:04:05"), up.Sub(tKill).Round(time.Second), gMember1.Format("15:04:05"), gBroker1.Format("15:04:05"), other, gCreate1.Format("15:04:05"), topic, gConfig1.Format("15:04:05"))
	waitFor(t, "a capture after the resumption", 90*time.Second, func() bool { return captureAt(c2, "main") > up.UnixMilli() })
	firstAfter := captureAt(c2, "main")
	offsCaptures(t, c2, "main", 3, time.Minute)
	waitFor(t, "the stream to be live again", 90*time.Second, func() bool { return offsStream(c2, "main").State == "live" })
	fact("last capture before the stop %s, first after the resumption %s: %s between", stamp(lastBefore), stamp(firstAfter), time.Duration(firstAfter-lastBefore)*time.Millisecond)

	// The problems.
	waitDump(t, "the problems of the incident", 60*time.Second, func() bool {
		p := issueKinds(c2, "main")
		return p["broker_lost"] == "4" && hasKind(p, "stopped_with_lag")
	}, func() { t.Logf("dump: problems %v", issueKinds(c2, "main")) })
	fact("problems: %v", issueKinds(c2, "main"))

	// The events of the downtime, each bracketing its gesture.
	bracket := func(typ, subject string, lo, hi time.Time) {
		var found []offsEvent
		waitDump(t, typ+" "+subject+" in the journal", 60*time.Second, func() bool {
			found = offsEvents(c2, "main", subject, typ)
			return len(found) > 0
		}, func() {
			for _, e := range offsEvents(c2, "main", "") {
				t.Logf("dump: %s", e)
			}
		})
		e := found[len(found)-1]
		fact("%s %s: %s, ts_lo %s, ts_hi %s, width %s (gesture %s to %s)", typ, subject, e.Type, stamp(e.TsLo), stamp(e.TsHi), time.Duration(e.TsHi-e.TsLo)*time.Millisecond,
			lo.Format("15:04:05.000"), hi.Format("15:04:05.000"))
		// A broker that stops is dated by its last fetch, which falls in the few seconds of its controlled
		// stop: two seconds of tolerance on the gesture (the date is never after the end of it by more).
		const tol = 2 * time.Second
		if e.TsLo > lo.Add(tol).UnixMilli() || e.TsHi < hi.Add(-tol).UnixMilli() {
			t.Errorf("%s %s does not bracket its gesture: ts_lo %s, ts_hi %s, gesture %s to %s", typ, subject, stamp(e.TsLo), stamp(e.TsHi), lo.Format("15:04:05.000"), hi.Format("15:04:05.000"))
		}
	}
	bracket("broker_left", "4", gBroker0, gBroker1)
	bracket("topic_created", other, gCreate0, gCreate1)
	bracket("topic_config_changed", topic, gConfig0, gConfig1)
	bracket("group_state_changed", group, gMember0, gMember1)

	// The lag of the group is Kafka's: end offsets minus its commits (the production has stopped).
	ends, err := b.adm.ListEndOffsets(context.Background(), topic)
	if err != nil {
		t.Fatal(err)
	}
	var want int64
	held := b.committed(group)[topic]
	ends.Each(func(o kadm.ListedOffset) { want += o.Offset - held[o.Partition] })
	var got struct {
		Items []struct {
			Group  string `json:"group"`
			State  string `json:"state"`
			Lag    int64  `json:"lag"`
			Health string `json:"health"`
			Behind *struct {
				Lo   int64 `json:"lo"`
				Hi   int64 `json:"hi"`
				Open bool  `json:"open"`
			} `json:"behind"`
		} `json:"items"`
	}
	waitDump(t, "the group on the topic with its lag", time.Minute, func() bool {
		c2.get("/api/v1/clusters/main/topics/"+topic+"/groups", &got)
		for _, it := range got.Items {
			if it.Group == group && it.Lag == want {
				return true
			}
		}
		return false
	}, func() { t.Logf("dump: kafka lag %d, koncierge %+v", want, got.Items) })
	for _, it := range got.Items {
		if it.Group == group {
			behind := "none"
			if it.Behind != nil {
				behind = fmt.Sprintf("lo %s, hi %s, open %v", time.Duration(it.Behind.Lo)*time.Millisecond, time.Duration(it.Behind.Hi)*time.Millisecond, it.Behind.Open)
			}
			fact("group %s on %s: state %s, lag %d (Kafka %d), health %s, behind: %s", group, topic, it.State, it.Lag, want, it.Health, behind)
		}
	}

	// What is declared of the stop itself.
	var tl struct {
		Items []struct {
			From    int64 `json:"from"`
			To      int64 `json:"to"`
			Unknown bool  `json:"unknown"`
			Events  int   `json:"events"`
		} `json:"items"`
	}
	from, to := lastBefore-60_000, time.Now().UnixMilli()
	c2.get(fmt.Sprintf("/api/v1/clusters/main/timeline?from=%d&to=%d&buckets=%d", from, to, (to-from)/10_000), &tl)
	covered, unknown := int64(0), 0
	for _, bk := range tl.Items {
		if bk.Unknown {
			unknown++
			covered += max(min(bk.To, firstAfter)-max(bk.From, lastBefore), 0)
		}
	}
	fact("timeline over %s in %d buckets of 10 s: %d say unknown, covering %s of the %s without capture", time.Duration(to-from)*time.Millisecond, len(tl.Items), unknown,
		time.Duration(max(covered, 0))*time.Millisecond, time.Duration(firstAfter-lastBefore)*time.Millisecond)
	if want := firstAfter - lastBefore - 20_000; covered < want {
		t.Errorf("the timeline says unknown over %s of the %s without capture", time.Duration(covered)*time.Millisecond, time.Duration(firstAfter-lastBefore)*time.Millisecond)
	}
	// The journal tells the stop: one collection_gap between the last capture before and the first after.
	gaps := offsEvents(c2, "main", "", "collection_gap")
	if len(gaps) != 1 {
		t.Fatalf("%d collection_gap events, want 1: %v", len(gaps), gaps)
	}
	if g := gaps[0]; g.TsLo != lastBefore || g.TsHi < lastBefore+int64(downFor/time.Millisecond) || g.TsHi > firstAfter {
		t.Errorf("collection_gap ts_lo %s, ts_hi %s; last capture before %s, first after %s", stamp(g.TsLo), stamp(g.TsHi), stamp(lastBefore), stamp(firstAfter))
	} else {
		fact("collection_gap: ts_lo %s, ts_hi %s, %v ms", stamp(g.TsLo), stamp(g.TsHi), g.Details["duration_ms"])
	}
	types := map[string]int{}
	for _, e := range offsEvents(c2, "main", "") {
		if e.TsHi >= lastBefore {
			types[e.Type]++
		}
	}
	fact("events of the window by type: %v", types)
	var summary struct {
		Collection collector.Health `json:"collection"`
	}
	c2.get("/api/v1/clusters/main/summary", &summary)
	j, _ := json.Marshal(summary.Collection)
	fact("health of the collection after the resumption: %s", j)
}

// issueKinds gives the subject of the first problem of each kind of a cluster.
func issueKinds(c *client, cluster string) map[string]string {
	var out struct {
		Items []struct {
			Kind    string `json:"kind"`
			Subject string `json:"subject"`
		} `json:"items"`
	}
	c.get("/api/v1/clusters/"+cluster+"/issues", &out)
	m := map[string]string{}
	for _, it := range out.Items {
		if _, ok := m[it.Kind]; !ok {
			m[it.Kind] = it.Subject
		}
	}
	return m
}

func hasKind(p map[string]string, kind string) bool {
	_, ok := p[kind]
	return ok
}
