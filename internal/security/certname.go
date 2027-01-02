package security

import (
	"cmp"
	"encoding/asn1"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// A CertName is the name of a certificate as Kafka writes it: what
// X500Principal.getName() gives in Java (RFC 2253), the most specific RDN first, a comma and no
// space between two RDNs, a plus between the values of one RDN. Go writes it almost so, but it
// knows neither DC nor UID and spells SERIALNUMBER and POSTALCODE where Java writes the OID and
// the bytes of the value.
type CertName struct {
	RDNs [][]CertAttr
}

// A CertAttr is one attribute of a name. Key is a keyword of RFC 2253 (CN, C, L, ST, STREET, O, OU,
// DC, UID) or a dotted OID; Value is its text, or, when Hex is set (an OID, or a value that is not a text), the hexadecimal
// DER of the value that Java writes after a "#".
type CertAttr struct {
	Key, Value string
	Hex        bool
}

var rfc2253Keys = map[string]string{
	"CN": "2.5.4.3", "C": "2.5.4.6", "L": "2.5.4.7", "ST": "2.5.4.8", "STREET": "2.5.4.9", "O": "2.5.4.10",
	"OU": "2.5.4.11", "DC": "0.9.2342.19200300.100.1.25", "UID": "0.9.2342.19200300.100.1.1",
}

// keyOfOID is rfc2253Keys read the other way.
var keyOfOID = func() map[string]string {
	m := make(map[string]string, len(rfc2253Keys))
	for k, oid := range rfc2253Keys {
		m[oid] = k
	}
	return m
}()

const oidEmail = "1.2.840.113549.1.9.1"

// writtenAsOID are the keywords that Java reads but writes as an OID.
var writtenAsOID = map[string]string{
	"EMAILADDRESS": oidEmail, "SERIALNUMBER": "2.5.4.5", "T": "2.5.4.12", "SURNAME": "2.5.4.4", "GIVENNAME": "2.5.4.42",
	"INITIALS": "2.5.4.43", "GENERATION": "2.5.4.44", "DNQ": "2.5.4.46", "DNQUALIFIER": "2.5.4.46",
}

var (
	dottedOID = regexp.MustCompile(`^[0-9]+(\.[0-9]+)+$`)
	printable = regexp.MustCompile(`^[A-Za-z0-9 '()+,\-./:=?]*$`) // the characters of a PrintableString
)

// Get gives the first value of an attribute (`CN`, `OU`…), "" when the name has none or writes it as bytes.
func (n CertName) Get(key string) string {
	for _, rdn := range n.RDNs {
		for _, a := range rdn {
			if a.Key == key && !a.Hex {
				return a.Value
			}
		}
	}
	return ""
}

// String writes the name as Kafka does.
func (n CertName) String() string {
	rdns := make([]string, len(n.RDNs))
	for i, rdn := range n.RDNs {
		attrs := make([]string, len(rdn))
		for j, a := range rdn {
			if a.Hex {
				attrs[j] = a.Key + "=#" + a.Value
			} else {
				attrs[j] = a.Key + "=" + escapeCertValue(a.Value)
			}
		}
		rdns[i] = strings.Join(attrs, "+")
	}
	return strings.Join(rdns, ",")
}

// escapeCertValue escapes like Java, which goes further than RFC 2253 (measured, certname_test.go): `,=+<>#;"\` anywhere, a
// NUL, a space or a carriage return at either end.
func escapeCertValue(v string) string {
	var b strings.Builder
	for _, c := range v {
		switch {
		case strings.ContainsRune(`,=+<>#;"\`, c):
			b.WriteByte('\\')
			b.WriteRune(c)
		case c == 0:
			b.WriteString(`\00`)
		default:
			b.WriteRune(c)
		}
	}
	s := b.String()
	lead, trail := 0, len(s)-1
	for lead < len(s) && (s[lead] == ' ' || s[lead] == '\r') {
		lead++
	}
	for trail >= 0 && (s[trail] == ' ' || s[trail] == '\r') {
		trail--
	}
	b.Reset()
	for i := 0; i < len(s); i++ {
		if i < lead || i > trail {
			b.WriteByte('\\')
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

type derAttr struct {
	Type  asn1.ObjectIdentifier
	Value asn1.RawValue
}

type derRDNSET []derAttr

// CertNameOfSubject writes the subject of a certificate (its DER, `RawSubject`) like Java.
func CertNameOfSubject(raw []byte) (CertName, error) {
	var seq []derRDNSET
	if rest, err := asn1.Unmarshal(raw, &seq); err != nil || len(rest) > 0 {
		return CertName{}, errors.New("the subject of the certificate cannot be read")
	}
	var n CertName
	for i := len(seq) - 1; i >= 0; i-- {
		var rdn []CertAttr
		for _, a := range seq[i] {
			oid := a.Type.String()
			k, ok := keyOfOID[oid]
			if ok && isDERString(a.Value) {
				if a.Value.Tag == asn1.TagUTF8String && !utf8.Valid(a.Value.Bytes) {
					return CertName{}, errors.New("the subject of the certificate has a text that is not UTF-8")
				}
				rdn = append(rdn, CertAttr{Key: k, Value: derText(a.Value)})
				continue
			}
			rdn = append(rdn, CertAttr{Key: cmp.Or(k, oid), Value: hex.EncodeToString(a.Value.FullBytes), Hex: true})
		}
		n.RDNs = append(n.RDNs, rdn)
	}
	return n, nil
}

func isDERString(v asn1.RawValue) bool {
	if v.Class != asn1.ClassUniversal {
		return false
	}
	switch v.Tag {
	case asn1.TagPrintableString, asn1.TagT61String, asn1.TagIA5String, asn1.TagGeneralString, asn1.TagBMPString, asn1.TagUTF8String:
		return true
	}
	return false
}

// derText reads a string of a certificate as Java does (measured on Java 21, 25 and 27): two bytes a character in a BMPString,
// UTF-8 in a UTF8String, and one byte a character in the others, the PrintableString included.
func derText(v asn1.RawValue) string {
	switch v.Tag {
	case asn1.TagUTF8String:
		return string(v.Bytes)
	case asn1.TagBMPString:
		u := make([]uint16, 0, len(v.Bytes)/2+1)
		for i := 0; i+1 < len(v.Bytes); i += 2 {
			u = append(u, uint16(v.Bytes[i])<<8|uint16(v.Bytes[i+1]))
		}
		if len(v.Bytes)%2 == 1 {
			u = append(u, utf8.RuneError)
		}
		return string(utf16.Decode(u))
	}
	r := make([]rune, len(v.Bytes))
	for i, b := range v.Bytes {
		r[i] = rune(b)
	}
	return string(r)
}

// ParseCertName reads a name as Kafka writes it, and also with a space after the commas, a
// semicolon between the RDNs, a quoted value or an escape in hexadecimal. It refuses what is not
// a list of `attribute=value`, or names an attribute that Java does not know.
func ParseCertName(s string) (CertName, error) {
	var n CertName
	var rdn []CertAttr
	for i := 0; ; {
		a, next, err := parseCertAttr(s, i)
		if err != nil {
			return CertName{}, err
		}
		rdn = append(rdn, a)
		i = next
		if i < len(s) && s[i] == '+' {
			i++
			continue
		}
		n.RDNs = append(n.RDNs, rdn)
		rdn = nil
		if i >= len(s) {
			return n, nil
		}
		i++ // "," or ";"
	}
}

func parseCertAttr(s string, i int) (CertAttr, int, error) {
	i = skipSpaces(s, i)
	eq := strings.IndexByte(s[i:], '=')
	if eq <= 0 || strings.ContainsAny(s[i:i+eq], ",;+") {
		return CertAttr{}, 0, fmt.Errorf("no attribute=value at position %d", i)
	}
	key := strings.TrimSpace(s[i : i+eq])
	i = skipSpaces(s, i+eq+1)
	var buf []byte
	keep, hexed, quoted, closed := 0, false, false, false
	if i < len(s) && s[i] == '#' {
		hexed = true
		i++
	} else if i < len(s) && s[i] == '"' {
		quoted = true
		i++
	}
loop:
	for i < len(s) {
		c := s[i]
		switch {
		case c == '\\' && !hexed:
			if i+1 >= len(s) {
				return CertAttr{}, 0, errors.New("a backslash ends the name")
			}
			if i+2 < len(s) && isHex(s[i+1]) && isHex(s[i+2]) {
				b, _ := hex.DecodeString(s[i+1 : i+3])
				buf, i = append(buf, b[0]), i+3
			} else {
				_, size := utf8.DecodeRuneInString(s[i+1:])
				buf, i = append(buf, s[i+1:i+1+size]...), i+1+size
			}
			keep = len(buf)
			continue
		case quoted && c == '"':
			i, closed = skipSpaces(s, i+1), true
			break loop
		case !quoted && (c == ',' || c == ';' || c == '+'):
			break loop
		}
		buf, i = append(buf, c), i+1
		if c != ' ' {
			keep = len(buf)
		}
	}
	if quoted {
		if !closed || i < len(s) && strings.IndexByte(",;+", s[i]) < 0 {
			return CertAttr{}, 0, errors.New("a quoted value does not end where it should")
		}
		keep = len(buf)
	}
	a, err := certAttrOf(key, string(buf[:keep]), hexed)
	return a, i, err
}

func skipSpaces(s string, i int) int {
	for i < len(s) && s[i] == ' ' {
		i++
	}
	return i
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

// certAttrOf puts an attribute read from a text in the form that Java writes.
func certAttrOf(key, value string, hexed bool) (CertAttr, error) {
	key = strings.TrimPrefix(strings.ToUpper(key), "OID.")
	switch key {
	case "S":
		key = "ST"
	case "EMAIL":
		key = "EMAILADDRESS"
	}
	oid := key
	if o, ok := rfc2253Keys[key]; ok {
		oid = o
	} else if o, ok := writtenAsOID[key]; ok {
		oid = o
	} else if !dottedOID.MatchString(key) {
		return CertAttr{}, fmt.Errorf("%s: an attribute that a certificate name does not know", key)
	}
	var der []byte
	if hexed {
		b, err := hex.DecodeString(value)
		if err != nil || len(b) == 0 {
			return CertAttr{}, fmt.Errorf("%s: the bytes after # are not hexadecimal", key)
		}
		var raw asn1.RawValue
		if rest, err := asn1.Unmarshal(b, &raw); err != nil || len(rest) > 0 {
			return CertAttr{}, fmt.Errorf("%s: the bytes after # are not a value", key)
		}
		der = b
	}
	k, known := keyOfOID[oid]
	if known {
		if der == nil {
			return CertAttr{Key: k, Value: value}, nil
		}
		var raw asn1.RawValue
		if rest, err := asn1.Unmarshal(der, &raw); err == nil && len(rest) == 0 && isDERString(raw) {
			return CertAttr{Key: k, Value: derText(raw)}, nil
		}
	}
	if der == nil {
		tag := asn1.TagUTF8String
		if oid == oidEmail {
			tag = asn1.TagIA5String
		} else if printable.MatchString(value) {
			tag = asn1.TagPrintableString
		}
		var err error
		if der, err = asn1.Marshal(asn1.RawValue{Class: asn1.ClassUniversal, Tag: tag, Bytes: []byte(value)}); err != nil {
			return CertAttr{}, err
		}
	}
	return CertAttr{Key: cmp.Or(k, oid), Value: hex.EncodeToString(der), Hex: true}, nil
}
