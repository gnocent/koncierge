package config

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
)

// Weakening is a change of the settings that takes a guard away, or that points a secret somewhere
// else: valid, but not saved without an explicit confirmation. It names things (a rule, an account, a
// cluster, a field), never a value of the configuration.
type Weakening struct {
	// Kind is one of the Weak* constants.
	Kind    string `json:"kind"`
	Section string `json:"section"`
	// Detail is the name of the rule, of the account or group, of the cluster and family, or the path
	// of the address.
	Detail string `json:"detail"`
	// NeedsPassword says that the write is taken only with the current password of whoever saves
	// (current_password) on top of the confirmation: the change can send a secret somewhere else.
	NeedsPassword bool `json:"needs_password,omitempty"`
	// Unconfirmed is set by the api on the answer 409 confirm_weaker, on the entries that the request did not
	// confirm (they were not in its `confirmed` list: the person never saw them).
	Unconfirmed bool `json:"unconfirmed,omitempty"`
}

// Same says whether two entries are the same weakening: the kind, the section and the detail, which is what
// a confirmation names.
func (w Weakening) Same(o Weakening) bool {
	return w.Kind == o.Kind && w.Section == o.Section && w.Detail == o.Detail
}

// The kinds of Weakening.
const (
	// Any change of the masking is one: a rule that is added can win over a rule with a pattern, and
	// the order of the rules breaks ties, so what looks like a hardening can unmask a field.
	WeakMaskingRuleAdded      = "masking_rule_added"
	WeakMaskingRuleRemoved    = "masking_rule_removed"
	WeakMaskingRuleNarrowed   = "masking_rule_narrowed" // a topic or a field less, or another method
	WeakMaskingRuleChanged    = "masking_rule_changed"  // anything else about a rule (a topic more, the category)
	WeakMaskingOrderChanged   = "masking_order_changed"
	WeakMaskingExemptAdded    = "masking_exempt_added"
	WeakMaskingExemptRemoved  = "masking_exempt_removed"
	WeakMaskingKeyChanged     = "masking_hash_key_changed"
	WeakApprovalFamilyRemoved = "approval_family_removed"
	// Where a secret can be sent (they ask for the current password): in a section that names the file
	// of a secret, an address that is new or changed, a transport that is weaker, a pair (key, file)
	// that is new or moved.
	WeakAddressNew        = "address_new_with_secret"
	WeakAddressWithSecret = "address_changed_with_secret"
	WeakTransport         = "transport_weakened_with_secret"
	WeakSecretFileNew     = "secret_file_new"
	WeakSecretFileMoved   = "secret_file_moved"
	// A cluster that carried an approval is gone: it would be made again without it.
	WeakClusterGuardRemoved = "cluster_guard_removed"
	// The writes on a Kafka cluster are opened (actions.enabled, actions.produce, actions.security), on a
	// cluster that was closed or that is new: confirmation only.
	WeakActionsEnabled  = "actions_enabled_opened"
	WeakActionsProduce  = "actions_produce_opened"
	WeakActionsSecurity = "actions_security_opened"
	// The directory is reached without TLS, or without the check of its certificate, where it was
	// not: passwords of the people would travel in clear, or to anyone who answers.
	// A detail (retention.aggregates, retention.topology) is kept longer than 15 days, new or raised: not a guard
	// taken away, a cost taken on (the disk), told and confirmed.
	WeakRetentionExtended  = "retention_extended"
	WeakLDAPPlain          = "ldap_without_tls"
	WeakLDAPUnverifiedCert = "ldap_certificate_unchecked"
)

// addressNames are the keys of the configuration that hold where something is reached: a string, a
// list of strings, or a map whose values are addresses (metrics.brokers, hosts.names).
var addressNames = []string{"url", "urls", "addr", "bootstrap", "addresses", "brokers", "names"}

// transportNames are the keys that say how an address is reached; tls.enabled is the one named by its
// parent as well (see transportOf).
var transportNames = []string{"scheme", "skip_hostname_verify", "insecure_skip_verify"}

// publicFiles are the files that no secret is in: the others (passwords, tokens, keys) are.
var publicFiles = []string{"ca_file", "cert_file", "truststore_file"}

