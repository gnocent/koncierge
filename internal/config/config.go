// Package config loads and validates the YAML configuration file: the HTTP
// server, authentication and the list of Kafka clusters with their
// collection and retention settings.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/go-ldap/ldap/v3"
	"gopkg.in/yaml.v3"
)

// Config is the whole configuration file.
type Config struct {
	Server    Server    `yaml:"server"`
	Auth      Auth      `yaml:"auth"`
	Alerts    Alerts    `yaml:"alerts"`
	Assistant Assistant `yaml:"assistant"`
	// Teams own topics, groups and principals by their names, whatever the
	// cluster; without any, nothing is owned and nothing changes.
	Teams []Team `yaml:"teams"`
	// Export is nil, and nothing leaves the instance, unless the section is there.
	Export *Export `yaml:"export"`
	// Masking hides fields of the messages when they are read in Koncierge, for
	// every account except the exempted ones; without rules nothing is masked.
	Masking  Masking   `yaml:"masking"`
	Clusters []Cluster `yaml:"clusters"`
	// Settings says what the start made this configuration of: set by the start, never read from
	// a file.
	Settings SettingsOrigin `yaml:"-" json:"-"`
	// noDirectory lets auth.mode ldap pass without a directory: see ParseWithoutDirectory.
	noDirectory bool
	// secretsDefault says that server.secrets_dir was empty and took the default folder.
	secretsDefault bool
}

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// attributePattern is an LDAP attribute description (RFC 4512).
var attributePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]*$`)

// headerNamePattern is the token of an HTTP header name (RFC 9110).
var headerNamePattern = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$")

// prefixPattern is what the prefix of the data streams may be: lower case, and
// not starting with a dash, an underscore, a plus or a dot, which an index name
// cannot (or should not) start with.
var prefixPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,99}$`)

// MinExportInterval is the shortest period of the export.
const MinExportInterval = 15 * time.Second

// Load reads the file, applies the defaults and validates the result.
// Secrets given as *_file are read into their in-memory field.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	cfg, err := Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return cfg, nil
}

// Parse is Load on bytes already read.
func Parse(data []byte) (*Config, error) { return parseWith(data, true, false) }

// ParseWithoutDirectory is Parse that does not ask a directory of auth.mode ldap: the file may
// have no auth.ldap, or one that does not hold. It is for the start that has nothing better to
// serve (see loadServeConfig, the repair mode), where the rescue account is the one way in; the
// configuration that it gives is never used otherwise.
func ParseWithoutDirectory(data []byte) (*Config, error) {
	return parseWith(data, true, true)
}

// parse is Parse, reading the files of the secrets or not.
func parse(data []byte, readFiles bool) (*Config, error) {
	return parseWith(data, readFiles, false)
}

func parseWith(data []byte, readFiles, noDirectory bool) (*Config, error) {
	var cfg Config
	cfg.noDirectory = noDirectory
	dec := yaml.NewDecoder(strings.NewReader(string(data)))
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil && !errors.Is(err, errEOF(err)) {
		return nil, err
	}
	cfg.defaults()
	if err := cfg.defaultSecretsDir(); err != nil {
		return nil, err
	}
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	if readFiles {
		if err := cfg.readSecrets(); err != nil {
			return nil, err
		}
	}
	return &cfg, nil
}

// errEOF turns an empty document into an empty configuration.
func errEOF(err error) error {
	if err != nil && err.Error() == "EOF" {
		return err
	}
	return errors.New("not EOF")
}

// defaultSecretsDir gives an empty server.secrets_dir the folder "secrets" of the data folder (made
// absolute), so that the settings kept in the database can name files of secrets without the file
// having to say where. A value in the file is kept as it is. Parsing creates nothing: the start
// calls EnsureSecretsDir once it writes in the data folder.
func (c *Config) defaultSecretsDir() error {
	if c.Server.SecretsDir != "" {
		return nil
	}
	dir, err := filepath.Abs(filepath.Join(c.Server.DataDir, "secrets"))
	if err != nil {
		return fmt.Errorf("server.secrets_dir: %w", err)
	}
	c.Server.SecretsDir, c.secretsDefault = dir, true
	return nil
}

