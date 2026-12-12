package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/restclient"
)

// certStep is the step of the lines that say when a certificate ends.
const certStep = "certificate"

// checkWarn is the state of a certificate that ends before the first threshold (alerts.certificates.warn).
// It is for the eye: it does not change the exit code, as CheckFailed does.
const checkWarn = "warn"

// certProbeBudget bounds the handshake of a probe of the check, certProbeParallel how many go at once.
const (
	certProbeBudget   = 10 * time.Second
	certProbeParallel = 8
)

// checkNow is the clock of the lines of the certificates, which the tests fix.
var checkNow = time.Now

// certAge writes a delay in days, or in hours under a day: the reader wants the order of magnitude.
func certAge(d time.Duration) string {
	if d < 0 {
		d = -d
	}
	if d < 24*time.Hour {
		return fmt.Sprintf("%d h", int(d/time.Hour))
	}
	return fmt.Sprintf("%d d", int(d/(24*time.Hour)))
}

// certName is the subject of the certificate that ends first, with its role when it is not the leaf:
// the one to renew is then not the one that is presented.
func certName(e kafkaclient.CertExpiry) string {
	if e.Role == kafkaclient.RoleLeaf || e.Role == "" {
		return e.Subject
	}
	return e.Role + " " + e.Subject
}

// certEnd gives the state and the words of an end of validity: "expires 2027-03-01 (106 d)", warn under
// the first threshold, "expired since 2026-11-01 (14 d ago)" and failed once it is over.
func certEnd(e kafkaclient.CertExpiry, now time.Time, warn time.Duration) (state, words string) {
	left := e.NotAfter.Sub(now)
	day := e.NotAfter.UTC().Format("2006-01-02")
	switch {
	case left <= 0:
		return kafkaclient.CheckFailed, fmt.Sprintf("expired since %s (%s ago)", day, certAge(left))
	case left < warn:
		return checkWarn, fmt.Sprintf("expires %s (%s)", day, certAge(left))
	}
	return kafkaclient.CheckOK, fmt.Sprintf("expires %s (%s)", day, certAge(left))
}

// certTarget is an address whose certificate is read by a handshake; forWhat says which authorities
// stand behind it (the For of the files: cluster, controller, registry, connect:<name>).
type certTarget struct {
	what, addr, forWhat string
	tc                  *tls.Config
}

// certRow is a line of the certificates, with the lines that follow it.
type certRow struct {
	state, detail string
	more          []certRow
}

// authorityFile is a file of authorities whose line is written once the servers are read: it is judged
// by the authorities that serve, which only the chains of the servers say.
type authorityFile struct {
	row  *certRow
	what string
	file collector.CertFile
	es   []kafkaclient.CertExpiry
}

