package config

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"koncierge/internal/rules"
)

// EventTypes are the types of event of the journal (internal/store/history_events.go), the ones
// that a rule of alerts.events may name. The store cannot be read from here (it reads the
// configuration), so a test of the store keeps this list equal to its constants.
var EventTypes = []string{
	"broker_joined", "broker_left", "broker_config_changed", "broker_restarted", "broker_log_dirs_changed",
	"quorum_leader_changed", "quorum_voters_changed",
	"topic_created", "topic_deleted", "topic_config_changed", "partitions_added",
	"leader_changed", "isr_shrunk", "isr_expanded", "partition_offline", "partition_online",
	"replicas_changed", "reassignment_started", "reassignment_finished",
	"group_created", "group_deleted", "group_state_changed", "group_members_changed", "group_rebalanced",
	"capture_failed", "capture_partial", "metadata_log_gap", "collection_gap",
	"offsets_rewound", "offsets_removed", "offset_beyond_end", "group_clients_changed",
	"acl_added", "acl_removed",
	"log_dir_offline", "log_dir_online",
	"connector.failed", "connector.recovered",
	"connector.created", "connector.deleted", "connector.config_changed", "connector.state_changed", "connect.gap",
	"schema.registered", "schema.deleted", "schema.level_changed", "schema.mode_changed",
	"broker_release_changed",
}

// EventSeverities are the severities of a rule of alerts.events, the default being DefaultEventSeverity.
var EventSeverities = []string{"info", "warn", "severe"}

// DefaultEventSeverity is that of a rule of alerts.events that names none.
const DefaultEventSeverity = "warn"

// EventRule is a rule of alerts.events: one notification, once, when an event of the journal
// matches. Unlike a threshold (alerts.rules) it has no beginning and no end.
type EventRule struct {
	// Name is unique among the rules of events and the thresholds: lowercase letters, digits, dashes.
	Name string `yaml:"name"`
	// Types are the types of event that the rule watches, at least one.
	Types []string `yaml:"types"`
	// Match is a regular expression found anywhere in the name of the object of the event (its
	// subject: topic, group, broker...); none: every object.
	Match string `yaml:"match"`
	// Except is a regular expression that, found in the name of the object, sets the event aside.
	Except string `yaml:"except"`
	// Clusters limits the rule to those clusters; none for all.
	Clusters []string `yaml:"clusters"`
	// OffIn lists the environments (rules.Environments, and rules.EnvUndeclared for the clusters that declare none) where the
	// rule is not followed; none: followed everywhere.
	OffIn []string `yaml:"off_in"`
	// Severity is info, warn (the default) or severe.
	Severity string `yaml:"severity"`

	// compiled and compiledExcept are the expressions of Match and Except, filled by the validation.
	compiled, compiledExcept *regexp.Regexp
}

// AppliesEnv says whether the rule is followed in an environment ("" for a cluster that declares none).
func (r EventRule) AppliesEnv(env string) bool {
	if env == "" {
		env = rules.EnvUndeclared
	}
	return !slices.Contains(r.OffIn, env)
}

// Level is the severity of the rule, warn when it names none.
func (r EventRule) Level() string {
	if r.Severity == "" {
		return DefaultEventSeverity
	}
	return r.Severity
}

// Matches says whether an event of a cluster is one the rule watches: its cluster, its type and,
// when the rule has one, its match found in the subject of the event.
func (r EventRule) Matches(cluster, typ, subject string) bool {
	if len(r.Clusters) > 0 && !slices.Contains(r.Clusters, cluster) {
		return false
	}
	if !slices.Contains(r.Types, typ) {
		return false
	}
	re := r.compiled
	if re == nil && r.Match != "" { // a configuration built by hand, not validated
		re, _ = regexp.Compile(r.Match)
	}
	if re != nil && !re.MatchString(subject) {
		return false
	}
	ex := r.compiledExcept
	if ex == nil && r.Except != "" {
		ex, _ = regexp.Compile(r.Except)
	}
	return ex == nil || !ex.MatchString(subject)
}

// validateEvents checks the rules of alerts.events: each one on its own, the names (once among
// the events and the thresholds) and the clusters they name. It compiles their expressions.
func (c *Config) validateEvents() error {
	ids := map[string]bool{}
	for _, cl := range c.Clusters {
		ids[cl.ID] = true
	}
	names := map[string]bool{}
	for _, r := range c.Alerts.Rules {
		names[r.Name] = true
	}
	for i := range c.Alerts.Events {
		r := &c.Alerts.Events[i]
		where := fmt.Sprintf("alerts.events[%d]", i)
		if r.Name != "" {
			where = fmt.Sprintf("alerts.events %q", r.Name)
		}
		if err := r.Check(where); err != nil {
			return err
		}
		if names[r.Name] {
			return rules.NewFieldError("name", "duplicate_name", "%s: name used twice (the names of alerts.events and of alerts.rules are one list)", where)
		}
		names[r.Name] = true
		for _, id := range r.Clusters {
			if !ids[id] {
				return rules.NewFieldError("clusters", "unknown_cluster", "%s: clusters: %q is not a cluster of the file", where, id)
			}
		}
	}
	return nil
}

// Check validates a rule of events on its own, the name aside from its uniqueness and the clusters it names: the name, the
// types, the severity, the expressions of match and except (compiled here) and the environments of off_in. The refusal is a
// rules.FieldError, the field at fault and its stable code; where opens the message.
func (r *EventRule) Check(where string) error {
	if !eventName.MatchString(r.Name) {
		return rules.NewFieldError("name", "bad_name", "%s: name %q: expected lowercase letters, digits and dashes", where, r.Name)
	}
	if len(r.Types) == 0 {
		return rules.NewFieldError("types", "types_required", "%s: types is required: at least one of %s", where, strings.Join(EventTypes, ", "))
	}
	for _, t := range r.Types {
		if !slices.Contains(EventTypes, t) {
			return rules.NewFieldError("types", "unknown_type", "%s: types: %q is not a type of event (%s)", where, t, strings.Join(EventTypes, ", "))
		}
	}
	if r.Severity != "" && !slices.Contains(EventSeverities, r.Severity) {
		return rules.NewFieldError("severity", "bad_severity", "%s: severity %q: expected %s", where, r.Severity, strings.Join(EventSeverities, ", "))
	}
	if r.Match != "" {
		re, err := regexp.Compile(r.Match)
		if err != nil {
			return rules.NewFieldError("match", "bad_pattern", "%s: match %q: %v", where, r.Match, err)
		}
		r.compiled = re
	}
	if r.Except != "" {
		re, err := regexp.Compile(r.Except)
		if err != nil {
			return rules.NewFieldError("except", "bad_pattern", "%s: except %q: %v", where, r.Except, err)
		}
		r.compiledExcept = re
	}
	return validateOffIn(where, r.OffIn)
}

// eventName is the form of the name of a rule, that of alerts.rules.
var eventName = regexp.MustCompile(`^[a-z0-9-]+$`)
