package clustercheck

import (
	"fmt"
	"strings"

	"koncierge/internal/config"
	"koncierge/internal/security"
)

// The step "commands" of the check: the lines that let a person do, with the tools of Kafka, what the assistant
// "Add a cluster" asks for, and try the connection without Koncierge. It opens no file, joins nobody and writes
// nothing: the paths are only named. A secret is never written, the file says <password> where it goes.

// scramIterations is what Koncierge proposes for the account it makes (internal/clusters, defaultIterations).
const scramIterations = 8192

// clientFile and pemFile are the names of the files of the client that the commands read and make.
const (
	clientFile = "client.properties"
	pemFile    = "client-kafka.pem"
)

// AccountCommands makes the account of Koncierge: File is the line of the file the command reads, with <password>.
type AccountCommands struct {
	File    string `json:"file"`
	Command string `json:"command"`
}

// ConnectionCommands tries the connection as Koncierge makes it. Prepare is a line to run before (the certificate
// and the key of Koncierge, two files, in the one file that Kafka reads), File the client properties (empty when
// the connection is plain), Command the tool that reads them.
type ConnectionCommands struct {
	Prepare string `json:"prepare"`
	File    string `json:"file"`
	Command string `json:"command"`
}

// CommandsResult is the answer of the step. Account is absent unless the account is a SCRAM one with a user name:
// the tools of Kafka make no other.
type CommandsResult struct {
	Account    *AccountCommands   `json:"account,omitempty"`
	Connection ConnectionCommands `json:"connection"`
}

// Commands writes the commands of the cluster from its settings alone. cfg is not modified. A mechanism that is none of
// the three of the configuration is a mistake of the caller: nothing is written for it, since it would go in a file as it is.
func Commands(cfg config.Cluster) (CommandsResult, error) {
	switch cfg.SASL.Mechanism = strings.ToUpper(cfg.SASL.Mechanism); cfg.SASL.Mechanism {
	case "", "PLAIN", "SCRAM-SHA-256", "SCRAM-SHA-512":
	default:
		return CommandsResult{}, fmt.Errorf("sasl.mechanism %q: expected PLAIN, SCRAM-SHA-256 or SCRAM-SHA-512", cfg.SASL.Mechanism)
	}
	bootstrap := "<host:port>"
	if len(cfg.Bootstrap) > 0 && cfg.Bootstrap[0] != "" {
		bootstrap = cfg.Bootstrap[0]
	}
	var res CommandsResult
	if m := cfg.SASL.Mechanism; strings.HasPrefix(m, "SCRAM-") && cfg.SASL.Username != "" {
		c := security.SCRAMCommand(bootstrap, cfg.SASL.Username, m, scramIterations, false)
		res.Account = &AccountCommands{File: c.File, Command: c.Text}
	}
	res.Connection = connection(cfg, bootstrap)
	return res, nil
}

func connection(cfg config.Cluster, bootstrap string) ConnectionCommands {
	tool := "kafka-broker-api-versions.sh --bootstrap-server " + security.ShellWord(bootstrap)
	t, sasl := cfg.TLS, cfg.SASL.Mechanism != ""
	if !t.Enabled && !sasl {
		return ConnectionCommands{Command: tool}
	}
	var c ConnectionCommands
	var lines []string
	add := func(key, value string) { lines = append(lines, key+"="+propertiesEscape(value)) }
	switch {
	case t.Enabled && sasl:
		add("security.protocol", "SASL_SSL")
	case t.Enabled:
		add("security.protocol", "SSL")
	default:
		add("security.protocol", "SASL_PLAINTEXT")
	}
	if sasl {
		add("sasl.mechanism", cfg.SASL.Mechanism)
		add("sasl.jaas.config", jaasConfig(cfg.SASL))
	}
	if t.Enabled {
		switch {
		case t.CAFile != "":
			add("ssl.truststore.type", "PEM")
			add("ssl.truststore.location", t.CAFile)
		case t.TruststoreFile != "":
			add("ssl.truststore.type", "PKCS12")
			add("ssl.truststore.location", t.TruststoreFile)
			add("ssl.truststore.password", security.PasswordPlaceholder)
		}
		switch {
		case t.CertFile != "" && t.KeyFile != "":
			c.Prepare = fmt.Sprintf("(umask 077; { cat %s; echo; openssl pkcs8 -topk8 -nocrypt -in %s; } > %s)",
				security.ShellWord(t.CertFile), security.ShellWord(t.KeyFile), pemFile)
			add("ssl.keystore.type", "PEM")
			add("ssl.keystore.location", pemFile)
		case t.KeystoreFile != "":
			add("ssl.keystore.type", "PKCS12")
			add("ssl.keystore.location", t.KeystoreFile)
			add("ssl.keystore.password", security.PasswordPlaceholder)
		}
		if t.SkipHostnameVerify {
			add("ssl.endpoint.identification.algorithm", "")
		}
	}
	c.File = strings.Join(lines, "\n")
	c.Command = tool + " \\\n  --command-config " + clientFile
	return c
}

// jaasConfig is the login line of the mechanism, the password left as <password>. The name of the account goes
// through JAAS first (\, " and the line breaks, which end a string there), then through the file (propertiesEscape): a
// quote is written \\" in the end, and a name cannot end the string early or add a field to the line.
func jaasConfig(s config.SASL) string {
	module := "org.apache.kafka.common.security.scram.ScramLoginModule"
	if s.Mechanism == "PLAIN" {
		module = "org.apache.kafka.common.security.plain.PlainLoginModule"
	}
	user := s.Username
	if user == "" {
		user = "<user>"
	}
	return module + ` required username="` + jaasEscape(user) + `" password="` + security.PasswordPlaceholder + `";`
}

func jaasEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`).Replace(s)
}

// propertiesEscape writes a value of a .properties file as java.util.Properties reads it: the file is read as ISO-8859-1,
// so what is not ASCII is written \uXXXX (a surrogate pair above the first plane), and \, the line breaks and a leading
// space are escaped.
func propertiesEscape(s string) string {
	var b strings.Builder
	for i, r := range s {
		switch {
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\f':
			b.WriteString(`\f`)
		case r == ' ' && i == 0:
			b.WriteString(`\ `)
		case r < 0x20 || r > 0x7e:
			if r > 0xffff {
				r -= 0x10000
				fmt.Fprintf(&b, `\u%04x\u%04x`, 0xd800+(r>>10), 0xdc00+(r&0x3ff))
			} else {
				fmt.Fprintf(&b, `\u%04x`, r)
			}
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
