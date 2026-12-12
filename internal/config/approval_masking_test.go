package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Each family of actions.approval covers its kinds, and only them; all covers
// everything, and destructive follows the flag of the action.
func TestNeedsApproval(t *testing.T) {
	kinds := []string{"topic.create", "topic.delete", "topic.replay", "message.produce", "offsets.reset",
		"placement.move", "acl.create", "scram.upsert", "quota.set", "schema.delete", "connector.restart", "task.restart", "other.kind"}
	for family, want := range map[string][]string{
		"topics":    {"topic.create", "topic.delete"},
		"messages":  {"message.produce", "topic.replay"},
		"offsets":   {"offsets.reset"},
		"placement": {"placement.move"},
		"security":  {"acl.create", "scram.upsert", "quota.set"},
		"ecosystem": {"schema.delete", "connector.restart", "task.restart"},
		"all":       kinds,
	} {
		a := Actions{Approval: []string{family}}
		for _, k := range kinds {
			got := a.NeedsApproval(k, false)
			if wanted := contains(want, k); got != wanted {
				t.Errorf("%s: NeedsApproval(%q) = %v, want %v", family, k, got, wanted)
			}
		}
	}
	d := Actions{Approval: []string{"destructive"}}
	if !d.NeedsApproval("topic.delete", true) || d.NeedsApproval("topic.delete", false) || d.NeedsApproval("topic.create", false) {
		t.Error("destructive follows the flag of the action, not its kind")
	}
	// An action is submitted when one of its families is listed.
	both := Actions{Approval: []string{"destructive", "security"}}
	if !both.NeedsApproval("acl.create", false) || !both.NeedsApproval("topic.delete", true) || both.NeedsApproval("topic.create", false) {
		t.Error("destructive and security together")
	}
	if (Actions{}).NeedsApproval("topic.delete", true) {
		t.Error("without a family nothing waits")
	}
}

func contains(l []string, s string) bool {
	for _, v := range l {
		if v == s {
			return true
		}
	}
	return false
}

func TestApprovalValidation(t *testing.T) {
	cluster := func(actions string) string {
		return "clusters:\n  - {id: a, sim: small, actions: " + actions + "}\n"
	}
	cfg, err := Parse([]byte(cluster("{enabled: true, approval: [all, topics]}")))
	if err != nil || len(cfg.Clusters[0].Actions.Approval) != 2 {
		t.Fatalf("all with another family: %v", err)
	}
	if _, err := Parse([]byte(cluster("{enabled: true, approval: [destructive, topics, messages, offsets, placement, security, ecosystem, all]}"))); err != nil {
		t.Errorf("every family: %v", err)
	}
	if _, err := Parse([]byte(cluster("{approval: []}"))); err != nil {
		t.Errorf("an empty list needs nothing: %v", err)
	}
	for name, tc := range map[string]struct{ src, want string }{
		"unknown":     {cluster("{enabled: true, approval: [topic]}"), "clusters[0].actions.approval[0]"},
		"twice":       {cluster("{enabled: true, approval: [topics, topics]}"), "clusters[0].actions.approval[1]"},
		"all twice":   {cluster("{enabled: true, approval: [all, all]}"), "listed twice"},
		"not enabled": {cluster("{approval: [topics]}"), "actions.enabled"},
		"disabled":    {cluster("{enabled: false, approval: [all]}"), "actions.enabled"},
	} {
		if _, err := Parse([]byte(tc.src)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want an error naming %q", name, err, tc.want)
		}
	}
}

