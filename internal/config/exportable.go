package config

import (
	"fmt"
	"net/url"
	"reflect"
	"strings"
	"time"
)

// What the diagnostic bundle of Koncierge may say of the configuration in force. The bundle leaves the building (it is attached to a ticket),
// so it is built from the structure that was decoded, never from the text of a file (a password written in a comment cannot come out), and by
// a list of authorizations: every field of the configuration carries a decision below, and a field that is added without one fails the test
// of this file. What no decision names is left out.

// Decision is what becomes of a field in the bundle.
type Decision int

const (
	// Plain: the value is said as it is (a number, a duration, a name, a switch, a pattern of topics).
	Plain Decision = iota + 1
	// Secret: a secret or a token, said "defined" or "absent", never its value.
	Secret
	// Person: the name of an account or a directory entry of a person, said "defined" or "absent".
	Person
	// File: the path of a file is kept, its content is never read.
	File
	// URL: an address reduced to its scheme and its host, without credentials, path, parameters or fragment (the token of a webhook is in
	// the path).
	URL
	// Count: a list of people or of groups of people, said by its number only.
	Count
	// Omit: left out.
	Omit
)

// exportDecisions lists the fields of the configuration by decision; the path is that of the YAML ("clusters.sasl.password"), a list or a
// map being crossed without a sign.
var exportDecisions = map[Decision][]string{
	Plain: {
		"alerts.abandoned_days",
		"alerts.certificates.severe",
		"alerts.certificates.warn",
		"alerts.disk_target.clusters",
		"alerts.disk_target.default",
		"alerts.events.clusters",
		"alerts.events.except",
		"alerts.events.match",
		"alerts.events.name",
		"alerts.events.off_in",
		"alerts.events.severity",
		"alerts.events.types",
		"alerts.exclude",
		"alerts.future_timestamp.ahead",
		"alerts.mail.addr",
		"alerts.mail.from",
		"alerts.mail.require_tls",
		"alerts.min_duration",
		"alerts.notify.channels.channel",
		"alerts.notify.channels.max_per_hour",
		"alerts.notify.channels.min_severity",
		"alerts.notify.channels.reminder",
		"alerts.notify.channels.type",
		"alerts.partitioning.over_factor",
		"alerts.partitioning.over_rate",
		"alerts.partitioning.target_rate",
		"alerts.partitioning.under_disk_share",
		"alerts.partitioning.under_rate",
		"alerts.producer_silent.min_rate",
		"alerts.producer_silent.silence",
		"alerts.producer_silent.topics.match",
		"alerts.producer_silent.topics.silence",
		"alerts.rules.and.metric",
		"alerts.rules.and.op",
		"alerts.rules.and.value",
		"alerts.rules.brokers",
		"alerts.rules.clusters",
		"alerts.rules.except",
		"alerts.rules.floor",
		"alerts.rules.for",
		"alerts.rules.match",
		"alerts.rules.metric",
		"alerts.rules.name",
		"alerts.rules.off_in",
		"alerts.rules.op",
		"alerts.rules.severity",
		"alerts.rules.value",
		"alerts.rules.vs",
		"alerts.procedures.kind",
		"alerts.procedures.label",
		"alerts.saturation_days",
		"alerts.shipped.for",
		"alerts.shipped.name",
		"alerts.shipped.off_in",
		"alerts.shipped.value",
		"assistant.alert_comments",
		"assistant.label",
		"assistant.language",
		"assistant.mcp",
		"assistant.model",
		"assistant.models.label",
		"assistant.models.name",
		"assistant.models.timeout",
		"assistant.speech.model",
		"assistant.speech.voice",
		"assistant.speech.voices",
		"assistant.timeout",
		"assistant.transcription.language",
		"assistant.transcription.model",
		"auth.allow_unauthenticated_network",
		"auth.ldap.group_member_attribute",
		"auth.ldap.insecure_skip_verify",
		"auth.ldap.start_tls",
		"auth.ldap.user_attribute",
		"auth.mode",
		"auth.oidc.client_id",
		"auth.oidc.groups_claim",
		"auth.oidc.scopes",
		"auth.oidc.username_claim",
		"auth.session.idle",
		"auth.session.max",
		"clusters.actions.approval",
		"clusters.actions.enabled",
		"clusters.actions.guardrails.max_partitions",
		"clusters.actions.guardrails.max_replay_messages",
		"clusters.actions.guardrails.max_replication",
		"clusters.actions.guardrails.max_throttle_mib",
		"clusters.actions.guardrails.min_throttle_mib",
		"clusters.actions.guardrails.strict",
		"clusters.actions.produce",
		"clusters.actions.security",
		"clusters.bootstrap",
		"clusters.client_id",
		"clusters.collect.config_interval",
		"clusters.collect.consumer_offsets",
		"clusters.collect.logdir_interval",
		"clusters.collect.offsets_interval",
		"clusters.collect.topology_interval",
		"clusters.connect.internal_topics.config",
		"clusters.connect.internal_topics.offsets",
		"clusters.connect.internal_topics.status",
		"clusters.connect.managed",
		"clusters.connect.name",
		"clusters.connect.secret_settings",
		"clusters.connect.sim",
		"clusters.connect.tls.skip_hostname_verify",
		"clusters.controller.addresses",
		"clusters.controller.sasl.mechanism",
		"clusters.controller.tls.enabled",
		"clusters.controller.tls.skip_hostname_verify",
		"clusters.environment",
		"clusters.families.depth",
		"clusters.families.group_depth",
		"clusters.families.rules.match",
		"clusters.families.rules.name",
		"clusters.hosts.agent.path",
		"clusters.hosts.agent.port",
		"clusters.hosts.agent.scheme",
		"clusters.hosts.agent.sim",
		"clusters.hosts.agent.tls.skip_hostname_verify",
		"clusters.hosts.map",
		"clusters.hosts.names",
		"clusters.hosts.pattern",
		"clusters.id",
		"clusters.messages.enabled",
		"clusters.metrics.agent.path",
		"clusters.metrics.agent.port",
		"clusters.metrics.agent.scheme",
		"clusters.metrics.agent.sim",
		"clusters.metrics.agent.tls.skip_hostname_verify",
		"clusters.metrics.brokers",
		"clusters.metrics.source",
		"clusters.name",
		"clusters.retention.aggregates",
		"clusters.retention.coarse",
		"clusters.retention.events",
		"clusters.retention.fine",
		"clusters.retention.topology",
		"clusters.sasl.mechanism",
		"clusters.schema_registry.sim",
		"clusters.schema_registry.sim_history",
		"clusters.schema_registry.sim_contexts",
		"clusters.schema_registry.sim_subjects",
		"clusters.schema_registry.history_topic",
		"clusters.schema_registry.history_cluster",
		"clusters.schema_registry.tls.skip_hostname_verify",
		"clusters.sim",
		"clusters.sim_fetch_delay",
		"clusters.sim_replay",
		"clusters.sim_speed",
		"clusters.tls.enabled",
		"clusters.tls.skip_hostname_verify",
		"export.elastic.bulk_max_docs",
		"export.elastic.prefix",
		"export.elastic.setup",
		"export.interval",
		"export.max_series",
		"masking.rules.category",
		"masking.rules.fields",
		"masking.rules.method",
		"masking.rules.name",
		"masking.rules.topics",
		"server.data_dir",
		"server.listen",
		"server.secrets_dir",
		"teams.groups",
		"teams.name",
		"teams.topics",
	},
	Secret: {
		"alerts.mail.password",
		"assistant.api_key",
		"assistant.models.api_key",
		"auth.ldap.bind_password",
		"clusters.connect.password",
		"clusters.connect.token",
		"clusters.controller.sasl.password",
		"clusters.controller.tls.keystore_password",
		"clusters.controller.tls.truststore_password",
		"clusters.sasl.password",
		"clusters.schema_registry.password",
		"clusters.schema_registry.token",
		"clusters.tls.keystore_password",
		"clusters.tls.truststore_password",
		"export.elastic.api_key",
		"export.elastic.password",
		"export.otlp.headers",
	},
	Person: {
		"alerts.mail.username",
		"auth.ldap.bind_dn",
		"clusters.connect.username",
		"clusters.controller.sasl.username",
		"clusters.hosts.agent.username",
		"clusters.metrics.agent.username",
		"clusters.principal",
		"clusters.sasl.username",
		"clusters.schema_registry.username",
		"export.elastic.username",
	},
	File: {
		"alerts.mail.ca_file",
		"alerts.mail.password_file",
		"assistant.api_key_file",
		"assistant.models.api_key_file",
		"assistant.speech.api_key_file",
		"assistant.transcription.api_key_file",
		"auth.ldap.bind_password_file",
		"auth.ldap.ca_file",
		"auth.oidc.ca_file",
		"auth.oidc.client_secret_file",
		"clusters.connect.password_file",
		"clusters.connect.tls.ca_file",
		"clusters.connect.tls.cert_file",
		"clusters.connect.tls.key_file",
		"clusters.connect.token_file",
		"clusters.controller.sasl.password_file",
		"clusters.controller.tls.ca_file",
		"clusters.controller.tls.cert_file",
		"clusters.controller.tls.key_file",
		"clusters.controller.tls.keystore_file",
		"clusters.controller.tls.keystore_password_file",
		"clusters.controller.tls.truststore_file",
		"clusters.controller.tls.truststore_password_file",
		"clusters.hosts.agent.password_file",
		"clusters.hosts.agent.tls.ca_file",
		"clusters.hosts.agent.tls.cert_file",
		"clusters.hosts.agent.tls.key_file",
		"clusters.metrics.agent.password_file",
		"clusters.metrics.agent.tls.ca_file",
		"clusters.metrics.agent.tls.cert_file",
		"clusters.metrics.agent.tls.key_file",
		"clusters.sasl.password_file",
		"clusters.schema_registry.password_file",
		"clusters.schema_registry.tls.ca_file",
		"clusters.schema_registry.tls.cert_file",
		"clusters.schema_registry.tls.key_file",
		"clusters.schema_registry.token_file",
		"clusters.tls.ca_file",
		"clusters.tls.cert_file",
		"clusters.tls.key_file",
		"clusters.tls.keystore_file",
		"clusters.tls.keystore_password_file",
		"clusters.tls.truststore_file",
		"clusters.tls.truststore_password_file",
		"export.elastic.api_key_file",
		"export.elastic.ca_file",
		"export.elastic.password_file",
		"export.otlp.ca_file",
		"alerts.webhook.header_files",
		"export.otlp.header_files",
		"masking.hash_key_file",
		"teams.webhook.header_files",
		"server.metrics_token_file",
		"server.tls.cert_file",
		"server.tls.key_file",
	},
	URL: {
		"alerts.notify.public_url",
		"alerts.procedures.url",
		"alerts.webhook.url",
		"assistant.models.url",
		"assistant.speech.url",
		"assistant.transcription.url",
		"assistant.url",
		"auth.ldap.url",
		"auth.oidc.issuer",
		"auth.oidc.redirect_url",
		"clusters.connect.urls",
		"clusters.schema_registry.urls",
		"export.elastic.urls",
		"export.otlp.url",
		"teams.webhook.url",
	},
	Count: {
		"alerts.mail.to",
		"auth.ldap.operator_groups",
		"auth.ldap.reader_groups",
		"auth.oidc.operator_groups",
		"auth.oidc.reader_groups",
		"auth.super_admins",
		"clusters.access.operator_groups",
		"clusters.access.reader_groups",
		"clusters.messages.readers",
		"masking.exempt.groups",
		"masking.exempt.users",
		"teams.mail.to",
		"teams.principals",
	},
	Omit: {
		"alerts.notify.channels.template", // may hold a token
		"auth.ldap.group_base_dn",
		"auth.ldap.user_base_dn",
		"auth.ldap.user_filter",
	},
}

