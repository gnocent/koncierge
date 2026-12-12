package kafkaclient

import (
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"errors"
	"os"

	"koncierge/internal/config"
)

// ClientCertSubject reads the subject of the client certificate of a cluster (cert_file, or the
// PKCS12 keystore) and writes it as a DN, the most specific RDN first, like the name that Kafka
// gives a certificate by default. It is for people to read, to set beside the principal key: Kafka
// may write a multi-valued RDN in another order, or an OID Go does not know otherwise, so the name
// that counts is the one of the ACLs. "" and no error when the cluster has no client certificate.
func ClientCertSubject(t config.TLS) (string, error) {
	var cert *x509.Certificate
	switch {
	case t.CertFile != "":
		leaf, err := leafOf(t.CertFile)
		if err != nil {
			return "", err
		}
		cert = leaf
	case t.KeystoreFile != "":
		data, err := os.ReadFile(t.KeystoreFile)
		if err != nil {
			return "", err
		}
		pair, err := keyPair(t.KeystoreFile, data, t.KeystorePassword)
		if err != nil {
			return "", err
		}
		leaf, err := x509.ParseCertificate(pair.Certificate[0])
		if err != nil {
			return "", err
		}
		cert = leaf
	default:
		return "", nil
	}
	var rdns pkix.RDNSequence
	if rest, err := asn1.Unmarshal(cert.RawSubject, &rdns); err != nil || len(rest) > 0 {
		return "", errors.New("the subject of the client certificate cannot be read")
	}
	return rdns.String(), nil
}

// leafOf reads the first certificate of a PEM file: the client's, which comes before its chain.
func leafOf(file string) (*x509.Certificate, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	for rest := data; ; {
		var b *pem.Block
		b, rest = pem.Decode(rest)
		if b == nil {
			return nil, errors.New(file + ": no certificate")
		}
		if b.Type == "CERTIFICATE" {
			return x509.ParseCertificate(b.Bytes)
		}
	}
}
