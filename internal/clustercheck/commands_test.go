package clustercheck

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"koncierge/internal/config"
)

func commandsOf(t *testing.T, cfg config.Cluster) CommandsResult {
	t.Helper()
	res, err := Commands(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestClientPropertiesByMode(t *testing.T) {
	cases := []struct {
		name    string
		cfg     config.Cluster
		prepare string
		file    string
		command string
		account bool
	}{
		{"none", config.Cluster{Bootstrap: []string{"k1:9092", "k2:9092"}}, "", "",
			"kafka-broker-api-versions.sh --bootstrap-server k1:9092", false},
		{"tls with an authority", config.Cluster{Bootstrap: []string{"k1:9093"}, TLS: config.TLS{Enabled: true, CAFile: "/s/ca.pem"}}, "",
			"security.protocol=SSL\nssl.truststore.type=PEM\nssl.truststore.location=/s/ca.pem",
			"kafka-broker-api-versions.sh --bootstrap-server k1:9093 \\\n  --command-config client.properties", false},
		{"tls without an authority", config.Cluster{Bootstrap: []string{"k1:9093"}, TLS: config.TLS{Enabled: true}}, "",
			"security.protocol=SSL",
			"kafka-broker-api-versions.sh --bootstrap-server k1:9093 \\\n  --command-config client.properties", false},
		{"tls, host name not checked", config.Cluster{Bootstrap: []string{"k1:9093"}, TLS: config.TLS{Enabled: true, SkipHostnameVerify: true}}, "",
			"security.protocol=SSL\nssl.endpoint.identification.algorithm=",
			"kafka-broker-api-versions.sh --bootstrap-server k1:9093 \\\n  --command-config client.properties", false},
		{"mtls, two files", config.Cluster{Bootstrap: []string{"k1:9093"}, TLS: config.TLS{Enabled: true, CAFile: "/s/ca.pem", CertFile: "/s/my cert.pem", KeyFile: "/s/client.key"}},
			"(umask 077; { cat '/s/my cert.pem'; echo; openssl pkcs8 -topk8 -nocrypt -in /s/client.key; } > client-kafka.pem)",
			"security.protocol=SSL\nssl.truststore.type=PEM\nssl.truststore.location=/s/ca.pem\nssl.keystore.type=PEM\nssl.keystore.location=client-kafka.pem",
			"kafka-broker-api-versions.sh --bootstrap-server k1:9093 \\\n  --command-config client.properties", false},
		{"java stores", config.Cluster{Bootstrap: []string{"k1:9093"}, TLS: config.TLS{Enabled: true, TruststoreFile: "/s/t.p12", KeystoreFile: "/s/k.p12", TruststorePassword: "secret-t", KeystorePassword: "secret-k"}}, "",
			"security.protocol=SSL\nssl.truststore.type=PKCS12\nssl.truststore.location=/s/t.p12\nssl.truststore.password=<password>\nssl.keystore.type=PKCS12\nssl.keystore.location=/s/k.p12\nssl.keystore.password=<password>",
			"kafka-broker-api-versions.sh --bootstrap-server k1:9093 \\\n  --command-config client.properties", false},
		{"scram on tls", config.Cluster{Bootstrap: []string{"k1:9093"}, SASL: config.SASL{Mechanism: "SCRAM-SHA-512", Username: "koncierge", Password: "secret"}, TLS: config.TLS{Enabled: true}}, "",
			`security.protocol=SASL_SSL` + "\n" + `sasl.mechanism=SCRAM-SHA-512` + "\n" + `sasl.jaas.config=org.apache.kafka.common.security.scram.ScramLoginModule required username="koncierge" password="<password>";`,
			"kafka-broker-api-versions.sh --bootstrap-server k1:9093 \\\n  --command-config client.properties", true},
		{"plain, plaintext", config.Cluster{Bootstrap: []string{"k1:9092"}, SASL: config.SASL{Mechanism: "PLAIN", Username: "u"}}, "",
			`security.protocol=SASL_PLAINTEXT` + "\n" + `sasl.mechanism=PLAIN` + "\n" + `sasl.jaas.config=org.apache.kafka.common.security.plain.PlainLoginModule required username="u" password="<password>";`,
			"kafka-broker-api-versions.sh --bootstrap-server k1:9092 \\\n  --command-config client.properties", false},
		{"scram without a user", config.Cluster{Bootstrap: []string{"k1:9092"}, SASL: config.SASL{Mechanism: "SCRAM-SHA-256"}}, "",
			`security.protocol=SASL_PLAINTEXT` + "\n" + `sasl.mechanism=SCRAM-SHA-256` + "\n" + `sasl.jaas.config=org.apache.kafka.common.security.scram.ScramLoginModule required username="<user>" password="<password>";`,
			"kafka-broker-api-versions.sh --bootstrap-server k1:9092 \\\n  --command-config client.properties", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res := commandsOf(t, c.cfg)
			got := res.Connection
			if got.Prepare != c.prepare || got.File != c.file || got.Command != c.command {
				t.Errorf("connection:\n%+v\nwant\n{%q %q %q}", got, c.prepare, c.file, c.command)
			}
			if (res.Account != nil) != c.account {
				t.Errorf("account: %+v", res.Account)
			}
		})
	}
	t.Run("the account", func(t *testing.T) {
		res := commandsOf(t, config.Cluster{Bootstrap: []string{"k1:9092"}, SASL: config.SASL{Mechanism: "SCRAM-SHA-512", Username: "my user"}})
		if res.Account == nil || res.Account.File != "SCRAM-SHA-512=iterations=8192,password=<password>" ||
			!strings.HasPrefix(res.Account.Command, "kafka-configs.sh --bootstrap-server k1:9092") || !strings.Contains(res.Account.Command, "--entity-name 'my user'") {
			t.Errorf("%+v", res.Account)
		}
	})
	t.Run("no address", func(t *testing.T) {
		if c := commandsOf(t, config.Cluster{}).Connection.Command; c != "kafka-broker-api-versions.sh --bootstrap-server '<host:port>'" {
			t.Error(c)
		}
	})
}

func TestPropertiesEscape(t *testing.T) {
	for in, want := range map[string]string{
		`plain`:      `plain`,
		`a\b`:        `a\\b`,
		"é":          `\u00e9`,
		"a\nb":       `a\nb`,
		" lead":      `\ lead`,
		"mid dle":    "mid dle",
		"\U0001F600": `\ud83d\ude00`,
		"a=b:c#d":    "a=b:c#d",
	} {
		if got := propertiesEscape(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	// A name that tries to close the JAAS string: the quote is written \\" in the file, which Java reads as \" in JAAS.
	f := commandsOf(t, config.Cluster{SASL: config.SASL{Mechanism: "PLAIN", Username: `a" password="x`}}).Connection.File
	if !strings.Contains(f, `username="a\\" password=\\"x" password="<password>";`) {
		t.Errorf("%s", f)
	}
	f = commandsOf(t, config.Cluster{SASL: config.SASL{Mechanism: "PLAIN", Username: `a\`}}).Connection.File
	if !strings.Contains(f, `username="a\\\\" password=`) {
		t.Errorf("%s", f)
	}
}

// A line break in a name would end the string of JAAS, and what follows would be read as fields of the login line.
func TestANameCannotBreakTheLoginLine(t *testing.T) {
	f := commandsOf(t, config.Cluster{SASL: config.SASL{Mechanism: "PLAIN", Username: "a\r\npassword=\"x\";"}}).Connection.File
	if !strings.Contains(f, `username="a\\r\\npassword=\\"x\\";" password="<password>";`) {
		t.Errorf("%s", f)
	}
}

// The mechanism goes in two files as it is: one that is not of the configuration is refused, a small letter is not.
func TestCommandsKnowTheMechanism(t *testing.T) {
	for _, m := range []string{"SCRAM-SHA-512\nother=1", "OAUTHBEARER", "SCRAM-SHA-1"} {
		if res, err := Commands(config.Cluster{SASL: config.SASL{Mechanism: m, Username: "u"}}); err == nil || res.Connection.File != "" || res.Account != nil {
			t.Errorf("%q: %+v, %v", m, res, err)
		}
	}
	res := commandsOf(t, config.Cluster{SASL: config.SASL{Mechanism: "scram-sha-256", Username: "u"}})
	if res.Account == nil || !strings.HasPrefix(res.Account.File, "SCRAM-SHA-256=") || !strings.Contains(res.Connection.File, "sasl.mechanism=SCRAM-SHA-256\n") {
		t.Errorf("%+v", res)
	}
}

// TestCommandsOpenNoFile: files that do not exist do not stop the step, and nothing is written where they are named.
func TestCommandsOpenNoFile(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Cluster{Bootstrap: []string{"127.0.0.1:1"}, TLS: config.TLS{Enabled: true, CAFile: dir + "/nope-ca.pem", CertFile: dir + "/nope.pem", KeyFile: dir + "/nope.key"},
		SASL: config.SASL{Mechanism: "SCRAM-SHA-256", Username: "u", PasswordFile: dir + "/nope.pw"}}
	res := commandsOf(t, cfg)
	if res.Connection.File == "" || res.Account == nil {
		t.Errorf("%+v", res)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Errorf("files made: %v", ents)
	}
}

// TestCommandsGiveNoSecret: no password of the settings, inline or by file, is in the answer.
func TestCommandsGiveNoSecret(t *testing.T) {
	cfg := config.Cluster{Bootstrap: []string{"k:9093"},
		SASL: config.SASL{Mechanism: "SCRAM-SHA-512", Username: "u", Password: "s3cr3t-sasl", PasswordFile: "/x/s3cr3t-file"},
		TLS:  config.TLS{Enabled: true, TruststoreFile: "/s/t", TruststorePassword: "s3cr3t-ts", KeystoreFile: "/s/k", KeystorePassword: "s3cr3t-ks"}}
	b, _ := json.Marshal(commandsOf(t, cfg))
	for _, s := range []string{"s3cr3t"} {
		if strings.Contains(string(b), s) {
			t.Errorf("a secret in the answer: %s", b)
		}
	}
	if !strings.Contains(string(b), `\u003cpassword\u003e`) {
		t.Errorf("%s", b)
	}
}
