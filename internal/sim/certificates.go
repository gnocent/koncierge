package sim

import (
	"strconv"
	"strings"

	"koncierge/internal/security"
)

// The accounts of a cluster whose clients present a certificate (SecuritySpec.Certificates).
const (
	certOrg = "O=Exemple"
	// certSpaced is a name written with spaces after its commas: Kafka writes it without, so its ACLs never match.
	certSpaced = "CN=facturation, OU=Paiement, " + certOrg
	// certPartner is an account that only the listener with a rule for it can name: its name is short.
	certPartner = "partenaire-paiement"
)

// certName is the name of the certificate of an account: its CN is the account, its OU the team it stands for.
func certName(account string) string {
	ou := "Plateforme"
	switch {
	case strings.HasPrefix(account, "app-") || strings.HasPrefix(account, "feed-"):
		ou = "Applications"
	case strings.Contains(account, "-"):
		if first, _, _ := strings.Cut(account, "-"); first != "" {
			ou = strings.ToUpper(first[:1]) + first[1:]
		}
	}
	return "CN=" + account + ",OU=" + ou + "," + certOrg
}

// certifyAccess turns the accounts that seedAccess drew into accounts by certificate: their names become the name of
// their certificate, the SCRAM accounts go, and two accounts are added that the screen has to tell apart: a partner
// with a short name (which the rule of the listener PARTENAIRES gives, beside contractor), and a name written with spaces
// (which no listener gives).
func (c *Cluster) certifyAccess() {
	a := c.access
	keep := map[string]bool{"contractor": true} // the second partner with a short name
	rename := func(name string) string {
		if name == "" || keep[name] || strings.HasPrefix(name, "CN=") {
			return name
		}
		return certName(name)
	}
	for i := range a.acls {
		p := a.acls[i].Principal
		if p == security.WildcardPrincipal || !strings.HasPrefix(p, "User:") {
			continue
		}
		a.acls[i].Principal = security.Principal(rename(strings.TrimPrefix(p, "User:")))
	}
	for i := range a.quotas {
		for j := range a.quotas[i].Entity {
			if e := &a.quotas[i].Entity[j]; e.Type == security.QuotaUser {
				e.Name = rename(e.Name)
			}
		}
	}
	a.users = nil
	var topics []string
	for _, tp := range c.topics {
		if !tp.internal {
			topics = append(topics, tp.name)
		}
	}
	if len(topics) == 0 {
		return
	}
	first, last := topics[0], topics[len(topics)-1]
	for _, op := range []security.Operation{security.Read, security.Describe} {
		a.acls = append(a.acls, security.ACL{ResourceType: security.Topic, Pattern: security.Literal, Name: last, Principal: security.Principal(certPartner), Host: security.Wildcard, Operation: op, Permission: security.Allow})
	}
	for _, op := range []security.Operation{security.Write, security.Describe} {
		a.acls = append(a.acls, security.ACL{ResourceType: security.Topic, Pattern: security.Literal, Name: first, Principal: security.Principal(certSpaced), Host: security.Wildcard, Operation: op, Permission: security.Allow})
	}
}

// certificateListeners gives a broker the listeners of the certificates: PROD, for the applications of the company, and
// PARTENAIRES, for those of its partners, both in SSL with a certificate required, beside REPLICATION, which stays as it
// was. PARTENAIRES names the account by the CN of the certificate alone.
func certificateListeners(config map[string]string) {
	rewrite := func(key string, client func(entry string) []string) {
		var out []string
		for _, entry := range strings.Split(config[key], ",") {
			if strings.HasPrefix(entry, "CLIENT://") {
				out = append(out, client(entry)...)
				continue
			}
			out = append(out, entry)
		}
		config[key] = strings.Join(out, ",")
	}
	rewrite("listeners", func(e string) []string {
		return []string{"PROD://" + strings.TrimPrefix(e, "CLIENT://"), "PARTENAIRES://:" + shift(strings.TrimPrefix(e, "CLIENT://:"))}
	})
	rewrite("advertised.listeners", func(e string) []string {
		host, port, _ := strings.Cut(strings.TrimPrefix(e, "CLIENT://"), ":")
		return []string{"PROD://" + host + ":" + port, "PARTENAIRES://" + host + ":" + shift(port)}
	})
	config["listener.security.protocol.map"] = "PROD:SSL,PARTENAIRES:SSL,REPLICATION:PLAINTEXT"
	config["ssl.client.auth"] = "required"
	config["listener.name.partenaires.ssl.principal.mapping.rules"] = "RULE:^CN=(.*?),.*$/$1/,DEFAULT"
}

// shift is the port of PARTENAIRES: 20000 above the port of PROD.
func shift(port string) string {
	n := 0
	for _, r := range port {
		n = n*10 + int(r-'0')
	}
	return strconv.Itoa(n + 20000)
}