// checkCertificates writes one line per certificate that Koncierge reads for a cluster: the files of its
// configuration (client certificate, authorities), then, by a handshake alone, each broker (brokers, or the
// bootstrap addresses when none is known), the controllers, the registry and each Connect cluster in https.
// A cluster without TLS has no line. It says whether none is expired or unreadable; warn is only a warning.
func checkCertificates(ctx context.Context, c config.Cluster, brokers []string, certs config.Certificates, w io.Writer) bool {
	now, warn := checkNow(), certs.WarnBefore()
	var rows []*certRow
	line := func(state, detail string) *certRow {
		r := &certRow{state: state, detail: detail}
		rows = append(rows, r)
		return r
	}
	endRow := func(what string, e kafkaclient.CertExpiry, extra string) certRow {
		state, words := certEnd(e, now, warn)
		return certRow{state: state, detail: fmt.Sprintf("%s: %s, %s%s", what, certName(e), words, extra)}
	}
	end := func(what string, e kafkaclient.CertExpiry, extra string) { *line("", "") = endRow(what, e, extra) }

	var authorities []authorityFile
	for _, f := range collector.ConfigCertFiles(c) {
		if strings.HasPrefix(f.For, "agent:") {
			continue // the agents are tried by their own lines
		}
		what := "client file " + f.Path
		if f.Kind == collector.CertAuthority {
			what = "authority file " + f.Path
		}
		if f.For != "cluster" {
			what += " (" + f.For + ")"
		}
		es, err := kafkaclient.FileExpiry(f.Path, f.Password)
		if err != nil || len(es) == 0 {
			line(kafkaclient.CheckFailed, fmt.Sprintf("%s: unreadable: %v", what, err))
			continue
		}
		if f.Kind == collector.CertAuthority {
			authorities = append(authorities, authorityFile{line("", ""), what, f, es})
			continue
		}
		end(what, es[0], "")
	}

	var targets []certTarget
	tlsOf := func(what string, t config.TLS) *tls.Config {
		tc, err := kafkaclient.TLSConfig(t)
		if err != nil {
			line(kafkaclient.CheckFailed, fmt.Sprintf("%s: the TLS settings cannot be read: %v", what, err))
		}
		return tc
	}
	if c.TLS.Enabled {
		if tc := tlsOf("brokers", c.TLS); tc != nil {
			for _, a := range brokers {
				targets = append(targets, certTarget{"broker " + a, a, "cluster", tc})
			}
		}
	}
	if k := c.Controller; k != nil && k.TLS.Enabled {
		if tc := tlsOf("controllers", k.TLS); tc != nil {
			for _, a := range k.Addresses {
				targets = append(targets, certTarget{"controller " + a, a, "controller", tc})
			}
		}
	}
	https := func(label, where, forWhat string, urls []string, t config.ClientTLS) {
		for _, raw := range urls {
			u, err := url.Parse(raw)
			if err != nil || u.Scheme != "https" || u.Hostname() == "" {
				continue
			}
			tc, err := restclient.TLSConfig(where, t)
			if err != nil {
				line(kafkaclient.CheckFailed, fmt.Sprintf("%s: the TLS settings cannot be read: %v", label, err))
				return
			}
			port := u.Port()
			if port == "" {
				port = "443"
			}
			addr := net.JoinHostPort(u.Hostname(), port)
			targets = append(targets, certTarget{label + " " + addr, addr, forWhat, tc})
		}
	}
	if sr := c.SchemaRegistry; sr != nil && !sr.Sim {
		https("schema registry", "schema_registry", "registry", sr.URLs, sr.TLS)
	}
	for _, cn := range c.Connect {
		if !cn.Sim {
			https("connect "+cn.Name, "connect "+cn.Name, "connect:"+cn.Name, cn.URLs, cn.TLS)
		}
	}

	type result struct {
		p   kafkaclient.CertProbe
		err error
	}
	results := make([]result, len(targets))
	var wg sync.WaitGroup
	sem := make(chan struct{}, certProbeParallel)
	for i, t := range targets {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			results[i].p, results[i].err = kafkaclient.ProbeCert(ctx, t.addr, t.tc, certProbeBudget)
		}()
	}
	wg.Wait()
	tops := map[string][]*x509.Certificate{} // what the chains read stand on, by what the authorities serve
	for i, t := range targets {
		if results[i].err == nil {
			tops[t.forWhat] = append(tops[t.forWhat], results[i].p.Nearest.Top)
		}
	}
	for _, a := range authorities {
		*a.row = judgeAuthorities(a, tops[a.file.For], now, warn)
	}
	for i, t := range targets {
		r := results[i]
		if r.err != nil {
			line(kafkaclient.CheckFailed, fmt.Sprintf("%s: no certificate read: %v", t.what, r.err))
			continue
		}
		extra := ""
		// an end of validity is already said by the line: the chain is not "unverified" for that alone
		var invalid x509.CertificateInvalidError
		if !r.p.Verified && r.p.VerifyErr != nil && !(errors.As(r.p.VerifyErr, &invalid) && invalid.Reason == x509.Expired) {
			extra = "; chain not verified: " + r.p.VerifyErr.Error()
		}
		end(t.what, r.p.Nearest, extra)
	}

	ok := true
	var write func(r certRow)
	write = func(r certRow) {
		fmt.Fprintf(w, "  %-7s %-22s %s\n", r.state, certStep, r.detail)
		if r.state == kafkaclient.CheckFailed {
			ok = false
		}
		for _, m := range r.more {
			write(m)
		}
	}
	for _, r := range rows {
		write(*r)
	}
	return ok
}

