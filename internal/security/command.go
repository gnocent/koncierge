package security

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
)

// The one place that writes the commands of the tools of Kafka (kafka-acls.sh, kafka-configs.sh) for
// the rights, the accounts and the quotas. A command is pasted in a terminal: every name goes
// through ShellWord, and the shape is the same everywhere, the tool and its address on the first
// line, then one line per part, two spaces in. Nothing here holds a password: the file of an account
// says <password>.

// commandConfig is the file of client properties that the command names: the account of the
// administrator of the cluster, which Koncierge does not know the way to.
const commandConfig = "admin.properties"

// AccountFile is the name of the file of a SCRAM account in its command, and PasswordPlaceholder
// what stands for the password in it.
const (
	AccountFile         = "account.properties"
	PasswordPlaceholder = "<password>"
)

// Command is a command of the tools of Kafka and, for an account, the content of the file it reads
// (empty otherwise).
type Command struct {
	Text string
	File string
}

// ShellWord writes s as one word of a shell: the plain names stay as they are, any other is
// between apostrophes (a name of a certificate holds spaces, "=" and ",", and may hold $ or an accent).
func ShellWord(s string) string {
	plain := func(r rune) bool {
		return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._:@/-", r)
	}
	if s != "" && strings.IndexFunc(s, func(r rune) bool { return !plain(r) }) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// Chain links commands so that a shell stops at the first that fails: without it, a refusal that
// did not come would leave an account with its rights and without its denial.
func Chain(cmds []string) string { return strings.Join(cmds, " &&\n") }

// OneLine folds a command on one line, for the lists of lines that a screen or a tool shows.
func OneLine(cmd string) string { return strings.ReplaceAll(cmd, " \\\n  ", " ") }

// build writes a tool, its address and the parts, one line each.
func build(tool, broker string, parts ...string) string {
	lines := []string{tool + " --bootstrap-server " + ShellWord(broker) + " --command-config " + commandConfig}
	for _, p := range parts {
		if p != "" {
			lines = append(lines, "  "+p)
		}
	}
	return strings.Join(lines, " \\\n")
}

// resourceFlag is how kafka-acls names a type of resource, and whether it takes a name.
func resourceFlag(t ResourceType) (flag string, named bool) {
	switch t {
	case Topic:
		return "--topic", true
	case Group:
		return "--group", true
	case Cluster:
		return "--cluster", false
	case TransactionalID:
		return "--transactional-id", true
	case DelegationToken:
		return "--delegation-token", true
	case User:
		return "--user-principal", true
	}
	return "--" + strings.ReplaceAll(string(t), "_", "-"), true
}

func resourcePart(t ResourceType, name string) string {
	flag, named := resourceFlag(t)
	if !named {
		return flag
	}
	return flag + " " + ShellWord(name)
}

// ACLCommands writes the ACLs as commands of kafka-acls.sh: one per resource, principal, host and
// permission, the operations together. To add, the denials come first; to remove, last, so that a
// chain never leaves a moment with the rights and without the denial. A removal carries --force
// (without it the tool asks, and the next command of the paste would be taken for the answer), the
// host and the type of pattern, even when they are the defaults: the command says what it removes.
func ACLCommands(broker string, acls []ACL, remove bool) []string {
	type key struct {
		t          ResourceType
		pattern    Pattern
		name, who  string
		host       string
		permission Permission
	}
	var keys []key
	ops := map[key][]Operation{}
	for _, a := range acls {
		k := key{a.ResourceType, cmp.Or(a.Pattern, Literal), a.Name, a.Principal, a.Host, a.Permission}
		if _, ok := ops[k]; !ok {
			keys = append(keys, k)
		}
		if !slices.Contains(ops[k], a.Operation) {
			ops[k] = append(ops[k], a.Operation)
		}
	}
	first := Deny
	if remove {
		first = Allow
	}
	// the ones of the permission that comes first go first
	slices.SortStableFunc(keys, func(a, b key) int {
		switch {
		case a.permission == b.permission:
			return 0
		case a.permission == first:
			return -1
		}
		return 1
	})
	var out []string
	for _, k := range keys {
		who, host := "--allow-principal", "--allow-host"
		if k.permission == Deny {
			who, host = "--deny-principal", "--deny-host"
		}
		var head, opPart, resPart string
		head = "--add " + who + " " + ShellWord(k.who)
		if remove {
			head = "--remove --force " + who + " " + ShellWord(k.who)
		}
		if remove || k.host != Wildcard {
			head += " " + host + " " + ShellWord(k.host)
		}
		var o []string
		for _, op := range ops[k] {
			o = append(o, "--operation "+string(op))
		}
		opPart = strings.Join(o, " ")
		resPart = resourcePart(k.t, k.name)
		if remove || k.pattern != Literal {
			resPart += " --resource-pattern-type " + string(k.pattern)
		}
		out = append(out, build("kafka-acls.sh", broker, head, opPart, resPart))
	}
	return out
}

// RecipeCommand writes a recipe as the one command that says the same with --producer or
// --consumer. It says false when it cannot: a pattern of prefix (--resource-pattern-type holds for
// the whole command, and the tool has one for all the resources it makes).
func RecipeCommand(broker string, r Recipe) (string, bool) {
	literal := func(p Pattern) bool { return p == "" || p == Literal }
	if !literal(r.TopicPattern) || !literal(r.GroupPattern) || !literal(r.TransactionalIDPattern) {
		return "", false
	}
	if _, code, _ := r.ACLs(); code != "" {
		return "", false
	}
	head := "--add --allow-principal " + ShellWord(r.Principal)
	if h := cmp.Or(r.Host, Wildcard); h != Wildcard {
		head += " --allow-host " + ShellWord(h)
	}
	switch r.Kind {
	case Producer:
		what := "--producer --topic " + ShellWord(r.Topic)
		var extra []string
		if r.Idempotent {
			extra = append(extra, "--idempotent")
		}
		if r.TransactionalID != "" {
			extra = append(extra, "--transactional-id "+ShellWord(r.TransactionalID))
		}
		return build("kafka-acls.sh", broker, head, what, strings.Join(extra, " ")), true
	case Consumer:
		return build("kafka-acls.sh", broker, head, "--consumer --topic "+ShellWord(r.Topic), "--group "+ShellWord(r.Group)), true
	}
	return "", false
}

// SCRAMCommand writes the command of an account: to set it, a file of one line that the
// command reads (the password is not on a command line, where it would stay in the history), to
// remove it, the mechanism to delete.
func SCRAMCommand(broker, user, mechanism string, iterations int32, remove bool) Command {
	who := "--entity-type users --entity-name " + ShellWord(user)
	if remove {
		return Command{Text: build("kafka-configs.sh", broker, "--alter --delete-config "+ShellWord(mechanism), who)}
	}
	return Command{
		Text: build("kafka-configs.sh", broker, "--alter --add-config-file "+AccountFile, who),
		File: mechanism + "=iterations=" + strconv.Itoa(int(iterations)) + ",password=" + PasswordPlaceholder,
	}
}

// QuotaCommand writes the command of the quotas of an entity: the limits to set and the ones to
// remove, whole numbers written whole. The default of a type is --entity-default. "" when there
// is nothing to set or remove.
func QuotaCommand(broker string, entity []QuotaEntity, set map[string]float64, remove []string) string {
	if len(set) == 0 && len(remove) == 0 {
		return ""
	}
	var ent []string
	for _, e := range sortedEntity(entity) {
		typ := map[string]string{QuotaUser: "users", QuotaClientID: "clients", QuotaIP: "ips"}[e.Type]
		if typ == "" {
			typ = e.Type
		}
		if e.Name == "" {
			ent = append(ent, "--entity-type "+typ+" --entity-default")
		} else {
			ent = append(ent, "--entity-type "+typ+" --entity-name "+ShellWord(e.Name))
		}
	}
	var change []string
	if len(set) > 0 {
		names := make([]string, 0, len(set))
		for n := range set {
			names = append(names, n)
		}
		slices.Sort(names)
		for i, n := range names {
			names[i] = n + "=" + strconv.FormatFloat(set[n], 'f', -1, 64)
		}
		change = append(change, "--add-config "+ShellWord(strings.Join(names, ",")))
	}
	if len(remove) > 0 {
		r := slices.Clone(remove)
		slices.Sort(r)
		change = append(change, "--delete-config "+ShellWord(strings.Join(r, ",")))
	}
	parts := []string{"--alter " + strings.Join(change, " ")}
	return build("kafka-configs.sh", broker, append(parts, ent...)...)
}

// sortedEntity puts the user before the client, the order that the tool reads.
func sortedEntity(e []QuotaEntity) []QuotaEntity {
	rank := map[string]int{QuotaUser: 0, QuotaClientID: 1, QuotaIP: 2}
	out := slices.Clone(e)
	slices.SortStableFunc(out, func(a, b QuotaEntity) int { return rank[a.Type] - rank[b.Type] })
	return out
}