func TestMaskingValidation(t *testing.T) {
	ldap := "auth:\n  mode: ldap\n  ldap: {url: ldap://x, user_base_dn: dc=x, bind_dn: cn=s, bind_password: p, operator_groups: [cn=o]}\n"
	rule := func(r string) string { return "masking:\n  rules:\n    - " + r + "\n" }
	const ok = "name: r, topics: [pay*], fields: [value.card.number], method: last-4"
	cfg, err := Parse([]byte(rule("{" + ok + ", category: pci}")))
	if err != nil {
		t.Fatal(err)
	}
	if r := cfg.Masking.Rules[0]; r.Name != "r" || r.Topics[0] != "pay*" || r.Fields[0] != "value.card.number" || r.Method != "last-4" || r.Category != "pci" {
		t.Errorf("rule %+v", r)
	}
	// Every kind of field, every method.
	fields := "[key, value, value.a, value.a.*.c, value.*, headers.customer-id]"
	if _, err := Parse([]byte(rule("{name: r, topics: ['*', a.b-c_d], fields: " + fields + ", method: all}"))); err != nil {
		t.Errorf("fields: %v", err)
	}
	keyFile := filepath.Join(t.TempDir(), "hash.key")
	if err := os.WriteFile(keyFile, []byte("0123456789abcdef0123456789abcdef\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, m := range MaskMethods {
		src := rule("{name: r, topics: [a], fields: [key], method: " + m + "}")
		if m == "hash" {
			src = "masking:\n  hash_key_file: " + keyFile + "\n" + strings.TrimPrefix(src, "masking:\n")
		}
		if _, err := Parse([]byte(src)); err != nil {
			t.Errorf("method %s: %v", m, err)
		}
	}
	if len(MaskMethods) != 16 || MaskMethods[0] != "all" || MaskMethods[len(MaskMethods)-1] != "none" {
		t.Errorf("MaskMethods: %v", MaskMethods)
	}
	// The exemptions.
	if _, err := Parse([]byte(ldap + "masking:\n  exempt: {groups: [cn=auditors], users: [alice]}\n")); err != nil {
		t.Errorf("exempt with ldap: %v", err)
	}
	if _, err := Parse([]byte("masking:\n  exempt: {users: [alice]}\n")); err != nil {
		t.Errorf("exempt users without ldap: %v", err)
	}
	for name, tc := range map[string]struct{ src, want string }{
		"no name":          {rule("{topics: [a], fields: [key], method: all}"), "masking.rules[0].name"},
		"duplicate":        {rule("{"+ok+"}") + "    - {" + ok + "}\n", "masking.rules[1].name"},
		"no topics":        {rule("{name: r, fields: [key], method: all}"), "masking.rules[0].topics"},
		"no fields":        {rule("{name: r, topics: [a], method: all}"), "masking.rules[0].fields"},
		"no method":        {rule("{name: r, topics: [a], fields: [key]}"), "masking.rules[0].method"},
		"unknown method":   {rule("{name: r, topics: [a], fields: [key], method: first-5}"), "masking.rules[0].method"},
		"topic regex":      {rule("{name: r, topics: ['^a.*$'], fields: [key], method: all}"), "masking.rules[0].topics[0]"},
		"topic empty":      {rule("{name: r, topics: [''], fields: [key], method: all}"), "masking.rules[0].topics[0]"},
		"field unknown":    {rule("{name: r, topics: [a], fields: [values], method: all}"), "masking.rules[0].fields[0]"},
		"value dot":        {rule("{name: r, topics: [a], fields: [value.], method: all}"), "masking.rules[0].fields[0]"},
		"empty segment":    {rule("{name: r, topics: [a], fields: [value.a..b], method: all}"), "masking.rules[0].fields[0]"},
		"partial wildcard": {rule("{name: r, topics: [a], fields: [value.a*], method: all}"), "masking.rules[0].fields[0]"},
		"headers empty":    {rule("{name: r, topics: [a], fields: [headers.], method: all}"), "masking.rules[0].fields[0]"},
		"key path":         {rule("{name: r, topics: [a], fields: [key.id], method: all}"), "masking.rules[0].fields[0]"},
		"unknown field":    {"masking:\n  rules:\n    - {" + ok + ", color: red}\n", "color"},
		"groups no ldap":   {"masking:\n  exempt: {groups: [cn=a]}\n", "masking.exempt.groups"},
		"groups local":     {"auth:\n  mode: local\nmasking:\n  exempt: {groups: [cn=a]}\n", "masking.exempt.groups"},
		"group blank":      {ldap + "masking:\n  exempt: {groups: [' ']}\n", "masking.exempt.groups[0]"},
		"user blank":       {"masking:\n  exempt: {users: ['']}\n", "masking.exempt.users[0]"},
	} {
		if _, err := Parse([]byte(tc.src)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want an error naming %q", name, err, tc.want)
		}
	}
}

// The commented blocks of the reference file, actions.approval and masking, are valid
// once uncommented.
func TestApprovalAndMaskingExampleParse(t *testing.T) {
	b, err := os.ReadFile("../../koncierge.reference.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var approval, masking []string
	in := false
	for _, line := range strings.Split(string(b), "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case trimmed == "#   approval: [destructive, security]":
			approval = append(approval, "      approval: [destructive, security]")
		case line == "# masking:":
			in = true
		case in && line == "":
			in = false
		}
		if in {
			masking = append(masking, strings.TrimPrefix(strings.TrimPrefix(line, "#"), " "))
		}
	}
	if len(approval) != 1 || len(masking) < 10 {
		t.Fatalf("the reference misses actions.approval (%q) or the masking block (%q)", approval, masking)
	}
	src := "auth:\n  mode: ldap\n  ldap: {url: ldap://x, user_base_dn: dc=x, bind_dn: cn=s, bind_password: p, operator_groups: [cn=o]}\n" +
		strings.Join(masking, "\n") + "\nclusters:\n  - {id: banc, sim: small}\n"
	cfg, err := Parse([]byte(src))
	if err != nil {
		t.Fatalf("%v\n%s", err, src)
	}
	if len(cfg.Masking.Rules) != 2 || len(cfg.Masking.Exempt.Groups) != 1 || cfg.Masking.Rules[0].Category != "pci" {
		t.Errorf("masking of the example: %+v", cfg.Masking)
	}
	src = "clusters:\n  - id: banc\n    sim: small\n    actions:\n      enabled: true\n" + approval[0] + "\n"
	cfg, err = Parse([]byte(src))
	if err != nil || len(cfg.Clusters[0].Actions.Approval) != 2 {
		t.Errorf("approval of the example: %v", err)
	}
}

// The family offsets covers the gestures that act on a group (group.delete, group.remove_member) as it covers those on its
// positions, and no other family does.
func TestTheOffsetsFamilyCoversTheGestureOnAGroup(t *testing.T) {
	for _, k := range []string{"group.delete", "group.remove_member"} {
		if !(Actions{Approval: []string{"offsets"}}).NeedsApproval(k, false) {
			t.Errorf("offsets does not cover %s", k)
		}
		for _, other := range []string{"topics", "messages", "placement", "security", "ecosystem"} {
			if (Actions{Approval: []string{other}}).NeedsApproval(k, false) {
				t.Errorf("%s covers %s", other, k)
			}
		}
	}
	if !(Actions{Approval: []string{"destructive"}}).NeedsApproval("group.delete", true) {
		t.Error("a deletion of a group asks the name again: the family destructive follows it")
	}
}
