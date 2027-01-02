package security

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
)

func TestShellWord(t *testing.T) {
	for _, s := range []string{"plain", "User:CN=a b,O=x", "it's", "a$b", "a`b`", "é", "*", "<broker:port>", "a\\b", ""} {
		out, err := exec.Command("sh", "-c", "printf %s "+ShellWord(s)).Output()
		if err != nil || string(out) != s {
			t.Errorf("%q written %s, read back %q (%v)", s, ShellWord(s), out, err)
		}
	}
	if ShellWord("User:alice") != "User:alice" {
		t.Error("a plain name is written as it is")
	}
}

func cmdACL(t ResourceType, name string, op Operation, perm Permission) ACL {
	return ACL{ResourceType: t, Pattern: Literal, Name: name, Principal: "User:alice", Host: "*", Operation: op, Permission: perm}
}

// What Kafka holds of a later version, or with a character that a terminal obeys, is not copied.
func TestCopyableRefusesWhatNoRequestCarries(t *testing.T) {
	good := cmdACL(Topic, "orders", Read, Allow)
	if !good.Copyable() {
		t.Error("an ordinary ACL")
	}
	for what, change := range map[string]func(*ACL){
		"type":              func(a *ACL) { a.ResourceType = "unknown" },
		"pattern":           func(a *ACL) { a.Pattern = "unknown" },
		"operation":         func(a *ACL) { a.Operation = "Operation15" },
		"permission":        func(a *ACL) { a.Permission = "unknown" },
		"control character": func(a *ACL) { a.Name = "x\nreboot" },
	} {
		odd := good
		change(&odd)
		if odd.Copyable() {
			t.Errorf("%s: %+v is taken", what, odd)
		}
	}
}

func TestACLCommandsGroupOperations(t *testing.T) {
	cmds := ACLCommands("kafka-a:9092", []ACL{
		cmdACL(Topic, "orders", Read, Allow), cmdACL(Topic, "orders", Describe, Allow), cmdACL(Topic, "orders", Describe, Allow),
		cmdACL(Group, "g", Read, Allow), cmdACL(Cluster, ClusterName, IdempotentWrite, Allow),
	}, false)
	if len(cmds) != 3 {
		t.Fatalf("one per resource: %d", len(cmds))
	}
	want := "kafka-acls.sh --bootstrap-server kafka-a:9092 --command-config admin.properties \\\n" +
		"  --add --allow-principal User:alice \\\n  --operation Read --operation Describe \\\n  --topic orders"
	if cmds[0] != want {
		t.Errorf("got\n%s\nwant\n%s", cmds[0], want)
	}
	if !strings.HasSuffix(cmds[2], "--cluster") {
		t.Errorf("the cluster has no name: %s", cmds[2])
	}
	a := cmdACL(Topic, "pay ments", Write, Allow)
	a.Pattern, a.Host, a.Principal = Prefixed, "10.0.0.1", "User:CN=a b"
	c := ACLCommands("<broker:port>", []ACL{a}, false)[0]
	for _, s := range []string{"'<broker:port>'", "'User:CN=a b'", "--allow-host 10.0.0.1", "--topic 'pay ments'", "--resource-pattern-type prefixed"} {
		if !strings.Contains(c, s) {
			t.Errorf("%q missing: %s", s, c)
		}
	}
	for _, ty := range []struct {
		t    ResourceType
		flag string
	}{{DelegationToken, "--delegation-token x"}, {User, "--user-principal x"}, {TransactionalID, "--transactional-id x"}} {
		if c := ACLCommands("b", []ACL{cmdACL(ty.t, "x", Describe, Allow)}, false)[0]; !strings.Contains(c, ty.flag) {
			t.Errorf("%s: %s", ty.t, c)
		}
	}
}

func TestDenialsComeFirstAndStopTheRest(t *testing.T) {
	acls := []ACL{cmdACL(Topic, "a", Read, Allow), cmdACL(Topic, "b", Read, Deny), cmdACL(Topic, "c", Read, Allow)}
	add := ACLCommands("b", acls, false)
	if !strings.Contains(add[0], "--deny-principal") || strings.Contains(add[1], "--deny-principal") || strings.Contains(add[2], "--deny-principal") {
		t.Errorf("to add, the denial first: %v", add)
	}
	rm := ACLCommands("b", acls, true)
	if !strings.Contains(rm[2], "--deny-principal") || strings.Contains(rm[0], "--deny-principal") {
		t.Errorf("to remove, the denial last: %v", rm)
	}
	if got := Chain(add); strings.Count(got, " &&\n") != 2 {
		t.Errorf("the commands are linked: %s", got)
	}
	if strings.Contains(OneLine(add[0]), "\n") || strings.Contains(OneLine(add[0]), "  ") {
		t.Errorf("one line: %q", OneLine(add[0]))
	}
}

