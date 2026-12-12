//go:build bench

package recette

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"

	"koncierge/internal/config"
	"koncierge/internal/registry"
	"koncierge/internal/registry/decode"
	"koncierge/internal/registry/fake"
)

// Criteria 2 and 3 of the v13 on a real Kafka: the approval of the actions and
// the masking of the fields of the messages, through the API of a Koncierge that
// runs for real, behind a real OpenLDAP. The bench is the mini-bench of the
// security (banc-consoles/secure: one broker with SASL and TLS, the SCRAM
// accounts that Koncierge makes can sign in there), Koncierge signs in to it as
// the super user admin (PLAIN), and an OpenLDAP of the bench (the image
// koncierge-banc-ldap, in a container of its own, on 127.0.0.1:1390) holds three
// operators: auteur, approbateur and exempte, the last one in a group that
// masking.exempt.groups names. The Schema Registry is the in-memory registry of
// internal/registry/fake behind a local HTTP server, because the image of
// Confluent is not always on the workstation and the registry is not what this
// recipe tries (recette/pass-eco.sh proves Koncierge against the real one): the
// messages are written by a real producer (franz-go) in the wire format of
// the registry.
//
// The oracles are Kafka itself: kafka-topics.sh and kafka-configs.sh of the
// container, and a client that signs in with the SCRAM password. The facts that
// the run finds out are logged as "fact: ..." lines.
//
// The v26 adds the approval of a gesture of messages (message.produce with `messages`, family messages, actions.produce open):
// the approver reads the messages that they approve through the masking of their own rights (auteur reads what they typed,
// approbateur reads the e-mail and a header masked, exempte reads it all), nothing of the content is in the journal, the log
// or the files of Koncierge once the request is decided, and what the approval writes is where the preview said, with the
// header of Koncierge, in the clear as it was typed.

const (
	govLDAPPort  = "1390"
	govLDAPURL   = "ldap://127.0.0.1:" + govLDAPPort
	govLDAPName  = "kc-ldap-gov"
	govBase      = "dc=banc,dc=local"
	govOperators = "cn=koncierge-operators,ou=groups," + govBase
	govExempt    = "cn=koncierge-exempt,ou=groups," + govBase
	govEmail     = "jean@example.com"
	govMasked    = "j•••@example.com"
	govCustomer  = `{"id":"X1","customer":{"email":"` + govEmail + `","name":"Dupont"}}`
	govAvro      = `{"type":"record","name":"Order","fields":[{"name":"id","type":"string"},{"name":"customer","type":{"type":"record","name":"Customer","fields":[{"name":"email","type":"string"},{"name":"name","type":"string"}]}}]}`
	govProto     = `syntax = "proto3";
package shop.payments;

message Payment {
  string id = 1;
  Customer customer = 2;
}

message Customer {
  string email = 1;
  string name = 2;
}
`
)

// govLDAPUp starts the OpenLDAP of the bench in a container of its own (never
// the one of the main bench, which it leaves alone), adds the three operators and
// the group of the exempted, and removes the container at the end of the test.
func govLDAPUp(t *testing.T) {
	t.Helper()
	down := func() { exec.Command("docker", "rm", "-f", "-v", govLDAPName).Run() }
	down()
	t.Cleanup(down)
	if out, err := exec.Command("docker", "run", "-d", "--pull", "never", "--name", govLDAPName, "-p", "127.0.0.1:"+govLDAPPort+":389", "koncierge-banc-ldap").CombinedOutput(); err != nil {
		t.Fatalf("docker run %s: %v\n%s", govLDAPName, err, out)
	}
	whoami := func() bool {
		return exec.Command("docker", "exec", govLDAPName, "ldapwhoami", "-x", "-H", "ldap://localhost",
			"-D", "cn=koncierge,ou=services,"+govBase, "-w", "koncierge-banc").Run() == nil
	}
	waitFor(t, "the directory to answer", 90*time.Second, whoami)
	var ldif strings.Builder
	for _, u := range []string{"auteur", "approbateur", "exempte"} {
		fmt.Fprintf(&ldif, "dn: uid=%[1]s,ou=people,%[2]s\nobjectClass: inetOrgPerson\nuid: %[1]s\ncn: %[1]s\nsn: Recette\nuserPassword: %[1]s-banc\n\n", u, govBase)
	}
	fmt.Fprintf(&ldif, "dn: %s\nchangetype: modify\nadd: member\nmember: uid=auteur,ou=people,%s\nmember: uid=approbateur,ou=people,%s\nmember: uid=exempte,ou=people,%s\n\n", govOperators, govBase, govBase, govBase)
	fmt.Fprintf(&ldif, "dn: %s\nobjectClass: groupOfNames\ncn: koncierge-exempt\nmember: uid=exempte,ou=people,%s\n", govExempt, govBase)
	cmd := exec.Command("docker", "exec", "-i", govLDAPName, "ldapmodify", "-x", "-c", "-H", "ldap://localhost", "-D", "cn=admin,"+govBase, "-w", "admin-banc", "-a")
	cmd.Stdin = strings.NewReader(ldif.String())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ldapmodify: %v\n%s", err, out)
	}
}

