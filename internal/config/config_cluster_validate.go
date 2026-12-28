package config

import (
	"fmt"
	"maps"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// validateConnection checks the SASL and the TLS of a connection to Kafka.
func validateConnection(where string, sasl SASL, tls TLS) error {
	switch strings.ToUpper(sasl.Mechanism) {
	case "", "PLAIN", "SCRAM-SHA-256", "SCRAM-SHA-512":
	default:
		return fmt.Errorf("%s.sasl.mechanism %q: expected PLAIN, SCRAM-SHA-256 or SCRAM-SHA-512", where, sasl.Mechanism)
	}
	if sasl.Mechanism != "" && sasl.Username == "" {
		return fmt.Errorf("%s.sasl.username is required", where)
	}
	// Certificates without enabled would be ignored: the client would
	// connect in clear.
	if t := tls; !t.Enabled && (t.CAFile != "" || t.CertFile != "" || t.KeyFile != "" || t.TruststoreFile != "" || t.KeystoreFile != "") {
		return fmt.Errorf("%s.tls: certificate files are set but enabled is false: add enabled: true", where)
	}
	if (tls.CertFile == "") != (tls.KeyFile == "") {
		return fmt.Errorf("%s.tls: cert_file and key_file go together", where)
	}
	if tls.KeystoreFile != "" && tls.CertFile != "" {
		return fmt.Errorf("%s.tls: keystore_file or cert_file, not both", where)
	}
	return nil
}

// validatePrincipal checks the principal of a cluster: it is for a connection without SASL
// (with SASL, the user name is the principal), and a name, not a blank. It is required with a client
// certificate when actions.security is open.
func validatePrincipal(where string, cl Cluster) error {
	switch {
	case cl.Principal == "":
		if cl.ByCertificate() && cl.Actions.Enabled && cl.Actions.Security {
			return fmt.Errorf("%s.actions.security needs principal: the cluster is reached by a client certificate, so Koncierge cannot know its own account and could take its own rights away; set %s.principal to the name Kafka gives the certificate (User:CN=...), or close actions.security", where, where)
		}
		return nil
	case cl.SASL.Mechanism != "":
		return fmt.Errorf("%s.principal: the principal is the sasl.username when there is SASL, remove principal", where)
	case strings.TrimSpace(cl.Principal) != cl.Principal || strings.ContainsFunc(cl.Principal, unicode.IsControl):
		return fmt.Errorf("%s.principal %q: spaces around or control characters", where, cl.Principal)
	case strings.TrimPrefix(cl.Principal, "User:") == "":
		return fmt.Errorf("%s.principal: the name after User: is empty", where)
	case strings.TrimPrefix(cl.Principal, "User:") == "*":
		return fmt.Errorf("%s.principal %q: the wildcard is everyone, not the account of Koncierge: write the name Kafka gives its certificate", where, cl.Principal)
	}
	return nil
}

// validateController checks the controllers of a cluster, when it has any.
func validateController(where string, cl Cluster) error {
	k := cl.Controller
	if k == nil {
		return nil
	}
	where += ".controller"
	if len(k.Addresses) == 0 {
		return fmt.Errorf("%s.addresses is required", where)
	}
	for _, a := range k.Addresses {
		if strings.TrimSpace(a) == "" {
			return fmt.Errorf("%s.addresses: an address cannot be empty", where)
		}
	}
	return validateConnection(where, k.SASL, k.TLS)
}

// validTopicName says that a name is one that Kafka accepts for a topic.
func validTopicName(name string) bool {
	if name == "." || name == ".." || len(name) > 249 {
		return false
	}
	for _, r := range name {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-') {
			return false
		}
	}
	return name != ""
}

