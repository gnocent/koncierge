//go:build bench

package recette

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/store"
)

// The alert model of the v17 (track D, step D8a), on a real Kafka: the alerts on the events of the journal
// (alerts.events), the ACLs that Koncierge follows, and the rule that compares with the hour before
// (vs: 1h). Played by recette/pass-alertmodel.sh on the mini-bench of the security (banc-consoles/secure:
// one broker whose authorizer is ACTIVE, a SCRAM account kc for Koncierge that is no super user and holds
// the rights that the recipe of the security gives it, see TestSecurityOnARealKafka), with a webhook in the
// process of the test that dates what it receives. The Kafka tools of the container (kafka-topics.sh,
// kafka-configs.sh, kafka-acls.sh) are the authors of the events that must be told "outside Koncierge".
//
// TestAlertModelEvents plays on every version of Kafka: a notification for each of the five events (topic
// created, topic configuration changed, ACL added, ACL removed, topic deleted), one for an ACL made by the
// action of Koncierge (linked to its audit), one for a burst of 400 topics, then the restart of Koncierge
// (nothing is told again, a new event is told once). TestAlertModelRelativeRule plays on one version (the
// rule does not depend on Kafka's, and it takes about two hours): a producer at a steady rate for 70
// minutes, then stopped (the rule rings), then started again (the rule is over).

// amKcRights are the rights of the account of Koncierge on the bench, as the security recipe gives them.
func amKcRights() []aclSpec {
	return slices.Concat(
		acls(yes, "User:kc", clus, lit, "kafka-cluster", kmsg.ACLOperationDescribe, kmsg.ACLOperationDescribeConfigs, kmsg.ACLOperationAlter, kmsg.ACLOperationAlterConfigs),
		acls(yes, "User:kc", tpc, lit, "*", kmsg.ACLOperationDescribe, kmsg.ACLOperationDescribeConfigs, kmsg.ACLOperationCreate, kmsg.ACLOperationDelete, kmsg.ACLOperationAlter, kmsg.ACLOperationAlterConfigs),
		acls(yes, "User:kc", grp, lit, "*", kmsg.ACLOperationDescribe),
	)
}

// amCluster is the YAML of the cluster of the bench for Koncierge, signed in as kc.
func amCluster(b *secureBench, collect string) string {
	return fmt.Sprintf(`  - id: secure
    name: Secure
    bootstrap: [%s]
    sasl: {mechanism: SCRAM-SHA-512, username: kc, password: kc-banc}
    tls: {enabled: true, ca_file: %s}
%s    messages: {enabled: false}
    actions: {enabled: true, security: true}
`, secureBroker, b.ca, collect)
}

// amNote is a notification as the webhook receives it, with the instant of its reception.
type amNote struct {
	Cluster    string   `json:"cluster"`
	ID         string   `json:"id"`
	Kind       string   `json:"kind"`
	Severity   string   `json:"severity"`
	Subject    string   `json:"subject"`
	Phase      string   `json:"phase"`
	Since      int64    `json:"since"`
	At         int64    `json:"at"`
	Total      int      `json:"total"`
	Items      []string `json:"items"`
	Rule       string   `json:"rule"`
	EventTypes []string `json:"event_types"`
	Last       int64    `json:"last"`
	By         string   `json:"by"`
	Lang       string   `json:"lang"`
	Text       string   `json:"text"`
	got        time.Time
}

type amHooks struct {
	mu  sync.Mutex
	got []amNote
	srv *httptest.Server
}

func amWebhook(t *testing.T) *amHooks {
	h := &amHooks{}
	h.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		now := time.Now()
		raw, _ := io.ReadAll(r.Body)
		var n amNote
		if err := json.Unmarshal(raw, &n); err != nil {
			t.Errorf("a notification that is no JSON: %v: %s", err, raw)
		}
		n.got = now
		h.mu.Lock()
		h.got = append(h.got, n)
		h.mu.Unlock()
	}))
	t.Cleanup(h.srv.Close)
	return h
}

func (h *amHooks) all() []amNote {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.got)
}

