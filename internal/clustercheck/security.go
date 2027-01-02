package clustercheck

import (
	"context"
	"crypto/tls"
	"net"
	"os"
	"strconv"
	"sync"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
)

// States of a file, of the connection and of a broker.
const (
	FileOK         = "ok"
	FileUnreadable = "unreadable"
	FileInvalid    = "invalid"
	FileExpired    = "expired"
	// FileOutside is a file named out of server.secrets_dir: it is not read.
	FileOutside  = "outside_secrets_dir"
	ConnOK       = "ok"
	ConnFailed   = "failed"
	BrokerOK     = "ok"
	BrokerFailed = "unreachable"
)

// connectTimeout bounds the connection and the reading of the metadata.
const connectTimeout = 10 * time.Second

// FileLine is one file of the security settings. Role is ca, certificate, key, truststore, keystore
// or sasl_password.
type FileLine struct {
	Role    string     `json:"role"`
	Path    string     `json:"path"`
	State   string     `json:"state"`
	Cause   string     `json:"cause,omitempty"`
	Expires *time.Time `json:"expires,omitempty"`
	Subject string     `json:"subject,omitempty"`
	// ExpectedDir is server.secrets_dir for a file in the state outside_secrets_dir, empty when unset.
	ExpectedDir string `json:"expected_dir,omitempty"`
}

// ConnectionLine is the connection to the cluster.
type ConnectionLine struct {
	State     string `json:"state"`
	Cause     string `json:"cause,omitempty"`
	ClusterID string `json:"cluster_id,omitempty"`
}

// BrokerLine is one broker that the metadata announces, joined by itself.
type BrokerLine struct {
	ID      int32  `json:"id"`
	Address string `json:"address"`
	Rack    string `json:"rack,omitempty"`
	State   string `json:"state"`
	// Kind says why the broker was not joined: timeout, refused, unreachable, tls, sasl or other (the interface translates it).
	Kind string `json:"kind,omitempty"`
	// Cause is the raw detail of the failure.
	Cause      string `json:"cause,omitempty"`
	DurationMs int64  `json:"duration_ms"`
}

// SecurityResult is what Security found, in the order it looked.
type SecurityResult struct {
	Files      []FileLine      `json:"files"`
	Connection *ConnectionLine `json:"connection,omitempty"`
	Brokers    []BrokerLine    `json:"brokers,omitempty"`
}

// Security checks the files of the settings, then the connection, then each broker announced. A file in
// error stops it before the connection; a connection in error ends it without brokers. cfg is not
// modified.
func Security(ctx context.Context, cfg config.Cluster, secretsDir string) SecurityResult {
	res := SecurityResult{Files: []FileLine{}}
	if res.Files = OutsideFiles(cfg, secretsDir); len(res.Files) > 0 {
		return res
	}
	res.Files = []FileLine{}
	cfg = withPasswords(cfg)
	t := cfg.TLS

	add := func(l FileLine) { res.Files = append(res.Files, l) }
	if t.CAFile != "" {
		add(certFile("ca", t.CAFile, ""))
	}
	if t.CertFile != "" {
		l := certFile("certificate", t.CertFile, "")
		if l.State == FileOK {
			if s, err := kafkaclient.ClientCertSubject(t); err == nil {
				l.Subject = s
			}
		}
		add(l)
	}
	if t.KeyFile != "" {
		add(readable("key", t.KeyFile))
	}
	if t.CertFile != "" && t.KeyFile != "" && ok(res.Files) {
		if _, err := tls.LoadX509KeyPair(t.CertFile, t.KeyFile); err != nil {
			add(FileLine{Role: "key", Path: t.KeyFile, State: FileInvalid, Cause: "the key does not match the certificate"})
		}
	}
	if t.TruststoreFile != "" {
		add(certFile("truststore", t.TruststoreFile, t.TruststorePassword))
	}
	if t.KeystoreFile != "" {
		l := certFile("keystore", t.KeystoreFile, t.KeystorePassword)
		if l.State == FileOK {
			if s, err := kafkaclient.ClientCertSubject(t); err == nil {
				l.Subject = s
			}
		}
		add(l)
	}
	if cfg.SASL.PasswordFile != "" {
		add(readable("sasl_password", cfg.SASL.PasswordFile))
	}
	if !ok(res.Files) {
		return res
	}

	cl, err := kafkaclient.New(cfg)
	if err != nil {
		res.Connection = &ConnectionLine{State: ConnFailed, Cause: err.Error()}
		return res
	}
	defer cl.Close()
	cctx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	md, err := cl.Metadata(cctx)
	if err != nil {
		res.Connection = &ConnectionLine{State: ConnFailed, Cause: err.Error()}
		return res
	}
	res.Connection = &ConnectionLine{State: ConnOK, ClusterID: md.ClusterID}

	res.Brokers = make([]BrokerLine, len(md.Brokers))
	var wg sync.WaitGroup
	for i, b := range md.Brokers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			addr := hostPort(b.Host, b.Port)
			start := time.Now()
			line := BrokerLine{ID: b.ID, Address: addr, Rack: b.Rack, State: BrokerOK}
			if f := cl.ReachCause(ctx, addr); f != nil {
				line.State, line.Kind, line.Cause = BrokerFailed, f.Kind, f.Detail
			}
			line.DurationMs = time.Since(start).Milliseconds()
			res.Brokers[i] = line
		}()
	}
	wg.Wait()
	return res
}

