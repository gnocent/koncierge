package main

import (
	"bytes"
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/config"
	"koncierge/internal/offsetstream"
	"koncierge/internal/source"
)

func offsetsTopology() *source.Topology {
	return &source.Topology{Topics: []source.Topic{{Name: offsetstream.Topic, Internal: true}}}
}

func checkOffsetsOn(t *testing.T, c config.Cluster, topo *source.Topology) (bool, string) {
	t.Helper()
	ok, _, out := checkOffsetsRight(t, c, topo)
	return ok, out
}

// checkOffsetsRight is checkOffsetsOn with the right that the line says is missing.
func checkOffsetsRight(t *testing.T, c config.Cluster, topo *source.Topology) (ok bool, right, out string) {
	t.Helper()
	var w bytes.Buffer
	ok, right = checkOffsets(context.Background(), c, topo, &w)
	return ok, right, w.String()
}

// The stream of __consumer_offsets is tried among the lines of a cluster: readable, denied for want of
// Read on the topic (a way the collection goes on, with the captures: not a failure), or not
// readable. A cluster without the topic, or that turned the stream off, has nothing to try.
func TestCheckTriesTheStreamOfConsumerOffsets(t *testing.T) {
	line := func(state, detail string) *regexp.Regexp {
		return regexp.MustCompile(`(?m)^  ` + state + ` +__consumer_offsets +` + detail)
	}

	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(50, offsetstream.Topic))
	if err != nil {
		t.Fatal(err)
	}
	defer fc.Close()
	cl := config.Cluster{ID: "a", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()}
	if ok, out := checkOffsetsOn(t, cl, offsetsTopology()); !ok || !line("ok", `readable`).MatchString(out) {
		t.Errorf("a readable topic: %v\n%s", ok, out)
	}

	acl, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(50, offsetstream.Topic), kfake.EnableSASL(), kfake.EnableACLs(),
		kfake.Superuser("PLAIN", "root", "root"), kfake.User("PLAIN", "watch", "watch"))
	if err != nil {
		t.Fatal(err)
	}
	defer acl.Close()
	cl = config.Cluster{ID: "a", ClientID: "koncierge", Bootstrap: acl.ListenAddrs(), SASL: config.SASL{Mechanism: "PLAIN", Username: "watch", Password: "watch"}}
	if ok, right, out := checkOffsetsRight(t, cl, offsetsTopology()); !ok || right != "Read on the topic __consumer_offsets (optional: the captures are used without it)" ||
		!line("denied", `fallback to the captures \(Read on the topic __consumer_offsets is missing\): the commits and the rebalances are deduced`).MatchString(out) {
		t.Errorf("a refused account does not fail the check: %v\n%s", ok, out)
	}

	// The topic is not there: no connection is made.
	cl = config.Cluster{ID: "a", ClientID: "koncierge", Bootstrap: []string{"127.0.0.1:1"}}
	if ok, out := checkOffsetsOn(t, cl, &source.Topology{}); !ok || !line("none", `the topic is not in the metadata`).MatchString(out) {
		t.Errorf("no topic: %v\n%s", ok, out)
	}

	// Turned off: no line.
	off := false
	cl.Collect.ConsumerOffsets = &off
	if ok, out := checkOffsetsOn(t, cl, offsetsTopology()); !ok || out != "" {
		t.Errorf("off: %v %q", ok, out)
	}

	// A topic listed on a cluster that does not answer is not readable.
	defer func(was time.Duration) { offsetsProbe = was }(offsetsProbe)
	offsetsProbe = 600 * time.Millisecond
	cl.Collect.ConsumerOffsets = nil
	if ok, out := checkOffsetsOn(t, cl, offsetsTopology()); ok || !line("failed", `no answer in`).MatchString(out) {
		t.Errorf("no answer: %v\n%s", ok, out)
	}
}

// The refusal is a fallback that the cluster has planned for: the whole check exits 0, and the right is named
// in the list of the rights that are missing, as the optional one it is.
func TestCheckNamesTheRightOfTheStreamWithoutFailing(t *testing.T) {
	allow := func(res kmsg.ACLResourceType, name string, op kmsg.ACLOperation) kfake.ACL {
		return kfake.ACL{Resource: res, Name: name, Pattern: kmsg.ACLResourcePatternTypeLiteral, Operation: op, Allow: true}
	}
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.EnableSASL(), kfake.EnableACLs(), kfake.Superuser("PLAIN", "root", "root"),
		kfake.User("PLAIN", "watch", "watch",
			allow(kmsg.ACLResourceTypeCluster, "kafka-cluster", kmsg.ACLOperationDescribe),
			allow(kmsg.ACLResourceTypeCluster, "kafka-cluster", kmsg.ACLOperationDescribeConfigs),
			allow(kmsg.ACLResourceTypeTopic, "*", kmsg.ACLOperationDescribe),
			allow(kmsg.ACLResourceTypeTopic, "*", kmsg.ACLOperationDescribeConfigs),
			allow(kmsg.ACLResourceTypeGroup, "*", kmsg.ACLOperationDescribe)),
		kfake.SeedTopics(50, offsetstream.Topic))
	if err != nil {
		t.Fatal(err)
	}
	defer fc.Close()
	code, out := checkRun(t, fmt.Sprintf(`  - id: watcher
    bootstrap: [%s]
    sasl: {mechanism: PLAIN, username: watch, password: watch}
    messages: {enabled: false}
`, fc.ListenAddrs()[0]))
	if code != 0 {
		t.Fatalf("exit %d: a refused stream does not fail the check\n%s", code, out)
	}
	for _, want := range []string{"denied  __consumer_offsets", "fallback to the captures", "rights missing:", "Read on the topic __consumer_offsets (optional"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
}