// EnsureSecretsDir creates the folder of secrets that the default named (mode 0700) when it is
// missing; it does nothing for a folder that the file set. A data folder that cannot be written is
// an error that says what to do.
func (c *Config) EnsureSecretsDir() error {
	if !c.secretsDefault {
		return nil
	}
	if err := os.MkdirAll(c.Server.SecretsDir, 0o700); err != nil {
		return fmt.Errorf("server.secrets_dir is empty, so it is %s, which cannot be created (set server.secrets_dir, or make server.data_dir writable): %w", c.Server.SecretsDir, err)
	}
	return nil
}

func (c *Config) defaults() {
	if c.Server.Listen == "" {
		c.Server.Listen = "127.0.0.1:8090"
	}
	if c.Server.DataDir == "" {
		c.Server.DataDir = "data"
	}
	if c.Auth.Mode == "" {
		c.Auth.Mode = "none"
	}
	if c.Auth.Session.Idle == 0 {
		c.Auth.Session.Idle = 12 * time.Hour
	}
	if c.Auth.Session.Max == 0 {
		c.Auth.Session.Max = 7 * 24 * time.Hour
	}
	if c.Auth.LDAP.UserFilter == "" {
		c.Auth.LDAP.UserFilter = "(uid=%s)"
	}
	if c.Auth.LDAP.UserAttribute == "" {
		c.Auth.LDAP.UserAttribute = "uid"
	}
	if c.Auth.LDAP.GroupMemberAttribute == "" {
		c.Auth.LDAP.GroupMemberAttribute = "member"
	}
	if len(c.Auth.OIDC.Scopes) == 0 {
		c.Auth.OIDC.Scopes = []string{"openid", "profile", "email"}
	}
	if c.Auth.OIDC.UsernameClaim == "" {
		c.Auth.OIDC.UsernameClaim = "preferred_username"
	}
	if c.Auth.OIDC.GroupsClaim == "" {
		c.Auth.OIDC.GroupsClaim = "groups"
	}
	if c.Assistant.Timeout == 0 {
		c.Assistant.Timeout = 2 * time.Minute
	}
	if c.Assistant.AlertComments == nil {
		n := DefaultAlertComments
		c.Assistant.AlertComments = &n
	}
	if c.Assistant.Language == "" {
		c.Assistant.Language = "en"
	}
	if c.Alerts.MinDuration == 0 {
		c.Alerts.MinDuration = 2 * time.Minute
	}
	if c.Alerts.SaturationDays == nil {
		n := DefaultSaturationDays
		c.Alerts.SaturationDays = &n
	}
	if c.Alerts.AbandonedDays == nil {
		n := DefaultAbandonedDays
		c.Alerts.AbandonedDays = &n
	}
	if c.Alerts.Exclude == nil {
		c.Alerts.Exclude = []string{"no_reader", "disk_imbalance", "collection_partial", "leaders_not_preferred", "members_unbalanced", "leadership_away", "eager_rebalances", "group_member_lagging", "group_late"}
	}
	if e := c.Export; e != nil {
		if e.Interval == 0 {
			e.Interval = time.Minute
		}
		if e.MaxSeries == 0 {
			e.MaxSeries = 500_000
		}
		if o := e.OTLP; o != nil {
			o.URL = strings.TrimRight(o.URL, "/")
		}
		if el := e.Elastic; el != nil {
			for i := range el.URLs {
				el.URLs[i] = strings.TrimRight(el.URLs[i], "/")
			}
			if el.Prefix == "" {
				el.Prefix = "koncierge"
			}
			if el.Setup == nil {
				t := true
				el.Setup = &t
			}
			if el.BulkMaxDocs == 0 {
				el.BulkMaxDocs = 2000
			}
		}
	}
	for i := range c.Clusters {
		cl := &c.Clusters[i]
		if cl.Name == "" {
			cl.Name = cl.ID
		}
		if cl.ClientID == "" {
			cl.ClientID = "koncierge"
		}
		if cl.Messages.Enabled == nil {
			t := true
			cl.Messages.Enabled = &t
		}
		if cl.SimReplay > 0 && cl.SimSpeed == 0 {
			cl.SimSpeed = 60
		}
		if sr := cl.SchemaRegistry; sr != nil {
			for j := range sr.URLs {
				sr.URLs[j] = strings.TrimRight(sr.URLs[j], "/")
			}
		}
		for j := range cl.Connect {
			for k := range cl.Connect[j].URLs {
				cl.Connect[j].URLs[k] = strings.TrimRight(cl.Connect[j].URLs[k], "/")
			}
		}
		if h := &cl.Hosts; h.ReadsHosts() && !h.Sim && h.Port == 0 {
			h.Port = DefaultHostPort
		}
		if cl.Collect.TopologyInterval == 0 {
			cl.Collect.TopologyInterval = 30 * time.Second
		}
		if cl.Collect.OffsetsInterval == 0 {
			cl.Collect.OffsetsInterval = 15 * time.Second
		}
		if cl.Retention.Fine == 0 {
			cl.Retention.Fine = 3 * time.Hour
		}
		if cl.Retention.Coarse == 0 {
			cl.Retention.Coarse = 72 * time.Hour
		}
		if cl.Retention.Aggregates == 0 {
			cl.Retention.Aggregates = 15 * 24 * time.Hour
		}
		if cl.Retention.Topology == 0 {
			cl.Retention.Topology = 15 * 24 * time.Hour
		}
		if cl.Retention.Events >= 0 { // a negative one is refused below, as the others
			cl.Retention.Events = cl.Retention.EventsKept()
		}
		g := &cl.Actions.Guardrails
		if g.MaxPartitions == 0 {
			g.MaxPartitions = 1000
		}
		if g.MaxReplication == 0 {
			g.MaxReplication = 5
		}
		if g.MinThrottle == 0 {
			g.MinThrottle = 10
		}
		if g.MaxThrottle == 0 {
			g.MaxThrottle = 500
		}
	}
}

