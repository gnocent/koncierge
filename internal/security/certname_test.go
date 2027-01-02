package security

import (
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/hex"
	"os"
	"strings"
	"testing"
)

func attr(oid asn1.ObjectIdentifier, v any) pkix.AttributeTypeAndValue {
	return pkix.AttributeTypeAndValue{Type: oid, Value: v}
}

var (
	oidCN    = asn1.ObjectIdentifier{2, 5, 4, 3}
	oidOU    = asn1.ObjectIdentifier{2, 5, 4, 11}
	oidO     = asn1.ObjectIdentifier{2, 5, 4, 10}
	oidDC    = asn1.ObjectIdentifier{0, 9, 2342, 19200300, 100, 1, 25}
	oidUID   = asn1.ObjectIdentifier{0, 9, 2342, 19200300, 100, 1, 1}
	oidMail  = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 9, 1}
	oidSerie = asn1.ObjectIdentifier{2, 5, 4, 5}
)

func TestCertNameAsJavaWritesIt(t *testing.T) {
	mail := asn1.RawValue{Class: asn1.ClassUniversal, Tag: asn1.TagIA5String, Bytes: []byte("a@b.fr")}
	for _, tc := range []struct {
		what string
		rdns pkix.RDNSequence
		want string
	}{
		{"the most specific first", pkix.RDNSequence{{attr(oidO, "Acme")}, {attr(oidOU, "Sales")}, {attr(oidCN, "Steve Weir")}}, "CN=Steve Weir,OU=Sales,O=Acme"},
		{"DC and UID have their keyword", pkix.RDNSequence{{attr(oidDC, "com")}, {attr(oidDC, "example")}, {attr(oidUID, "u1")}, {attr(oidCN, "x")}}, "CN=x,UID=u1,DC=example,DC=com"},
		{"the mail and the serial number are bytes", pkix.RDNSequence{{attr(oidMail, mail)}, {attr(oidSerie, "1")}, {attr(oidCN, "x")}}, "CN=x,2.5.4.5=#130131,1.2.840.113549.1.9.1=#16066140622e6672"},
		{"a comma is escaped", pkix.RDNSequence{{attr(oidCN, "Doe, John")}}, `CN=Doe\, John`},
		{"several values of one RDN", pkix.RDNSequence{{attr(oidCN, "a"), attr(oidOU, "b")}}, "CN=a+OU=b"},
		{"the ends are escaped", pkix.RDNSequence{{attr(oidCN, " #a ")}}, `CN=\ \#a\ `},
	} {
		raw, err := asn1.Marshal(tc.rdns)
		if err != nil {
			t.Fatal(err)
		}
		n, err := CertNameOfSubject(raw)
		if err != nil || n.String() != tc.want {
			t.Errorf("%s: %q, %v; want %q", tc.what, n.String(), err, tc.want)
		}
	}
	if _, err := CertNameOfSubject([]byte{1, 2, 3}); err == nil {
		t.Error("bytes that are not a subject were read")
	}
}

func TestCertNameIsReadAndWrittenBack(t *testing.T) {
	for in, want := range map[string]string{
		"CN=facturation,OU=Paiement,O=Exemple": "CN=facturation,OU=Paiement,O=Exemple",
		"cn=a, ou=b ; O=c":                     "CN=a,OU=b,O=c",
		`CN=Doe\, John,O=X`:                    `CN=Doe\, John,O=X`,
		`CN=a\2Cb`:                             `CN=a\,b`,
		`CN="a,b"`:                             `CN=a\,b`,
		`CN=\ a\ `:                             `CN=\ a\ `,
		"CN=a  ,O=b":                           "CN=a,O=b",
		"S=IdF,CN=a+UID=1":                     "ST=IdF,CN=a+UID=1",
		"CN=#0c03616263":                       "CN=abc",
		"SERIALNUMBER=1,CN=a":                  "2.5.4.5=#130131,CN=a",
		"2.5.4.5=#130131":                      "2.5.4.5=#130131",
		"emailAddress=a@b.fr":                  "1.2.840.113549.1.9.1=#16066140622e6672",
		"CN=Jürgen,O=Exemple":                  "CN=Jürgen,O=Exemple",
		"CN=a=b":                               `CN=a\=b`,
		`CN=\#x`:                               `CN=\#x`,
		"0.9.2342.19200300.100.1.25=#16026161,CN=a": "DC=aa,CN=a",
	} {
		n, err := ParseCertName(in)
		if err != nil || n.String() != want {
			t.Errorf("%q: %q, %v; want %q", in, n.String(), err, want)
		}
	}
	n, _ := ParseCertName("CN=facturation,OU=Paiement,O=Exemple")
	if n.Get("CN") != "facturation" || n.Get("OU") != "Paiement" || n.Get("DC") != "" {
		t.Errorf("CN %q, OU %q", n.Get("CN"), n.Get("OU"))
	}
}

// The reference is what Java answered, kept in testdata: the escapes of "=" and "#" go further than RFC 2253, and a wrong one
// would call a good name « never given ».
func TestCertNameAnswersWhatJavaAnswered(t *testing.T) {
	data, err := os.ReadFile("testdata/certname-java.txt")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for line := range strings.Lines(string(data)) {
		f := strings.Split(strings.TrimSuffix(line, "\n"), "\t")
		var name CertName
		switch f[0] {
		case "der":
			raw, err := hex.DecodeString(f[1])
			if err != nil {
				t.Fatal(err)
			}
			name, err = CertNameOfSubject(raw)
			if err != nil {
				t.Errorf("%s: %v", f[1], err)
				continue
			}
		case "text":
			if name, err = ParseCertName(f[1]); err != nil {
				t.Errorf("%q: %v", f[1], err)
				continue
			}
		case "refused":
			if name, err := ParseCertName(f[1]); err == nil {
				t.Errorf("%q was read as %q", f[1], name)
			}
			n++
			continue
		default:
			continue
		}
		if n++; name.String() != f[2] {
			t.Errorf("%q: %q, Java says %q", f[1], name, f[2])
		}
	}
	if n < 100 {
		t.Errorf("only %d names compared", n)
	}
}

func TestCertNameRefusesWhatIsNotOne(t *testing.T) {
	for _, in := range []string{"", "facturation", "foo=bar", "CN=a,", `CN=\`, "CN=#zz", "=a", "CN=a,b", "alice@EXAMPLE.COM"} {
		if n, err := ParseCertName(in); err == nil {
			t.Errorf("%q was read as %q", in, n.String())
		}
	}
}