// validateHistoryClusters checks that the cluster that holds the topic of a registry is one of the file, and that a
// simulated cluster designates a simulated one.
func (c *Config) validateHistoryClusters() error {
	byID := map[string]Cluster{}
	for _, cl := range c.Clusters {
		byID[cl.ID] = cl
	}
	for i, cl := range c.Clusters {
		sr := cl.SchemaRegistry
		if sr == nil || sr.HistoryCluster == "" {
			continue
		}
		where := fmt.Sprintf("clusters[%d].schema_registry.history_cluster", i)
		host, ok := byID[sr.HistoryCluster]
		switch {
		case !ok:
			return fmt.Errorf("%s: %q is not a cluster of the file", where, sr.HistoryCluster)
		case (cl.Sim != "") != (host.Sim != ""):
			return fmt.Errorf("%s: a simulated cluster designates a simulated one, and a real one a real one", where)
		}
	}
	return nil
}

// validateSchemaRegistry checks the registry of a cluster, when it has one.
func validateSchemaRegistry(where string, cl Cluster) error {
	sr := cl.SchemaRegistry
	if sr == nil {
		return nil
	}
	where += ".schema_registry"
	password := sr.Password != "" || sr.PasswordFile != ""
	token := sr.Token != "" || sr.TokenFile != ""
	if sr.SimHistory && !sr.Sim {
		return fmt.Errorf("%s.sim_history: only a simulated registry (sim: true) keeps a simulated history", where)
	}
	if sr.SimContexts && !sr.Sim {
		return fmt.Errorf("%s.sim_contexts: only a simulated registry (sim: true) has simulated contexts", where)
	}
	if sr.SimSubjects < 0 {
		return fmt.Errorf("%s.sim_subjects: %d is negative", where, sr.SimSubjects)
	}
	if sr.SimSubjects > 0 && !sr.SimHistory {
		return fmt.Errorf("%s.sim_subjects: needs sim_history: true, which dates the subjects", where)
	}
	if sr.HistoryTopic != nil && *sr.HistoryTopic != "" && !validTopicName(*sr.HistoryTopic) {
		return fmt.Errorf("%s.history_topic %q: expected the name of a topic (letters, digits, dots, dashes and underscores, 249 at most), or empty to read none", where, *sr.HistoryTopic)
	}
	if sr.Sim {
		switch {
		case cl.Sim == "":
			return fmt.Errorf("%s.sim: only a simulated cluster (sim) has a simulated registry", where)
		case len(sr.URLs) > 0 || sr.Username != "" || password || token || sr.TLS.Set():
			return fmt.Errorf("%s: sim replaces the urls, the authentication and the tls", where)
		}
		return nil
	}
	if len(sr.URLs) == 0 {
		return fmt.Errorf("%s.urls is required (or sim: true on a simulated cluster)", where)
	}
	secure := false
	for i, raw := range sr.URLs {
		https, err := exportURL(fmt.Sprintf("%s.urls[%d]", where, i), raw)
		if err != nil {
			return err
		}
		secure = secure || https
	}
	switch {
	case sr.Username != "" && token:
		return fmt.Errorf("%s: username with password, or token, not both", where)
	case sr.Username != "" && !password:
		return fmt.Errorf("%s.password (or password_file) is required with username", where)
	case sr.Username == "" && password:
		return fmt.Errorf("%s.username is required with password", where)
	case (sr.TLS.CertFile == "") != (sr.TLS.KeyFile == ""):
		return fmt.Errorf("%s.tls: cert_file and key_file go together", where)
	case sr.TLS.Set() && !secure:
		return fmt.Errorf("%s.tls: no url is https://, the settings would not be used", where)
	}
	return nil
}

// validateAgent checks the settings of an agent of metrics. Everything is refused
// that would be ignored: a certificate without https, a user without a password.
func validateAgent(where string, a Agent, simulated bool) error {
	if a.Sim {
		switch {
		case !simulated:
			return fmt.Errorf("%s.sim: only a simulated cluster (sim) has simulated agents", where)
		case a.Port != 0 || a.Path != "" || a.Scheme != "" || a.Username != "" || a.PasswordFile != "" || a.TLS.Set():
			return fmt.Errorf("%s: sim replaces the port, the path, the scheme, the authentication and the tls", where)
		}
		return nil
	}
	switch {
	case a.Port < 0 || a.Port > 65535:
		return fmt.Errorf("%s.port %d: expected a port from 1 to 65535", where, a.Port)
	case a.Scheme != "" && a.Scheme != "http" && a.Scheme != "https":
		return fmt.Errorf("%s.scheme %q: expected http or https", where, a.Scheme)
	case a.Path != "" && !strings.HasPrefix(a.Path, "/"):
		return fmt.Errorf("%s.path %q: expected a path that starts with /", where, a.Path)
	case (a.Username == "") != (a.PasswordFile == ""):
		return fmt.Errorf("%s: username and password_file go together", where)
	case (a.TLS.CertFile == "") != (a.TLS.KeyFile == ""):
		return fmt.Errorf("%s.tls: cert_file and key_file go together", where)
	case a.TLS.Set() && a.Scheme != "https":
		return fmt.Errorf("%s.tls: the scheme is not https, the settings would not be used", where)
	}
	return nil
}