func TestRemovalNeverAsks(t *testing.T) {
	for _, c := range ACLCommands("b", []ACL{cmdACL(Topic, "a", Read, Allow), cmdACL(Topic, "b", Read, Deny), cmdACL(Cluster, ClusterName, Alter, Allow)}, true) {
		for _, s := range []string{"--remove --force", "-host '*'", "--resource-pattern-type literal"} {
			if !strings.Contains(c, s) {
				t.Errorf("%q missing: %s", s, c)
			}
		}
	}
	for _, c := range ACLCommands("b", []ACL{cmdACL(Topic, "a", Read, Allow)}, false) {
		if strings.Contains(c, "--force") || strings.Contains(c, "--resource-pattern-type") {
			t.Errorf("an addition is plain: %s", c)
		}
	}
	if c := SCRAMCommand("b", "bob", "SCRAM-SHA-512", 8192, true); strings.Contains(c.Text, "--force") || c.File != "" {
		t.Errorf("deleting an account asks nothing: %+v", c)
	}
}

// expand reads a command of --producer or --consumer as the tool does, to compare it with the ACLs.
func expand(cmd string) []ACL {
	f := strings.Fields(OneLine(cmd))
	val := func(flag string) string {
		i := slices.Index(f, flag)
		if i < 0 {
			return ""
		}
		return strings.Trim(f[i+1], "'")
	}
	p, host := val("--allow-principal"), val("--allow-host")
	if host == "" {
		host = "*"
	}
	mk := func(ty ResourceType, name string, ops ...Operation) (out []ACL) {
		for _, op := range ops {
			out = append(out, ACL{ty, Literal, name, p, host, op, Allow})
		}
		return
	}
	var out []ACL
	if slices.Contains(f, "--producer") {
		out = append(out, mk(Topic, val("--topic"), Write, Describe, Create)...)
		if slices.Contains(f, "--idempotent") {
			out = append(out, mk(Cluster, ClusterName, IdempotentWrite)...)
		}
		if v := val("--transactional-id"); v != "" {
			out = append(out, mk(TransactionalID, v, Write, Describe)...)
		}
	} else {
		out = append(out, mk(Topic, val("--topic"), Read, Describe)...)
		out = append(out, mk(Group, val("--group"), Read)...)
	}
	return out
}

func TestRecipeCommandOnlyWhenItSaysTheSame(t *testing.T) {
	ok := []Recipe{
		{Kind: Producer, Principal: "User:p", Topic: "orders"},
		{Kind: Producer, Principal: "User:p", Topic: "orders", Host: "10.0.0.1", Idempotent: true},
		{Kind: Producer, Principal: "User:p", Topic: "orders", Idempotent: true, TransactionalID: "tx-1"},
		{Kind: Producer, Principal: "User:p", Topic: "orders", TransactionalID: "tx-1"},
		{Kind: Consumer, Principal: "User:c", Topic: "orders", Group: "g"},
	}
	for _, r := range ok {
		cmd, good := RecipeCommand("b", r)
		if !good {
			t.Errorf("%+v should be said", r)
			continue
		}
		want, _, _ := r.ACLs()
		got := expand(cmd)
		key := func(a ACL) string {
			return string(a.ResourceType) + a.Name + string(a.Operation) + a.Host + a.Principal
		}
		slices.SortFunc(want, func(a, b ACL) int { return strings.Compare(key(a), key(b)) })
		slices.SortFunc(got, func(a, b ACL) int { return strings.Compare(key(a), key(b)) })
		if !slices.Equal(want, got) {
			t.Errorf("%+v\nthe command says %v\nthe recipe has %v", r, got, want)
		}
	}
	for name, r := range map[string]Recipe{
		"prefixed topic":       {Kind: Producer, Principal: "User:p", Topic: "o", TopicPattern: Prefixed},
		"prefixed group":       {Kind: Consumer, Principal: "User:c", Topic: "o", Group: "g", GroupPattern: Prefixed},
		"prefixed transaction": {Kind: Producer, Principal: "User:p", Topic: "o", Idempotent: true, TransactionalID: "tx", TransactionalIDPattern: Prefixed},
		"consumer no group":    {Kind: Consumer, Principal: "User:c", Topic: "o"},
	} {
		if _, good := RecipeCommand("b", r); good {
			t.Errorf("%s: the tool cannot say it", name)
		}
	}
}

func TestSCRAMCommand(t *testing.T) {
	c := SCRAMCommand("b", "bob", "SCRAM-SHA-512", 8192, false)
	if c.File != "SCRAM-SHA-512=iterations=8192,password=<password>" || !strings.Contains(c.Text, "--add-config-file account.properties") || !strings.Contains(c.Text, "--entity-name bob") {
		t.Errorf("%+v", c)
	}
	if d := SCRAMCommand("b", "bob", "SCRAM-SHA-256", 0, true); !strings.Contains(d.Text, "--delete-config SCRAM-SHA-256") {
		t.Error(d.Text)
	}
}

func TestQuotaCommandWritesWholeNumbers(t *testing.T) {
	c := QuotaCommand("b", []QuotaEntity{{QuotaClientID, "app"}, {QuotaUser, ""}},
		map[string]float64{"producer_byte_rate": 1e6, "request_percentage": 12.5}, []string{"consumer_byte_rate"})
	for _, s := range []string{"'producer_byte_rate=1000000,request_percentage=12.5'", "--delete-config consumer_byte_rate",
		"--entity-type users --entity-default \\\n  --entity-type clients --entity-name app"} {
		if !strings.Contains(c, s) {
			t.Errorf("%q missing:\n%s", s, c)
		}
	}
	if strings.Contains(c, "e+") {
		t.Error("an exponent")
	}
	if QuotaCommand("b", nil, nil, nil) != "" {
		t.Error("nothing to say")
	}
}