// DecisionPaths lists the paths of the fields that carry a decision (for the tests of the other packages).
func DecisionPaths(d Decision) []string { return append([]string(nil), exportDecisions[d]...) }

// decisionOf maps a path to its decision; built once.
var decisionOf = func() map[string]Decision {
	m := map[string]Decision{}
	for d, paths := range exportDecisions {
		for _, p := range paths {
			m[p] = d
		}
	}
	return m
}()

const (
	definedMark = "‹défini›"
	absentMark  = "‹absent›"
)

// ForBundle gives the configuration in force as the diagnostic bundle says it: a tree of the fields that the decisions let out, with the
// secrets replaced by "‹défini›" or "‹absent›", the files by their path, the addresses by their scheme and host, the people by their number.
// A field without a decision is omitted. The tree is meant to be written as YAML.
func ForBundle(cfg Config) map[string]any {
	out, _ := walkExport(reflect.ValueOf(cfg), "").(map[string]any)
	return out
}

// ExportableFields lists the paths of the leaf fields of the configuration, by the names of the YAML: the tests hold the table of decisions
// to it.
func ExportableFields() []string {
	var out []string
	var walk func(t reflect.Type, path string, depth int)
	walk = func(t reflect.Type, path string, depth int) {
		for t.Kind() == reflect.Ptr || t.Kind() == reflect.Slice || t.Kind() == reflect.Map {
			t = t.Elem()
		}
		if t.Kind() != reflect.Struct || depth > 8 || t == reflect.TypeOf(time.Time{}) {
			out = append(out, path)
			return
		}
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			name := yamlName(f)
			if name == "" {
				continue
			}
			walk(f.Type, join(path, name), depth+1)
		}
	}
	walk(reflect.TypeOf(Config{}), "", 0)
	return out
}

