package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Actions controls the changes made to a cluster.
type Actions struct {
	// Enabled opens the cluster to changes; closed by default, the interface
	// and the API only read it.
	Enabled bool `yaml:"enabled"`
	// Security opens the changes of the security of Kafka (ACLs, SCRAM
	// accounts, quotas) to the operators of the cluster, on top of Enabled:
	// they can lock an application out, or Koncierge itself. Closed by default.
	Security bool `yaml:"security"`
	// Produce opens the writing of messages (message.produce) to the operators of the cluster, on
	// top of Enabled: Koncierge writes with its own account, so what an operator sends is not
	// held back by the ACLs of Kafka. Closed by default.
	Produce bool `yaml:"produce"`
	// Approval lists the families of actions that wait for the agreement of a
	// second operator instead of running: one or more of ApprovalFamilies. An
	// execution that belongs to a listed family becomes a request. It needs
	// Enabled, and an authentication (a request cannot be approved with
	// auth.mode none: koncierge check says so). Read it with NeedsApproval.
	Approval   []string   `yaml:"approval"`
	Guardrails Guardrails `yaml:"guardrails"`
}

// ApprovalFamilies are the values of actions.approval: all stands for every
// other family.
var ApprovalFamilies = []string{"destructive", "topics", "messages", "offsets", "placement", "security", "ecosystem", "all"}

// NeedsApproval says whether an action of this kind (topic.delete,
// offsets.reset, acl.create...) waits for an approval on this cluster.
// destructive is true for an action that asks to type a name again. An action
// is submitted when one of its families is listed: topics is topic.* except
// topic.replay, messages is message.produce and topic.replay, offsets is
// offsets.*, placement is placement.*, security is acl.*, scram.* and quota.*,
// ecosystem is schema.*, connector.* and task.*.
func (a Actions) NeedsApproval(kind string, destructive bool) bool {
	return len(a.ApprovalFamiliesOf(kind, destructive)) > 0
}

// ApprovalFamiliesOf lists, in the order of actions.approval, the families that make an action of this
// kind wait for an approval on this cluster: the ones NeedsApproval looks for.
func (a Actions) ApprovalFamiliesOf(kind string, destructive bool) []string {
	var out []string
	for _, f := range a.Approval {
		var hit bool
		switch f {
		case "all":
			hit = true
		case "destructive":
			hit = destructive
		case "topics":
			hit = strings.HasPrefix(kind, "topic.") && kind != "topic.replay"
		case "messages":
			hit = kind == "message.produce" || kind == "topic.replay"
		case "offsets":
			hit = strings.HasPrefix(kind, "offsets.") || strings.HasPrefix(kind, "group.")
		case "placement":
			hit = strings.HasPrefix(kind, "placement.")
		case "security":
			hit = strings.HasPrefix(kind, "acl.") || strings.HasPrefix(kind, "scram.") || strings.HasPrefix(kind, "quota.")
		case "ecosystem":
			hit = strings.HasPrefix(kind, "schema.") || strings.HasPrefix(kind, "connector.") || strings.HasPrefix(kind, "task.")
		}
		if hit {
			out = append(out, f)
		}
	}
	return out
}

// Masking is the global masking of message fields. A rule picks fields of the
// messages of the topics it names and the method that hides them; the accounts
// of Exempt read them in the clear.
type Masking struct {
	Rules  []MaskRule `yaml:"rules"`
	Exempt MaskExempt `yaml:"exempt"`
	// HashKeyFile is the file that holds the key of the method hash: at least
	// MinHashKeyBytes bytes, without the line break that ends it. The key is
	// never written in the YAML.
	HashKeyFile string `yaml:"hash_key_file"`
	// HashKey is the content of HashKeyFile, read at load. It is a secret: it is
	// neither logged nor served.
	HashKey string `yaml:"-" json:"-"`
}

// MinHashKeyBytes is the shortest key accepted for the method hash.
const MinHashKeyBytes = 32

