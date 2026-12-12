// Package ldaptest is a minimal LDAP server for tests: simple bind, search
// with and/or/not/equality/present filters, StartTLS, over LDAPS or plain
// LDAP with a test CA. It behaves like OpenLDAP where it matters for
// koncierge (an empty password is an unauthenticated bind that succeeds;
// searches need an authenticated bind). The real OpenLDAP is exercised by
// the bench.
package ldaptest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	ber "github.com/go-asn1-ber/asn1-ber"
)

// Directory content.
const (
	Base            = "dc=example,dc=org"
	ServiceDN       = "cn=koncierge,ou=services," + Base
	ServicePass     = "service-secret"
	PeopleBase      = "ou=people," + Base
	GroupBase       = "ou=groups," + Base
	OperatorGroupDN = "cn=kafka-operators," + GroupBase // groupOfNames (member)
	ReaderGroupDN   = "cn=kafka-readers," + GroupBase   // groupOfNames (member)
	ViewerGroupDN   = "cn=kafka-viewers," + GroupBase   // groupOfUniqueNames (uniqueMember)
	UnusedGroupDN   = "cn=others," + GroupBase
	AlicePassword   = "alice-password" // alice: operator
	BobPassword     = "bob-password"   // bob: reader
	CarolPassword   = "carol-password" // carol: no koncierge group
	DavePassword    = "dave-password"  // dave: viewer
)

// Entry is a directory entry.
type Entry struct {
	DN       string
	Attrs    map[string][]string // lower-case attribute names
	Password string
}

// Server is a running test directory, reachable over LDAPS (URL) and over
// plain LDAP with StartTLS (PlainURL).
type Server struct {
	URL      string // ldaps://127.0.0.1:<port>
	PlainURL string // ldap://127.0.0.1:<port>
	CAFile   string // PEM of the test CA

	tlsConfig *tls.Config
	entries   []Entry

	mu    sync.Mutex
	binds []string // "dn:ok|fail|anonymous"
	delay time.Duration
}

// SetDelay makes every search wait d before it answers: a slow directory.
func (s *Server) SetDelay(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.delay = d
}

// Start runs a directory with alice, bob, carol, dave and their groups.
func Start(tb testing.TB) *Server {
	tb.Helper()
	dir := tb.TempDir()
	cert, caPEM, err := generatePKI()
	if err != nil {
		tb.Fatal(err)
	}
	caFile := filepath.Join(dir, "ca.crt")
	if err := os.WriteFile(caFile, caPEM, 0o600); err != nil {
		tb.Fatal(err)
	}
	s := &Server{CAFile: caFile, entries: directory(),
		tlsConfig: &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}}
	secure, err := tls.Listen("tcp", "127.0.0.1:0", s.tlsConfig)
	if err != nil {
		tb.Fatal(err)
	}
	plain, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		secure.Close()
		tb.Fatal(err)
	}
	s.URL = "ldaps://" + secure.Addr().String()
	s.PlainURL = "ldap://" + plain.Addr().String()
	go s.serve(secure)
	go s.serve(plain)
	tb.Cleanup(func() { secure.Close(); plain.Close() })
	return s
}

func person(uid, pw string, groups ...string) Entry {
	return Entry{DN: "uid=" + uid + "," + PeopleBase, Password: pw,
		Attrs: map[string][]string{"objectclass": {"inetOrgPerson"}, "uid": {uid}, "cn": {uid},
			"mail": {uid + "@example.org"}, "memberof": groups}}
}

func directory() []Entry {
	return []Entry{
		{DN: ServiceDN, Password: ServicePass, Attrs: map[string][]string{"objectclass": {"organizationalRole"}, "cn": {"koncierge"}}},
		person("alice", AlicePassword, OperatorGroupDN),
		person("bob", BobPassword, ReaderGroupDN),
		person("carol", CarolPassword, UnusedGroupDN),
		person("dave", DavePassword, ViewerGroupDN),
		{DN: OperatorGroupDN, Attrs: map[string][]string{"objectclass": {"groupOfNames"}, "member": {"uid=alice," + PeopleBase}}},
		// Spacing and case differ on purpose: DNs compare like LDAP does.
		{DN: ReaderGroupDN, Attrs: map[string][]string{"objectclass": {"groupOfNames"}, "member": {"UID=bob, ou=People, dc=example, dc=org"}}},
		{DN: ViewerGroupDN, Attrs: map[string][]string{"objectclass": {"groupOfUniqueNames"}, "uniquemember": {"uid=dave," + PeopleBase}}},
		{DN: UnusedGroupDN, Attrs: map[string][]string{"objectclass": {"groupOfNames"}, "member": {"uid=carol," + PeopleBase}}},
	}
}