// of gives the notifications of a rule of events, or of a problem (kind and phase), in order of reception.
func (h *amHooks) of(kind, phase, rule string) []amNote {
	var out []amNote
	for _, n := range h.all() {
		if n.Kind == kind && n.Phase == phase && (n.Rule == rule || n.Subject == rule) {
			out = append(out, n)
		}
	}
	return out
}

// event gives the notifications of a rule on events.
func (h *amHooks) event(rule string) []amNote { return h.of("event", "event", rule) }

func amRound(d time.Duration) time.Duration { return d.Round(100 * time.Millisecond) }

// amFirstReading waits until Koncierge has read the cluster.
func amFirstReading(t *testing.T, c *client, min int) {
	t.Helper()
	var sum summary
	waitFor(t, "the first reading", 90*time.Second, func() bool {
		return c.get("/api/v1/clusters/secure/summary", &sum) == 200 && sum.Counts.Topics >= min
	})
}

// amJournal reads the events of the journal of types, from a date.
func amJournal(t *testing.T, c *client, from time.Time, types string) []store.Event {
	t.Helper()
	var out struct {
		Items []store.Event `json:"items"`
	}
	path := fmt.Sprintf("/api/v1/clusters/secure/events?from=%d&to=%d&types=%s&limit=1000", from.UnixMilli(), time.Now().Add(time.Minute).UnixMilli(), types)
	if status := c.get(path, &out); status != 200 {
		t.Fatalf("GET %s: %d", path, status)
	}
	return out.Items
}

// oneLine says whether the text of a notification of events is one line.
func oneLine(text string) bool { return !strings.Contains(strings.TrimSpace(text), "\n") }