func join(path, name string) string {
	if path == "" {
		return name
	}
	return path + "." + name
}

// yamlName is the name of a field in the YAML; "" for one that is not in it.
func yamlName(f reflect.StructField) string {
	if !f.IsExported() {
		return ""
	}
	tag := strings.Split(f.Tag.Get("yaml"), ",")[0]
	if tag == "-" {
		return ""
	}
	if tag == "" {
		return strings.ToLower(f.Name)
	}
	return tag
}

func walkExport(v reflect.Value, path string) any {
	for v.Kind() == reflect.Ptr || v.Kind() == reflect.Interface {
		if v.IsNil() {
			return nil
		}
		v = v.Elem()
	}
	switch {
	case v.Kind() == reflect.Struct && v.Type() != reflect.TypeOf(time.Time{}):
		m := map[string]any{}
		for i := 0; i < v.NumField(); i++ {
			name := yamlName(v.Type().Field(i))
			if name == "" {
				continue
			}
			if x := walkExport(v.Field(i), join(path, name)); x != nil {
				m[name] = x
			}
		}
		if len(m) == 0 {
			return nil
		}
		return m
	case v.Kind() == reflect.Slice && isStructy(v.Type().Elem()):
		var items []any
		for i := 0; i < v.Len(); i++ {
			if x := walkExport(v.Index(i), path); x != nil {
				items = append(items, x)
			}
		}
		if items == nil {
			return nil
		}
		return items
	}
	return leafExport(v, path)
}