func (c *Config) validate() error {
	if u := c.Alerts.Webhook.URL; u != "" && !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return errors.New("alerts.webhook.url: expected http:// or https://")
	}
	if m := c.Alerts.Mail; m.Addr != "" && (m.From == "" || len(m.To) == 0) {
		return errors.New("alerts.mail: from and to are required with addr")
	}
	if err := c.Alerts.Notify.validate(); err != nil {
		return err
	}
	if a := c.Assistant; a.URL != "" {
		if !strings.HasPrefix(a.URL, "http://") && !strings.HasPrefix(a.URL, "https://") {
			return errors.New("assistant.url: expected http:// or https://")
		}
		if a.Model == "" {
			return errors.New("assistant.model is required with url")
		}
	} else if a.Model != "" || a.APIKey != "" || a.APIKeyFile != "" || len(a.Models) > 0 {
		return errors.New("assistant: model, api_key and models go with url")
	}
	if t := c.Assistant.Transcription; t.URL != "" {
		switch {
		case c.Assistant.URL == "":
			return errors.New("assistant.transcription goes with assistant.url")
		case !strings.HasPrefix(t.URL, "http://") && !strings.HasPrefix(t.URL, "https://"):
			return errors.New("assistant.transcription.url: expected http:// or https://")
		case t.Model == "":
			return errors.New("assistant.transcription.model is required with url")
		}
	} else if t.Model != "" || t.APIKeyFile != "" {
		return errors.New("assistant.transcription: model and api_key_file go with url")
	}
	if sp := c.Assistant.Speech; sp.URL != "" {
		switch {
		case c.Assistant.URL == "":
			return errors.New("assistant.speech goes with assistant.url")
		case !strings.HasPrefix(sp.URL, "http://") && !strings.HasPrefix(sp.URL, "https://"):
			return errors.New("assistant.speech.url: expected http:// or https://")
		case sp.Model == "":
			return errors.New("assistant.speech.model is required with url")
		case sp.Voice == "":
			return errors.New("assistant.speech.voice is required with url")
		}
		for lang, v := range sp.Voices {
			if lang != "en" && lang != "fr" {
				return fmt.Errorf("assistant.speech.voices.%s: expected en or fr", lang)
			}
			if v == "" {
				return fmt.Errorf("assistant.speech.voices.%s: the voice is empty", lang)
			}
		}
	} else if sp.Model != "" || sp.Voice != "" || sp.APIKeyFile != "" || len(sp.Voices) > 0 {
		return errors.New("assistant.speech: model, voice, voices and api_key_file go with url")
	}
	if l := c.Assistant.Transcription.Language; l != "" && l != "en" && l != "fr" {
		return fmt.Errorf("assistant.transcription.language %q: expected en or fr", l)
	}
	// A timeout under 10 s is a unit forgotten ("timeout: 300" is 300 ns).
	answer := func(where string, d time.Duration) error {
		if d != 0 && (d < 10*time.Second || d > MaxAnswer) {
			return fmt.Errorf("%s.timeout %s: between 10s and %s", where, d, MaxAnswer)
		}
		return nil
	}
	if err := answer("assistant", c.Assistant.Timeout); err != nil {
		return err
	}
	if n := c.Assistant.MaxAlertComments(); n < 0 || n > MaxAlertCommentsSet {
		return fmt.Errorf("assistant.alert_comments %d: between 0 and %d", n, MaxAlertCommentsSet)
	}
	if l := c.Assistant.Language; l != "en" && l != "fr" {
		return fmt.Errorf("assistant.language %q: expected en or fr", l)
	}
	names := map[string]bool{c.Assistant.Model: true}
	for i, m := range c.Assistant.Models {
		where := fmt.Sprintf("assistant.models[%d]", i)
		switch {
		case m.Name == "":
			return fmt.Errorf("%s.name is required", where)
		case names[m.Name]:
			return fmt.Errorf("%s.name %q: listed twice", where, m.Name)
		case m.URL != "" && !strings.HasPrefix(m.URL, "http://") && !strings.HasPrefix(m.URL, "https://"):
			return fmt.Errorf("%s.url: expected http:// or https://", where)
		}
		if err := answer(where, m.Timeout); err != nil {
			return err
		}
		names[m.Name] = true
	}
	switch c.Auth.Mode {
	case "none", "local", "ldap", "oidc":
	default:
		return fmt.Errorf("auth.mode %q: expected none, local, ldap or oidc", c.Auth.Mode)
	}
	if err := c.validateBootstrapKeys(); err != nil {
		return err
	}
	if c.Auth.Mode == "oidc" {
		o := c.Auth.OIDC
		switch {
		case o.Issuer == "":
			return errors.New("auth.oidc.issuer is required")
		case !secureOrLoopback(o.Issuer):
			return errors.New("auth.oidc.issuer: expected https:// (http:// only for localhost)")
		case o.RedirectURL == "":
			return errors.New("auth.oidc.redirect_url is required")
		case !secureOrLoopback(o.RedirectURL):
			return errors.New("auth.oidc.redirect_url: expected https:// (http:// only for localhost)")
		case o.ClientID == "":
			return errors.New("auth.oidc.client_id is required")
		case len(o.OperatorGroups)+len(o.ReaderGroups) == 0 && !c.everyClusterHasAccess():
			// Clusters that all have groups of their own need no global one.
			return errors.New("auth.oidc: operator_groups or reader_groups is required")
		}
	}
	if c.Auth.Mode == "ldap" && !c.noDirectory {
		l := c.Auth.LDAP
		switch {
		case l.URL == "":
			return errors.New("auth.ldap.url is required")
		case !strings.HasPrefix(l.URL, "ldap://") && !strings.HasPrefix(l.URL, "ldaps://"):
			return errors.New("auth.ldap.url: expected ldap:// or ldaps://")
		case l.UserBaseDN == "":
			return errors.New("auth.ldap.user_base_dn is required")
		case strings.Count(l.UserFilter, "%s") != 1:
			return fmt.Errorf("auth.ldap.user_filter %q: expected exactly one %%s", l.UserFilter)
		case !attributePattern.MatchString(l.UserAttribute):
			return fmt.Errorf("auth.ldap.user_attribute %q: expected an attribute name (letters, digits and dashes)", l.UserAttribute)
		case !attributePattern.MatchString(l.GroupMemberAttribute):
			return fmt.Errorf("auth.ldap.group_member_attribute %q: expected an attribute name (letters, digits and dashes)", l.GroupMemberAttribute)
		case len(l.OperatorGroups)+len(l.ReaderGroups) == 0 && !c.everyClusterHasAccess():
			// Clusters that all have groups of their own need no global one.
			return errors.New("auth.ldap: operator_groups or reader_groups is required")
		case l.BindDN == "" || (l.BindPassword == "" && l.BindPasswordFile == ""):
			// The service account searches the users; the client refuses a
			// bind with an empty password.
			return errors.New("auth.ldap: bind_dn and bind_password (or bind_password_file) are required")
		}
		// The filter as the login fills it must compile: (uid=%s), not uid=%s.
		if _, err := ldap.CompileFilter(strings.Replace(l.UserFilter, "%s", ldap.EscapeFilter("login"), 1)); err != nil {
			return fmt.Errorf("auth.ldap.user_filter %q: %v", l.UserFilter, err)
		}
		// And as the check of an account applies it, with the login left open.
		if _, err := l.LookupFilter(); err != nil {
			return err
		}
	}
	// An idle timeout under a minute, or a lifetime under it, is a unit
	// forgotten: everybody would be logged out at once.
	if s := c.Auth.Session; s.Idle < time.Minute || s.Max < s.Idle {
		return fmt.Errorf("auth.session: expected idle (%s) of at least 1m and max (%s) not under idle", s.Idle, s.Max)
	}
	if c.Alerts.MinDuration < 0 {
		return fmt.Errorf("alerts.min_duration %s: cannot be negative", c.Alerts.MinDuration)
	}
	if n := c.Alerts.Saturation(); n < 0 {
		return fmt.Errorf("alerts.saturation_days %d: cannot be negative (0 turns the projection off)", n)
	}
	if err := c.validateDiskTarget(); err != nil {
		return err
	}
	if n := c.Alerts.Abandoned(); n < 0 {
		return fmt.Errorf("alerts.abandoned_days %d: cannot be negative (0 never sets a group aside)", n)
	}
	if err := c.validatePartitioning(); err != nil {
		return err
	}
	if err := c.validateFutureTimestamp(); err != nil {
		return err
	}
	if err := c.validateRules(); err != nil {
		return err
	}
	if err := c.validateShipped(); err != nil {
		return err
	}
	if err := c.validateProcedures(); err != nil {
		return err
	}
	if err := c.validateEvents(); err != nil {
		return err
	}
	if err := c.validateProducerSilent(); err != nil {
		return err
	}
	if err := c.validateCertificates(); err != nil {
		return err
	}
	if err := c.Alerts.Webhook.validate("alerts.webhook"); err != nil {
		return err
	}
	if err := c.validateTeams(); err != nil {
		return err
	}
	if err := c.validateExport(); err != nil {
		return err
	}
	if err := c.validateMasking(); err != nil {
		return err
	}
	if err := c.validateHistoryClusters(); err != nil {
		return err
	}
	if (c.Server.TLS.CertFile == "") != (c.Server.TLS.KeyFile == "") {
		return errors.New("server.tls: cert_file and key_file go together")
	}
	seen := map[string]bool{}
	for i, cl := range c.Clusters {
		where := fmt.Sprintf("clusters[%d]", i)
		if !idPattern.MatchString(cl.ID) {
			return fmt.Errorf("%s.id %q: expected lowercase letters, digits and dashes", where, cl.ID)
		}
		if seen[cl.ID] {
			return fmt.Errorf("%s.id %q: duplicate", where, cl.ID)
		}
		seen[cl.ID] = true
		if cl.Sim == "" && len(cl.Bootstrap) == 0 {
			return fmt.Errorf("%s.bootstrap is required", where)
		}
		if err := validateEnvironment(where, cl.Environment); err != nil {
			return err
		}
		if a := cl.Access; a != nil {
			switch {
			case c.Auth.Mode != "ldap" && c.Auth.Mode != "oidc":
				return fmt.Errorf("%s.access: roles by group need auth.mode ldap or oidc", where)
			case len(a.OperatorGroups)+len(a.ReaderGroups) == 0:
				return fmt.Errorf("%s.access: operator_groups or reader_groups is required", where)
			}
			for _, g := range slices.Concat(a.OperatorGroups, a.ReaderGroups) {
				if strings.TrimSpace(g) == "" {
					return fmt.Errorf("%s.access: a group cannot be empty", where)
				}
			}
		}
		if err := c.validateApproval(where, cl); err != nil {
			return err
		}
		if cl.SimReplay != 0 && cl.Sim == "" {
			return fmt.Errorf("%s.sim_replay needs a simulated cluster", where)
		}
		if cl.SimFetchDelay != 0 && cl.Sim == "" {
			return fmt.Errorf("%s.sim_fetch_delay needs a simulated cluster", where)
		}
		if cl.SimFetchDelay < 0 {
			return fmt.Errorf("%s.sim_fetch_delay: expected a duration of zero or more", where)
		}
		if cl.SimReplay > 0 && cl.SimSpeed <= 1 {
			return fmt.Errorf("%s.sim_speed: expected more than 1", where)
		}
		if err := validateConnection(where, cl.SASL, cl.TLS); err != nil {
			return err
		}
		if err := validatePrincipal(where, cl); err != nil {
			return err
		}
		if err := validateController(where, cl); err != nil {
			return err
		}
		if err := validateSchemaRegistry(where, cl); err != nil {
			return err
		}
		if err := validateConnect(where, cl); err != nil {
			return err
		}
		if err := validateMetrics(where, cl); err != nil {
			return err
		}
		for j, rule := range cl.Families.Rules {
			if rule.Name == "" {
				return fmt.Errorf("%s.families.rules[%d].name is required", where, j)
			}
			if _, err := regexp.Compile(rule.Match); err != nil {
				return fmt.Errorf("%s.families.rules[%d].match: %w", where, j, err)
			}
		}
		if cl.Families.Depth < 0 || cl.Families.GroupDepth < 0 {
			return fmt.Errorf("%s.families: depths cannot be negative", where)
		}
		if cl.Hosts.Pattern != "" {
			if _, err := regexp.Compile(cl.Hosts.Pattern); err != nil {
				return fmt.Errorf("%s.hosts.pattern: %w", where, err)
			}
		}
		if v := cl.Collect.ConfigInterval; v != 0 && v < time.Second {
			return fmt.Errorf("%s.collect.config_interval: expected at least 1s", where)
		}
		if v := cl.Collect.LogDirInterval; v != 0 && v < time.Second {
			return fmt.Errorf("%s.collect.logdir_interval: expected at least 1s", where)
		}
		if g := cl.Actions.Guardrails; g.MaxPartitions < 1 || g.MaxReplication < 1 || g.MinThrottle <= 0 || g.MaxThrottle < g.MinThrottle || g.MaxReplayMessages < 0 {
			return fmt.Errorf("%s.actions.guardrails: expected positive bounds, min_throttle_mib not above max_throttle_mib", where)
		}
		for _, d := range []struct {
			name string
			v    time.Duration
		}{
			{"collect.topology_interval", cl.Collect.TopologyInterval},
			{"collect.offsets_interval", cl.Collect.OffsetsInterval},
			{"retention.fine", cl.Retention.Fine},
			{"retention.coarse", cl.Retention.Coarse},
			{"retention.aggregates", cl.Retention.Aggregates},
			{"retention.topology", cl.Retention.Topology},
			{"retention.events", cl.Retention.Events},
		} {
			if d.v < time.Second {
				return fmt.Errorf("%s.%s: expected at least 1s", where, d.name)
			}
		}
		// The series live in the weekly topology files: those files go with
		// retention.topology, and the series with them.
		for _, d := range []struct {
			name string
			v    time.Duration
		}{
			{"fine", cl.Retention.Fine}, {"coarse", cl.Retention.Coarse}, {"aggregates", cl.Retention.Aggregates},
		} {
			if d.v > cl.Retention.Topology {
				return fmt.Errorf("%s.retention.%s (%s) exceeds retention.topology (%s): the series live in the topology files", where, d.name, d.v, cl.Retention.Topology)
			}
		}
	}
	return nil
}