// AddPerson adds a person of the directory, member of the groups: one the directory has that the standard content does not.
func (s *Server) AddPerson(uid, password string, groups ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entries = append(s.entries, person(uid, password, groups...))
}

// Remove deletes the entry with that DN: a person who left, or a group that
// was dissolved.
func (s *Server) Remove(dn string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := make([]Entry, 0, len(s.entries))
	for _, e := range s.entries {
		if normDN(e.DN) != normDN(dn) {
			kept = append(kept, e)
		}
	}
	s.entries = kept
}

// SetAttr replaces the values of an attribute of the entry with that DN (none
// removes it): the members of a group, for one. The entry is copied, so that
// a search under way keeps what it started with.
func (s *Server) SetAttr(dn, attr string, values ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	attr = strings.ToLower(attr)
	for i, e := range s.entries {
		if normDN(e.DN) != normDN(dn) {
			continue
		}
		attrs := make(map[string][]string, len(e.Attrs))
		for k, v := range e.Attrs {
			attrs[k] = v
		}
		if len(values) == 0 {
			delete(attrs, attr)
		} else {
			attrs[attr] = append([]string(nil), values...)
		}
		s.entries[i].Attrs = attrs
	}
}

// Binds returns the binds received so far ("dn:ok", "dn:fail", "dn:anonymous").
func (s *Server) Binds() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.binds...)
}

func (s *Server) serve(ln net.Listener) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		go s.handle(c)
	}
}

// LDAP result codes and application tags (RFC 4511).
const (
	codeSuccess           = 0
	codeProtocolError     = 2
	codeSizeLimitExceeded = 4
	codeInvalidCreds      = 49
	codeInsufficientRight = 50

	tagBindRequest     = 0
	tagBindResponse    = 1
	tagUnbindRequest   = 2
	tagSearchRequest   = 3
	tagSearchEntry     = 4
	tagSearchDone      = 5
	tagExtendedRequest = 23
	tagExtendedResult  = 24

	startTLSOID = "1.3.6.1.4.1.1466.20037"
)

func (s *Server) handle(c net.Conn) {
	defer c.Close()
	c.SetDeadline(time.Now().Add(time.Minute))
	bound := "" // authenticated DN
	for {
		p, err := ber.ReadPacket(c)
		if err != nil {
			return
		}
		if len(p.Children) < 2 {
			return
		}
		id, _ := p.Children[0].Value.(int64)
		op := p.Children[1]
		switch op.Tag {
		case tagBindRequest:
			code := s.bind(op, &bound)
			c.Write(envelope(id, result(tagBindResponse, code)).Bytes())
		case tagSearchRequest:
			if bound == "" {
				c.Write(envelope(id, result(tagSearchDone, codeInsufficientRight)).Bytes())
				continue
			}
			s.search(c, id, op)
		case tagExtendedRequest:
			// StartTLS (RFC 4511 §4.14), the only extended operation.
			if _, already := c.(*tls.Conn); already || len(op.Children) == 0 || str(op.Children[0]) != startTLSOID {
				c.Write(envelope(id, result(tagExtendedResult, codeProtocolError)).Bytes())
				continue
			}
			c.Write(envelope(id, result(tagExtendedResult, codeSuccess)).Bytes())
			c = tls.Server(c, s.tlsConfig)
			bound = ""
		case tagUnbindRequest:
			return
		default:
			c.Write(envelope(id, result(tagExtendedResult, codeProtocolError)).Bytes())
		}
	}
}

func (s *Server) bind(op *ber.Packet, bound *string) int {
	if len(op.Children) < 3 {
		return codeProtocolError
	}
	dn, pw := str(op.Children[1]), str(op.Children[2])
	s.mu.Lock()
	defer s.mu.Unlock()
	if pw == "" {
		// RFC 4513 §5.1.2: unauthenticated bind, accepted by OpenLDAP.
		s.binds = append(s.binds, dn+":anonymous")
		*bound = ""
		return codeSuccess
	}
	for _, e := range s.entries {
		if normDN(e.DN) == normDN(dn) && e.Password != "" && e.Password == pw {
			s.binds = append(s.binds, dn+":ok")
			*bound = e.DN
			return codeSuccess
		}
	}
	s.binds = append(s.binds, dn+":fail")
	*bound = ""
	return codeInvalidCreds
}