// MaskRule hides Fields, in the messages of the topics that match Topics, with
// Method.
type MaskRule struct {
	// Name identifies the rule, unique.
	Name string `yaml:"name"`
	// Topics are names where * stands for any run of characters.
	Topics []string `yaml:"topics"`
	// Fields are key, value, value.<path> (segments separated by dots, * for a
	// whole segment) or headers.<name>.
	Fields []string `yaml:"fields"`
	// Method is one of MaskMethods.
	Method string `yaml:"method"`
	// Category is a free label (pci, pii...), shown with the rule.
	Category string `yaml:"category"`
}

// MaskExempt names who reads the masked fields in the clear: the members of
// LDAP groups (auth.mode ldap only) and named accounts. With auth.mode none
// nobody is exempted.
type MaskExempt struct {
	Groups []string `yaml:"groups"`
	Users  []string `yaml:"users"`
}

// MaskMethods are the masking methods, in the order the interface lists them.
var MaskMethods = []string{
	"all", "email",
	"first-1", "first-2", "first-3", "first-4",
	"last-1", "last-2", "last-3", "last-4",
	"initials", "number-to-zero", "number-to-negative-one", "number-to-null", "hash", "none",
}

var topicPatternRe = regexp.MustCompile(`^[a-zA-Z0-9._*-]+$`)

// validateMasking checks the masking rules and the exemptions.
func (c *Config) validateMasking() error {
	m := c.Masking
	names := map[string]bool{}
	for i, r := range m.Rules {
		where := fmt.Sprintf("masking.rules[%d]", i)
		switch {
		case r.Name == "":
			return fmt.Errorf("%s.name is required", where)
		case names[r.Name]:
			return fmt.Errorf("%s.name %q: duplicate", where, r.Name)
		case len(r.Topics) == 0:
			return fmt.Errorf("%s.topics is required", where)
		case len(r.Fields) == 0:
			return fmt.Errorf("%s.fields is required", where)
		case !slices.Contains(MaskMethods, r.Method):
			return fmt.Errorf("%s.method %q: expected one of %s", where, r.Method, strings.Join(MaskMethods, ", "))
		}
		if r.Method == "hash" && m.HashKeyFile == "" {
			return fmt.Errorf("%s (%s, %s): the method hash needs masking.hash_key_file, which is not set; add masking.hash_key_file (a file of %d bytes at least, readable by Koncierge only), or change the method of this rule",
				where, r.Name, strings.Join(r.Fields, ", "), MinHashKeyBytes)
		}
		names[r.Name] = true
		for j, t := range r.Topics {
			if !topicPatternRe.MatchString(t) {
				return fmt.Errorf("%s.topics[%d] %q: expected a topic name, with * for any run of characters", where, j, t)
			}
		}
		for j, f := range r.Fields {
			if err := validateMaskField(f); err != nil {
				return fmt.Errorf("%s.fields[%d] %q: %v", where, j, f, err)
			}
		}
	}
	for j, g := range m.Exempt.Groups {
		if strings.TrimSpace(g) == "" {
			return fmt.Errorf("masking.exempt.groups[%d]: a group cannot be empty", j)
		}
	}
	if len(m.Exempt.Groups) > 0 && c.Auth.Mode != "ldap" {
		return errors.New("masking.exempt.groups: exemption by group needs auth.mode ldap")
	}
	for j, u := range m.Exempt.Users {
		if strings.TrimSpace(u) == "" {
			return fmt.Errorf("masking.exempt.users[%d]: a user cannot be empty", j)
		}
	}
	return nil
}

