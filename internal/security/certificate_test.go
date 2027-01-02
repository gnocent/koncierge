package security

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"math/big"
	"strings"
	"testing"
	"time"
)

// certNow is the clock of these tests: no date is taken from the day they run.
var certNow = time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)

func certPEM(t *testing.T, tpl *x509.Certificate) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if tpl.SerialNumber == nil {
		tpl.SerialNumber = big.NewInt(1)
	}
	if tpl.NotBefore.IsZero() {
		tpl.NotBefore, tpl.NotAfter = certNow.Add(-time.Hour), certNow.Add(time.Hour)
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

// signedPEM is a certificate that an authority signed, where certPEM signs itself.
func signedPEM(t *testing.T, tpl *x509.Certificate) string {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl.SerialNumber = big.NewInt(2)
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Authority"}, IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, tpl, ca, pub, key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func clientCert(t *testing.T, cn string) string {
	return certPEM(t, &x509.Certificate{Subject: pkix.Name{CommonName: cn, OrganizationalUnit: []string{"Paiement"}, Organization: []string{"Exemple"}}})
}

func keyPEM(t *testing.T) string {
	t.Helper()
	_, k, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}

func TestAPrivateKeyIsRefusedAndNeverEchoed(t *testing.T) {
	key := keyPEM(t)
	body := strings.Join(strings.Split(strings.TrimSpace(key), "\n")[1:2], "")
	for name, text := range map[string]string{
		"after a certificate": clientCert(t, "facturation") + key,
		"alone":               key,
		"lower case":          strings.ToLower(key),
		"without its header":  body,
	} {
		_, err := ReadCertificate(text, certNow)
		if name == "without its header" {
			if !LooksLikeKey(body) {
				t.Errorf("%s: the body of an Ed25519 key, %d characters, is not taken for a key", name, len(body))
			}
			continue
		}
		if !errors.Is(err, ErrPrivateKey) {
			t.Errorf("%s: %v, want a private key", name, err)
			continue
		}
		if strings.Contains(err.Error(), body) {
			t.Errorf("%s: the error repeats the key", name)
		}
	}
	for _, name := range []string{"MARKETING", "MCP", "facturation", "CN=facturation,OU=Paiement", base64.StdEncoding.EncodeToString([]byte("plain text, not a structure of DER"))} {
		if LooksLikeKey(name) {
			t.Errorf("%q is taken for a key", name)
		}
	}
}

// A key is often copied from a file that does not hold its header: a line of properties, a PEM cut by the selection, the format of
// OpenSSH.
func TestTheBodyOfAKeyIsKnownWithoutItsHeader(t *testing.T) {
	block, _ := pem.Decode([]byte(keyPEM(t)))
	body := base64.StdEncoding.EncodeToString(block.Bytes)
	openSSH := base64.StdEncoding.EncodeToString(append([]byte("openssh-key-v1\x00"), block.Bytes...))
	for name, text := range map[string]string{
		"cut of three characters":  strings.TrimRight(body, "=")[:61],
		"cut of one character":     strings.TrimRight(body, "=")[:63],
		"of OpenSSH":               openSSH,
		"in a file of properties":  "ssl.keystore.key=" + body,
		"on two lines":             body[:30] + "\\\n  " + body[30:],
		"as the value of a name":   "CN=" + body + ",O=Exemple",
		"as the last of two names": "O=Exemple;CN=" + strings.TrimRight(body, "="),
	} {
		if !LooksLikeKey(text) {
			t.Errorf("the body of a key %s is not taken for a key", name)
		}
	}
	for _, name := range []string{"service-account-of-the-orders-in-production-eu-west-1", "CN=service-account-of-the-orders-in-production-eu-west-1,OU=Paiement", "ssl.key.password=secret"} {
		if LooksLikeKey(name) {
			t.Errorf("%q is taken for a key", name)
		}
	}
}

// A word of capitals that only decodes to 0x30 is no key; the starts of the keys that Kafka's clients use are, whole or cut at 40 characters.
func TestAnOrdinaryNameIsNotTakenForAKeyButTheStartOfARealOneIs(t *testing.T) {
	// MEMC decodes to 30 43 02: a sequence, a valid length, an integer that is not a version.
	for _, name := range []string{"MARKETING_CAMPAIGN_EVENTS_PRODUCTION_EUROPE_V2", "MEMCACHED_INVALIDATION_EVENTS_PRODUCTION_EU"} {
		if LooksLikeKey(name) {
			t.Errorf("the topic %s is taken for a key", name)
		}
	}
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	_, edKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	must := func(der []byte, err error) []byte {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return der
	}
	type encrypted struct {
		Alg  struct{ OID asn1.ObjectIdentifier }
		Data []byte
	}
	enc := encrypted{Data: make([]byte, 300)}
	enc.Alg.OID = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 5, 13}
	for name, der := range map[string][]byte{
		"RSA, PKCS#1":          x509.MarshalPKCS1PrivateKey(rsaKey),
		"RSA, PKCS#8":          must(x509.MarshalPKCS8PrivateKey(rsaKey)),
		"EC, SEC1":             must(x509.MarshalECPrivateKey(ecKey)),
		"EC, PKCS#8":           must(x509.MarshalPKCS8PrivateKey(ecKey)),
		"Ed25519":              must(x509.MarshalPKCS8PrivateKey(edKey)),
		"PKCS#8 of a password": must(asn1.Marshal(enc)),
		"PKCS#12, any length":  {0x30, 0x80, 0x02, 0x01, 0x03, 0x30, 0x80, 0x06, 0x09, 0x2a, 0x86, 0x48, 0x86, 0xf7, 0x0d, 0x01, 0x07, 0x01, 0xa0, 0x80, 0x24, 0x80, 0x04, 0x82, 0x01, 0x00, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16},
		"OpenSSH":              append([]byte("openssh-key-v1\x00"), make([]byte, 64)...),
	} {
		body := base64.StdEncoding.EncodeToString(der)
		for how, text := range map[string]string{"whole": body, "cut": body[:40]} {
			if !LooksLikeKey(text) {
				t.Errorf("the start of a key (%s, %s) is not taken for a key", name, how)
			}
		}
	}
}

