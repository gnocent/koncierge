package clusters

import (
	"encoding/json"
	"strings"
	"testing"

	"koncierge/internal/security"
)

const kafkaYAML = "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    actions: {enabled: true, security: true}\n"

type kafkaPlan struct {
	Blockers []note `json:"blockers"`
	Kafka    *struct {
		Command string `json:"command"`
		File    string `json:"file"`
		Traced  bool   `json:"traced"`
	} `json:"kafka"`
}

func (r *rig) kafkaPlan(body actionBody) (kafkaPlan, string) {
	r.t.Helper()
	raw := r.rawPlan(body)
	var p kafkaPlan
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		r.t.Fatal(err)
	}
	return p, raw
}

func TestPlanGivesTheKafkaCommand(t *testing.T) {
	r := rigWith(t, kafkaYAML)
	r.run(1)
	acl := aclOf(security.Topic, security.Literal, "orders", "User:it's $me", security.Read, security.Allow)
	r.apply(actionBody{Kind: actACLCreate, ACLs: []security.ACL{acl}})
	r.apply(actionBody{Kind: actSCRAMUpsert, User: "bob", Mechanism: "SCRAM-SHA-256", Iterations: 4096})
	ent := []security.QuotaEntity{{Type: "user", Name: "bob"}}
	r.apply(actionBody{Kind: actQuotaSet, Entity: ent, Limits: map[string]float64{"producer_byte_rate": 1e6}})

	var bodies []actionBody
	for name, c := range map[string]struct {
		body actionBody
		want []string
		file string
	}{
		"acl.create": {actionBody{Kind: actACLCreate, ACLs: []security.ACL{aclOf(security.Topic, security.Literal, "t", "User:alice", security.Write, security.Allow)}},
			[]string{"kafka-acls.sh --bootstrap-server kafka-", "--command-config admin.properties", "--add", "--allow-principal User:alice", "--operation Write"}, ""},
		"acl.create of a recipe": {actionBody{Kind: actACLCreate, Recipe: &security.Recipe{Kind: security.Consumer, Principal: "User:alice", Topic: "t", Group: "g"}},
			[]string{"--consumer --topic t", "--group g"}, ""},
		"acl.delete": {actionBody{Kind: actACLDelete, ACLs: []security.ACL{acl}},
			[]string{"--remove --force", "--allow-principal 'User:it'\\''s $me'", "--resource-pattern-type literal"}, ""},
		"scram.upsert": {actionBody{Kind: actSCRAMUpsert, User: "carol", Mechanism: "SCRAM-SHA-512", Iterations: 8192},
			[]string{"kafka-configs.sh", "--add-config-file account.properties", "--entity-name carol"}, "SCRAM-SHA-512=iterations=8192,password=<password>"},
		"scram.delete": {actionBody{Kind: actSCRAMDelete, User: "bob", Mechanism: "SCRAM-SHA-256"},
			[]string{"--delete-config SCRAM-SHA-256", "--entity-name bob"}, ""},
		"quota.set": {actionBody{Kind: actQuotaSet, Entity: ent, Limits: map[string]float64{"producer_byte_rate": 2e6}},
			[]string{"--add-config 'producer_byte_rate=2000000'", "--entity-type users --entity-name bob"}, ""},
		"quota.delete": {actionBody{Kind: actQuotaDelete, Entity: ent},
			[]string{"--delete-config producer_byte_rate", "--entity-type users --entity-name bob"}, ""},
	} {
		p, _ := r.kafkaPlan(c.body)
		if p.Kafka == nil {
			t.Errorf("%s: no command (%+v)", name, p.Blockers)
			continue
		}
		for _, s := range c.want {
			if !strings.Contains(p.Kafka.Command, s) {
				t.Errorf("%s: %q missing:\n%s", name, s, p.Kafka.Command)
			}
		}
		if p.Kafka.File != c.file {
			t.Errorf("%s: file %q, want %q", name, p.Kafka.File, c.file)
		}
		if p.Kafka.Traced {
			t.Errorf("%s: said traced while no ACL was collected", name)
		}
		bodies = append(bodies, c.body)
	}
	// The Journal follows the ACLs once they are collected, and never the accounts nor the quotas.
	r.c.coll.CollectACLs(r.ctx)
	for _, body := range bodies {
		if p, _ := r.kafkaPlan(body); p.Kafka == nil || p.Kafka.Traced != strings.HasPrefix(body.Kind, "acl.") {
			t.Errorf("%s: %+v", body.Kind, p.Kafka)
		}
	}
	// Accounts and quotas do not read the topology: the address is still the one of a broker.
	if p, _ := r.kafkaPlan(actionBody{Kind: actQuotaDelete, Entity: ent}); strings.Contains(p.Kafka.Command, "<broker:port>") {
		t.Errorf("the address of a broker is known: %s", p.Kafka.Command)
	}
}