// validateBootstrapKeys checks auth.super_admins and server.secrets_dir, which only the file
// holds.
func (c *Config) validateBootstrapKeys() error {
	seen := map[string]bool{}
	for i, n := range c.Auth.SuperAdmins {
		switch {
		case strings.TrimSpace(n) == "":
			return fmt.Errorf("auth.super_admins[%d]: an account name cannot be empty", i)
		case n != strings.TrimSpace(n):
			return fmt.Errorf("auth.super_admins[%d] %q: remove the spaces around the name", i, n)
		case seen[n]:
			return fmt.Errorf("auth.super_admins[%d] %q: duplicate", i, n)
		}
		seen[n] = true
	}
	if len(seen) > 0 && c.Auth.Mode == "none" {
		return errors.New("auth.super_admins: needs auth.mode local or ldap (with none nobody is identified)")
	}
	if d := c.Server.SecretsDir; d != "" && !c.secretsDefault {
		if !filepath.IsAbs(d) {
			return fmt.Errorf("server.secrets_dir %q: expected an absolute path", d)
		}
		if fi, err := os.Stat(d); err != nil || !fi.IsDir() {
			return fmt.Errorf("server.secrets_dir %q: expected an existing folder", d)
		}
	}
	return nil
}

// validateMaskField checks a field path: key, value, value.<path> or
// headers.<name>.
func validateMaskField(f string) error {
	switch {
	case f == "key" || f == "value":
		return nil
	case strings.HasPrefix(f, "headers."):
		name := strings.TrimPrefix(f, "headers.")
		if name == "" || strings.ContainsAny(name, "*") {
			return errors.New("expected headers.<name>, the name without *")
		}
		return nil
	case strings.HasPrefix(f, "value."):
		for _, seg := range strings.Split(strings.TrimPrefix(f, "value."), ".") {
			if seg == "" || (strings.Contains(seg, "*") && seg != "*") {
				return errors.New("expected segments separated by dots, * only as a whole segment")
			}
		}
		return nil
	}
	return errors.New("expected key, value, value.<path> or headers.<name>")
}

// validateApproval checks actions.approval of a cluster.
func (c *Config) validateApproval(where string, cl Cluster) error {
	if len(cl.Actions.Approval) == 0 {
		return nil
	}
	if !cl.Actions.Enabled {
		return fmt.Errorf("%s.actions.approval needs actions.enabled: true, there is nothing to approve while the cluster only reads", where)
	}
	seen := map[string]bool{}
	for i, f := range cl.Actions.Approval {
		switch {
		case !slices.Contains(ApprovalFamilies, f):
			return fmt.Errorf("%s.actions.approval[%d] %q: expected one of %s", where, i, f, strings.Join(ApprovalFamilies, ", "))
		case seen[f]:
			return fmt.Errorf("%s.actions.approval[%d] %q: listed twice", where, i, f)
		}
		seen[f] = true
	}
	return nil
}

// Guardrails are the bounds that the actions of a cluster keep to: the forms
// propose values within them, and a plan beyond one warns, or is refused when
// Strict is set.
type Guardrails struct {
	// MaxPartitions is the most partitions of a topic, 1000 by default.
	MaxPartitions int `yaml:"max_partitions" json:"max_partitions"`
	// MaxReplication is the highest replication factor, 5 by default.
	MaxReplication int `yaml:"max_replication" json:"max_replication"`
	// MinThrottle and MaxThrottle bound the throttle of a job of moves, in
	// MiB/s, 10 and 500 by default.
	MinThrottle float64 `yaml:"min_throttle_mib" json:"min_throttle_mib"`
	MaxThrottle float64 `yaml:"max_throttle_mib" json:"max_throttle_mib"`
	// MaxReplayMessages is the most messages that a replay of a topic may
	// re-produce, counted by its preview after the filters: 100,000 when it is
	// left out (0). Beyond it the replay is refused, strict or not. Read it with
	// ReplayLimit.
	MaxReplayMessages int `yaml:"max_replay_messages" json:"max_replay_messages"`
	// Strict turns the warnings into blockers.
	Strict bool `yaml:"strict" json:"strict"`
}

// DefaultMaxReplayMessages is the bound of a replay when the configuration does
// not give one.
const DefaultMaxReplayMessages = 100_000

// ReplayLimit gives the most messages of a replay: the bound of the
// configuration, or the default when it gives none.
func (g Guardrails) ReplayLimit() int {
	if g.MaxReplayMessages == 0 {
		return DefaultMaxReplayMessages
	}
	return g.MaxReplayMessages
}