// validAddress checks a host:port override.
func validAddress(at, addr string) error {
	host, port, err := net.SplitHostPort(addr)
	// A login, a path or a space would make an address that is not one; brackets are for a literal IPv6 address.
	if err != nil || host == "" || strings.ContainsAny(addr, "@/?# \t") {
		return fmt.Errorf("%s %q: expected host:port", at, addr)
	}
	if strings.HasPrefix(addr, "[") {
		if ip, err := netip.ParseAddr(host); err != nil || !ip.Is6() || ip.Is4In6() {
			return fmt.Errorf("%s %q: expected host:port (brackets are for an IPv6 address)", at, addr)
		}
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("%s %q: expected a port from 1 to 65535", at, addr)
	}
	return nil
}

// validateMetrics checks the agents of the brokers and of the hosts of a cluster.
func validateMetrics(where string, cl Cluster) error {
	simulated := cl.Sim != ""
	if m := cl.Metrics; m != nil {
		at := where + ".metrics"
		switch m.Source {
		case MetricsPrometheus, MetricsJolokia:
		case "":
			if !m.Sim {
				return fmt.Errorf("%s.source is required: %s or %s", at, MetricsPrometheus, MetricsJolokia)
			}
		default:
			return fmt.Errorf("%s.source %q: expected %s or %s", at, m.Source, MetricsPrometheus, MetricsJolokia)
		}
		if err := validateAgent(at, m.Agent, simulated); err != nil {
			return err
		}
		if !m.Sim && m.Port == 0 {
			return fmt.Errorf("%s.port is required: the port of the agent of the brokers", at)
		}
		if m.Sim && len(m.Brokers) > 0 {
			return fmt.Errorf("%s: sim replaces the addresses of the brokers", at)
		}
		for _, id := range slices.Sorted(maps.Keys(m.Brokers)) {
			if id < 0 {
				return fmt.Errorf("%s.brokers: %d is not a broker id", at, id)
			}
			if err := validAddress(fmt.Sprintf("%s.brokers[%d]", at, id), m.Brokers[id]); err != nil {
				return err
			}
		}
	}
	h := cl.Hosts
	if !h.ReadsHosts() {
		return nil
	}
	at := where + ".hosts"
	if err := validateAgent(at, h.Agent, simulated); err != nil {
		return err
	}
	if h.Sim && len(h.Names) > 0 {
		return fmt.Errorf("%s: sim replaces the addresses of the hosts", at)
	}
	for _, name := range slices.Sorted(maps.Keys(h.Names)) {
		if strings.TrimSpace(name) == "" {
			return fmt.Errorf("%s.names: a host name cannot be empty", at)
		}
		if err := validAddress(fmt.Sprintf("%s.names[%s]", at, name), h.Names[name]); err != nil {
			return err
		}
	}
	return nil
}

// connectName is what a Connect cluster may be called: it stands in addresses.
var connectName = regexp.MustCompile(`^[A-Za-z0-9-]+$`)

