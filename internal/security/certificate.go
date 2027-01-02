package security

import (
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
)

// The errors of the reading of a pasted certificate. Their texts never repeat what was pasted.
var (
	ErrPrivateKey    = errors.New("a private key is in the text")
	ErrNoCertificate = errors.New("there is no BEGIN CERTIFICATE line in the text")
	ErrTrusted       = errors.New("BEGIN TRUSTED CERTIFICATE is the format of OpenSSL with trust settings, that Koncierge does not read: write the certificate with openssl x509 -in file -out client.pem")
	ErrUnreadable    = errors.New("a certificate of the text cannot be read")
)

// CertState is what the dates and the usage of a certificate let it do.
type CertState string

const (
	CertValid     CertState = "valid"
	CertExpired   CertState = "expired"
	CertNotYet    CertState = "not_yet"
	CertNotClient CertState = "not_client"
)

// Certificate is the client certificate that a text holds: the first that is not an authority, the
// first if all are.
type Certificate struct {
	CN      string `json:"cn"`
	Subject string `json:"subject"`
	// Rest is the subject without its CN.
	Rest       string    `json:"rest"`
	IssuerCN   string    `json:"issuer_cn"`
	Issuer     string    `json:"issuer"`
	NotBefore  time.Time `json:"not_before"`
	NotAfter   time.Time `json:"not_after"`
	State      CertState `json:"state"`
	SelfSigned bool      `json:"self_signed"`
	// Authority says that the certificate is also one (CA:TRUE, which openssl req -x509 sets by default).
	Authority bool `json:"authority"`
	// Others counts the other certificates of the text.
	Others int `json:"others"`
	// Name is the subject as Kafka writes it, in the order of the certificate.
	Name CertName `json:"-"`
}

// Connects says that Kafka lets the certificate in, if it trusts who signed it. Java takes a certificate that its store holds itself,
// as one that signs itself must be, without a look at its dates nor at its usage (measured on 01/01/2027, Java 27).
func (c Certificate) Connects() bool { return c.State == CertValid || c.SelfSigned }

// HasPrivateKey says that a private key, of whatever kind, is somewhere in the text.
func HasPrivateKey(text string) bool {
	return strings.Contains(strings.ToUpper(text), "PRIVATE KEY")
}

// minKeyText is the shortest text that is taken for the body of a key: the one of an Ed25519 key takes 64
// characters on its line, and a word like MARKETING also starts as a DER structure does.
const minKeyText = 40

var base64Text = regexp.MustCompile(`^[A-Za-z0-9+/_-]+={0,2}$`)

// openSSHKey starts the body of a key as OpenSSH writes it.
const openSSHKey = "openssh-key-v1"

// LooksLikeKey says that a text that is given as a name is, or gives as a value, the body of a key without its header, whole or cut:
// it decodes, as base64, into what starts the DER of a key (see startsDER) or a key of OpenSSH.
func LooksLikeKey(name string) bool {
	if isKeyBody(name) {
		return true
	}
	for _, part := range strings.FieldsFunc(name, func(r rune) bool { return r == ',' || r == ';' }) {
		if _, value, ok := strings.Cut(part, "="); ok && isKeyBody(value) {
			return true
		}
	}
	return false
}

