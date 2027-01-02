package sim

import (
	"context"
	"strings"
	"testing"

	"koncierge/internal/clock"
	"koncierge/internal/security"
)

func TestCertificatesNameTheAccountsByTheirCertificate(t *testing.T) {
	ctx := context.Background()
	for _, name := range []string{"certificates", VideoAms1} {
		c, err := New(name, clock.NewManual(t0))
		if err != nil {
			t.Fatal(err)
		}
		if users, err := c.SCRAMUsers(ctx); err != nil || len(users) != 0 {
			t.Errorf("%s: %d SCRAM accounts, %v", name, len(users), err)
		}
		acls, err := c.ACLs(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var certs, short int
		spaced, plain := false, false
		for _, a := range acls {
			switch {
			case a.Principal == security.WildcardPrincipal:
			case strings.HasPrefix(a.Principal, "User:CN="):
				certs++
				spaced = spaced || a.Principal == "User:CN=facturation, OU=Paiement, O=Exemple"
				plain = plain || a.Principal == "User:CN=facturation,OU=Paiement,O=Exemple"
			default:
				short++
			}
		}
		if certs < 10 || short == 0 || !spaced || plain {
			t.Errorf("%s: %d certificate names, %d short names, spaced=%v, unspaced=%v", name, certs, short, spaced, plain)
		}
		quotas, _ := c.Quotas(ctx)
		for _, q := range quotas {
			for _, e := range q.Entity {
				if e.Type == security.QuotaUser && e.Name != "" && !strings.HasPrefix(e.Name, "CN=") && e.Name != "contractor" {
					t.Errorf("%s: the quota of %q does not follow the account", name, e.Name)
				}
			}
		}
	}
}

func TestCertificatesGiveTheBrokersTheirListeners(t *testing.T) {
	c, err := New("certificates", clock.NewManual(t0))
	if err != nil {
		t.Fatal(err)
	}
	topo, err := c.Topology(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range topo.Brokers {
		got := map[string]string{}
		for _, e := range b.Settings {
			got[e.Key] = e.Value
		}
		for key, want := range map[string]string{
			"listener.security.protocol.map":                        "PROD:SSL,PARTENAIRES:SSL,REPLICATION:PLAINTEXT",
			"inter.broker.listener.name":                            "REPLICATION",
			"ssl.client.auth":                                       "required",
			"listener.name.partenaires.ssl.principal.mapping.rules": "RULE:^CN=(.*?),.*$/$1/,DEFAULT",
		} {
			if got[key] != want {
				t.Errorf("broker %d: %s = %q, want %q", b.ID, key, got[key], want)
			}
		}
		if l := got["listeners"]; !strings.HasPrefix(l, "PROD://:") || !strings.Contains(l, ",PARTENAIRES://:") || !strings.Contains(l, ",REPLICATION://:") {
			t.Errorf("broker %d: listeners = %q", b.ID, l)
		}
		if l := got["advertised.listeners"]; strings.Count(l, "://") != 3 {
			t.Errorf("broker %d: advertised.listeners = %q", b.ID, l)
		}
	}
}

func TestCertificatesLeaveTheOtherPresetsAlone(t *testing.T) {
	ctx := context.Background()
	for _, name := range []string{"small", VideoPar1} {
		c, err := New(name, clock.NewManual(t0))
		if err != nil {
			t.Fatal(err)
		}
		if users, _ := c.SCRAMUsers(ctx); len(users) == 0 {
			t.Errorf("%s lost its SCRAM accounts", name)
		}
		topo, _ := c.Topology(ctx)
		for _, e := range topo.Brokers[0].Settings {
			if e.Key == "listeners" && strings.Contains(e.Value, "PROD") {
				t.Errorf("%s has the listeners of the certificates", name)
			}
		}
	}
}