func (s *Server) search(w io.Writer, id int64, op *ber.Packet) {
	if len(op.Children) < 8 {
		w.Write(envelope(id, result(tagSearchDone, codeProtocolError)).Bytes())
		return
	}
	base := normDN(str(op.Children[0]))
	sizeLimit, _ := op.Children[3].Value.(int64)
	filter := op.Children[6]
	n := 0
	s.mu.Lock()
	entries := append([]Entry(nil), s.entries...)
	delay := s.delay
	s.mu.Unlock()
	time.Sleep(delay)
	for _, e := range entries {
		dn := normDN(e.DN)
		if dn != base && !strings.HasSuffix(dn, ","+base) {
			continue
		}
		if !match(filter, e) {
			continue
		}
		if sizeLimit > 0 && int64(n) >= sizeLimit {
			w.Write(envelope(id, result(tagSearchDone, codeSizeLimitExceeded)).Bytes())
			return
		}
		entry := ber.Encode(ber.ClassApplication, ber.TypeConstructed, tagSearchEntry, nil, "")
		entry.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, e.DN, ""))
		attrs := ber.Encode(ber.ClassUniversal, ber.TypeConstructed, ber.TagSequence, nil, "")
		for _, a := range op.Children[7].Children {
			name := strings.ToLower(str(a))
			vals, ok := e.Attrs[name]
			if !ok || len(vals) == 0 {
				continue
			}
			pa := ber.Encode(ber.ClassUniversal, ber.TypeConstructed, ber.TagSequence, nil, "")
			pa.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, name, ""))
			set := ber.Encode(ber.ClassUniversal, ber.TypeConstructed, ber.TagSet, nil, "")
			for _, v := range vals {
				set.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, v, ""))
			}
			pa.AppendChild(set)
			attrs.AppendChild(pa)
		}
		entry.AppendChild(attrs)
		w.Write(envelope(id, entry).Bytes())
		n++
	}
	w.Write(envelope(id, result(tagSearchDone, codeSuccess)).Bytes())
}

// match evaluates and (0), or (1), not (2), equalityMatch (3) and present (7).
func match(f *ber.Packet, e Entry) bool {
	switch f.Tag {
	case 0:
		for _, c := range f.Children {
			if !match(c, e) {
				return false
			}
		}
		return true
	case 1:
		for _, c := range f.Children {
			if match(c, e) {
				return true
			}
		}
		return false
	case 2:
		return len(f.Children) == 1 && !match(f.Children[0], e)
	case 3:
		if len(f.Children) != 2 {
			return false
		}
		attr, want := strings.ToLower(str(f.Children[0])), str(f.Children[1])
		for _, v := range e.Attrs[attr] {
			if strings.EqualFold(v, want) || normDN(v) == normDN(want) {
				return true
			}
		}
		return false
	case 7:
		return len(e.Attrs[strings.ToLower(str(f))]) > 0
	}
	return false
}

// normDN lower-cases a DN and removes the spaces around separators.
func normDN(dn string) string {
	parts := strings.Split(dn, ",")
	for i, p := range parts {
		kv := strings.SplitN(p, "=", 2)
		for j := range kv {
			kv[j] = strings.TrimSpace(kv[j])
		}
		parts[i] = strings.ToLower(strings.Join(kv, "="))
	}
	return strings.Join(parts, ",")
}

func str(p *ber.Packet) string {
	if p.Data == nil {
		return ""
	}
	return p.Data.String()
}

func envelope(id int64, op *ber.Packet) *ber.Packet {
	p := ber.Encode(ber.ClassUniversal, ber.TypeConstructed, ber.TagSequence, nil, "")
	p.AppendChild(ber.NewInteger(ber.ClassUniversal, ber.TypePrimitive, ber.TagInteger, id, ""))
	p.AppendChild(op)
	return p
}

func result(tag ber.Tag, code int) *ber.Packet {
	op := ber.Encode(ber.ClassApplication, ber.TypeConstructed, tag, nil, "")
	op.AppendChild(ber.NewInteger(ber.ClassUniversal, ber.TypePrimitive, ber.TagEnumerated, code, ""))
	op.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, "", ""))
	op.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, "", ""))
	return op
}

// generatePKI returns a server certificate for 127.0.0.1 and localhost
// signed by a fresh test CA, and the PEM of that CA.
func generatePKI() (tls.Certificate, []byte, error) {
	now := time.Now().Add(-time.Hour)
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	caTmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Koncierge test CA"},
		NotBefore: now, NotAfter: now.AddDate(1, 0, 0), IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "ldap test"},
		NotBefore: now, NotAfter: now.AddDate(1, 0, 0), KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:    []string{"localhost"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, caCert, &key.PublicKey, caKey)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	cert := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
	return cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}), nil
}