func TestTheCommandHoldsThePlaceholderWithoutAReading(t *testing.T) {
	var c Cluster
	if got := c.brokerAddress(); got != "<broker:port>" {
		t.Errorf("no collector: %q", got)
	}
	r := rigWith(t, kafkaYAML)
	if r.c.coll.Latest().Topology != nil {
		t.Fatal("something was read already")
	}
	if got := r.c.brokerAddress(); got != "<broker:port>" {
		t.Errorf("nothing read yet: %q", got)
	}
}

func TestABlockedPlanGivesNoCommand(t *testing.T) {
	r := rigWith(t, kafkaYAML)
	r.run(1)
	quota := actionBody{Kind: actQuotaSet, Entity: []security.QuotaEntity{{Type: "user", Name: "bob"}}, Limits: map[string]float64{"producer_byte_rate": 1e6}}
	r.apply(quota)
	for name, body := range map[string]actionBody{
		"an ACL that says nothing":     {Kind: actACLCreate, ACLs: []security.ACL{{}}},
		"an account with a bad name":   {Kind: actSCRAMUpsert, User: " x"},
		"a quota of no limit":          {Kind: actQuotaSet, Entity: []security.QuotaEntity{{Type: "user", Name: "bob"}}},
		"an account that is not there": {Kind: actSCRAMDelete, User: "ghost", Mechanism: "SCRAM-SHA-512"},
		// What follows is composed before it is blocked.
		"a quota as it is": quota,
	} {
		p, raw := r.kafkaPlan(body)
		if len(p.Blockers) == 0 || p.Kafka != nil || strings.Contains(raw, "kafka-") {
			t.Errorf("%s: %+v %s", name, p.Blockers, raw)
		}
	}
}

// The right that Koncierge refuses to take from itself is not handed as a command either.
func TestTheRightThatKonciergeKeepsHasNoCommand(t *testing.T) {
	r := declaringRig(t)
	own := aclOf(security.Cluster, security.Literal, security.ClusterName, dnApp, security.Alter, security.Allow)
	r.apply(actionBody{Kind: actACLCreate, ACLs: []security.ACL{own}})
	remove := func() string {
		status, out := r.root.do("POST", "/api/v1/clusters/demo/actions/plan", actionBody{Kind: actACLDelete, ACLs: []security.ACL{own}})
		if status != 200 {
			t.Fatalf("%d %s", status, out)
		}
		return out
	}
	if out := remove(); !strings.Contains(out, "kafka-acls.sh") {
		t.Fatalf("the right of somebody else: %s", out)
	}
	r.byCertificate(dnApp)
	if out := remove(); !strings.Contains(out, "koncierge_loses_right") || strings.Contains(out, "kafka-acls.sh") {
		t.Errorf("its own: %s", out)
	}
}

func TestThePasswordIsNowhereInThePlan(t *testing.T) {
	r := rigWith(t, kafkaYAML)
	r.run(1)
	const secret = "typed-secret-for-the-command-0451"
	p, raw := r.kafkaPlan(actionBody{Kind: actSCRAMUpsert, User: "bob", Password: secret})
	if p.Kafka == nil || strings.Contains(raw, secret) || !strings.Contains(p.Kafka.File, "<password>") {
		t.Errorf("%+v %s", p.Kafka, raw)
	}
}

// A request that waits keeps what was asked, never the copy of a command made for the preview.
func TestAKeptRequestHasNoCommand(t *testing.T) {
	r, _ := newScramRig(t)
	got, _ := r.submitAccount("dave", "")
	if b, _ := json.Marshal(got); strings.Contains(string(b), "kafka-") {
		t.Errorf("the request: %s", b)
	}
	if strings.Contains(string(r.raw()), "kafka-configs.sh") {
		t.Error("a command is in the base")
	}
}
