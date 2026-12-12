package clusters

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/twmb/franz-go/pkg/kfake"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// lagging is the source of a cluster of fake brokers whose reading is served by a broker that lags behind the others:
// what it lists lacks topics, or partitions of topics, that the other brokers hold. The edit is made on the real
// reading (replicas and leaders are those of the fake brokers), and the second opinion, which source.Kafka gives, is
// the real one, asked of the other brokers by name. kfake has one state for all its brokers, so a broker that diverges
// is written by hand (see lateBroker in internal/source/opinion_test.go, which does it in the metadata response); the
// edit here is that of the reading, whichever broker would have served it.
type lagging struct {
	*source.Kafka
	mu   sync.Mutex
	lose func(*source.Topology)
}

func (l *lagging) setLose(f func(*source.Topology)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lose = f
}

func (l *lagging) Topology(ctx context.Context) (*source.Topology, error) {
	t, err := l.Kafka.Topology(ctx)
	l.mu.Lock()
	f := l.lose
	l.mu.Unlock()
	if err == nil && f != nil {
		f(t)
	}
	return t, err
}

// losing makes a reading lose the topic billing and the half of the partitions of orders.
func losing(t *source.Topology) {
	kept := t.Topics[:0]
	for _, tp := range t.Topics {
		switch tp.Name {
		case "billing":
			continue
		case "orders":
			tp.Partitions = tp.Partitions[:len(tp.Partitions)/2]
		}
		kept = append(kept, tp)
	}
	t.Topics = kept
}

// laggingRig is a cluster of three fake brokers open to actions, read through a lagging source, with the topics
// orders and billing of four partitions and audit of two. The collector has made its readings: it holds a complete
// one as reference.
func laggingRig(t *testing.T) (*rig, *kfake.Cluster, *lagging) {
	t.Helper()
	fc, err := kfake.NewCluster(kfake.NumBrokers(3), kfake.SeedTopics(4, "orders", "billing"), kfake.SeedTopics(2, "audit"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	r := rigWith(t, fmt.Sprintf("clusters:\n  - id: demo\n    name: Demo\n    bootstrap: [%s]\n    actions: {enabled: true}\n", strings.Join(fc.ListenAddrs(), ", ")))
	lag := &lagging{Kafka: r.c.src.(*source.Kafka)}
	r.c.src = lag
	r.c.coll.SetSource(lag)
	r.run(4)
	if ri := r.c.coll.Health().ReadingIncomplete; ri != nil {
		t.Fatalf("incomplete before the loss: %+v", ri)
	}
	return r, fc, lag
}

// The actions the refusal is for, with the body that a preview takes. offsets.clean names its topics, as it must.
func wholeClusterBodies() map[string]actionBody {
	broker := int32(0)
	return map[string]actionBody{
		"drain":         {Kind: actDrain, Broker: &broker},
		"rebalance":     {Kind: actRebalance},
		"leaders":       {Kind: actLeaders},
		"offsets.clean": {Kind: actOffsetsClean, Topics: []string{"audit"}},
	}
}

func wantIncomplete(t *testing.T, what string, status int, out []byte) {
	t.Helper()
	if status != 409 || !strings.Contains(string(out), "reading_incomplete") {
		t.Errorf("%s: %d %s", what, status, out)
	}
}

func (r *rig) readingIssues(t *testing.T) (all issuesOut, incomplete []diag.Issue) {
	t.Helper()
	if status := r.get("/api/v1/clusters/demo/issues", &all); status != 200 {
		t.Fatalf("issues: %d", status)
	}
	for _, is := range all.Items {
		if is.Kind == diag.KindReadingIncomplete {
			incomplete = append(incomplete, is)
		}
	}
	return all, incomplete
}

// Critere 8, the loss: a reading that loses a part of the partitions without any deletion raises the problem on the
// home screen, and refuses the preview of the actions that compute on the whole cluster (a placement, the cleaning of
// offsets), also the execution of a plan prepared before, with 409 reading_incomplete; an action that names its
// topic is not refused. The reading back, everything falls.
func TestAReadingThatLosesPartitionsRaisesTheProblemAndRefusesThePlans(t *testing.T) {
	r, _, lag := laggingRig(t)
	bodies := wholeClusterBodies()
	before := map[string]planIn{}
	for name, body := range bodies {
		before[name] = r.plan(body) // 200, and not refused
	}
	if _, found := r.readingIssues(t); found != nil {
		t.Fatalf("the problem before the loss: %+v", found)
	}

	// The reading lags: the preview reads afresh and judges it, though the collector has not yet read again.
	lag.setLose(losing)
	if ri := r.c.coll.Health().ReadingIncomplete; ri != nil {
		t.Fatalf("the collector knows already: %+v", ri)
	}
	for name, body := range bodies {
		status, out := r.post("/api/v1/clusters/demo/actions/plan", body)
		wantIncomplete(t, "fresh preview of "+name, status, out)
	}

	// The collector reads it too: one problem, a warning, with what is lacking and the broker that knows it.
	r.run(2)
	all, found := r.readingIssues(t)
	if len(found) != 1 {
		t.Fatalf("problems: %+v", all.Items)
	}
	is := found[0]
	if is.Severity != diag.Warn || is.Since == 0 || is.Reading == nil || is.Reading.Topics != 2 || is.Reading.Partitions != 6 || is.Reading.Broker == nil {
		t.Errorf("the problem: %+v (%+v)", is, is.Reading)
	}
	if issue(all, diag.KindCollectionFailed) != nil || issue(all, diag.KindClusterChanged) != nil {
		t.Errorf("a failure beside it: %+v", all.Items)
	}
	if live, known, err := r.c.liveIssues(r.ctx); err != nil || !known || issue(issuesOut{Items: live}, diag.KindReadingIncomplete) == nil {
		t.Errorf("live issues: %v %v %+v", known, err, live)
	}
	for name, body := range bodies {
		status, out := r.post("/api/v1/clusters/demo/actions/plan", body)
		wantIncomplete(t, "preview of "+name, status, out)
		if name == "drain" && !strings.Contains(string(out), "Wait for the lagging broker") {
			t.Errorf("the message does not say what to do: %s", out)
		}
		status, out = r.execute(body, before[name].Fingerprint, before[name].Confirm)
		wantIncomplete(t, "execution of the plan of "+name, status, out)
	}

	// What names its object is not refused: a topic that the reading kept, a topic of its own election.
	leaders := actionBody{Kind: actLeaders, Topic: "audit"}
	if status, out := r.post("/api/v1/clusters/demo/actions/plan", leaders); status != 200 {
		t.Errorf("the election of a named topic: %d %s", status, out)
	}
	if status, out := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actTopicConfig, Topic: "audit", Config: map[string]*string{"retention.ms": new("60000")}}); status != 200 {
		t.Errorf("the config of a named topic: %d %s", status, out)
	}

	// The reading back: the problem ends, and the plans are made again.
	lag.setLose(nil)
	r.run(2)
	if _, found := r.readingIssues(t); found != nil {
		t.Errorf("the problem stays: %+v", found)
	}
	for name, body := range bodies {
		if status, out := r.post("/api/v1/clusters/demo/actions/plan", body); status != 200 {
			t.Errorf("preview of %s once the reading is back: %d %s", name, status, out)
		}
	}
}