// validateInternalTopics checks the internal topics that a Connect cluster says: all three or none, names that Kafka accepts for a
// topic, three different ones, and none that another Connect cluster of the same cluster already says.
func validateInternalTopics(at string, cn Connect, said map[string]string) error {
	t := cn.InternalTopics
	names := [...]struct{ field, name string }{{"config", t.Config}, {"offsets", t.Offsets}, {"status", t.Status}}
	if t == (ConnectInternalTopics{}) {
		return nil
	}
	if !t.Declared() {
		return fmt.Errorf("%s: config, offsets and status go together (all three or none)", at)
	}
	mine := map[string]string{}
	for _, n := range names {
		switch other, twice := mine[n.name]; {
		case !validTopicName(n.name):
			return fmt.Errorf("%s.%s %q: not a topic name that Kafka accepts", at, n.field, n.name)
		case twice:
			return fmt.Errorf("%s.%s %q: already the topic of %s", at, n.field, n.name, other)
		case said[n.name] != "":
			return fmt.Errorf("%s.%s %q: already declared by the Connect cluster %s", at, n.field, n.name, said[n.name])
		}
		mine[n.name] = n.field
	}
	for name := range mine {
		said[name] = cn.Name
	}
	return nil
}

// validateConnect checks the Kafka Connect clusters of a cluster.
func validateConnect(where string, cl Cluster) error {
	seen := map[string]bool{}
	// The internal topics said, with the Connect cluster that says them: a topic belongs to one worker group.
	said := map[string]string{}
	for i, cn := range cl.Connect {
		at := fmt.Sprintf("%s.connect[%d]", where, i)
		switch {
		case cn.Name == "":
			return fmt.Errorf("%s.name is required", at)
		case !connectName.MatchString(cn.Name):
			return fmt.Errorf("%s.name %q: letters, digits and hyphens only", at, cn.Name)
		case seen[cn.Name]:
			return fmt.Errorf("%s.name %q is used twice on this cluster", at, cn.Name)
		}
		seen[cn.Name] = true
		if err := validateInternalTopics(at+".internal_topics", cn, said); err != nil {
			return err
		}
		if cn.Managed != "" && cn.Managed != ManagedRepository && cn.Managed != ManagedNone {
			return fmt.Errorf("%s.managed %q: repository, none, or empty when it is not known", at, cn.Managed)
		}
		named := map[string]bool{}
		for j, name := range cn.SecretSettings {
			switch low := strings.ToLower(name); {
			case name == "":
				return fmt.Errorf("%s.secret_settings[%d]: a setting name cannot be empty", at, j)
			case strings.ContainsFunc(name, unicode.IsSpace):
				return fmt.Errorf("%s.secret_settings[%d] %q: no space in a setting name", at, j, name)
			case named[low]:
				return fmt.Errorf("%s.secret_settings[%d] %q: duplicate", at, j, name)
			default:
				named[low] = true
			}
		}
		password := cn.Password != "" || cn.PasswordFile != ""
		token := cn.Token != "" || cn.TokenFile != ""
		if cn.Sim {
			switch {
			case cl.Sim == "":
				return fmt.Errorf("%s.sim: only a simulated cluster (sim) has a simulated Connect", at)
			case len(cn.URLs) > 0 || cn.Username != "" || password || token || cn.TLS.Set():
				return fmt.Errorf("%s: sim replaces the urls, the authentication and the tls", at)
			}
			continue
		}
		if len(cn.URLs) == 0 {
			return fmt.Errorf("%s.urls is required (or sim: true on a simulated cluster)", at)
		}
		secure := false
		for j, raw := range cn.URLs {
			https, err := exportURL(fmt.Sprintf("%s.urls[%d]", at, j), raw)
			if err != nil {
				return err
			}
			secure = secure || https
		}
		switch {
		case cn.Username != "" && token:
			return fmt.Errorf("%s: username with password, or token, not both", at)
		case cn.Username != "" && !password:
			return fmt.Errorf("%s.password (or password_file) is required with username", at)
		case cn.Username == "" && password:
			return fmt.Errorf("%s.username is required with password", at)
		case (cn.TLS.CertFile == "") != (cn.TLS.KeyFile == ""):
			return fmt.Errorf("%s.tls: cert_file and key_file go together", at)
		case cn.TLS.Set() && !secure:
			return fmt.Errorf("%s.tls: no url is https://, the settings would not be used", at)
		}
	}
	return nil
}
