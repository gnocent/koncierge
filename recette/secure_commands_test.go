//go:build bench

package recette

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/security"
)

// The commands that Koncierge gives to copy (internal/security/command.go), on a real Kafka: each is
// pasted in a shell of the broker as a person would, then the cluster is read back by the Admin API
// and compared with what Koncierge meant to write.

const (
	pasteDir = "/tmp/paste"
	pasteEnd = "the paste went to its end"
)

// paste gives a text to a shell of the broker by its standard input, where a terminal puts it: a
// tool that asks a question takes the next line for the answer, and the last line then never runs.
func (b *secureBench) paste(text string, files map[string]string) string {
	b.t.Helper()
	files = maps.Clone(files)
	if files == nil {
		files = map[string]string{}
	}
	files["admin.properties"] = "security.protocol=PLAINTEXT\n"
	for name, content := range files {
		w := exec.Command("docker", "exec", "-i", "kafka-secure", "sh", "-c", "mkdir -p "+pasteDir+" && cat > "+pasteDir+"/"+name)
		w.Stdin = strings.NewReader(content)
		if out, err := w.CombinedOutput(); err != nil {
			b.t.Fatalf("%s: %v\n%s", name, err, out)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	c := exec.CommandContext(ctx, "docker", "exec", "-i", "-e", "JMX_PORT=", "-e", "KAFKA_JMX_PORT=", "-w", pasteDir, "kafka-secure", "bash")
	c.Stdin = strings.NewReader("export PATH=$PATH:/opt/kafka/bin\n" + text + " &&\necho " + pasteEnd + "\n")
	out, err := c.CombinedOutput()
	if err != nil || !strings.Contains(string(out), pasteEnd) {
		b.t.Errorf("the paste stopped (%v):\n%s\n---\n%s", err, text, out)
	}
	return string(out)
}

func aclKey(a security.ACL) string {
	return fmt.Sprintf("%s %s %q %q from %q %s %s", a.ResourceType, cmp.Or(a.Pattern, security.Literal), a.Name, a.Principal, a.Host, a.Permission, a.Operation)
}

// sameACLs compares the ACLs of the cluster with the ones wanted.
func (b *secureBench) sameACLs(cl *kafkaclient.Client, what string, want []security.ACL) {
	b.t.Helper()
	keys := func(list []security.ACL) map[string]bool {
		out := map[string]bool{}
		for _, a := range list {
			out[aclKey(a)] = true
		}
		return out
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	got, err := cl.ACLs(ctx)
	if err != nil {
		b.t.Fatal(err)
	}
	have, wanted := keys(got), keys(want)
	for _, k := range slices.Sorted(maps.Keys(wanted)) {
		if !have[k] {
			b.t.Errorf("%s: missing %s", what, k)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(have)) {
		if !wanted[k] {
			b.t.Errorf("%s: not asked for %s", what, k)
		}
	}
}

func TestCommandsOnARealKafka(t *testing.T) {
	b := secureUp(t)
	t.Logf("fact: image %s", env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0"))
	cl, err := kafkaclient.New(config.Cluster{ID: "commands", ClientID: "koncierge-commands", Bootstrap: []string{secureBroker},
		SASL: config.SASL{Mechanism: "PLAIN", Username: "admin", Password: "admin-banc"}, TLS: config.TLS{Enabled: true, CAFile: b.ca}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	const broker = "localhost:9095"

	t.Run("acl", func(t *testing.T) {
		b.t = t
		// Every operation that Koncierge offers on every type of resource, for names that a shell would read.
		names := map[security.ResourceType][]string{
			security.Topic:           {"pay.v1", "*"},
			security.Group:           {`group of "Ana" & co $HOME`, "pay-"},
			security.Cluster:         {security.ClusterName},
			security.TransactionalID: {"tx `id` 1;2", "d'été"},
			security.DelegationToken: {"token-1"},
			security.User:            {"User:CN=a b,O=c"},
		}
		who := []string{"User:simple", "User:CN=Ana O'Neil,OU=R&D $(touch owned) `touch owned`,O=Société \"Générale\"", security.WildcardPrincipal}
		var all []security.ACL
		for _, typ := range slices.Sorted(maps.Keys(names)) {
			for i, name := range names[typ] {
				for j, op := range security.Operations {
					a := security.ACL{ResourceType: typ, Pattern: security.Literal, Name: name, Principal: who[(i+j)%len(who)], Host: security.Wildcard, Operation: op, Permission: security.Allow}
					if j%3 == 1 {
						a.Host = "10.1.2.3"
					}
					if j%4 == 3 {
						a.Permission = security.Deny
					}
					if name == "pay-" {
						a.Pattern = security.Prefixed
					}
					if code, _ := a.Problem(); code == "" {
						all = append(all, a)
					}
				}
			}
		}
		t.Logf("fact: %d ACLs, %d commands", len(all), len(security.ACLCommands(broker, all, false)))
		b.paste(security.Chain(security.ACLCommands(broker, all, false)), nil)
		b.sameACLs(cl, "added", all)
		// A removal takes what it names and nothing else.
		half := all[:len(all)/2]
		b.paste(security.Chain(security.ACLCommands(broker, half, true)), nil)
		b.sameACLs(cl, "half removed", all[len(all)/2:])
		b.paste(security.Chain(security.ACLCommands(broker, all[len(all)/2:], true)), nil)
		b.sameACLs(cl, "removed", nil)
		if out, _ := exec.Command("docker", "exec", "kafka-secure", "sh", "-c", "find / -name owned -not -path '/proc/*' 2>/dev/null").Output(); len(out) > 0 {
			t.Errorf("a name ran as a command: %s", out)
		}
	})

	t.Run("recipe", func(t *testing.T) {
		b.t = t
		for _, r := range []security.Recipe{
			{Kind: security.Producer, Principal: "User:p1", Topic: "pay.v1"},
			{Kind: security.Producer, Principal: "User:p 2", Topic: "pay.v1", Host: "10.1.2.3", Idempotent: true},
			{Kind: security.Producer, Principal: "User:CN=p3,O=x", Topic: "pay.v1", Idempotent: true, TransactionalID: "tx 1"},
			{Kind: security.Producer, Principal: "User:p4", Topic: "pay.v1", TransactionalID: "tx-4"},
			{Kind: security.Consumer, Principal: "User:c1", Topic: "pay.v1", Group: "it's a group"},
			{Kind: security.Consumer, Principal: "User:c2", Topic: "pay.", TopicPattern: security.Prefixed, Group: "g"},
			{Kind: security.Consumer, Principal: "User:c3", Topic: "*", Group: "*"},
		} {
			want, code, detail := r.ACLs()
			if code != "" {
				t.Fatalf("%+v: %s %s", r, code, detail)
			}
			text, whole := security.RecipeCommand(broker, r)
			if !whole {
				t.Logf("fact: no command of its own for %+v, its ACLs are written one by one", r)
				text = security.Chain(security.ACLCommands(broker, want, false))
			}
			b.paste(text, nil)
			b.sameACLs(cl, text, want)
			b.paste(security.Chain(security.ACLCommands(broker, want, true)), nil)
			b.sameACLs(cl, "removed after "+text, nil)
		}
	})

	t.Run("account", func(t *testing.T) {
		b.t = t
		mechanisms := func(user string) []security.SCRAMMechanism {
			t.Helper()
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			list, err := cl.SCRAMUsers(ctx)
			if err != nil {
				t.Fatal(err)
			}
			for _, u := range list {
				if u.Name == user {
					return u.Mechanisms
				}
			}
			return nil
		}
		for _, user := range []string{"paie", "it's $HOME", "CN=a b,O=c"} {
			for _, password := range []string{"simple-Pass.1", "with = and , and ; and : and #", "with a \\ and é"} {
				cmd := security.SCRAMCommand(broker, user, "SCRAM-SHA-512", 8192, false)
				file := strings.Replace(cmd.File, security.PasswordPlaceholder, password, 1)
				b.paste(cmd.Text, map[string]string{security.AccountFile: file + "\n"})
				if got := mechanisms(user); len(got) != 1 || got[0].Mechanism != "SCRAM-SHA-512" || got[0].Iterations != 8192 {
					t.Errorf("%q: %+v", user, got)
				}
				in := b.signsIn(user, password)
				if plain := !strings.ContainsAny(password, "\\é"); plain && !in {
					t.Errorf("%q does not sign in with %q", user, password)
				} else if !plain {
					t.Logf("fact: %q written as it is in the file, the account signs in: %v", password, in)
				}
			}
			// The same account with the two mechanisms, then one less.
			cmd := security.SCRAMCommand(broker, user, "SCRAM-SHA-256", 4096, false)
			b.paste(cmd.Text, map[string]string{security.AccountFile: strings.Replace(cmd.File, security.PasswordPlaceholder, "other-1", 1) + "\n"})
			if got := mechanisms(user); len(got) != 2 {
				t.Errorf("%q with two mechanisms: %+v", user, got)
			}
			b.paste(security.SCRAMCommand(broker, user, "SCRAM-SHA-512", 0, true).Text, nil)
			if got := mechanisms(user); len(got) != 1 || got[0].Mechanism != "SCRAM-SHA-256" {
				t.Errorf("%q with one mechanism less: %+v", user, got)
			}
			b.paste(security.SCRAMCommand(broker, user, "SCRAM-SHA-256", 0, true).Text, nil)
			if got := mechanisms(user); len(got) != 0 {
				t.Errorf("%q removed: %+v", user, got)
			}
		}
	})

	t.Run("quota", func(t *testing.T) {
		b.t = t
		read := func(entity []security.QuotaEntity) map[string]float64 {
			t.Helper()
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			list, err := cl.Quotas(ctx)
			if err != nil {
				t.Fatal(err)
			}
			for _, q := range list {
				if len(q.Entity) == len(entity) && !slices.ContainsFunc(entity, func(e security.QuotaEntity) bool { return !slices.Contains(q.Entity, e) }) {
					return q.Values
				}
			}
			return nil
		}
		user := func(n string) security.QuotaEntity { return security.QuotaEntity{Type: security.QuotaUser, Name: n} }
		client := func(n string) security.QuotaEntity {
			return security.QuotaEntity{Type: security.QuotaClientID, Name: n}
		}
		bytes := map[string]float64{"producer_byte_rate": 10485760, "consumer_byte_rate": 1000000000000, "request_percentage": 12.5, "controller_mutation_rate": 0.5}
		for _, tc := range []struct {
			entity []security.QuotaEntity
			set    map[string]float64
		}{
			{[]security.QuotaEntity{user("paie")}, bytes},
			{[]security.QuotaEntity{user("CN=Ana O'Neil,OU=R&D,O=x")}, bytes},
			{[]security.QuotaEntity{user("")}, bytes},
			{[]security.QuotaEntity{client("app 1")}, bytes},
			{[]security.QuotaEntity{client("")}, bytes},
			{[]security.QuotaEntity{client("app 1"), user("paie")}, bytes},
			{[]security.QuotaEntity{user("paie"), client("")}, bytes},
			{[]security.QuotaEntity{user(""), client("")}, bytes},
			{[]security.QuotaEntity{{Type: security.QuotaIP, Name: "10.1.2.3"}}, map[string]float64{"connection_creation_rate": 20}},
			{[]security.QuotaEntity{{Type: security.QuotaIP, Name: ""}}, map[string]float64{"connection_creation_rate": 20}},
		} {
			b.paste(security.QuotaCommand(broker, tc.entity, tc.set, nil), nil)
			if got := read(tc.entity); !maps.Equal(got, tc.set) {
				t.Errorf("%+v: %v; want %v", tc.entity, got, tc.set)
			}
			keys := slices.Sorted(maps.Keys(tc.set))
			b.paste(security.QuotaCommand(broker, tc.entity, nil, keys[:1]), nil)
			left := maps.Clone(tc.set)
			delete(left, keys[0])
			if got := read(tc.entity); len(got) != len(left) || len(left) > 0 && !maps.Equal(got, left) {
				t.Errorf("%+v, %s removed: %v; want %v", tc.entity, keys[0], got, left)
			}
			if len(keys) > 1 {
				b.paste(security.QuotaCommand(broker, tc.entity, nil, keys[1:]), nil)
			}
			if got := read(tc.entity); len(got) != 0 {
				t.Errorf("%+v removed: %v", tc.entity, got)
			}
		}
	})
}