func TestAlertModelEvents(t *testing.T) {
	b := secureUp(t)
	image := env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0")
	t.Logf("fact: image %s; one broker, its authorizer is active; Koncierge signs in as kc (SCRAM, no super user); the collection reads the topology, the offsets and the configurations (and the ACLs, at that pace) every 10 s; assistant.language fr", image)
	b.addACLs(amKcRights()...)
	hooks := amWebhook(t)

	top := fmt.Sprintf(`auth:
  mode: none
assistant:
  language: fr
alerts:
  webhook: {url: %s}
  events:
    - {name: ev-created, types: [topic_created], match: '^kc-ev-'}
    - {name: ev-config, types: [topic_config_changed], match: '^kc-ev-'}
    - {name: ev-acl-added, types: [acl_added]}
    - {name: ev-acl-removed, types: [acl_removed]}
    - {name: ev-deleted, types: [topic_deleted], match: '^kc-ev-'}
    - {name: ev-burst, types: [topic_created], match: '^burst-'}
`, hooks.srv.URL)
	clusters := amCluster(b, "    collect: {topology_interval: 10s, offsets_interval: 10s, config_interval: 10s}\n")
	s := start(t, top, clusters)
	c := s.client()
	amFirstReading(t, c, 0)
	// The first reading of the ACLs is the reference, and writes nothing: the rights that were given to kc are in it.
	time.Sleep(40 * time.Second)
	if n := len(hooks.all()); n != 0 {
		t.Fatalf("the webhook received %d notifications before any event: %+v", n, hooks.all())
	}
	r := &secureRun{t: t, b: b, s: s, c: c, image: image}

	// ---- a. five events, made by the tools of Kafka, each told once.
	type step struct {
		rule string
		typ  string
		what string
		at   time.Time
	}
	var steps []*step
	do := func(rule, typ, what string, f func()) {
		f()
		steps = append(steps, &step{rule: rule, typ: typ, what: what, at: time.Now()})
	}
	begin := time.Now()
	do("ev-created", "topic_created", "kafka-topics.sh --create kc-ev-probe", func() {
		b.tool("kafka-topics.sh", "--create", "--topic", "kc-ev-probe", "--partitions", "1", "--replication-factor", "1")
	})
	time.Sleep(25 * time.Second) // two readings of the topology: the creation is seen before the rest
	do("ev-config", "topic_config_changed", "kafka-configs.sh --alter retention.ms on kc-ev-probe", func() {
		b.tool("kafka-configs.sh", "--alter", "--entity-type", "topics", "--entity-name", "kc-ev-probe", "--add-config", "retention.ms=86400000")
	})
	do("ev-acl-added", "acl_added", "kafka-acls.sh --add Read on kc-ev-probe for User:ev-probe", func() {
		b.tool("kafka-acls.sh", "--add", "--allow-principal", "User:ev-probe", "--operation", "Read", "--topic", "kc-ev-probe")
	})
	time.Sleep(25 * time.Second)
	do("ev-acl-removed", "acl_removed", "kafka-acls.sh --remove Read on kc-ev-probe for User:ev-probe", func() {
		b.tool("kafka-acls.sh", "--remove", "--force", "--allow-principal", "User:ev-probe", "--operation", "Read", "--topic", "kc-ev-probe")
	})
	time.Sleep(25 * time.Second)
	do("ev-deleted", "topic_deleted", "kafka-topics.sh --delete kc-ev-probe", func() {
		b.tool("kafka-topics.sh", "--delete", "--topic", "kc-ev-probe")
	})
	waitFor(t, "a notification for each of the five events", 5*time.Minute, func() bool {
		for _, st := range steps {
			if len(hooks.event(st.rule)) == 0 {
				return false
			}
		}
		return true
	})
	for _, st := range steps {
		got := hooks.event(st.rule)
		n := got[0]
		t.Logf("fact: [%s] %s: the webhook receives the notification of %s %v after the command (the notification says at %s UTC; text: %q)",
			image, st.what, st.rule, amRound(n.got.Sub(st.at)), time.UnixMilli(n.At).UTC().Format("15:04:05"), n.Text)
		if len(got) != 1 {
			t.Errorf("%s: %d notifications for one event: %+v", st.rule, len(got), got)
		}
		if n.Total != 1 || !slices.Equal(n.EventTypes, []string{st.typ}) || !slices.Equal(n.Items, []string{"kc-ev-probe"}) || n.Cluster != "secure" || n.Lang != "fr" {
			t.Errorf("%s: the notification is %+v", st.rule, n)
		}
		if !oneLine(n.Text) || !strings.Contains(n.Text, "kc-ev-probe") || !strings.Contains(n.Text, " UTC") {
			t.Errorf("%s: the text is not one line that names the topic and says UTC: %q", st.rule, n.Text)
		}
		if strings.HasPrefix(st.typ, "acl_") {
			if n.By != "outside" || !strings.Contains(n.Text, "hors de Koncierge") {
				t.Errorf("%s: an ACL made by the tool of Kafka is told by %q, text %q: wanted outside, \"hors de Koncierge\"", st.rule, n.By, n.Text)
			}
		} else if n.By != "" || strings.Contains(n.Text, "Koncierge") {
			t.Errorf("%s: an event of a topic has no origin: by %q, text %q", st.rule, n.By, n.Text)
		}
		if d := n.got.Sub(st.at); d < 55*time.Second || d > 3*time.Minute {
			t.Errorf("%s: received %v after the command, for a window of 60 s and readings every 10 s", st.rule, amRound(d))
		}
	}
	// What the journal dated, from the command (the part of the delay that is the reading).
	for _, e := range amJournal(t, c, begin.Add(-time.Minute), "topic_created,topic_config_changed,acl_added,acl_removed,topic_deleted") {
		for _, st := range steps {
			if st.typ == e.Type && e.Subject == "kc-ev-probe" {
				t.Logf("fact: [%s] the journal dates %s %v after the command (captures at 10 s)", image, e.Type, amRound(time.UnixMilli(e.TsHi).Sub(st.at)))
			}
		}
	}

	// ---- b. an ACL made by the action of Koncierge: the event says by Koncierge, with the identifier of its audit.
	b.topic("ap-orders", 1, nil)
	waitFor(t, "the topic ap-orders in the reading of Koncierge", 60*time.Second, func() bool {
		var topic struct{}
		return c.get("/api/v1/clusters/secure/topics/ap-orders", &topic) == 200
	})
	recipe := action{"kind": "acl.create", "recipe": action{"kind": "producer", "principal": "User:app-p", "topic": "ap-orders"}}
	_, body := r.apply(recipe)
	doneAt := time.Now()
	t.Logf("acl.create by the recipe of a producer: %s", body)
	var trail []store.AuditEntry
	if status := c.get("/api/v1/audit?limit=50", &trail); status != 200 {
		t.Fatalf("audit: %d", status)
	}
	var auditID int64
	for _, e := range trail { // the newest first
		if e.Action == "action.acl.create" {
			auditID = e.ID
			break
		}
	}
	if auditID == 0 {
		t.Fatalf("no entry action.acl.create in the audit: %+v", trail)
	}
	waitFor(t, "the notification of the ACLs made by Koncierge", 4*time.Minute, func() bool {
		for _, n := range hooks.event("ev-acl-added") {
			if n.got.After(doneAt) {
				return true
			}
		}
		return false
	})
	var viaKoncierge amNote
	for _, n := range hooks.event("ev-acl-added") {
		if n.got.After(doneAt) {
			viaKoncierge = n
		}
	}
	t.Logf("fact: [%s] an ACL made by the action of Koncierge: the webhook receives its notification %v after the action (text: %q), the audit entry is %d", image, amRound(viaKoncierge.got.Sub(doneAt)), viaKoncierge.Text, auditID)
	if viaKoncierge.By != "koncierge" || !strings.Contains(viaKoncierge.Text, "par Koncierge") || strings.Contains(viaKoncierge.Text, "hors de") || !oneLine(viaKoncierge.Text) {
		t.Errorf("the ACLs of the action are told by %q, text %q: wanted koncierge, \"par Koncierge\"", viaKoncierge.By, viaKoncierge.Text)
	}
	if viaKoncierge.Total != 3 || !slices.Equal(viaKoncierge.Items, []string{"ap-orders"}) {
		t.Errorf("the recipe of a producer makes 3 ACLs on ap-orders: %+v", viaKoncierge)
	}
	added := 0
	for _, e := range amJournal(t, c, doneAt.Add(-time.Minute), "acl_added") {
		var d struct {
			By      string `json:"by"`
			AuditID int64  `json:"audit_id"`
			Actor   string `json:"actor"`
		}
		if err := json.Unmarshal(e.Details, &d); err != nil {
			t.Fatal(err)
		}
		if e.Subject != "ap-orders" {
			continue
		}
		added++
		if d.By != "koncierge" || d.AuditID != auditID {
			t.Errorf("an event acl_added of ap-orders says by %q, audit %d (%s): wanted koncierge and %d", d.By, d.AuditID, e.Details, auditID)
		}
	}
	if added != 3 {
		t.Errorf("%d events acl_added on ap-orders in the journal, wanted 3", added)
	}

	// ---- c. a burst: 400 topics made by one call of the administration, one notification.
	names := make([]string, 400)
	for i := range names {
		names[i] = fmt.Sprintf("burst-%04d", i)
	}
	created, err := b.adm.CreateTopics(context.Background(), 1, 1, nil, names...)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range created.Sorted() {
		if r.Err != nil {
			t.Fatalf("create %s: %v", r.Topic, r.Err)
		}
	}
	burstAt := time.Now()
	waitFor(t, "the notification of the burst", 4*time.Minute, func() bool { return len(hooks.event("ev-burst")) > 0 })
	burst := hooks.event("ev-burst")[0]
	t.Logf("fact: [%s] 400 topics created by one call: the webhook receives %d notification %v after it (text: %q)", image, len(hooks.event("ev-burst")), amRound(burst.got.Sub(burstAt)), burst.Text)
	if burst.Total != 400 || len(burst.Items) != 3 || !strings.Contains(burst.Text, "400") || !oneLine(burst.Text) {
		t.Errorf("the burst: total %d, items %v, text %q: wanted 400, three names, a line that says 400", burst.Total, burst.Items, burst.Text)
	}
	for _, name := range burst.Items {
		if !strings.Contains(burst.Text, name) || !strings.HasPrefix(name, "burst-") {
			t.Errorf("the burst names %q, which the text %q does not carry", name, burst.Text)
		}
	}
	// The topics are all in the journal, and nothing else rings for them: no other rule watches them.
	if n := len(amJournal(t, c, burstAt.Add(-time.Minute), "topic_created")); n < 400 {
		t.Errorf("%d events topic_created in the journal for 400 topics", n)
	}

	// ---- d. Koncierge is restarted: nothing is told again; a new event is told once.
	time.Sleep(20 * time.Second) // what the burst left in flight is out
	before := hooks.all()
	byRule := func() map[string]int {
		out := map[string]int{}
		for _, n := range hooks.all() {
			out[n.Rule]++
		}
		return out
	}
	want := byRule()
	t.Logf("fact: [%s] before the restart the webhook holds %d notifications: %v", image, len(before), want)
	s = s.restart()
	c = s.client()
	amFirstReading(t, c, 0)
	restartAt := time.Now()
	for time.Since(restartAt) < 150*time.Second { // the window of the follower (60 s) and more
		time.Sleep(5 * time.Second)
		if got := byRule(); !mapsEqualInt(got, want) {
			t.Fatalf("a notification came after the restart, %v after it: %v then %v", amRound(time.Since(restartAt)), want, got)
		}
	}
	t.Logf("fact: [%s] Koncierge restarted (killed, and started on the same data): no notification in the %v that followed", image, amRound(time.Since(restartAt)))
	b.tool("kafka-topics.sh", "--create", "--topic", "kc-ev-after", "--partitions", "1", "--replication-factor", "1")
	afterAt := time.Now()
	waitFor(t, "the notification of the event after the restart", 4*time.Minute, func() bool { return len(hooks.event("ev-created")) > 1 })
	time.Sleep(100 * time.Second) // twice the window, to see a second one
	got := hooks.event("ev-created")
	if len(got) != 2 || !slices.Equal(got[1].Items, []string{"kc-ev-after"}) || got[1].Total != 1 {
		t.Errorf("an event after the restart: %d notifications for ev-created, the last %+v", len(got), got[len(got)-1])
	} else {
		t.Logf("fact: [%s] a topic created %v after the restart: one notification, %v after the command (text: %q)", image, amRound(afterAt.Sub(restartAt)), amRound(got[1].got.Sub(afterAt)), got[1].Text)
	}
	want["ev-created"]++
	if now := byRule(); !mapsEqualInt(now, want) {
		t.Errorf("the notifications at the end are %v, wanted %v", now, want)
	}
}

