//go:build bench

package recette

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

// The group made new of the lot B2b of the v30 (step 15 of its plan), on a real Kafka, by the API alone: positions frozen at the
// preview while their source keeps reading (the warning says so), written exactly, the source untouched; a name that is taken, and a
// name taken between the preview and the launch, refused with what the other wrote left alone; an application that joins the group
// starts at those positions (classic on both images, the consumer protocol on 4.4.0).

func TestGesteGroupeNeuf(t *testing.T) {
	r := gestesStart(t, "gst-neu")
	const topic, src = "gst-neu", "gst-neu-src"
	positions := map[int32]int64{0: 4, 1: 6, 2: 8}
	rows := func() []map[string]any {
		var out []map[string]any
		for _, id := range []int32{0, 1, 2} {
			out = append(out, map[string]any{"topic": topic, "partition": id, "offset": positions[id]})
		}
		return out
	}
	// The source reads (a member holds the group Stable, on an idle topic so that its positions stay where they are).
	r.b.commitAt(src, topic, positions)
	r.b.topic("gst-neu-idle", gstParts)
	r.b.committingMember(src, "gst-neu-idle", "recette-neu-src")
	r.ready(src)
	waitFor(t, "the source to be Stable", 60*time.Second, func() bool {
		return strings.Contains(r.b.tool("kafka-consumer-groups.sh", "--describe", "--group", src, "--state"), "Stable")
	})

	// The preview: nothing written, the source said active, the positions are those shown.
	fresh := func(name string) action {
		return action{"kind": "offsets.reset", "group": name, "fresh": true, "topics": []string{topic}, "to": "positions", "positions": rows(), "source": src}
	}
	p := r.c.plan(fresh("gst-neu-new"))
	warned := false
	for _, w := range p.Warnings {
		warned = warned || w.Code == "fresh_source_active"
	}
	if len(p.Blockers) != 0 || !warned || len(p.Changes) != 3 {
		t.Fatalf("plan: blockers %+v warnings %+v changes %d", p.Blockers, p.Warnings, len(p.Changes))
	}
	if got := r.b.committed("gst-neu-new"); len(got) != 0 {
		t.Fatalf("the preview wrote: %v", got)
	}
	// A fresh group is written as previewed, with a source that has not moved.
	if status, body := r.c.execute(fresh("gst-neu-new"), p, ""); status != 200 {
		t.Fatalf("execute: %d %s", status, body)
	}
	r.same("the new group", r.held("gst-neu-new", topic), positions)
	r.same("the source, which is not changed", r.held(src, topic), positions)

	// The name is taken: blocked at the preview, and at the launch of an old plan.
	if again := r.c.plan(fresh("gst-neu-new")); !again.blockedBy("group_exists") {
		t.Errorf("a name that is taken: %+v", again.Blockers)
	}
	if status, body := r.c.execute(fresh("gst-neu-new"), p, ""); status != 409 {
		t.Errorf("an old plan on a name that is taken: %d %s", status, body)
	}
	// A group made by another between the preview and the launch.
	late := r.c.plan(fresh("gst-neu-late"))
	r.b.commitAt("gst-neu-late", topic, map[int32]int64{0: 11, 1: 11, 2: 11})
	if status, body := r.c.execute(fresh("gst-neu-late"), late, ""); status != 409 || !(strings.Contains(string(body), "plan_stale") || strings.Contains(string(body), "plan_blocked")) {
		t.Errorf("a group made meanwhile: %d %s", status, body)
	}
	r.same("what the other commit wrote stays", r.held("gst-neu-late", topic), map[int32]int64{0: 11, 1: 11, 2: 11})
	// Never earliest nor latest: nothing is resolved at the launch.
	if status, _ := r.c.do("POST", actionsURL+"plan", action{"kind": "offsets.reset", "group": "gst-neu-x", "fresh": true, "topics": []string{topic}, "to": "latest"}); status != 400 {
		t.Errorf("latest for a new group: %d", status)
	}

	// An application that joins the group starts at the positions: classic, the first record of each partition is the position.
	cl, err := kgo.NewClient(kgo.SeedBrokers(offsPlain...), kgo.ClientID("recette-neu-app"), kgo.ConsumerGroup("gst-neu-new"), kgo.ConsumeTopics(topic),
		kgo.DisableAutoCommit(), kgo.ConsumeResetOffset(kgo.NewOffset().AtEnd()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	first := map[int32]int64{}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	for len(first) < 3 && ctx.Err() == nil {
		cl.PollFetches(ctx).EachRecord(func(rec *kgo.Record) {
			if _, ok := first[rec.Partition]; !ok {
				first[rec.Partition] = rec.Offset
			}
		})
	}
	r.same("the first record that a classic application of the new group reads", first, positions)
	cl.Close()

	// The consumer protocol (Kafka 4): the same, with a console consumer, on a second group made new the same way.
	if !strings.Contains(r.b.image, ":4.") {
		return
	}
	p2 := r.c.plan(fresh("gst-neu-k848"))
	if status, body := r.c.execute(fresh("gst-neu-k848"), p2, ""); status != 200 {
		t.Fatalf("execute: %d %s", status, body)
	}
	const name = "kc-offsets-c-gst-neu-k"
	t.Cleanup(func() { exec.Command("docker", "rm", "-f", name).Run() })
	out, err := exec.Command("docker", "run", "--rm", "--pull", "never", "--name", name, "--network", "kc-offsets_default", "-m", "400m", "-e", "KAFKA_HEAP_OPTS=-Xmx128m",
		r.b.image, "/opt/kafka/bin/kafka-console-consumer.sh", "--bootstrap-server", "kc-offsets-n1:9092", "--topic", topic, "--group", "gst-neu-k848",
		"--consumer-property", "group.protocol=consumer", "--property", "print.partition=true", "--property", "print.offset=true",
		"--max-messages", "42", "--timeout-ms", "40000").CombinedOutput()
	if err != nil && len(out) == 0 {
		t.Fatalf("console consumer: %v", err)
	}
	re := regexp.MustCompile(`Partition:(\d+)\s+Offset:(\d+)`)
	firstK := map[int32]int64{}
	for _, m := range re.FindAllStringSubmatch(string(out), -1) {
		id, _ := strconv.Atoi(m[1])
		off, _ := strconv.ParseInt(m[2], 10, 64)
		if _, ok := firstK[int32(id)]; !ok {
			firstK[int32(id)] = off
		}
	}
	r.same("the first record that an application of the consumer protocol reads", firstK, positions)
	t.Logf("fact: %s a group made by an administration commit is joined, at those positions, by a classic application%s", r.b.image, fmt.Sprint(" and by one of the consumer protocol"))
}
