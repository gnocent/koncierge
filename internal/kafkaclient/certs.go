package kafkaclient

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"os"
	"sort"
	"time"

	pkcs12 "software.sslmate.com/src/go-pkcs12"
)

// The roles a certificate has in a chain.
const (
	RoleLeaf         = "leaf"
	RoleIntermediate = "intermediate"
	RoleRoot         = "root"
)

// CertExpiry is the end of validity of one certificate, with enough to name it.
type CertExpiry struct {
	Subject  string // the subject as Go writes it, the most specific RDN first
	Role     string // RoleLeaf, RoleIntermediate or RoleRoot
	NotAfter time.Time
	// Cert is the certificate this is the end of.
	Cert *x509.Certificate
	// Top is the last certificate of the chain that Expiry was given: the authority that the chain
	// stands on (the root a verification ended on, or the highest one a server showed). Nil for a file.
	Top *x509.Certificate
}

func expiryOf(c *x509.Certificate, role string) CertExpiry {
	return CertExpiry{Subject: c.Subject.String(), Role: role, NotAfter: c.NotAfter, Cert: c}
}

// Serves says that authority is what a chain stands on, given the last certificate of that chain: the
// same certificate, or the one that signed it. The ends of the authority are not looked at: that of
// an authority that has ended is the very reason why the chain it signed is not verified.
func Serves(authority, top *x509.Certificate) bool {
	if authority == nil || top == nil {
		return false
	}
	if authority.Equal(top) {
		return true
	}
	// A certificate names the subject of its signer: the signature, which costs, is checked for that one only.
	return bytes.Equal(top.RawIssuer, authority.RawSubject) && top.CheckSignatureFrom(authority) == nil
}

// Serving gives, from the certificates of a file of authorities (FileExpiry), those that some chain
// stands on, given the last certificate of each chain, the one that ends first at the head. An
// authority that signs none of them is not among them: the chains of the servers do not need it.
func Serving(file []CertExpiry, tops []*x509.Certificate) []CertExpiry {
	var out []CertExpiry
	for _, f := range file {
		for _, top := range tops {
			if Serves(f.Cert, top) {
				out = append(out, f)
				break
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].NotAfter.Before(out[j].NotAfter) })
	return out
}

// nearestEnd is the end of the certificate of a chain that ends first.
func nearestEnd(chain []*x509.Certificate) time.Time {
	var end time.Time
	for i, c := range chain {
		if i == 0 || c.NotAfter.Before(end) {
			end = c.NotAfter
		}
	}
	return end
}

// bestChain is the chain, among those that a verification built, whose nearest end is the
// farthest: a server whose certificate has two paths (an authority renewed next to the one that is
// ending) stands on the one that lasts.
func bestChain(chains [][]*x509.Certificate) []*x509.Certificate {
	best := chains[0]
	for _, c := range chains[1:] {
		if nearestEnd(c).After(nearestEnd(best)) {
			best = c
		}
	}
	return best
}

// selfSigned says that the certificate is its own issuer, which is what a root is.
func selfSigned(c *x509.Certificate) bool {
	return bytes.Equal(c.RawSubject, c.RawIssuer) && c.CheckSignatureFrom(c) == nil
}

// chainRole is the role of the certificate at index i of a chain that starts at its leaf.
func chainRole(chain []*x509.Certificate, i int) string {
	switch {
	case i == 0:
		return RoleLeaf
	case selfSigned(chain[i]):
		return RoleRoot
	default:
		return RoleIntermediate
	}
}

// Expiry gives the certificate of a chain that ends first (the leaf, the first
// that reaches the end of its validity, comes first on a tie), with its subject
// and its role in the chain. The chain starts at its leaf. ok is false for an
// empty chain.
func Expiry(chain []*x509.Certificate) (e CertExpiry, ok bool) {
	for i, c := range chain {
		if x := expiryOf(c, chainRole(chain, i)); !ok || x.NotAfter.Before(e.NotAfter) {
			e, ok = x, true
		}
	}
	if ok {
		e.Top = chain[len(chain)-1]
	}
	return e, ok
}

// verifyChain verifies the chain a server presented against roots (the system's when nil), the
// host name aside, and gives the chain that Verify built: the leaf, its intermediates and the
// root that holds them.
func verifyChain(roots *x509.CertPool, peer []*x509.Certificate) ([]*x509.Certificate, error) {
	if len(peer) == 0 {
		return nil, errors.New("tls: no server certificate")
	}
	inter := x509.NewCertPool()
	for _, c := range peer[1:] {
		inter.AddCert(c)
	}
	chains, err := peer[0].Verify(x509.VerifyOptions{Roots: roots, Intermediates: inter})
	if err != nil {
		return nil, err
	}
	return bestChain(chains), nil
}

// VerifyChain verifies the chain of a connection against roots, the host name aside, and gives
// the chain that Verify built. It is what a VerifyConnection does when the host name is not
// checked (skip_hostname_verify).
func VerifyChain(roots *x509.CertPool, cs tls.ConnectionState) ([]*x509.Certificate, error) {
	return verifyChain(roots, cs.PeerCertificates)
}