// govRegistry serves a registry in memory with the schemas of two topics, and
// encodes values in its wire format.
type govRegistry struct {
	fake *fake.Registry
	url  string
	enc  *decode.Decoder
}

func govRegistryUp(t *testing.T) *govRegistry {
	t.Helper()
	fr := fake.New()
	fr.Add("gov-avro-value", fake.Avro, govAvro)
	fr.Add("gov-proto-value", fake.Protobuf, govProto)
	srv := httptest.NewServer(fr)
	t.Cleanup(srv.Close)
	client, err := registry.New(config.SchemaRegistry{URLs: []string{srv.URL}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return &govRegistry{fake: fr, url: srv.URL, enc: decode.New(client, nil)}
}

func (g *govRegistry) encode(t *testing.T, topic, js string) []byte {
	t.Helper()
	out, err := g.enc.Encode(context.Background(), g.fake.ID(topic+"-value", 1), []byte(js))
	if err != nil {
		t.Fatalf("encode for %s: %v", topic, err)
	}
	return out
}

// govApproval is a request as the API gives it.
type govApproval struct {
	ID        int64  `json:"id"`
	Kind      string `json:"kind"`
	Author    string `json:"author"`
	State     string `json:"state"`
	DecidedBy string `json:"decided_by"`
	CanDecide bool   `json:"can_decide"`
}

type govSubmitted struct {
	Approval          govApproval `json:"approval"`
	GeneratedPassword string      `json:"generated_password"`
}

type govDetail struct {
	govApproval
	CanApprove bool `json:"can_approve"`
	PreviewNow *struct {
		Fingerprint string       `json:"fingerprint"`
		Confirm     string       `json:"confirm"`
		Blockers    []actionNote `json:"blockers"`
		Error       *struct {
			Error string `json:"error"`
		} `json:"error"`
	} `json:"preview_now"`
}

// govPerson is one operator signed in to Koncierge.
type govPerson struct {
	name string
	run  *secureRun
}

func (p *govPerson) cluster(rest string) string { return "/api/v1/clusters/gov" + rest }

// request asks for an action with its plan, like the interface does.
func (p *govPerson) request(a action) (int, []byte) {
	p.run.t.Helper()
	asked := action{}
	for k, v := range a {
		if k != "reason" { // the reason goes with the execution, not with the preview
			asked[k] = v
		}
	}
	pl := p.run.plan("gov", asked)
	if len(pl.Blockers) != 0 {
		p.run.t.Fatalf("%v is blocked: %+v", a["kind"], pl.Blockers)
	}
	return p.run.execute("gov", a, pl)
}

func (p *govPerson) detail(id int64) govDetail {
	p.run.t.Helper()
	var d govDetail
	if status := p.run.c.get(p.cluster(fmt.Sprintf("/approvals/%d", id)), &d); status != 200 {
		p.run.t.Fatalf("%s reads the request %d: %d", p.name, id, status)
	}
	return d
}

// approve approves a request with the fingerprint and the name of its preview of now.
func (p *govPerson) approve(id int64) (int, []byte) {
	p.run.t.Helper()
	d := p.detail(id)
	body := map[string]any{"fingerprint": "not-seen"}
	if d.PreviewNow != nil {
		body["fingerprint"] = d.PreviewNow.Fingerprint
		if d.PreviewNow.Confirm != "" {
			body["confirm"] = d.PreviewNow.Confirm
		}
	}
	return p.run.c.do("POST", p.cluster(fmt.Sprintf("/approvals/%d/approve", id)), body)
}

// messages reads the page of the first partition of a topic as the person.
func (p *govPerson) messages(topic, query string) []messageGov {
	p.run.t.Helper()
	var page struct {
		Items []messageGov `json:"items"`
	}
	path := p.cluster("/topics/" + topic + "/messages?partition=0&offset=0&limit=20" + query)
	if status := p.run.c.get(path, &page); status != 200 {
		p.run.t.Fatalf("%s reads %s: %d", p.name, topic, status)
	}
	return page.Items
}

type messageGov struct {
	Value struct {
		Text   string `json:"text"`
		Format string `json:"format"`
		Schema *struct {
			Type string `json:"type"`
		} `json:"schema"`
	} `json:"value"`
	Masked []json.RawMessage `json:"masked"`
}

// govTopics lists the topics of the broker by the tool of Kafka.
func govTopics(b *secureBench) []string {
	return strings.Fields(b.tool("kafka-topics.sh", "--list"))
}

// TestGovernanceOnARealKafka plays the criteria 2 and 3 of the v13 on a real broker and a real directory.
func TestGovernanceOnARealKafka(t *testing.T) {
	image := env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0")
	t.Logf("fact: image %s", image)
	b := secureUp(t)
	govLDAPUp(t)
	reg := govRegistryUp(t)
	ctx := context.Background()

	// --- the bench: the topics and the messages, written by a real producer ---
	for _, name := range []string{"gov-doomed", "gov-conf", "gov-json", "gov-avro", "gov-proto"} {
		b.topic(name, 1, nil)
	}
	b.topic(govBatchTopic, 3, nil)
	b.produce("gov-doomed", 0, 1, nil)
	write := func(topic string, value []byte) {
		t.Helper()
		if err := b.admin.ProduceSync(ctx, &kgo.Record{Topic: topic, Partition: 0, Key: []byte("k1"), Value: value}).FirstErr(); err != nil {
			t.Fatalf("produce on %s: %v", topic, err)
		}
	}
	write("gov-json", []byte(govCustomer))
	write("gov-avro", reg.encode(t, "gov-avro", govCustomer))
	write("gov-proto", reg.encode(t, "gov-proto", govCustomer))

	// --- Koncierge, with approvals on destructive and security, masking, the directory ---
	authAndMasking := fmt.Sprintf(`auth:
  mode: ldap
  ldap:
    url: %s
    bind_dn: cn=koncierge,ou=services,%s
    bind_password: koncierge-banc
    user_base_dn: ou=people,%s
    group_base_dn: ou=groups,%s
    operator_groups: ["%s"]
masking:
  rules:
    - {name: pii-email, topics: [gov-json, gov-avro, gov-proto, gov-batch], fields: [value.customer.email], method: email, category: pii}
    - {name: secret-token, topics: [gov-batch], fields: ["headers.x-token"], method: all, category: secret}
  exempt:
    groups: ["%s"]
`, govLDAPURL, govBase, govBase, govBase, govOperators, govExempt)
	cluster := fmt.Sprintf(`  - id: gov
    name: gov
    bootstrap: [%s]
    sasl: {mechanism: PLAIN, username: admin, password: admin-banc}
    tls: {enabled: true, ca_file: %s}
    collect: {topology_interval: 2s, offsets_interval: 2s, config_interval: 2s}
    schema_registry: {urls: [%s]}
    actions: {enabled: true, security: true, produce: true, approval: [destructive, security, messages]}
`, secureBroker, b.ca, reg.url)
	s := start(t, authAndMasking, cluster)
	tp := &tap{next: http.DefaultTransport}
	person := func(name string) *govPerson {
		c := s.client()
		c.http.Transport = tp
		if status, role := c.login(name, name+"-banc"); status != 200 || role != "operator" {
			t.Fatalf("%s signs in: %d %s", name, status, role)
		}
		return &govPerson{name: name, run: &secureRun{t: t, b: b, s: s, c: c, tap: tp, image: image}}
	}
	auteur, approbateur, exempte := person("auteur"), person("approbateur"), person("exempte")
	var sum summary
	waitFor(t, "the first reading", 60*time.Second, func() bool {
		return auteur.run.c.get(auteur.cluster("/summary"), &sum) == 200 && sum.Counts.Topics >= 5
	})

	t.Logf("--- criterion 2: a deletion waits for a second operator")
	doomed := action{"kind": "topic.delete", "topic": "gov-doomed", "reason": "recette: nobody reads it"}
	status, body := auteur.request(doomed)
	var asked govSubmitted
	if status != 202 || json.Unmarshal(body, &asked) != nil || asked.Approval.State != "pending" || asked.Approval.Author != "auteur" {
		t.Fatalf("topic.delete by auteur: %d %s", status, body)
	}
	t.Logf("fact: topic.delete by auteur answers 202, request %d pending", asked.Approval.ID)
	if !slices.Contains(govTopics(b), "gov-doomed") {
		t.Fatalf("the topic is gone from Kafka before any approval")
	}
	if status, body := auteur.approve(asked.Approval.ID); status != 403 || !strings.Contains(string(body), "approval_own") {
		t.Errorf("auteur approves his own request: %d %s", status, body)
	}
	var list struct {
		Items  []govApproval  `json:"items"`
		Counts map[string]int `json:"counts"`
	}
	if status := approbateur.run.c.get(approbateur.cluster("/approvals"), &list); status != 200 || len(list.Items) != 1 || !list.Items[0].CanDecide || list.Counts["pending"] != 1 {
		t.Errorf("approbateur lists the pending requests: %d %+v", status, list)
	}
	if d := auteur.detail(asked.Approval.ID); d.CanDecide || d.CanApprove {
		t.Errorf("auteur can decide his own request: %+v", d)
	}
	if d := approbateur.detail(asked.Approval.ID); !d.CanApprove || d.PreviewNow == nil || d.PreviewNow.Fingerprint == "" || d.PreviewNow.Confirm != "gov-doomed" {
		t.Fatalf("approbateur cannot approve: %+v", d)
	}
	if !slices.Contains(govTopics(b), "gov-doomed") {
		t.Fatalf("the topic is gone from Kafka before the approval")
	}
	if status, body := approbateur.approve(asked.Approval.ID); status != 200 {
		t.Fatalf("approbateur approves: %d %s", status, body)
	}
	waitFor(t, "the topic to be gone from Kafka", 30*time.Second, func() bool { return !slices.Contains(govTopics(b), "gov-doomed") })
	t.Logf("fact: after the approval by approbateur, kafka-topics.sh no longer lists gov-doomed")
	var done govApproval
	if st := auteur.run.c.get(auteur.cluster(fmt.Sprintf("/approvals/%d", asked.Approval.ID)), &done); st != 200 || done.State != "executed" || done.DecidedBy != "approbateur" {
		t.Errorf("the request after the approval: %d %+v", st, done)
	}
	if status, body := approbateur.approve(asked.Approval.ID); status != 409 {
		t.Errorf("a request is decided once: %d %s", status, body)
	}

	t.Logf("--- criterion 2: an account of SCRAM waits for a second operator, and its password is nowhere")
	account := action{"kind": "scram.upsert", "user": "gov-app"}
	revealedAt := tp.count() // the answer to the request is the one response that gives the password
	status, body = auteur.request(account)
	var scramAsk govSubmitted
	if status != 202 || json.Unmarshal(body, &scramAsk) != nil || len(scramAsk.GeneratedPassword) < 20 {
		t.Fatalf("scram.upsert by auteur: %d %s", status, body)
	}
	password := scramAsk.GeneratedPassword
	t.Logf("fact: scram.upsert without a password answers 202 with a generated password of %d characters", len(password))
	if b.signsIn("gov-app", password) {
		t.Errorf("the account signs in before the approval")
	}
	before := b.tool("kafka-configs.sh", "--describe", "--entity-type", "users", "--entity-name", "gov-app")
	if strings.Contains(before, "SCRAM-SHA-512") {
		t.Errorf("Kafka holds a credential before the approval: %s", before)
	}
	if status, body := approbateur.approve(scramAsk.Approval.ID); status != 200 {
		t.Fatalf("approbateur approves the account: %d %s", status, body)
	}
	waitFor(t, "the approved account to sign in", 30*time.Second, func() bool { return b.signsIn("gov-app", password) })
	if b.signsIn("gov-app", password+"x") {
		t.Errorf("the broker takes a password that is not the one")
	}
	after := b.tool("kafka-configs.sh", "--describe", "--entity-type", "users", "--entity-name", "gov-app")
	t.Logf("fact: after the approval Kafka lists the credential of gov-app as: %s", strings.TrimSpace(after))
	if !strings.Contains(after, "SCRAM-SHA-512=iterations=8192") {
		t.Errorf("the credential on the broker: %s", after)
	}

	t.Logf("--- criterion 2: a family that is not listed runs at once")
	conf := action{"kind": "topic.config", "topic": "gov-conf", "config": map[string]any{"retention.ms": "3600000"}}
	pl := auteur.run.plan("gov", conf)
	if pl.Destructive || len(pl.Blockers) != 0 {
		t.Fatalf("the plan of topic.config: %+v", pl)
	}
	if status, body := auteur.run.execute("gov", conf, pl); status != 200 {
		t.Fatalf("topic.config by auteur: %d %s", status, body)
	}
	cfg, _ := b.topicConfigs("gov-conf")
	t.Logf("fact: topic.config answers 200 and Kafka holds retention.ms=%s on gov-conf", cfg["retention.ms"])
	if cfg["retention.ms"] != "3600000" {
		t.Errorf("the configuration on the broker: %v", cfg)
	}

	t.Logf("--- criterion 2: the audit names both operators")
	var trail []struct {
		Actor   string          `json:"actor"`
		Action  string          `json:"action"`
		Target  string          `json:"target"`
		Details json.RawMessage `json:"details"`
	}
	getAudit := func() {
		trail = nil
		if status := approbateur.run.c.get("/api/v1/audit?limit=500", &trail); status != 200 {
			t.Fatalf("audit: %d", status)
		}
	}
	getAudit()
	has := func(actor, action string, in ...string) bool {
		return slices.ContainsFunc(trail, func(e struct {
			Actor   string          `json:"actor"`
			Action  string          `json:"action"`
			Target  string          `json:"target"`
			Details json.RawMessage `json:"details"`
		}) bool {
			if e.Actor != actor || e.Action != action {
				return false
			}
			for _, s := range in {
				if !strings.Contains(string(e.Details)+e.Target, s) {
					return false
				}
			}
			return true
		})
	}
	if !has("auteur", "approval.request", "topic.delete") || !has("auteur", "approval.request", "scram.upsert") {
		t.Errorf("the audit does not hold the requests of auteur")
	}
	if !has("approbateur", "action.topic.delete", `"requested_by":"auteur"`, "gov-doomed") {
		t.Errorf("no action.topic.delete by approbateur with requested_by auteur")
	}
	if !has("approbateur", "action.scram.upsert", `"requested_by":"auteur"`, "gov-app") {
		t.Errorf("no action.scram.upsert by approbateur with requested_by auteur")
	}
	if !has("auteur", "action.topic.config", "gov-conf") {
		t.Errorf("no action.topic.config by auteur")
	}
	t.Logf("fact: the audit names both operators: action.topic.delete and action.scram.upsert by approbateur with requested_by auteur, action.topic.config by auteur")

	t.Logf("--- criterion 3: the e-mail is masked, in JSON, Avro and Protobuf, but for the exempted group")
	for _, tc := range []struct{ topic, schema string }{{"gov-json", ""}, {"gov-avro", "AVRO"}, {"gov-proto", "PROTOBUF"}} {
		for _, p := range []*govPerson{auteur, approbateur} {
			items := p.messages(tc.topic, "")
			if len(items) != 1 {
				t.Fatalf("%s reads %s: %d messages", p.name, tc.topic, len(items))
			}
			m := items[0]
			if strings.Contains(m.Value.Text, "jean@") || !strings.Contains(m.Value.Text, `"email": "`+govMasked+`"`) || !strings.Contains(m.Value.Text, `"name": "Dupont"`) {
				t.Errorf("%s reads %s: %s", p.name, tc.topic, m.Value.Text)
			}
			if len(m.Masked) == 0 {
				t.Errorf("%s reads %s: the message does not say what was masked", p.name, tc.topic)
			}
			// A value masked field by field tells nothing of its schema, neither id, subject nor version (v30 C1b).
			if m.Value.Schema != nil {
				t.Errorf("%s reads %s masked: schema %+v", p.name, tc.topic, m.Value.Schema)
			}
		}
		items := exempte.messages(tc.topic, "")
		if len(items) != 1 || !strings.Contains(items[0].Value.Text, `"email": "`+govEmail+`"`) || len(items[0].Masked) != 0 {
			t.Errorf("exempte reads %s: %+v", tc.topic, items)
		} else if s := items[0].Value.Schema; (tc.schema == "") != (s == nil) || (s != nil && s.Type != tc.schema) {
			t.Errorf("exempte reads %s: schema %+v", tc.topic, s)
		}
		// A filter on the e-mail in the clear finds nothing for an account that is masked.
		if n := len(auteur.messages(tc.topic, "&value="+govEmail)); n != 0 {
			t.Errorf("auteur filters %s on the clear e-mail: %d messages", tc.topic, n)
		}
		if n := len(exempte.messages(tc.topic, "&value="+govEmail)); n != 1 {
			t.Errorf("exempte filters %s on the clear e-mail: %d messages", tc.topic, n)
		}
	}
	t.Logf("fact: in gov-json, gov-avro (registry) and gov-proto (registry), auteur and approbateur read %s, exempte (group koncierge-exempt of the directory) reads %s; a filter on %s finds 0 messages for auteur and 1 for exempte", govMasked, govEmail, govEmail)
	govFieldAndExportOfTheV18(t, b, auteur, exempte)
	govGestureApproval(t, b, auteur, approbateur, exempte)
	getAudit()
	masked, clear := 0, 0
	for _, e := range trail {
		if e.Action != "messages.read" {
			continue
		}
		switch {
		case e.Actor == "exempte" && bytes.Contains(e.Details, []byte(`"masked":false`)):
			clear++
		case e.Actor != "exempte" && bytes.Contains(e.Details, []byte(`"masked":true`)):
			masked++
		default:
			t.Errorf("a reading of %s whose audit says otherwise: %s", e.Actor, e.Details)
		}
	}
	if masked == 0 || clear == 0 {
		t.Errorf("the audit of the readings: %d masked, %d in the clear", masked, clear)
	}
	t.Logf("fact: the audit of the readings tells %d masked and %d in the clear", masked, clear)

	t.Logf("--- criterion 2: the password of the account is nowhere")
	for i, resp := range tp.seen {
		n := bytes.Count(resp.body, []byte(password))
		switch {
		case i >= revealedAt && n == 1 && resp.status == 202 && resp.method == "POST" && strings.HasSuffix(resp.path, "/actions/execute"):
		case n > 0:
			t.Errorf("the password is in the answer to %s %s (%d)", resp.method, resp.path, resp.status)
		}
	}
	given := 0
	for _, resp := range tp.seen {
		if bytes.Contains(resp.body, []byte(password)) {
			given++
		}
	}
	if given != 1 {
		t.Errorf("%d answers give the password, wanted 1", given)
	}
	getAudit()
	if raw, _ := json.Marshal(trail); bytes.Contains(raw, []byte(password)) {
		t.Errorf("the password is in the audit")
	}
	t.Logf("fact: %d responses of the API read, one of them gives the password, the audit (%d entries) does not hold it", len(tp.seen), len(trail))
	s.cmd.Process.Kill()
	s.cmd.Wait()
	hits, files, size := scanFor(s.dataDir, append([]string{password}, govGestureSecrets...))
	t.Logf("fact: %d files of the data directory read (%d bytes), WAL included", files, size)
	if files == 0 {
		t.Errorf("no file in the data directory %s", s.dataDir)
	}
	if len(hits) > 0 {
		t.Errorf("the password, or the content of the gesture of messages, is in the files: %v", hits)
	}
	for _, secret := range append([]string{password}, govGestureSecrets...) {
		if strings.Contains(s.log.String(), secret) {
			t.Errorf("a secret (%.6s...) is in the log of Koncierge", secret)
		}
	}
	t.Logf("fact: %d bytes of log read", s.log.Len())
	probe := t.TempDir()
	os.WriteFile(filepath.Join(probe, "x-wal"), []byte("..."+password+"..."), 0o600)
	if hits, _, _ := scanFor(probe, []string{password}); len(hits) != 1 {
		t.Errorf("the search of the files does not find a password that is there: %v", hits)
	}
}
