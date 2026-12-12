package config

import (
	"strings"
	"testing"
)

func weak(t *testing.T, prev, next string) string {
	t.Helper()
	got, err := Weakenings(prev, next)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, w := range got {
		out = append(out, w.Kind+":"+w.Section+":"+w.Detail)
	}
	return strings.Join(out, " | ")
}

// What takes a guard away is found in the text, by names: nothing of a value is in the answer.
func TestWeakenings(t *testing.T) {
	const mask = "masking:\n  rules:\n    - {name: a, topics: [x, y], fields: [value.p], method: all}\n  exempt: {users: [u1]}\n"
	const cl = "clusters:\n  - {id: c1, sim: small, actions: {enabled: true, approval: [destructive, topics]}}\n" +
		"  - {id: c2, bootstrap: ['h:9092'], sasl: {mechanism: PLAIN, username: u, password_file: /s/p}, tls: {ca_file: /s/ca}}\n"
	for name, tc := range map[string]struct{ prev, next, want string }{
		"nothing":          {mask + cl, mask + cl, ""},
		"nothing at all":   {"", "", ""},
		"a rule goes":      {mask, "masking:\n  exempt: {users: [u1]}\n", "masking_rule_removed:masking:a"},
		"a topic goes":     {mask, strings.Replace(mask, "[x, y]", "[x]", 1), "masking_rule_narrowed:masking:a"},
		"a field goes":     {mask, strings.Replace(mask, "[value.p]", "[value.q]", 1), "masking_rule_narrowed:masking:a"},
		"a method changes": {mask, strings.Replace(mask, "all}", "hash}", 1), "masking_rule_narrowed:masking:a"},
		// A rule that grows is a change of the masking all the same (27-R1): any change of the
		// section is confirmed, and its kind goes to the audit.
		"a topic is added":  {mask, strings.Replace(mask, "[x, y]", "[x, y, z]", 1), "masking_rule_changed:masking:a"},
		"an exemption":      {mask, strings.Replace(mask, "[u1]", "[u1, u2]", 1), "masking_exempt_added:masking:user u2"},
		"a group":           {mask, strings.Replace(mask, "{users: [u1]}", "{users: [u1], groups: [g]}", 1), "masking_exempt_added:masking:group g"},
		"an exemption goes": {mask, strings.Replace(mask, "[u1]", "[]", 1), "masking_exempt_removed:masking:user u1"},
		"a family goes":     {cl, strings.Replace(cl, "[destructive, topics]", "[topics]", 1), "approval_family_removed:clusters:c1: destructive"},
		"all covers":        {cl, strings.Replace(cl, "[destructive, topics]", "[all]", 1), ""},
		"all goes":          {strings.Replace(cl, "[destructive, topics]", "[all]", 1), cl, "approval_family_removed:clusters:c1: all"},
		// A cluster that carried a guard cannot go and come back without it (27-R2).
		"a cluster goes":      {cl, "clusters:\n  - {id: c2, bootstrap: ['h:9092'], sasl: {mechanism: PLAIN, username: u, password_file: /s/p}, tls: {ca_file: /s/ca}}\n", "cluster_guard_removed:clusters:c1"},
		"a bare cluster goes": {cl, "clusters:\n  - {id: c1, sim: small, actions: {enabled: true, approval: [destructive, topics]}}\n", ""},
		"an address moves":    {cl, strings.Replace(cl, "h:9092", "evil:9092", 1), "address_changed_with_secret:clusters:clusters[c2].bootstrap"},
		"a second address":    {cl, strings.Replace(cl, "['h:9092']", "['h:9092', 'z:1']", 1), "address_changed_with_secret:clusters:clusters[c2].bootstrap"},
		// A new address in a section that names a secret is where the secret can be sent (27-R2).
		"a new cluster":      {cl, cl + "  - {id: c3, bootstrap: ['n:1'], sasl: {mechanism: PLAIN, username: u, password_file: /s/p}}\n", "address_new_with_secret:clusters:clusters[c3].bootstrap | secret_file_new:clusters:clusters[c3].sasl.password_file"},
		"no secret there":    {"clusters:\n  - {id: c, bootstrap: ['h:1'], tls: {ca_file: /s/ca}}\n", "clusters:\n  - {id: c, bootstrap: ['h:2'], tls: {ca_file: /s/ca}}\n", ""},
		"the url of a hook":  {"export:\n  otlp: {url: 'http://a', header_files: {A: /s/h}}\n", "export:\n  otlp: {url: 'http://b', header_files: {A: /s/h}}\n", "address_changed_with_secret:export:export.otlp.url"},
		"a plain hook":       {"teams:\n  - {name: t, topics: [x], webhook: {url: 'http://a'}}\n", "teams:\n  - {name: t, topics: [x], webhook: {url: 'http://b'}}\n", ""},
		"the section of one": {cl + "export:\n  otlp: {url: 'http://a'}\n", cl + "export:\n  otlp: {url: 'http://b'}\n", ""},
	} {
		if got := weak(t, tc.prev, tc.next); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
	if _, err := Weakenings("clusters: [", ""); err == nil {
		t.Error("a text that does not read")
	}
}

// 27-R3: opening the writes on a Kafka cluster is a weakening, of the three doors (actions.enabled,
// actions.produce, actions.security), for a cluster that exists and for one that is new; closing one is not.
func TestOpeningTheActionsOfAClusterIsAWeakening(t *testing.T) {
	cl := func(actions string) string { return "clusters:\n  - {id: c, sim: small" + actions + "}\n" }
	other := "  - {id: d, sim: small}\n"
	for name, tc := range map[string]struct{ prev, next, want string }{
		"enabled, was absent":       {cl(""), cl(", actions: {enabled: true}"), "actions_enabled_opened:clusters:c"},
		"enabled, was false":        {cl(", actions: {enabled: false}"), cl(", actions: {enabled: true}"), "actions_enabled_opened:clusters:c"},
		"produce, was absent":       {cl(", actions: {enabled: true}"), cl(", actions: {enabled: true, produce: true}"), "actions_produce_opened:clusters:c"},
		"security, was false":       {cl(", actions: {enabled: true, security: false}"), cl(", actions: {enabled: true, security: true}"), "actions_security_opened:clusters:c"},
		"all three":                 {cl(""), cl(", actions: {enabled: true, produce: true, security: true}"), "actions_enabled_opened:clusters:c | actions_produce_opened:clusters:c | actions_security_opened:clusters:c"},
		"a new cluster, closed":     {cl(""), cl("") + other, ""},
		"a new cluster, open":       {cl(""), cl("") + "  - {id: d, sim: small, actions: {enabled: true, produce: true}}\n", "actions_enabled_opened:clusters:d | actions_produce_opened:clusters:d"},
		"the first version, open":   {"", cl(", actions: {enabled: true}"), "actions_enabled_opened:clusters:c"},
		"already open":              {cl(", actions: {enabled: true, produce: true, security: true}"), cl(", actions: {enabled: true, produce: true, security: true, approval: [all]}"), ""},
		"closing":                   {cl(", actions: {enabled: true, produce: true, security: true}"), cl(", actions: {enabled: true}"), ""},
		"closing all":               {cl(", actions: {enabled: true, produce: true}"), cl(""), ""},
		"one of two":                {cl(", actions: {enabled: true}") + "  - {id: d, sim: small}\n", cl(", actions: {enabled: true}") + "  - {id: d, sim: small, actions: {security: true}}\n", "actions_security_opened:clusters:d"},
		"approval and open at once": {cl(", actions: {enabled: true, approval: [all]}"), cl(", actions: {enabled: true, produce: true}"), "approval_family_removed:clusters:c: all | actions_produce_opened:clusters:c"},
	} {
		if got := weak(t, tc.prev, tc.next); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
	// Confirmation only: none of the three asks for the current password.
	got, err := Weakenings(cl(""), cl(", actions: {enabled: true, produce: true, security: true}"))
	if err != nil || len(got) != 3 {
		t.Fatalf("%v %+v", err, got)
	}
	for _, w := range got {
		if w.NeedsPassword {
			t.Errorf("%s asks for the password", w.Kind)
		}
	}
}

// Any change of the masking is confirmed, with a kind of its own (27-R1): a rule that is added and
// wins over a pattern unmasks a field for everybody as surely as a rule that goes.
func TestEveryChangeOfTheMaskingIsAWeakening(t *testing.T) {
	const base = "masking:\n  rules:\n    - {name: pci, topics: ['pay*'], fields: [value.card], method: all}\n    - {name: pii, topics: ['*'], fields: [value.mail], method: email}\n"
	const key = "  hash_key_file: /s/k\n"
	for name, tc := range map[string]struct{ prev, next, want string }{
		"unchanged":            {base, base, ""},
		"only a comment":       {base, "# why\n" + base, ""},
		"a rule that unmasks":  {base, base + "    - {name: open, topics: [payments], fields: [value.card], method: none}\n", "masking_rule_added:masking:open"},
		"a first rule":         {"", "masking:\n  rules:\n    - {name: n, topics: [t], fields: [key], method: all}\n", "masking_rule_added:masking:n"},
		"rules reordered":      {base, "masking:\n  rules:\n    - {name: pii, topics: ['*'], fields: [value.mail], method: email}\n    - {name: pci, topics: ['pay*'], fields: [value.card], method: all}\n", "masking_order_changed:masking:rules"},
		"a rule slips between": {base, strings.Replace(base, "    - {name: pii", "    - {name: mid, topics: [x], fields: [key], method: all}\n    - {name: pii", 1), "masking_rule_added:masking:mid"},
		"a method changes":     {base, strings.Replace(base, "method: email", "method: hash", 1), "masking_rule_narrowed:masking:pii"},
		"a category changes":   {base, strings.Replace(base, "method: all}", "method: all, category: pci}", 1), "masking_rule_changed:masking:pci"},
		"an exemption added":   {base, base + "  exempt: {groups: [g]}\n", "masking_exempt_added:masking:group g"},
		"an exemption goes":    {base + "  exempt: {groups: [g]}\n", base, "masking_exempt_removed:masking:group g"},
		"a key appears":        {base, base + key, "masking_hash_key_changed:masking:masking.hash_key_file"},
		"a key moves":          {base + key, base + "  hash_key_file: /s/other\n", "masking_hash_key_changed:masking:masking.hash_key_file"},
	} {
		got := weak(t, tc.prev, tc.next)
		if name == "a key appears" || name == "a key moves" { // a file of a secret that is new or moved is another kind, kept apart
			got, _, _ = strings.Cut(got, " | ")
		}
		if got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

// 27-R2: where a secret can be sent. A session that is stolen adds a cluster at an address of its own
// with the file of the password of the directory: at the next start the secret leaves. In a section that
// names the file of a secret, a new or changed address, a weaker transport and a pair (key, file) that is
// new or moved are weakenings that ask for the current password.
func TestWhereASecretCanBeSentIsAWeakeningThatAsksForThePassword(t *testing.T) {
	const pw = "password_file: /s/p"
	cl := func(extra string) string {
		return "clusters:\n  - {id: c, bootstrap: ['h:9092'], sasl: {mechanism: PLAIN, username: u, " + pw + "}" + extra + "}\n"
	}
	for name, tc := range map[string]struct{ prev, next, want string }{
		"nothing":                    {cl(""), cl(""), ""},
		"the attack":                 {cl(""), cl("") + "  - {id: evil, bootstrap: ['attacker:9092'], sasl: {mechanism: PLAIN, username: u, password_file: /s/ldap.pw}}\n", "address_new_with_secret:clusters:clusters[evil].bootstrap | secret_file_new:clusters:clusters[evil].sasl.password_file"},
		"an address is only dropped": {"clusters:\n  - {id: c, bootstrap: ['h:9092', 'g:9092'], sasl: {mechanism: PLAIN, " + pw + "}}\n", cl(""), ""},
		"a broker agent":             {cl(", metrics: {source: prometheus, port: 1, password_file: /s/p, brokers: {1: 'a:1'}}"), cl(", metrics: {source: prometheus, port: 1, password_file: /s/p, brokers: {1: 'evil:1'}}"), "address_changed_with_secret:clusters:clusters[c].metrics.brokers.1"},
		"a host agent":               {cl(", hosts: {password_file: /s/p, names: {h1: 'a:1'}}"), cl(", hosts: {password_file: /s/p, names: {h1: 'a:1', h2: 'b:2'}}"), "address_new_with_secret:clusters:clusters[c].hosts.names.h2"},
		"the secret file moves":      {cl(""), strings.Replace(cl(""), "/s/p", "/s/ldap.pw", 1), "secret_file_moved:clusters:clusters[c].sasl.password_file"},
		"a public file moves":        {cl(", tls: {ca_file: /s/a}"), cl(", tls: {ca_file: /s/b}"), ""},
		"a file is taken away":       {cl(""), "clusters:\n  - {id: c, bootstrap: ['h:9092']}\n", ""},
		"https goes to http":         {cl(", metrics: {source: prometheus, port: 1, scheme: https, password_file: /s/p}"), cl(", metrics: {source: prometheus, port: 1, scheme: http, password_file: /s/p}"), "transport_weakened_with_secret:clusters:clusters[c].metrics.scheme"},
		"http stays http":            {cl(", metrics: {source: prometheus, port: 1, password_file: /s/p}"), cl(", metrics: {source: prometheus, port: 1, scheme: http, password_file: /s/p}"), ""},
		"http goes to https":         {cl(", metrics: {source: prometheus, port: 1, password_file: /s/p}"), cl(", metrics: {source: prometheus, port: 1, scheme: https, password_file: /s/p}"), ""},
		"tls is switched off":        {cl(", tls: {enabled: true}"), cl(", tls: {enabled: false}"), "transport_weakened_with_secret:clusters:clusters[c].tls.enabled"},
		"the host name is not read":  {cl(", tls: {enabled: true}"), cl(", tls: {enabled: true, skip_hostname_verify: true}"), "transport_weakened_with_secret:clusters:clusters[c].tls.skip_hostname_verify"},
		"a registry skips the name":  {cl(", schema_registry: {urls: ['https://r:1'], password_file: /s/p}"), cl(", schema_registry: {urls: ['https://r:1'], password_file: /s/p, tls: {skip_hostname_verify: true}}"), "transport_weakened_with_secret:clusters:clusters[c].schema_registry.tls.skip_hostname_verify"},
		"the directory skips":        {"auth:\n  ldap: {url: 'ldaps://l', bind_dn: x, bind_password_file: /s/l}\n", "auth:\n  ldap: {url: 'ldaps://l', bind_dn: x, bind_password_file: /s/l, insecure_skip_verify: true}\n", "ldap_certificate_unchecked:auth.ldap:auth.ldap.insecure_skip_verify"},
		"a section with no secret":   {"clusters:\n  - {id: c, bootstrap: ['h:1']}\n", "clusters:\n  - {id: c, bootstrap: ['h:1']}\n  - {id: d, bootstrap: ['evil:1']}\n", ""},
	} {
		if got := weak(t, tc.prev, tc.next); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
	// The ones that send a secret ask for the password; the others do not.
	got, err := Weakenings(cl(""), cl("")+"  - {id: e, bootstrap: ['x:1'], sasl: {mechanism: PLAIN, password_file: /s/q}}\n")
	if err != nil || len(got) != 2 || !got[0].NeedsPassword || !got[1].NeedsPassword {
		t.Errorf("%+v %v", got, err)
	}
	got, _ = Weakenings(cl(""), "clusters:\n  - {id: c, bootstrap: ['h:9092'], sasl: {mechanism: PLAIN, username: u, password_file: /s/p}, actions: {approval: [all]}}\n")
	if len(got) != 0 {
		t.Errorf("%+v", got)
	}
	got, _ = Weakenings("clusters:\n  - {id: c, sim: small, actions: {approval: [all]}}\n", "")
	if len(got) != 1 || got[0].Kind != WeakClusterGuardRemoved || got[0].NeedsPassword {
		t.Errorf("a guard that goes with its cluster: %+v", got)
	}
}
