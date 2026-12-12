package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const metricsCluster = "clusters:\n  - id: a\n    bootstrap: [a]\n"

func TestNoMetricsByDefault(t *testing.T) {
	cfg, err := Parse([]byte(metricsCluster))
	if err != nil {
		t.Fatal(err)
	}
	cl := cfg.Clusters[0]
	if cl.Metrics != nil || cl.Hosts.ReadsHosts() || cl.Hosts.Port != 0 {
		t.Errorf("nothing is read without the sections: %+v %+v", cl.Metrics, cl.Hosts)
	}
	// The grouping of the brokers into hosts alone reads no node_exporter.
	cfg, err = Parse([]byte(metricsCluster + "    hosts: {pattern: '^(kafka-[a-z]+)', map: {1: kafka-a}}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if h := cfg.Clusters[0].Hosts; h.ReadsHosts() || h.Port != 0 || h.Pattern == "" {
		t.Errorf("pattern and map are not a reading: %+v", h)
	}
}

func TestMetricsSettings(t *testing.T) {
	cfg, err := Parse([]byte(metricsCluster + `    metrics:
      source: jolokia
      port: 8778
      path: /jolokia/
      scheme: https
      username: kon
      password_file: ""
      tls: {ca_file: ca.pem}
      brokers: {3: "kafka-c.example:9404", 4: "[::1]:9404"}
    hosts:
      scheme: https
      tls: {ca_file: ca.pem, cert_file: c.pem, key_file: k.pem}
      names: {kafka-a: "10.0.0.1:9100"}
`))
	// A user without a password file is refused.
	if err == nil || !strings.Contains(err.Error(), "username and password_file go together") {
		t.Fatalf("user without password: %v", err)
	}
	dir := t.TempDir()
	pw := filepath.ToSlash(filepath.Join(dir, "pw"))
	if err := os.WriteFile(pw, []byte("s3cret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Parse([]byte(metricsCluster + `    metrics:
      source: jolokia
      port: 8778
      scheme: https
      username: kon
      password_file: ` + pw + `
      tls: {ca_file: ca.pem}
      brokers: {3: "kafka-c.example:9404", 4: "[::1]:9404"}
    hosts:
      scheme: https
      tls: {ca_file: ca.pem, cert_file: c.pem, key_file: k.pem}
      names: {kafka-a: "10.0.0.1:9100"}
`))
	if err != nil {
		t.Fatal(err)
	}
	m := cfg.Clusters[0].Metrics
	if m == nil || m.Source != MetricsJolokia || m.Port != 8778 || m.Scheme != "https" || m.Username != "kon" || m.Password != "s3cret" || m.Brokers[3] != "kafka-c.example:9404" || m.Sim {
		t.Errorf("metrics: %+v", m)
	}
	h := cfg.Clusters[0].Hosts
	if !h.ReadsHosts() || h.Port != DefaultHostPort || h.Names["kafka-a"] != "10.0.0.1:9100" || h.TLS.CertFile != "c.pem" {
		t.Errorf("hosts: %+v", h)
	}
}

func TestHostsReadWithOnlyTheirPort(t *testing.T) {
	cfg, err := Parse([]byte(metricsCluster + "    hosts: {port: 9101}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if h := cfg.Clusters[0].Hosts; !h.ReadsHosts() || h.Port != 9101 {
		t.Errorf("%+v", h)
	}
	cfg, err = Parse([]byte(metricsCluster + "    hosts: {names: {kafka-a: 'h:9100'}}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if h := cfg.Clusters[0].Hosts; !h.ReadsHosts() || h.Port != DefaultHostPort {
		t.Errorf("the default port is 9100: %+v", h)
	}
}

func TestMetricsSimulated(t *testing.T) {
	cfg, err := Parse([]byte("clusters:\n  - id: a\n    sim: small\n    metrics: {sim: true}\n    hosts: {sim: true}\n"))
	if err != nil {
		t.Fatal(err)
	}
	cl := cfg.Clusters[0]
	if !cl.Metrics.Sim || !cl.Hosts.Sim || !cl.Hosts.ReadsHosts() || cl.Hosts.Port != 0 {
		t.Errorf("%+v %+v", cl.Metrics, cl.Hosts)
	}
}

func TestMetricsRefused(t *testing.T) {
	cases := []struct{ name, yaml, want string }{
		{"no source", "    metrics: {port: 7071}\n", "metrics.source is required"},
		{"bad source", "    metrics: {source: statsd, port: 7071}\n", "expected prometheus or jolokia"},
		{"no port", "    metrics: {source: prometheus}\n", "metrics.port is required"},
		{"port range", "    metrics: {source: prometheus, port: 70000}\n", "expected a port from 1 to 65535"},
		{"scheme", "    metrics: {source: prometheus, port: 1, scheme: ftp}\n", "expected http or https"},
		{"path", "    metrics: {source: prometheus, port: 1, path: metrics}\n", "starts with /"},
		{"password without user", "    metrics: {source: prometheus, port: 1, password_file: pw}\n", "username and password_file go together"},
		{"tls without https", "    metrics: {source: prometheus, port: 1, tls: {ca_file: ca.pem}}\n", "the scheme is not https"},
		{"cert without key", "    metrics: {source: prometheus, port: 1, scheme: https, tls: {cert_file: c.pem}}\n", "cert_file and key_file go together"},
		{"broker address", "    metrics: {source: prometheus, port: 1, brokers: {1: kafka-a}}\n", "expected host:port"},
		{"broker port", "    metrics: {source: prometheus, port: 1, brokers: {1: 'kafka-a:x'}}\n", "expected a port from 1 to 65535"},
		{"broker id", "    metrics: {source: prometheus, port: 1, brokers: {-1: 'kafka-a:1'}}\n", "not a broker id"},
		{"broker address with a login", "    metrics: {source: prometheus, port: 1, brokers: {1: 'user@kafka-a:9404'}}\n", "expected host:port"},
		{"broker address with a password", "    metrics: {source: prometheus, port: 1, brokers: {1: 'user:pw@kafka-a:9404'}}\n", "expected host:port"},
		{"broker name in brackets", "    metrics: {source: prometheus, port: 1, brokers: {1: '[kafka-a]:9404'}}\n", "expected host:port"},
		{"broker IPv4 in brackets", "    metrics: {source: prometheus, port: 1, brokers: {1: '[10.0.0.1]:9404'}}\n", "expected host:port"},
		{"broker address with a path", "    metrics: {source: prometheus, port: 1, brokers: {1: 'kafka-a/metrics:9404'}}\n", "expected host:port"},
		{"broker address with a space", "    metrics: {source: prometheus, port: 1, brokers: {1: 'kafka a:9404'}}\n", "expected host:port"},
		{"host address with a login", "    hosts: {names: {a: 'user@h:9100'}}\n", "expected host:port"},
		{"host name in brackets", "    hosts: {names: {a: '[h]:9100'}}\n", "expected host:port"},
		{"sim on a real cluster", "    metrics: {sim: true}\n", "only a simulated cluster"},
		{"host name", "    hosts: {names: {'': 'h:9100'}}\n", "cannot be empty"},
		{"host address", "    hosts: {names: {a: 'h'}}\n", "expected host:port"},
		{"host tls without https", "    hosts: {tls: {ca_file: ca.pem}}\n", "the scheme is not https"},
		{"host scheme", "    hosts: {scheme: gopher}\n", "expected http or https"},
		{"host sim on a real cluster", "    hosts: {sim: true}\n", "only a simulated cluster"},
		{"unknown key", "    metrics: {source: prometheus, port: 1, password: x}\n", "field password not found"},
	}
	for _, c := range cases {
		_, err := Parse([]byte(metricsCluster + c.yaml))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
	sim := "clusters:\n  - id: a\n    sim: small\n"
	for name, c := range map[string]struct{ yaml, want string }{
		"sim with a port":    {"    metrics: {sim: true, port: 1}\n", "sim replaces the port"},
		"sim with addresses": {"    metrics: {sim: true, brokers: {1: 'h:1'}}\n", "sim replaces the addresses"},
		"sim hosts names":    {"    hosts: {sim: true, names: {a: 'h:1'}}\n", "sim replaces the addresses"},
	} {
		if _, err := Parse([]byte(sim + c.yaml)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
}

func TestMetricsPasswordFileMustExist(t *testing.T) {
	_, err := Parse([]byte(metricsCluster + "    hosts: {username: u, password_file: /nonexistent/pw}\n"))
	if err == nil || !strings.Contains(err.Error(), "clusters[0].hosts.password_file") {
		t.Errorf("%v", err)
	}
}

// A literal IPv6 address is the one thing that brackets are for.
func TestAnIPv6AddressIsWrittenInBrackets(t *testing.T) {
	cfg, err := Parse([]byte(metricsCluster + `    metrics: {source: prometheus, port: 1, brokers: {1: '[::1]:9404', 2: '[fe80::1%eth0]:9404', 3: '[2001:db8::7]:9404', 4: 'kafka-d.example:9404', 5: '10.0.0.5:9404'}}
    hosts: {names: {a: '[::1]:9100'}}
`))
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Clusters[0].Metrics.Brokers[2]; got != "[fe80::1%eth0]:9404" {
		t.Errorf("%q", got)
	}
}

// metrics.port is required even where brokers names an address for every broker of today: the broker that
// joins tomorrow has no override, and must have an address.
func TestThePortOfTheBrokersIsRequiredEvenWithEveryBrokerNamed(t *testing.T) {
	_, err := Parse([]byte(metricsCluster + "    metrics: {source: prometheus, brokers: {1: 'kafka-a:9404', 2: 'kafka-b:9404'}}\n"))
	if err == nil || !strings.Contains(err.Error(), "metrics.port is required") {
		t.Errorf("%v", err)
	}
}