func mapsEqualInt(a, b map[string]int) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// ---- the rule that compares with the hour before, on a real broker ----------------------------------------

// amProducer produces a steady rate to a partition of the bench, through the super user.
type amProducer struct {
	t     *testing.T
	b     *secureBench
	topic string
	rate  int
	mu    sync.Mutex
	on    bool
	sent  atomic.Int64
	fails atomic.Int64
	quit  chan struct{}
	done  chan struct{}
}

func amStartProducer(t *testing.T, b *secureBench, topic string, rate int) *amProducer {
	p := &amProducer{t: t, b: b, topic: topic, rate: rate, quit: make(chan struct{}), done: make(chan struct{})}
	go p.run()
	t.Cleanup(func() {
		close(p.quit)
		<-p.done
	})
	return p
}

func (p *amProducer) run() {
	defer close(p.done)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	value := []byte(strings.Repeat("x", 100))
	for {
		select {
		case <-p.quit:
			return
		case <-tick.C:
		}
		p.mu.Lock()
		if p.on {
			recs := make([]*kgo.Record, p.rate)
			for i := range recs {
				recs[i] = &kgo.Record{Topic: p.topic, Partition: 0, Value: value}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			if err := p.b.admin.ProduceSync(ctx, recs...).FirstErr(); err != nil {
				p.fails.Add(1)
			} else {
				p.sent.Add(int64(len(recs)))
			}
			cancel()
		}
		p.mu.Unlock()
	}
}

// set starts or stops the production, and returns the instant at which the last call that was running is over.
func (p *amProducer) set(on bool) time.Time {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.on = on
	return time.Now()
}

// amProblem is the problem of a rule in the API of Koncierge.
type amProblem struct {
	Kind     string `json:"kind"`
	Subject  string `json:"subject"`
	Severity string `json:"severity"`
	Items    []struct {
		Name    string   `json:"name"`
		Reading *float64 `json:"reading"`
		Ref     *float64 `json:"reference"`
		Change  *float64 `json:"change"`
	} `json:"items"`
}

// amRuleProblem gives the problem of a rule, or nil when there is none (or no answer yet).
func amRuleProblem(c *client, rule string) *amProblem {
	var out struct {
		Items []amProblem `json:"items"`
	}
	if c.get("/api/v1/clusters/secure/issues", &out) != 200 {
		return nil
	}
	for i := range out.Items {
		if out.Items[i].Kind == "rule_crossed" && out.Items[i].Subject == rule {
			return &out.Items[i]
		}
	}
	return nil
}

func amFloat(p *float64) string {
	if p == nil {
		return "-"
	}
	return fmt.Sprintf("%.2f", *p)
}

const (
	amProduceFor  = 70 * time.Minute // the production before the stop: more than the hour of reference plus the slices it takes
	amTotalBudget = 130 * time.Minute
)

// TestAlertModelRelativeRule plays the rule "a fall of more than 50 % against an hour earlier" on a real broker:
// the series of 5 minutes that it reads are the ones that the collection of Koncierge made, over more than an
// hour, from the offsets of the broker. Run only when KC_ALERTMODEL_RELATIVE is set (about 115 minutes).
func TestAlertModelRelativeRule(t *testing.T) {
	if os.Getenv("KC_ALERTMODEL_RELATIVE") == "" {
		t.Skip("the rule against the hour before takes about two hours: KC_ALERTMODEL_RELATIVE=1 (recette/pass-alertmodel.sh does it on one version)")
	}
	started := time.Now()
	deadline := started.Add(amTotalBudget)
	b := secureUp(t)
	image := env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0")
	b.addACLs(amKcRights()...)
	b.topic("steady", 1, nil)
	hooks := amWebhook(t)
	top := fmt.Sprintf(`auth:
  mode: none
alerts:
  webhook: {url: %s}
  rules:
    - {name: chute, metric: topic.produced, vs: 1h, op: "<", value: -50, floor: 5, for: 10m, match: '^steady$'}
`, hooks.srv.URL)
	// The collection at its defaults (offsets every 15 s, the series of 5 minutes made from them); the alerts at theirs
	// (alerts.min_duration 2 min, a look every 30 s).
	s := start(t, top, amCluster(b, ""))
	c := s.client()
	prod := amStartProducer(t, b, "steady", 30)
	t0 := prod.set(true)
	t.Logf("fact: image %s; a producer of 30 messages a second on the topic steady; the rule chute: topic.produced vs 1h, < -50 %%, floor 5 msg/s, for 10m, alerts.min_duration 2m (default); started at %s", image, t0.Format("15:04:05"))
	amFirstReading(t, c, 1)

	// ---- 70 minutes of production: nothing is raised, before there is a reference and after.
	stopAt := t0.Add(amProduceFor)
	nextLog := t0.Add(10 * time.Minute)
	for time.Now().Before(stopAt) {
		if time.Now().After(deadline) {
			t.Fatalf("over the budget of %v", amTotalBudget)
		}
		if p := amRuleProblem(c, "chute"); p != nil {
			t.Fatalf("the rule is raised %v after the start of a steady production: %+v", amRound(time.Since(t0)), p)
		}
		// Only the notifications of the rule are judged: the bench has certificates of 30 days, which Koncierge rightly
		// says are ending (cert_expiring, as soon as under 30 days are left), and that is not what this case watches.
		for _, n := range hooks.all() {
			if n.Kind == "rule_crossed" {
				t.Fatalf("a notification of the rule %v after the start of a steady production: %+v", amRound(time.Since(t0)), n)
			}
		}
		if time.Now().After(nextLog) {
			t.Logf("... %v: steady production, %d messages sent (%d calls failed), nothing raised", amRound(time.Since(t0)), prod.sent.Load(), prod.fails.Load())
			nextLog = nextLog.Add(10 * time.Minute)
		}
		time.Sleep(15 * time.Second)
	}
	t.Logf("fact: [%s] nothing raised in the first %v of a steady production (the first 60 minutes have no reference; %d messages sent, %d calls failed)", image, amRound(amProduceFor), prod.sent.Load(), prod.fails.Load())

	// ---- the stop: the rule rings.
	stopped := prod.set(false)
	t.Logf("--- the producer is stopped at %s, %v after the start", stopped.Format("15:04:05"), amRound(stopped.Sub(t0)))
	var problemAt time.Time
	var problem *amProblem
	for problem == nil || problemAt.IsZero() {
		if time.Now().After(deadline) || time.Since(stopped) > 40*time.Minute {
			t.Fatalf("the rule is not raised %v after the stop", amRound(time.Since(stopped)))
		}
		if p := amRuleProblem(c, "chute"); p != nil && len(p.Items) > 0 {
			problem, problemAt = p, time.Now()
			break
		}
		time.Sleep(5 * time.Second)
	}
	it := problem.Items[0]
	t.Logf("fact: [%s] the problem rule_crossed (%s) is in the API %v after the stop: %s, reading %s msg/s against a reference of %s an hour before, change %s %%",
		image, problem.Severity, amRound(problemAt.Sub(stopped)), it.Name, amFloat(it.Reading), amFloat(it.Ref), amFloat(it.Change))
	if it.Name != "steady" || it.Reading == nil || it.Ref == nil || it.Change == nil {
		t.Errorf("the problem lacks its value, its reference or its change: %+v", it)
	} else if *it.Ref < 20 || *it.Ref > 40 || *it.Change > -50 || *it.Reading > *it.Ref/2 {
		t.Errorf("the reference should be about 30 msg/s and the change under -50 %%: reading %v, reference %v, change %v", *it.Reading, *it.Ref, *it.Change)
	}
	waitFor(t, "the notification of the start of the rule", 10*time.Minute, func() bool { return len(hooks.of("rule_crossed", "start", "chute")) > 0 })
	start0 := hooks.of("rule_crossed", "start", "chute")[0]
	t.Logf("fact: [%s] the webhook receives the start of chute %v after the stop, %v after the problem was in the API (the notification says since %s)", image, amRound(start0.got.Sub(stopped)), amRound(start0.got.Sub(problemAt)), time.UnixMilli(start0.Since).Format("15:04:05"))
	if start0.Items == nil || !slices.Contains(start0.Items, "steady") {
		t.Errorf("the notification does not name the topic: %+v", start0)
	}

	// ---- the production starts again: the rule is over.
	time.Sleep(30 * time.Second)
	resumed := prod.set(true)
	t.Logf("--- the producer is started again at %s, %v after the stop", resumed.Format("15:04:05"), amRound(resumed.Sub(stopped)))
	var goneAt time.Time
	for goneAt.IsZero() {
		if time.Now().After(deadline) || time.Since(resumed) > 45*time.Minute {
			t.Fatalf("the rule is still raised %v after the resume", amRound(time.Since(resumed)))
		}
		if amRuleProblem(c, "chute") == nil {
			goneAt = time.Now()
			break
		}
		time.Sleep(5 * time.Second)
	}
	t.Logf("fact: [%s] the problem is gone from the API %v after the production started again", image, amRound(goneAt.Sub(resumed)))
	waitFor(t, "the notification of the end of the rule", 10*time.Minute, func() bool { return len(hooks.of("rule_crossed", "end", "chute")) > 0 })
	end0 := hooks.of("rule_crossed", "end", "chute")[0]
	t.Logf("fact: [%s] the webhook receives the end of chute %v after the production started again; whole run %v", image, amRound(end0.got.Sub(resumed)), amRound(time.Since(started)))
	if n := len(hooks.of("rule_crossed", "start", "chute")); n != 1 {
		t.Errorf("%d notifications of start for one fall", n)
	}
	for _, n := range hooks.all() {
		t.Logf("fact: [%s] the webhook received %s %s %s (%s), %v after the stop", image, n.Phase, n.Kind, n.Subject, n.Severity, amRound(n.got.Sub(stopped)))
	}
}