func isStructy(t reflect.Type) bool {
	for t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	return t.Kind() == reflect.Struct && t != reflect.TypeOf(time.Time{})
}

// leafExport applies the decision of a field to its value; nil leaves the key out.
func leafExport(v reflect.Value, path string) any {
	d, ok := decisionOf[path]
	if !ok || d == Omit {
		return nil
	}
	empty := v.IsZero() || ((v.Kind() == reflect.Slice || v.Kind() == reflect.Map) && v.Len() == 0)
	switch d {
	case Secret, Person:
		if empty {
			return absentMark
		}
		return definedMark
	case Count:
		if empty {
			return nil
		}
		n := 1
		if v.Kind() == reflect.Slice || v.Kind() == reflect.Map {
			n = v.Len()
		}
		return fmt.Sprintf("%d (non listés)", n)
	}
	if empty {
		return nil
	}
	switch d {
	case URL:
		return mapStrings(v, ReduceURL)
	case File, Plain:
		return plainValue(v)
	}
	return nil
}

func mapStrings(v reflect.Value, f func(string) string) any {
	if v.Kind() == reflect.Slice {
		out := make([]string, 0, v.Len())
		for i := 0; i < v.Len(); i++ {
			out = append(out, f(fmt.Sprint(v.Index(i).Interface())))
		}
		return out
	}
	return f(fmt.Sprint(v.Interface()))
}

// plainValue gives a value as YAML writes it: scalars as they are, durations and the like as their text, lists of them as lists.
func plainValue(v reflect.Value) any {
	switch v.Kind() {
	case reflect.Slice, reflect.Array:
		out := make([]any, 0, v.Len())
		for i := 0; i < v.Len(); i++ {
			out = append(out, plainValue(v.Index(i)))
		}
		return out
	case reflect.Map:
		out := map[string]any{}
		for _, k := range v.MapKeys() {
			out[fmt.Sprint(k.Interface())] = plainValue(v.MapIndex(k))
		}
		return out
	case reflect.Ptr, reflect.Interface:
		if v.IsNil() {
			return nil
		}
		return plainValue(v.Elem())
	}
	if s, ok := v.Interface().(fmt.Stringer); ok {
		return s.String()
	}
	if v.Type() == reflect.TypeOf(time.Duration(0)) {
		return v.Interface().(time.Duration).String()
	}
	return v.Interface()
}

// ReduceURL reduces an address to its scheme and its host (with the port): no credentials, path, parameters or fragment. An address with no
// scheme (host:port) is kept as a host; one that cannot be read is not repeated.
func ReduceURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if !strings.Contains(raw, "://") {
		host := raw
		if j := strings.IndexAny(host, "/?#"); j >= 0 {
			host = host[:j]
		}
		if i := strings.LastIndex(host, "@"); i >= 0 {
			host = host[i+1:]
		}
		return host
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		scheme, _, _ := strings.Cut(raw, "://")
		return scheme + "://‹illisible›"
	}
	return u.Scheme + "://" + u.Host
}