// Weakenings compares two documents of settings, the current one and the one to save, and lists
// what the second takes away from the first:
//   - any change of the masking section (maskingChanges): a rule added, gone, narrower or changed, the
//     rules in another order, an account or a group added to or taken from masking.exempt, another key
//     file of the method hash. Only a masking that reads the same passes;
//   - a family that a cluster no longer sends to approval (actions.approval);
//   - a cluster that opens the writes on Kafka (actions.enabled, actions.produce, actions.security went
//     from false or absent to true), a new cluster that comes with one of them open included;
//   - a directory (auth.ldap) that is now reached over plain ldap:// without start_tls, or with
//     insecure_skip_verify, and was not before;
//   - a cluster that carried an approval and is gone (it would be made again without it);
//   - where a secret can be sent, in a section that names the file of a secret: an address (url, urls,
//     addr, bootstrap, addresses, metrics.brokers, hosts.names) that is new or changed, a transport that
//     is weaker (scheme, tls.enabled, skip_hostname_verify, insecure_skip_verify), and in every section
//     a pair (key, file of a secret) that is new or moved. server.secrets_dir holds the files where they
//     can be, not where they are sent: a session that is stolen must not be able to point a secret at
//     an address of its own, or at the file of another secret.
func Weakenings(prev, next string) ([]Weakening, error) {
	a, err := decodeConfig(prev)
	if err != nil {
		return nil, err
	}
	b, err := decodeConfig(next)
	if err != nil {
		return nil, err
	}
	return weakeningsOf(a, b), nil
}

// AddClusterWeakenings lists what saving the cluster c into the document prev would weaken: the
// document with c added (or replacing the cluster of the same id), compared with prev. The assistant
// "Add a cluster" asks it to know whether its check may send a secret where the settings do not.
func AddClusterWeakenings(prev string, c Cluster) ([]Weakening, error) {
	a, err := decodeConfig(prev)
	if err != nil {
		return nil, err
	}
	b := *a
	b.Clusters = slices.DeleteFunc(slices.Clone(a.Clusters), func(o Cluster) bool { return o.ID == c.ID })
	b.Clusters = append(b.Clusters, c)
	return weakeningsOf(a, &b), nil
}

// weakeningsOf is Weakenings on two documents that were read.
func weakeningsOf(a, b *Config) []Weakening {
	var out []Weakening
	add := func(kind, section, detail string) {
		out = append(out, Weakening{Kind: kind, Section: section, Detail: detail})
	}

	for _, w := range maskingChanges(a.Masking, b.Masking) {
		add(w.Kind, "masking", w.Detail)
	}

	if pa, pb := a.Auth.LDAP, b.Auth.LDAP; plainDirectory(pb) && !plainDirectory(pa) {
		add(WeakLDAPPlain, "auth.ldap", "auth.ldap.url")
	}
	if b.Auth.LDAP.InsecureSkipVerify && !a.Auth.LDAP.InsecureSkipVerify {
		add(WeakLDAPUnverifiedCert, "auth.ldap", "auth.ldap.insecure_skip_verify")
	}

	now := map[string][]string{}
	for _, c := range b.Clusters {
		now[c.ID] = c.Actions.Approval
	}
	for _, old := range a.Clusters {
		next, ok := now[old.ID]
		if !ok {
			continue
		}
		for _, f := range old.Actions.Approval {
			if !slices.Contains(next, f) && !slices.Contains(next, "all") {
				add(WeakApprovalFamilyRemoved, "clusters", old.ID+": "+f)
			}
		}
	}

	opened := map[string]Actions{}
	for _, old := range a.Clusters {
		opened[old.ID] = old.Actions
	}
	for _, c := range b.Clusters {
		was := opened[c.ID] // a cluster that is new was closed
		if c.Actions.Enabled && !was.Enabled {
			add(WeakActionsEnabled, "clusters", c.ID)
		}
		if c.Actions.Produce && !was.Produce {
			add(WeakActionsProduce, "clusters", c.ID)
		}
		if c.Actions.Security && !was.Security {
			add(WeakActionsSecurity, "clusters", c.ID)
		}
	}

	for _, detail := range retentionExtended(a, b) {
		add(WeakRetentionExtended, "clusters", detail)
	}

	for _, old := range a.Clusters {
		if len(old.Actions.Approval) > 0 && !slices.ContainsFunc(b.Clusters, func(c Cluster) bool { return c.ID == old.ID }) {
			add(WeakClusterGuardRemoved, "clusters", old.ID)
		}
	}

	for _, key := range SettingsKeys {
		before, after := secretFiles(a, key), secretFiles(b, key)
		if len(after) > 0 {
			out = append(out, sendsSecret(a, b, key)...)
		}
		for _, k := range slices.Sorted(maps.Keys(after)) {
			if was, ok := before[k]; !ok {
				out = append(out, Weakening{Kind: WeakSecretFileNew, Section: key, Detail: k, NeedsPassword: true})
			} else if was != after[k] {
				out = append(out, Weakening{Kind: WeakSecretFileMoved, Section: key, Detail: k, NeedsPassword: true})
			}
		}
	}
	return out
}