// everyClusterHasAccess says that the clusters, at least one, all have groups of
// their own: nobody needs a global role then.
// secureOrLoopback accepts an https URL, or an http one whose host is a loopback name or address.
func secureOrLoopback(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return false
	}
	switch u.Scheme {
	case "https":
		return true
	case "http":
		h := u.Hostname()
		return h == "localhost" || h == "127.0.0.1" || h == "::1"
	}
	return false
}

func (c *Config) everyClusterHasAccess() bool {
	return len(c.Clusters) > 0 && !slices.ContainsFunc(c.Clusters, func(cl Cluster) bool { return cl.Access == nil })
}

// readSecrets loads every *_file into its value field, or only those of the given sections (the keys of
// SettingsKeys; auth.ldap for the directory) when there are some: a file that is gone from a section
// that nobody asked about is not an error.
func (c *Config) readSecrets(only ...string) error {
	want := func(section string) bool { return len(only) == 0 || slices.Contains(only, section) }
	read := func(what, file string, into *string) error {
		if file == "" {
			return nil
		}
		if *into != "" {
			return fmt.Errorf("%s: value and file both set", what)
		}
		b, err := os.ReadFile(file)
		if err != nil {
			return fmt.Errorf("%s: %w", what, err)
		}
		*into = strings.TrimRight(string(b), "\r\n")
		return nil
	}
	if !c.noDirectory && want(ldapKey) {
		if err := read("auth.ldap.bind_password_file", c.Auth.LDAP.BindPasswordFile, &c.Auth.LDAP.BindPassword); err != nil {
			return err
		}
	}
	if c.Auth.Mode == "oidc" && want("auth") {
		if err := read("auth.oidc.client_secret_file", c.Auth.OIDC.ClientSecretFile, &c.Auth.OIDC.ClientSecret); err != nil {
			return err
		}
	}
	if want("alerts") {
		if err := read("alerts.mail.password_file", c.Alerts.Mail.PasswordFile, &c.Alerts.Mail.Password); err != nil {
			return err
		}
		if err := c.Alerts.Webhook.readHeaders("alerts.webhook", read); err != nil {
			return err
		}
	}
	if want("teams") {
		for i := range c.Teams {
			if err := c.Teams[i].Webhook.readHeaders(fmt.Sprintf("teams[%d].webhook", i), read); err != nil {
				return err
			}
		}
	}
	if want("assistant") {
		if err := read("assistant.api_key_file", c.Assistant.APIKeyFile, &c.Assistant.APIKey); err != nil {
			return err
		}
		if err := read("assistant.transcription.api_key_file", c.Assistant.Transcription.APIKeyFile, &c.Assistant.Transcription.APIKey); err != nil {
			return err
		}
		if err := read("assistant.speech.api_key_file", c.Assistant.Speech.APIKeyFile, &c.Assistant.Speech.APIKey); err != nil {
			return err
		}
	}
	if want("server") && c.Server.MetricsTokenFile != "" {
		if err := read("server.metrics_token_file", c.Server.MetricsTokenFile, &c.Server.MetricsToken); err != nil {
			return err
		}
		c.Server.MetricsToken = strings.TrimSpace(c.Server.MetricsToken)
		if c.Server.MetricsToken == "" {
			return fmt.Errorf("server.metrics_token_file %s: the file is empty; write the token in it", c.Server.MetricsTokenFile)
		}
	}
	if want("masking") {
		if err := read("masking.hash_key_file", c.Masking.HashKeyFile, &c.Masking.HashKey); err != nil {
			return err
		}
		if c.Masking.HashKeyFile != "" && len(c.Masking.HashKey) < MinHashKeyBytes {
			return fmt.Errorf("masking.hash_key_file %s: the key has %d bytes (the line break that ends the file is not counted), %d are needed at least; write a longer random key in it",
				c.Masking.HashKeyFile, len(c.Masking.HashKey), MinHashKeyBytes)
		}
	}
	if want("export") {
		if err := c.readExportSecrets(read); err != nil {
			return err
		}
	}
	for i := range c.Assistant.Models {
		if !want("assistant") {
			break
		}
		m := &c.Assistant.Models[i]
		if err := read(fmt.Sprintf("assistant.models[%d].api_key_file", i), m.APIKeyFile, &m.APIKey); err != nil {
			return err
		}
	}
	for i := range c.Clusters {
		if !want("clusters") {
			break
		}
		cl := &c.Clusters[i]
		if err := read(fmt.Sprintf("clusters[%d].sasl.password_file", i), cl.SASL.PasswordFile, &cl.SASL.Password); err != nil {
			return err
		}
		if err := read(fmt.Sprintf("clusters[%d].tls.truststore_password_file", i), cl.TLS.TruststorePasswordFile, &cl.TLS.TruststorePassword); err != nil {
			return err
		}
		if err := read(fmt.Sprintf("clusters[%d].tls.keystore_password_file", i), cl.TLS.KeystorePasswordFile, &cl.TLS.KeystorePassword); err != nil {
			return err
		}
		if k := cl.Controller; k != nil {
			if err := read(fmt.Sprintf("clusters[%d].controller.sasl.password_file", i), k.SASL.PasswordFile, &k.SASL.Password); err != nil {
				return err
			}
			if err := read(fmt.Sprintf("clusters[%d].controller.tls.truststore_password_file", i), k.TLS.TruststorePasswordFile, &k.TLS.TruststorePassword); err != nil {
				return err
			}
			if err := read(fmt.Sprintf("clusters[%d].controller.tls.keystore_password_file", i), k.TLS.KeystorePasswordFile, &k.TLS.KeystorePassword); err != nil {
				return err
			}
		}
		if sr := cl.SchemaRegistry; sr != nil {
			if err := read(fmt.Sprintf("clusters[%d].schema_registry.password_file", i), sr.PasswordFile, &sr.Password); err != nil {
				return err
			}
			if err := read(fmt.Sprintf("clusters[%d].schema_registry.token_file", i), sr.TokenFile, &sr.Token); err != nil {
				return err
			}
		}
		if m := cl.Metrics; m != nil {
			if err := read(fmt.Sprintf("clusters[%d].metrics.password_file", i), m.PasswordFile, &m.Password); err != nil {
				return err
			}
		}
		if err := read(fmt.Sprintf("clusters[%d].hosts.password_file", i), cl.Hosts.PasswordFile, &cl.Hosts.Password); err != nil {
			return err
		}
		for j := range cl.Connect {
			cn := &cl.Connect[j]
			if err := read(fmt.Sprintf("clusters[%d].connect[%d].password_file", i, j), cn.PasswordFile, &cn.Password); err != nil {
				return err
			}
			if err := read(fmt.Sprintf("clusters[%d].connect[%d].token_file", i, j), cn.TokenFile, &cn.Token); err != nil {
				return err
			}
		}
	}
	return nil
}

// Cluster returns the cluster with that ID.
func (c *Config) Cluster(id string) (Cluster, bool) {
	for _, cl := range c.Clusters {
		if cl.ID == id {
			return cl, true
		}
	}
	return Cluster{}, false
}