// VerifiedChain gives the chain that verified a connection, for Expiry: the one the standard
// verification kept, or, when the host name is not checked (skip_hostname_verify sets
// InsecureSkipVerify, which leaves VerifiedChains empty), the one Verify rebuilds from roots, the
// RootCAs of the configuration. nil when the chain is not verified.
func VerifiedChain(cs tls.ConnectionState, roots *x509.CertPool) []*x509.Certificate {
	if len(cs.VerifiedChains) > 0 {
		return bestChain(cs.VerifiedChains)
	}
	chain, err := VerifyChain(roots, cs)
	if err != nil {
		return nil
	}
	return chain
}

// CertProbe is what a bare TLS handshake with a server showed.
type CertProbe struct {
	// Nearest is the certificate that ends first: of the verified chain, root included, when
	// there is one; of the chain the server presented otherwise.
	Nearest CertExpiry
	// Chain is the chain Nearest comes from.
	Chain []*x509.Certificate
	// Verified says that the presented chain is verified by the authorities of the configuration
	// (the host name aside); VerifyErr says why not.
	Verified  bool
	VerifyErr error
	// HandshakeErr is why the handshake did not end, when the server refused it after having
	// shown its certificate (the client certificate, in TLS 1.2).
	HandshakeErr error
}

// ProbeCert makes a TLS handshake with addr and nothing else: no SASL, no Kafka request. It
// reads the chain the server presents, in VerifyPeerCertificate, so that an expired certificate,
// an unknown authority or a refusal that follows (the client certificate, in TLS 1.2) do not
// hide it. tc is the configuration of the cluster (TLSConfig): its authorities judge the chain
// and its client certificate, if any, is presented. The error is for a server that showed no
// certificate (not reached, silent after timeout, not in TLS).
func ProbeCert(ctx context.Context, addr string, tc *tls.Config, timeout time.Duration) (CertProbe, error) {
	if tc == nil {
		tc = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var presented []*x509.Certificate
	cfg := cloneForHandshake(tc)
	roots := cfg.RootCAs
	cfg.InsecureSkipVerify = true // the chain is judged below, once it is read
	cfg.VerifyConnection = nil
	cfg.VerifyPeerCertificate = func(raw [][]byte, _ [][]*x509.Certificate) error {
		presented = presented[:0]
		for _, r := range raw {
			c, err := x509.ParseCertificate(r)
			if err != nil {
				return err
			}
			presented = append(presented, c)
		}
		return nil
	}
	if cfg.ServerName == "" {
		if name, _, err := net.SplitHostPort(addr); err == nil {
			cfg.ServerName = name
		}
	}
	raw, err := (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return CertProbe{}, err
	}
	defer raw.Close()
	if dl, ok := ctx.Deadline(); ok {
		raw.SetDeadline(dl)
	}
	conn := tls.Client(raw, cfg)
	hsErr := conn.HandshakeContext(ctx)
	if len(presented) == 0 {
		if hsErr == nil {
			hsErr = errors.New("tls: no server certificate")
		}
		return CertProbe{}, hsErr
	}
	p := CertProbe{Chain: presented, HandshakeErr: hsErr}
	if verified, err := verifyChain(roots, presented); err != nil {
		p.VerifyErr = err
	} else {
		p.Verified, p.Chain = true, verified
	}
	p.Nearest, _ = Expiry(p.Chain)
	conn.Close()
	return p, nil
}

// FileExpiry gives every certificate of a file with its end of validity, the one that ends first
// at the head: a PEM that holds one or more certificates (a client certificate with its chain,
// a file of authorities, the key is ignored) or a PKCS12 store, keystore or truststore, opened
// with password. The role is the one the certificate says of itself: a root when self-signed,
// an intermediate when it may sign certificates, a leaf otherwise.
func FileExpiry(file, password string) ([]CertExpiry, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var certs []*x509.Certificate
	switch {
	case isPEM(data):
		for rest := data; ; {
			var b *pem.Block
			b, rest = pem.Decode(rest)
			if b == nil {
				break
			}
			if b.Type != "CERTIFICATE" {
				continue
			}
			c, err := x509.ParseCertificate(b.Bytes)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", file, err)
			}
			certs = append(certs, c)
		}
	case bytes.HasPrefix(data, []byte{0xFE, 0xED, 0xFE, 0xED}):
		return nil, fmt.Errorf("%s: JKS is not supported, convert it to PKCS12 or PEM (keytool -importkeystore -deststoretype PKCS12)", file)
	default:
		_, leaf, cas, err := pkcs12.DecodeChain(data, password)
		if err == nil {
			certs = append([]*x509.Certificate{leaf}, cas...)
			break
		}
		var terr error
		if certs, terr = pkcs12.DecodeTrustStore(data, password); terr != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
	}
	if len(certs) == 0 {
		return nil, errors.New(file + ": no certificate")
	}
	out := make([]CertExpiry, 0, len(certs))
	for _, c := range certs {
		role := RoleLeaf
		switch {
		case selfSigned(c):
			role = RoleRoot
		case c.IsCA:
			role = RoleIntermediate
		}
		out = append(out, expiryOf(c, role))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].NotAfter.Before(out[j].NotAfter) })
	return out, nil
}