// Critere 8, the deletion: the same topics really deleted (DeleteTopics) are not a lagging reading, every broker
// ignores them: nothing is raised, nothing is refused.
func TestARealDeletionOfTheSameTopicsRaisesNothing(t *testing.T) {
	r, fc, _ := laggingRig(t)
	for _, name := range []string{"billing", "orders"} {
		if err := fc.DeleteTopic(name); err != nil {
			t.Fatal(err)
		}
	}
	for name, body := range wholeClusterBodies() {
		if status, out := r.post("/api/v1/clusters/demo/actions/plan", body); status != 200 { // fresh: the collector has not read yet
			t.Errorf("preview of %s on the fresh reading: %d %s", name, status, out)
		}
	}
	r.run(2)
	if ri := r.c.coll.Health().ReadingIncomplete; ri != nil {
		t.Errorf("the collector says the reading incomplete: %+v", ri)
	}
	if _, found := r.readingIssues(t); found != nil {
		t.Errorf("the problem: %+v", found)
	}
	for name, body := range wholeClusterBodies() {
		if status, out := r.post("/api/v1/clusters/demo/actions/plan", body); status != 200 {
			t.Errorf("preview of %s after the deletion: %d %s", name, status, out)
		}
	}
}

// groupsUnread says that the reading of the groups lacks a coordinator that did not answer.
type groupsUnread struct{ source.Source }

func (s groupsUnread) Topology(ctx context.Context) (*source.Topology, error) {
	t, err := s.Source.Topology(ctx)
	if err == nil {
		t.GroupsIncomplete = true
	}
	return t, err
}

// T8.14: a cleaning of offsets whose reading of the groups is incomplete (a coordinator did not answer) is blocked:
// the preview says why, and the execution is refused by the blockers.
func TestAGroupsReadingThatIsIncompleteBlocksTheCleaning(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(2)
	clean := actionBody{Kind: actOffsetsClean, Topics: []string{"orders"}, Keep: "billing"}
	if p := r.plan(clean); p.blockedBy("groups_incomplete") {
		t.Fatalf("blocked while the groups are all read: %+v", p.Blockers)
	}
	r.c.src = groupsUnread{r.c.src} // a coordinator that does not answer, for as long as the test says
	p := r.plan(clean)              // 200: the preview says why
	if !p.blockedBy("groups_incomplete") {
		t.Fatalf("the blockers: %+v", p.Blockers)
	}
	if status, out := r.execute(clean, p.Fingerprint, p.Confirm); status != 409 || !strings.Contains(string(out), "plan_blocked") {
		t.Errorf("executed: %d %s", status, out)
	}
	// An action on the groups it names is not made a cleaning: no blocker of this kind.
	if q := r.plan(actionBody{Kind: actOffsetsDelete, Group: "analytics"}); q.blockedBy("groups_incomplete") {
		t.Errorf("another action: %+v", q.Blockers)
	}
}

// A topic made since the last collection is not in the reference of the collector: a preview served by a broker that
// does not list it yet loses nothing against it, and is refused all the same, by its total of partitions against the
// other brokers. Once the broker lists it, the preview is granted.
func TestAPreviewThatLacksATopicTheReferenceDoesNotHoldIsRefused(t *testing.T) {
	r, fc, lag := laggingRig(t)
	if err := fc.CreateTopic("fresh", 5, nil); err != nil {
		t.Fatal(err)
	}
	lag.setLose(func(t *source.Topology) {
		t.Topics = slices.DeleteFunc(t.Topics, func(tp source.Topic) bool { return tp.Name == "fresh" })
	})
	body := actionBody{Kind: actRebalance}
	status, out := r.post("/api/v1/clusters/demo/actions/plan", body)
	wantIncomplete(t, "preview on a reading that lacks the new topic", status, out)
	if !strings.Contains(string(out), "5 partition") {
		t.Errorf("the message does not say what is lacking: %s", out)
	}
	lag.setLose(nil)
	if status, out := r.post("/api/v1/clusters/demo/actions/plan", body); status != 200 {
		t.Errorf("preview once the broker lists the topic: %d %s", status, out)
	}
}