// plainDirectory says whether a directory is reached without TLS: ldap:// and no start_tls. An empty
// directory is not one.
func plainDirectory(l LDAP) bool {
	return strings.HasPrefix(l.URL, "ldap://") && !l.StartTLS
}

// lostAny says whether something of old is not in now.
func lostAny(old, now []string) bool {
	for _, s := range old {
		if !slices.Contains(now, s) {
			return true
		}
	}
	return false
}

// publicFile says whether the field of a path names a file that holds no secret (the end of the
// path, or a segment of it for the files of a map).
func publicFile(path string) bool {
	for _, seg := range strings.Split(path, ".") {
		if i := strings.Index(seg, "["); i >= 0 {
			seg = seg[:i]
		}
		if slices.Contains(publicFiles, seg) {
			return true
		}
	}
	return false
}

// secretFiles lists the pairs (key, path) of a section that name the file of a secret, by the name of
// the key (clusters[b].sasl.password_file).
func secretFiles(c *Config, key string) map[string]string {
	out := map[string]string{}
	for _, f := range c.findings(key) {
		if f.file && !publicFile(f.path) {
			out[f.key] = f.value
		}
	}
	return out
}

// sendsSecret compares the addresses and the transports of a section that names the file of a secret.
func sendsSecret(a, b *Config, key string) []Weakening {
	var out []Weakening
	was, now := walkEndpoints(a, key), walkEndpoints(b, key)
	for _, p := range slices.Sorted(maps.Keys(now.addresses)) {
		kind := ""
		switch old, ok := was.addresses[p]; {
		case !ok:
			kind = WeakAddressNew
		case !subset(now.addresses[p], old):
			kind = WeakAddressWithSecret
		}
		if kind != "" {
			out = append(out, Weakening{Kind: kind, Section: key, Detail: p, NeedsPassword: true})
		}
	}
	for _, p := range slices.Sorted(maps.Keys(now.secure)) {
		if now.secure[p] || key == ldapKey { // the directory has its own kinds (WeakLDAP...)
			continue
		}
		old, ok := was.secure[p]
		if !ok {
			old = transportDefault(p)
		}
		if old {
			out = append(out, Weakening{Kind: WeakTransport, Section: key, Detail: p, NeedsPassword: true})
		}
	}
	return out
}

// subset says whether everything of list is in of.
func subset(list, of []string) bool {
	for _, s := range list {
		if !slices.Contains(of, s) {
			return false
		}
	}
	return true
}

// transportDefault says whether a transport setting that a document does not have is the safe one: the
// check of the name is on by default, and so is nothing else.
func transportDefault(path string) bool {
	return strings.HasSuffix(path, "skip_hostname_verify") || strings.HasSuffix(path, "insecure_skip_verify")
}

// endpoints are where a section reaches something and how: the addresses by the path of their field
// (a list holds all of its values, a map has one path for each key), and whether each transport
// setting is the secure one.
type endpoints struct {
	addresses map[string][]string
	secure    map[string]bool
}

func walkEndpoints(c *Config, key string) endpoints {
	e := endpoints{addresses: map[string][]string{}, secure: map[string]bool{}}
	for _, s := range c.sectionValues() {
		if s.key == key {
			e.walk(s.v, key)
		}
	}
	return e
}