func isKeyBody(text string) bool {
	// A file of properties cuts its lines with a backslash.
	s := strings.Join(strings.Fields(strings.ReplaceAll(text, `\`, "")), "")
	if len(s) < minKeyText || !base64Text.MatchString(s) {
		return false
	}
	s = strings.NewReplacer("-", "+", "_", "/").Replace(strings.TrimRight(s, "="))
	b, err := base64.RawStdEncoding.DecodeString(s[:len(s)/4*4])
	return err == nil && (startsDER(b) || strings.HasPrefix(string(b), openSSHKey))
}

// startsDER says that the bytes start as the DER of a key does: a sequence (0x30), a length that is valid (one byte, the indefinite
// 0x80 that some Java tools write for a PKCS#12, or 0x81 to 0x83 and the bytes that tell it), then the version of the key (an integer
// of one byte, 0 to 3: PKCS#1, PKCS#8, SEC1, PKCS#12) or another sequence (a PKCS#8 that a password encrypts). A word of capitals that
// only decodes to 0x30 and an integer is none.
func startsDER(b []byte) bool {
	if len(b) < 2 || b[0] != 0x30 {
		return false
	}
	at := 2
	if b[1] > 0x80 {
		n := int(b[1] - 0x80)
		if n > 3 {
			return false
		}
		at += n
	}
	if len(b) <= at {
		return false
	}
	return b[at] == 0x30 || len(b) > at+2 && b[at] == 0x02 && b[at+1] == 0x01 && b[at+2] <= 3
}

// ReadCertificate reads the certificates of a pasted PEM text and says, at now, what the one that
// counts may do. The text is refused if a private key is in it.
func ReadCertificate(text string, now time.Time) (Certificate, error) {
	if HasPrivateKey(text) {
		return Certificate{}, ErrPrivateKey
	}
	var certs []*x509.Certificate
	trusted := false
	for rest := []byte(text); ; {
		var b *pem.Block
		b, rest = pem.Decode(rest)
		if b == nil {
			break
		}
		switch b.Type {
		case "TRUSTED CERTIFICATE":
			trusted = true
		case "CERTIFICATE":
			c, err := x509.ParseCertificate(b.Bytes)
			if err != nil {
				return Certificate{}, ErrUnreadable
			}
			certs = append(certs, c)
		}
	}
	if len(certs) == 0 {
		if trusted {
			return Certificate{}, ErrTrusted
		}
		return Certificate{}, ErrNoCertificate
	}
	pick := 0
	for i, c := range certs {
		if !isAuthority(c) {
			pick = i
			break
		}
	}
	c := certs[pick]
	name, err := CertNameOfSubject(c.RawSubject)
	if err != nil {
		return Certificate{}, ErrUnreadable
	}
	out := Certificate{CN: name.Get("CN"), Subject: name.String(), Rest: name.without("CN").String(),
		NotBefore: c.NotBefore, NotAfter: c.NotAfter, Authority: isAuthority(c), Others: len(certs) - 1, Name: name,
		SelfSigned: signsItself(c)}
	if issuer, err := CertNameOfSubject(c.RawIssuer); err == nil {
		out.IssuerCN, out.Issuer = issuer.Get("CN"), issuer.String()
	}
	switch {
	case now.After(c.NotAfter):
		out.State = CertExpired
	case now.Before(c.NotBefore):
		out.State = CertNotYet
	case !canBeClient(c):
		out.State = CertNotClient
	default:
		out.State = CertValid
	}
	return out, nil
}

// signsItself says that the certificate is its own issuer: its subject and its issuer are the same name, and its key checks its
// signature (an authority and a client created with the same name are not, and Java refuses the client). When Go will not check
// the algorithm (SHA-1, MD5, an unknown one), the name alone decides.
func signsItself(c *x509.Certificate) bool {
	if string(c.RawSubject) != string(c.RawIssuer) {
		return false
	}
	err := c.CheckSignature(c.SignatureAlgorithm, c.RawTBSCertificate, c.Signature)
	var insecure x509.InsecureAlgorithmError
	return err == nil || errors.As(err, &insecure) || errors.Is(err, x509.ErrUnsupportedAlgorithm)
}

func isAuthority(c *x509.Certificate) bool { return c.BasicConstraintsValid && c.IsCA }

// canBeClient says that Java accepts the certificate from a client (sun.security.validator.EndEntityChecker): a key usage, when
// there is one, must allow signatures, and an extended usage must name client authentication or any usage. A certificate that signs
// itself is trusted only as an authority of the broker, and Java looks at the usage of none of these.
func canBeClient(c *x509.Certificate) bool {
	if signsItself(c) {
		return true
	}
	if c.KeyUsage != 0 && c.KeyUsage&x509.KeyUsageDigitalSignature == 0 {
		return false
	}
	return len(c.ExtKeyUsage)+len(c.UnknownExtKeyUsage) == 0 ||
		slices.Contains(c.ExtKeyUsage, x509.ExtKeyUsageClientAuth) || slices.Contains(c.ExtKeyUsage, x509.ExtKeyUsageAny)
}

// without is the name without the attributes of a key.
func (n CertName) without(key string) CertName {
	var out CertName
	for _, rdn := range n.RDNs {
		var kept []CertAttr
		for _, a := range rdn {
			if a.Key != key || a.Hex {
				kept = append(kept, a)
			}
		}
		if len(kept) > 0 {
			out.RDNs = append(out.RDNs, kept)
		}
	}
	return out
}
