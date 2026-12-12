package main

import (
	"fmt"
	"io"

	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
)

// checkPrincipal says, for a cluster reached by a client certificate without SASL, which principal
// Koncierge was told it is and beside it the subject of the certificate, read locally and only for
// the eye: Koncierge guesses nothing from it. Without the key it warns, since the protection that
// keeps Koncierge from taking its own rights away cannot know which principal to keep. It never
// changes the outcome of the check, but for a certificate that has ended: the line is then failed (and
// false is given), since the certificate it has just read is the one the cluster will refuse.
func checkPrincipal(c config.Cluster, w io.Writer) bool {
	if !c.ByCertificate() {
		return true
	}
	subject, err := kafkaclient.ClientCertSubject(c.TLS)
	switch {
	case err != nil:
		subject = "unreadable: " + err.Error()
	case subject == "":
		subject = "none"
	}
	if c.Principal == "" {
		fmt.Fprintf(w, "  warn    %-22s no principal key: set principal in the cluster, as the ACLs write the name Kafka gives the certificate (subject read here: %s)\n", "principal", subject)
		return true
	}
	if e, ok := clientCertEnd(c.TLS); ok && !e.NotAfter.After(checkNow()) {
		_, words := certEnd(e, checkNow(), 0)
		fmt.Fprintf(w, "  %-7s %-22s principal %s; subject of the certificate, as Go reads it: %s; %s\n", kafkaclient.CheckFailed, "principal", c.Principal, subject, words)
		return false
	}
	fmt.Fprintf(w, "  ok      %-22s principal %s; subject of the certificate, as Go reads it: %s\n", "principal", c.Principal, subject)
	return true
}

// clientCertEnd is the end of the client certificate of the cluster: the one of its files that ends first.
func clientCertEnd(t config.TLS) (kafkaclient.CertExpiry, bool) {
	file, password := t.CertFile, ""
	if file == "" {
		file, password = t.KeystoreFile, t.KeystorePassword
	}
	es, err := kafkaclient.FileExpiry(file, password)
	if err != nil || len(es) == 0 {
		return kafkaclient.CertExpiry{}, false
	}
	return es[0], true
}