// What Java does with the dates was measured on 01/01/2027 with its own trust manager (PKIX, Java 27): a certificate that signs itself
// is accepted from the store that holds it, expired or not yet valid, where one that an authority signed is refused.
func TestACertificateThatSignsItselfConnectsWhateverItsDates(t *testing.T) {
	for name, c := range map[string]struct{ from, to time.Duration }{"expired": {-2 * time.Hour, -time.Hour}, "not yet": {time.Hour, 2 * time.Hour}, "valid": {-time.Hour, time.Hour}} {
		tpl := func() *x509.Certificate {
			return &x509.Certificate{Subject: pkix.Name{CommonName: "a"}, NotBefore: certNow.Add(c.from), NotAfter: certNow.Add(c.to)}
		}
		self, err := ReadCertificate(certPEM(t, tpl()), certNow)
		if err != nil || !self.Connects() {
			t.Errorf("%s, signed by itself: %q does not connect, %v", name, self.State, err)
		}
		signed, err := ReadCertificate(signedPEM(t, tpl()), certNow)
		if err != nil || signed.Connects() != (name == "valid") {
			t.Errorf("%s, signed by an authority: %q connects: %v, %v", name, signed.State, signed.Connects(), err)
		}
	}
}

func TestTheNameFollowsTheOrderOfTheCertificate(t *testing.T) {
	sequence := func(rdns ...pkix.AttributeTypeAndValue) []byte {
		var seq pkix.RDNSequence
		for _, a := range rdns {
			seq = append(seq, pkix.RelativeDistinguishedNameSET{a})
		}
		raw, err := asn1.Marshal(seq)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	attr := func(oid asn1.ObjectIdentifier, v string) pkix.AttributeTypeAndValue {
		return pkix.AttributeTypeAndValue{Type: oid, Value: v}
	}
	cn, ou, o := asn1.ObjectIdentifier{2, 5, 4, 3}, asn1.ObjectIdentifier{2, 5, 4, 11}, asn1.ObjectIdentifier{2, 5, 4, 10}
	for raw, want := range map[string]string{
		string(sequence(attr(o, "Exemple"), attr(ou, "Paiement"), attr(cn, "a"))): "CN=a,OU=Paiement,O=Exemple",
		string(sequence(attr(cn, "a"), attr(ou, "Paiement"), attr(o, "Exemple"))): "O=Exemple,OU=Paiement,CN=a",
	} {
		got, err := ReadCertificate(certPEM(t, &x509.Certificate{RawSubject: []byte(raw)}), certNow)
		if err != nil || got.Subject != want || got.CN != "a" {
			t.Errorf("%q, %v; want %q", got.Subject, err, want)
		}
		if strings.Contains(got.Rest, "CN=") || got.Rest == "" {
			t.Errorf("the rest of %q is %q", want, got.Rest)
		}
	}
}

// What Java accepts of a client was measured on 01/01/2027 with its own trust manager (PKIX, Java 27): a usage that leaves the client
// out is refused, except for a certificate that the store of the broker holds itself, as one that signs itself must be.
func TestTheStateFollowsTheDatesAndTheUsage(t *testing.T) {
	type usage struct {
		key x509.KeyUsage
		ext []x509.ExtKeyUsage
	}
	tpl := func(from, to time.Duration, u usage) *x509.Certificate {
		return &x509.Certificate{Subject: pkix.Name{CommonName: "a"}, NotBefore: certNow.Add(from), NotAfter: certNow.Add(to), KeyUsage: u.key, ExtKeyUsage: u.ext}
	}
	ext := func(l ...x509.ExtKeyUsage) usage { return usage{ext: l} }
	for name, c := range map[string]struct {
		from, to time.Duration
		usage    usage
		want     CertState
	}{
		"valid":                   {-time.Hour, time.Hour, usage{}, CertValid},
		"expired":                 {-2 * time.Hour, -time.Hour, usage{}, CertExpired},
		"not yet":                 {time.Hour, 2 * time.Hour, usage{}, CertNotYet},
		"a server only":           {-time.Hour, time.Hour, ext(x509.ExtKeyUsageServerAuth), CertNotClient},
		"a server and client":     {-time.Hour, time.Hour, ext(x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth), CertValid},
		"any usage":               {-time.Hour, time.Hour, ext(x509.ExtKeyUsageAny), CertValid},
		"expired and a server":    {-2 * time.Hour, -time.Hour, ext(x509.ExtKeyUsageServerAuth), CertExpired},
		"a key that signs":        {-time.Hour, time.Hour, usage{key: x509.KeyUsageDigitalSignature}, CertValid},
		"a key that only ciphers": {-time.Hour, time.Hour, usage{key: x509.KeyUsageKeyEncipherment, ext: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}, CertNotClient},
	} {
		got, err := ReadCertificate(signedPEM(t, tpl(c.from, c.to, c.usage)), certNow)
		if err != nil || got.State != c.want || got.SelfSigned {
			t.Errorf("%s: %q, self signed %v, %v; want %q", name, got.State, got.SelfSigned, err, c.want)
		}
	}
	for name, u := range map[string]usage{"a server only": ext(x509.ExtKeyUsageServerAuth), "a key that only ciphers": {key: x509.KeyUsageKeyEncipherment}} {
		got, err := ReadCertificate(certPEM(t, tpl(-time.Hour, time.Hour, u)), certNow)
		if err != nil || got.State != CertValid || !got.SelfSigned {
			t.Errorf("%s that signs itself: %q, %v", name, got.State, err)
		}
	}
}

func TestTheFirstCertificateThatIsNotAnAuthority(t *testing.T) {
	ca := certPEM(t, &x509.Certificate{Subject: pkix.Name{CommonName: "Autorite"}, IsCA: true, BasicConstraintsValid: true})
	leaf := clientCert(t, "facturation")
	got, err := ReadCertificate(ca+leaf+clientCert(t, "autre"), certNow)
	if err != nil || got.CN != "facturation" || got.Others != 2 || got.Authority {
		t.Errorf("chain: %q, %d others, authority %v, %v", got.CN, got.Others, got.Authority, err)
	}
	got, err = ReadCertificate(ca, certNow)
	if err != nil || got.CN != "Autorite" || !got.Authority || got.Others != 0 || got.State != CertValid || !got.SelfSigned {
		t.Errorf("an authority alone: %+v, %v", got, err)
	}
	if got.IssuerCN != "Autorite" {
		t.Errorf("issuer %q", got.IssuerCN)
	}
}

func TestACertificateIsReadWhateverTheLineEnds(t *testing.T) {
	leaf := clientCert(t, "facturation")
	got, err := ReadCertificate("texte avant\r\n"+strings.ReplaceAll(leaf, "\n", "\r\n"), certNow)
	if err != nil || got.CN != "facturation" {
		t.Errorf("%q, %v", got.CN, err)
	}
}

func TestWhatIsNotACertificateIsRefusedWithItsReason(t *testing.T) {
	leaf := clientCert(t, "a")
	trusted := strings.ReplaceAll(leaf, "CERTIFICATE", "TRUSTED CERTIFICATE")
	for name, c := range map[string]struct {
		text string
		want error
	}{
		"trusted":                     {trusted, ErrTrusted},
		"nothing":                     {"", ErrNoCertificate},
		"a name":                      {"CN=a,OU=b", ErrNoCertificate},
		"unreadable":                  {"-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n", ErrUnreadable},
		"unreadable after a good one": {leaf + "-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n", ErrUnreadable},
	} {
		if _, err := ReadCertificate(c.text, certNow); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}

// An authority and a client that carry the same name are not one certificate that signs itself: Java refuses the client once it is
// past its dates, and the name alone does not say otherwise.
func TestACertificateOfTheNameOfItsAuthorityDoesNotSignItself(t *testing.T) {
	caPub, caKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	name := pkix.Name{CommonName: "kafka"}
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: name, IsCA: true, BasicConstraintsValid: true}
	_ = caPub
	clientPub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	client := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: name, NotBefore: certNow.Add(-2 * time.Hour), NotAfter: certNow.Add(-time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, client, ca, clientPub, caKey)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ReadCertificate(string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), certNow)
	if err != nil || got.SelfSigned || got.State != CertExpired || got.Connects() {
		t.Errorf("self signed %v, %q, connects %v, %v", got.SelfSigned, got.State, got.Connects(), err)
	}
}