// judgeAuthorities is the line of a file of authorities, judged by the authorities that serve: those that a
// chain read from a server of what the file serves stands on (tops, the last certificate of each chain). An
// authority that signs none of them is no concern of the file: when it has ended, one line of information says
// so. While no server was read nothing tells which serve, and the file is judged on its nearest end, as a
// warning at most.
func judgeAuthorities(a authorityFile, tops []*x509.Certificate, now time.Time, warn time.Duration) certRow {
	var row certRow
	state, words := certEnd(a.es[0], now, warn)
	served := kafkaclient.Serving(a.es, tops)
	switch {
	case len(tops) == 0:
		row = certRow{state: state, detail: fmt.Sprintf("%s: %s, %s", a.what, certName(a.es[0]), words)}
		if state == kafkaclient.CheckFailed {
			row.state = checkWarn
		}
		if state != kafkaclient.CheckOK {
			row.detail += "; no server read to tell which authority serves"
		}
		return row
	case len(served) == 0:
		return certRow{state: kafkaclient.CheckOK, detail: fmt.Sprintf("%s: no chain read stands on it", a.what)}
	default:
		state, words = certEnd(served[0], now, warn)
		row = certRow{state: state, detail: fmt.Sprintf("%s: %s, %s", a.what, certName(served[0]), words)}
	}
	var unused []kafkaclient.CertExpiry
	for _, e := range a.es {
		if !e.NotAfter.After(now) && !slices.ContainsFunc(served, func(s kafkaclient.CertExpiry) bool { return s.Cert == e.Cert }) {
			unused = append(unused, e)
		}
	}
	if len(unused) > 0 {
		_, words = certEnd(unused[0], now, warn)
		more := ""
		if len(unused) > 1 {
			more = fmt.Sprintf(" and %d more", len(unused)-1)
		}
		row.more = append(row.more, certRow{state: kafkaclient.CheckOK, detail: fmt.Sprintf("%s: unused authority %s%s, %s", a.what, certName(unused[0]), more, words)})
	}
	return row
}

// checkServerCertificate writes the line of the certificate that Koncierge itself serves over HTTPS
// (server.tls.cert_file), once and out of any cluster. Nothing when the server is not in HTTPS.
func checkServerCertificate(cfg config.Server, certs config.Certificates, w io.Writer) bool {
	f := cfg.TLS.CertFile
	if f == "" {
		return true
	}
	fmt.Fprintln(w, "server")
	es, err := kafkaclient.FileExpiry(f, "")
	if err != nil || len(es) == 0 {
		fmt.Fprintf(w, "  %-7s %-22s https file %s: unreadable: %v\n", kafkaclient.CheckFailed, certStep, f, err)
		return false
	}
	state, words := certEnd(es[0], checkNow(), certs.WarnBefore())
	fmt.Fprintf(w, "  %-7s %-22s https file %s: %s, %s\n", state, certStep, f, certName(es[0]), words)
	return state != kafkaclient.CheckFailed
}

// brokerAddresses are the addresses whose certificate is read: the brokers of the metadata when the
// connection was made, the bootstrap addresses of the configuration otherwise (a certificate that ended
// is a reason why it was not). Nothing is asked when the cluster is not in TLS.
func brokerAddresses(ctx context.Context, c config.Cluster, cl *kafkaclient.Client, lines []kafkaclient.CheckLine) []string {
	if !c.TLS.Enabled {
		return nil
	}
	if len(lines) > 0 && lines[0].State == kafkaclient.CheckOK {
		if md, err := cl.Metadata(ctx); err == nil && len(md.Brokers) > 0 {
			seen := map[string]bool{}
			var out []string
			for _, b := range md.Brokers {
				a := net.JoinHostPort(b.Host, fmt.Sprint(b.Port))
				if !seen[a] {
					seen[a] = true
					out = append(out, a)
				}
			}
			return out
		}
	}
	return c.Bootstrap
}