// ok says that no file is in error.
func ok(files []FileLine) bool {
	for _, f := range files {
		if f.State != FileOK {
			return false
		}
	}
	return true
}

func readable(role, path string) FileLine {
	l := FileLine{Role: role, Path: path, State: FileOK}
	if b, err := os.ReadFile(path); err != nil {
		l.State, l.Cause = FileUnreadable, reason(err)
	} else if len(b) == 0 {
		l.State, l.Cause = FileInvalid, "file is empty"
	}
	return l
}

// certFile reads a file of certificates; its date is that of the certificate that ends first.
func certFile(role, path, password string) FileLine {
	l := FileLine{Role: role, Path: path, State: FileOK}
	certs, err := kafkaclient.FileExpiry(path, password)
	if err != nil {
		if _, serr := os.Stat(path); serr != nil {
			l.State, l.Cause = FileUnreadable, reason(serr)
		} else {
			l.State, l.Cause = FileInvalid, err.Error()
		}
		return l
	}
	end := certs[0].NotAfter
	l.Expires = &end
	l.Subject = certs[0].Subject
	if time.Now().After(end) {
		l.State, l.Cause = FileExpired, "certificate has expired"
	}
	return l
}

func reason(err error) string {
	switch {
	case os.IsNotExist(err):
		return "file not found"
	case os.IsPermission(err):
		return "permission denied"
	}
	return err.Error()
}

func hostPort(host string, port int32) string {
	return net.JoinHostPort(host, strconv.Itoa(int(port)))
}

// fileRoles name the fields that the interface knows by a role; any other file keeps its field as role.
var fileRoles = map[string]string{
	"tls.ca_file": "ca", "tls.cert_file": "certificate", "tls.key_file": "key",
	"tls.truststore_file": "truststore", "tls.truststore_password_file": "truststore_password",
	"tls.keystore_file": "keystore", "tls.keystore_password_file": "keystore_password",
	"sasl.password_file": "sasl_password",
}

// OutsideFiles lists every file that the cluster names (tls, truststore, keystore and their password
// files, sasl, metrics and the rest) that is not under secretsDir, in the state outside_secrets_dir.
// Every step of the check runs it before it reads anything: a file out of the folder is never opened.
func OutsideFiles(cfg config.Cluster, secretsDir string) []FileLine {
	files, _ := config.ClusterReferences(cfg)
	var out []FileLine
	for _, f := range files {
		if f.Path == "" || config.FileUnderSecretsDir(secretsDir, f.Path) == nil {
			continue
		}
		role := fileRoles[f.Field]
		if role == "" {
			role = f.Field
		}
		l := FileLine{Role: role, Path: f.Path, State: FileOutside, ExpectedDir: secretsDir, Cause: "the file is not under server.secrets_dir"}
		if secretsDir == "" {
			l.Cause = "server.secrets_dir is not set"
		}
		out = append(out, l)
	}
	return out
}