func (e endpoints) walk(v reflect.Value, key string) {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			e.walk(v.Elem(), key)
		}
	case reflect.Slice:
		for i := 0; i < v.Len(); i++ {
			e.walk(v.Index(i), key+"["+label(v.Index(i), i)+"]")
		}
	case reflect.Map:
		for _, k := range sortedKeys(v) {
			e.walk(v.MapIndex(k), key+"."+k.String())
		}
	case reflect.Struct:
		t := v.Type()
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			if !f.IsExported() {
				continue
			}
			name, opts, _ := strings.Cut(f.Tag.Get("yaml"), ",")
			if name == "-" {
				continue
			}
			fv := v.Field(i)
			if strings.Contains(opts, "inline") {
				e.walk(fv, key)
				continue
			}
			at := key + "." + name
			switch {
			case slices.Contains(addressNames, name) && fv.Kind() == reflect.String:
				if fv.String() != "" {
					e.addresses[at] = []string{fv.String()}
				}
			case slices.Contains(addressNames, name) && fv.Kind() == reflect.Slice && fv.Type().Elem().Kind() == reflect.String:
				for j := 0; j < fv.Len(); j++ {
					e.addresses[at] = append(e.addresses[at], fv.Index(j).String())
				}
			case slices.Contains(addressNames, name) && fv.Kind() == reflect.Map && fv.Type().Elem().Kind() == reflect.String:
				for _, k := range sortedKeys(fv) {
					e.addresses[at+"."+fmt.Sprint(k.Interface())] = []string{fv.MapIndex(k).String()}
				}
			case name == "scheme" && fv.Kind() == reflect.String:
				e.secure[at] = fv.String() == "https"
			case name == "enabled" && fv.Kind() == reflect.Bool && strings.HasSuffix(key, ".tls"):
				e.secure[at] = fv.Bool()
			case slices.Contains(transportNames, name) && fv.Kind() == reflect.Bool:
				e.secure[at] = !fv.Bool()
			default:
				e.walk(fv, at)
			}
		}
	}
}

// maskingChanges lists every difference between two maskings, each with its kind, by names.
func maskingChanges(a, b Masking) []Weakening {
	var out []Weakening
	add := func(kind, detail string) {
		out = append(out, Weakening{Kind: kind, Section: "masking", Detail: detail})
	}
	was, now := map[string]MaskRule{}, map[string]MaskRule{}
	for _, r := range a.Rules {
		was[r.Name] = r
	}
	for _, r := range b.Rules {
		now[r.Name] = r
	}
	var before, after []string // the names that both have, in the order each has them
	for _, old := range a.Rules {
		cur, ok := now[old.Name]
		switch {
		case !ok:
			add(WeakMaskingRuleRemoved, old.Name)
			continue
		case lostAny(old.Topics, cur.Topics) || lostAny(old.Fields, cur.Fields) || old.Method != cur.Method:
			add(WeakMaskingRuleNarrowed, old.Name)
		case !slices.Equal(old.Topics, cur.Topics) || !slices.Equal(old.Fields, cur.Fields) || old.Category != cur.Category:
			add(WeakMaskingRuleChanged, old.Name)
		}
		before = append(before, old.Name)
	}
	for _, r := range b.Rules {
		if _, ok := was[r.Name]; ok {
			after = append(after, r.Name)
		} else {
			add(WeakMaskingRuleAdded, r.Name)
		}
	}
	if !slices.Equal(before, after) {
		add(WeakMaskingOrderChanged, "rules")
	}
	exempt := func(kind, who string, old, cur []string) {
		for _, x := range cur {
			if !slices.Contains(old, x) {
				add(kind, who+" "+x)
			}
		}
	}
	exempt(WeakMaskingExemptAdded, "group", a.Exempt.Groups, b.Exempt.Groups)
	exempt(WeakMaskingExemptAdded, "user", a.Exempt.Users, b.Exempt.Users)
	exempt(WeakMaskingExemptRemoved, "group", b.Exempt.Groups, a.Exempt.Groups)
	exempt(WeakMaskingExemptRemoved, "user", b.Exempt.Users, a.Exempt.Users)
	if a.HashKeyFile != b.HashKeyFile {
		add(WeakMaskingKeyChanged, "masking.hash_key_file")
	}
	return out
}
