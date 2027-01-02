package clusters

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"koncierge/internal/security"
	"koncierge/internal/source"
)

// Where an account comes from, and which name each listener gives it: a certificate is named by the rules of its listener
// (`ssl.principal.mapping.rules`), so an ACL on a name that no listener gives serves nothing. Everything here is computed
// from the settings that the brokers answered, on demand, and kept by the readings it rests on (namedCache): nothing is stored
// and nothing is guessed. A "no" is an accusation (it leads to removing ACLs), so each doubt is an "unknown".
//
// Nothing of it reaches the guards: protectKoncierge and principal never read a computed name (TestNamingTheComputedNameNeverReachesTheGuard).

// The origins of an account.
const (
	originPassword    = "password"    // a SCRAM account that the cluster lists
	originCertificate = "certificate" // named by the certificate of its client
	originUnknown     = "unknown"     // the rest: the reason is in `why`
)

// The reasons that an account is of unknown origin.
const (
	whyAnonymous    = "anonymous"       // the name of a client without identity
	whyScramUnread  = "scram_unread"    // the SCRAM accounts could not be read: a short name may be one of them
	whySaslAny      = "sasl_any"        // a SASL listener (PLAIN, OAUTHBEARER, GSSAPI, or delegation tokens) may give any name
	whyNoListener   = "no_listener"     // no listener can give this name
	whyNotProven    = "not_proven"      // Koncierge cannot tell
	whyNotRead      = "settings_unread" // the settings of some broker are not read
	neverSpaces     = "spaces"          // the name has spaces that Kafka does not write
	neverCase       = "case"            // it differs from what Kafka writes by letter case
	neverShort      = "short"           // a short name that no rule gives, nor a SCRAM account
	neverNoListener = "no_certificate"  // the name of a certificate, and no listener asks for one
	neverWritten    = "written"         // Kafka writes the name of that certificate another way
	neverRule       = "rule"            // the rules give the certificate of that name another name
	neverRefused    = "refused"         // the rules of the listeners that ask for a certificate give it no name: its connection is refused
	anonymousName   = "ANONYMOUS"
	defaultProtoMap = "PLAINTEXT:PLAINTEXT,SSL:SSL,SASL_PLAINTEXT:SASL_PLAINTEXT,SASL_SSL:SASL_SSL"
	// kafkaBuilder is the class that names the clients when the settings give no other: it applies the rules of names.
	kafkaBuilder = "org.apache.kafka.common.security.authenticator.DefaultKafkaPrincipalBuilder"
)

// listenerOut is a listener of the brokers, as the screen draws a column: Auth says how it names a client (certificate, sasl,
// none), Rules is the text of its rules (certificate), Why says why it is not read, and Differs that the brokers do not agree.
type listenerOut struct {
	Name  string `json:"name"`
	Auth  string `json:"auth"`
	Inter bool   `json:"inter"`
	State string `json:"state"`
	listenerWhy
	Rules   string `json:"rules,omitempty"`
	Differs bool   `json:"differs"`
	partly  bool   // unknown for the only reason that some broker is not read: the others tell its rules
}

// listenerWhy is what to know of a listener whose names are not all computed: in words, and as a code for a screen that says it in its
// own language. WhyN is the broker that is not read (lsnUnread) or the rule that is not computed (lsnRule), a pointer since a broker
// may be 0; for a class that is not Kafka's (lsnClass), Why is the setting and the class.
type listenerWhy struct {
	Why     string `json:"why,omitempty"`
	WhyCode string `json:"why_code,omitempty"`
	WhyN    *int   `json:"why_n,omitempty"`
}

const (
	lsnUnread    = "unread"    // the settings of a broker are not read
	lsnProtocol  = "protocol"  // the protocol of the listener is not read
	lsnClass     = "class"     // the setting gives the names to a class that is not Kafka's
	lsnRules     = "rules"     // the rules are not valid
	lsnRule      = "rule"      // one of the rules is not computed
	lsnAnonymous = "anonymous" // ssl.client.auth=requested: the listener is read, and takes a client without a certificate
	// Of the panel "try a certificate" alone.
	lsnStale    = "stale"    // no broker answered again: what the collection knows gives no name, and may be old
	lsnUnproven = "unproven" // nothing proves that a certificate gets the name, nor that none does
	lsnDisagree = "disagree" // the brokers do not make the same of it: ByBroker says what each one does
	lsnNoCert   = "no_cert"  // a broker asks for no certificate there
)

func unreadWhy(broker int32) listenerWhy {
	return listenerWhy{fmt.Sprintf("the settings of broker %d are not read", broker), lsnUnread, new(int(broker))}
}

// listenerGives is what a listener does with the name of an account. Rule is the position of the rule that gave the name, 0
// when the name comes whole (and Name is "" when the connection is refused).
type listenerGives struct {
	Listener string         `json:"listener"`
	Gives    security.Gives `json:"gives"`
	Rule     int            `json:"rule"`
	Name     string         `json:"name,omitempty"`
}

// accountNamed is the origin of an account. Names holds the listeners that ask for a certificate, for an account of that origin.
type accountNamed struct {
	Origin   string          `json:"origin"`
	Why      string          `json:"why,omitempty"`
	CN       string          `json:"cn,omitempty"`
	OU       string          `json:"ou,omitempty"`
	Never    bool            `json:"never"`
	NeverWhy string          `json:"never_why,omitempty"`
	Names    []listenerGives `json:"names,omitempty"`
}

// named is what the brokers and the accounts say together. Unread lists the brokers whose settings are not read.
type named struct {
	Listeners []listenerOut
	Unread    []int32
	rules     map[string][]rulesOf     // by listener, what each group of brokers reads of it
	Accounts  map[string]*accountNamed // by name, without "User:"
	Origins   map[string]int
	// Never counts, by origin, the names that no listener gives, and NeverACLs the ACLs that name them. Judged says, by origin, that
	// nothing kept the names from being judged: without it, no name counted means nothing.
	Never, NeverACLs map[string]int
	Judged           map[string]bool
}

// rulesOf is how the brokers that read a listener the same way name its clients; asks says that they ask for a certificate there.
type rulesOf struct {
	brokers []int32
	rules   security.NameRules
	asks    bool
}

// namedInput is what the names of the accounts are told apart by.
type namedInput struct {
	Names     []string // without "User:", sorted
	SCRAM     map[string]bool
	SCRAMRead bool
	ACLs      func(name string) int
	// Stale says that the topology, and so the settings of the brokers, may be older than the readings of the accounts: it proves nothing.
	Stale bool
}

// lsn is a listener of a broker, as its settings read it. What two brokers do not share is a variant.
type lsn struct {
	Name       string
	Proto      string // "" when not read
	Controller bool   // the listener of the controllers: no column, but its names carry ClusterAction
	Hidden     bool   // a listener of the controllers that this broker does not serve: its rules are not read
	Inter      bool
	Auth       string
	ClientAuth string
	Rules      string
	Mechanisms []string
	Tokens     bool   // delegation tokens are enabled: over SCRAM, one names its owner, whoever that is
	Custom     string // the setting that gives the naming of the clients to a class that is not Kafka's, with that class
}

func (l lsn) key() string { return strings.ToUpper(l.Name) }

var protocols = []string{"PLAINTEXT", "SSL", "SASL_PLAINTEXT", "SASL_SSL"}

func splitList(v string) []string {
	var out []string
	for _, s := range strings.Split(v, ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// callbackHandler is the setting of the class that checks the accounts of a mechanism, after the name of the mechanism.
const callbackHandler = ".sasl.server.callback.handler.class"

// namesClients says that the listeners are read from a setting, which a listener may override.
func namesClients(key string) bool {
	return slices.ContainsFunc([]string{"listeners", "listener.security.protocol.map", "inter.broker.listener.name", "security.inter.broker.protocol",
		"controller.listener.names", "ssl.client.auth", "ssl.principal.mapping.rules", "sasl.enabled.mechanisms", "principal.builder.class"},
		func(k string) bool { return key == k || strings.HasSuffix(key, "."+k) }) || strings.HasSuffix(key, callbackHandler)
}

// listenersOf reads the listeners of a broker from its settings; why says that they cannot be read.
func listenersOf(b source.Broker) (out []lsn, why string) {
	if b.ConfigErr != nil || len(b.Settings) == 0 { // a broker that does not answer keeps the settings of its last answer
		return nil, fmt.Sprintf("the settings of broker %d are not read", b.ID)
	}
	s, tokens := make(map[string]string, len(b.Settings)), false
	for _, e := range b.Settings {
		if e.Sensitive && namesClients(e.Key) {
			return nil, fmt.Sprintf("broker %d hides %s", b.ID, e.Key)
		}
		// The secret of the delegation tokens has no value: that it is set shows by where it comes from (measured on 3.9.2 and 4.4.0).
		tokens = tokens || (e.Key == "delegation.token.secret.key" || e.Key == "delegation.token.master.key") && e.Source != "" && e.Source != source.ConfigDefault
		s[e.Key] = e.Value
	}
	get := func(listener, key string) string {
		if v := strings.TrimSpace(s["listener.name."+strings.ToLower(listener)+"."+key]); v != "" {
			return v
		}
		return strings.TrimSpace(s[key])
	}
	protoMap := map[string]string{}
	for _, e := range splitList(cmp.Or(strings.TrimSpace(s["listener.security.protocol.map"]), defaultProtoMap)) {
		k, v, _ := strings.Cut(e, ":")
		protoMap[strings.ToUpper(strings.TrimSpace(k))] = strings.ToUpper(strings.TrimSpace(v))
	}
	protoOf := func(key string) string {
		p, mapped := protoMap[key]
		if !mapped {
			p = key
		}
		if slices.Contains(protocols, p) {
			return p
		}
		return "" // not read: what such a listener makes of a client is not known
	}
	inter := strings.ToUpper(cmp.Or(strings.TrimSpace(s["inter.broker.listener.name"]), strings.TrimSpace(s["security.inter.broker.protocol"]), "PLAINTEXT"))
	controllers := map[string]bool{}
	for _, n := range splitList(s["controller.listener.names"]) {
		controllers[strings.ToUpper(n)] = true
	}
	var names []string
	for _, e := range splitList(s["listeners"]) {
		if n, _, ok := strings.Cut(e, "://"); ok && strings.TrimSpace(n) != "" {
			names = append(names, strings.TrimSpace(n))
		}
	}
	if len(names) == 0 {
		return nil, fmt.Sprintf("the listeners of broker %d are not read", b.ID)
	}
	for _, n := range names {
		key := strings.ToUpper(n)
		l := lsn{Name: n, Proto: protoOf(key), Controller: controllers[key], Inter: key == inter, Tokens: tokens}
		if class := get(n, "principal.builder.class"); class != "" && class != kafkaBuilder {
			l.Custom = "principal.builder.class=" + class
		}
		delete(controllers, key)
		readAuth(&l, get)
		out = append(out, l)
	}
	for _, n := range slices.Sorted(maps.Keys(controllers)) {
		l := lsn{Name: n, Proto: protoOf(n), Controller: true, Hidden: true, Auth: "none"}
		out = append(out, l)
	}
	return out, ""
}

// readAuth says how a listener names a client: by its certificate (SSL that asks for one), by SASL, or not at all.
func readAuth(l *lsn, get func(listener, key string) string) {
	switch l.Proto {
	case "SSL":
		l.Auth, l.ClientAuth = "none", strings.ToLower(cmp.Or(get(l.Name, "ssl.client.auth"), "none"))
		if l.ClientAuth == "required" || l.ClientAuth == "requested" {
			l.Auth, l.Rules = "certificate", cmp.Or(get(l.Name, "ssl.principal.mapping.rules"), "DEFAULT")
		}
	case "SASL_SSL", "SASL_PLAINTEXT":
		l.Auth = "sasl"
		for _, m := range splitList(cmp.Or(get(l.Name, "sasl.enabled.mechanisms"), "GSSAPI")) {
			m = strings.ToUpper(m)
			l.Mechanisms = append(l.Mechanisms, m)
			// A class that is not Kafka's may take, over SCRAM, accounts that the cluster does not list.
			key := strings.ToLower(m) + callbackHandler
			if class := get(l.Name, key); class != "" && strings.HasPrefix(m, "SCRAM-") {
				l.Custom = cmp.Or(l.Custom, key+"="+class)
			}
		}
	default:
		l.Auth = "none"
	}
}

// saslAny says that a SASL listener takes another mechanism than SCRAM, or delegation tokens: it may give any name.
func (l lsn) saslAny() bool {
	return l.Auth == "sasl" && (l.Tokens || slices.ContainsFunc(l.Mechanisms, func(m string) bool { return !strings.HasPrefix(m, "SCRAM-") }))
}

// ruleSets keeps the rules that were read, by their text: reading a set costs milliseconds, and brokers share theirs.
type ruleSets struct {
	mu     sync.Mutex
	sets   map[string]parsedRules
	parsed int // how many were read, for the test
}

type parsedRules struct {
	rules security.NameRules
	err   error
}

func (r *ruleSets) get(text string) parsedRules {
	r.mu.Lock()
	defer r.mu.Unlock()
	if p, ok := r.sets[text]; ok {
		return p
	}
	if len(r.sets) >= 64 {
		clear(r.sets)
	}
	if r.sets == nil {
		r.sets = map[string]parsedRules{}
	}
	var p parsedRules
	p.rules, p.err = security.ParseNameRules(text)
	r.parsed++
	r.sets[text] = p
	return p
}

// A variant is what some brokers say of their listeners, with the rules of each read.
type variant struct {
	brokers []int32
	ls      []lsn
	rules   []parsedRules
}

// variantsOf groups the brokers that read their listeners the same way; unread says which could not be read, a stopped broker
// that still holds replicas among them: Kafka no longer lists it, and it names clients again when it starts.
func variantsOf(t *source.Topology, rs *ruleSets) (out []*variant, unread []int32) {
	if t == nil {
		return nil, nil
	}
	seen, listed := map[string]*variant{}, map[int32]bool{}
	for _, b := range t.Brokers {
		listed[b.ID] = true
		ls, why := listenersOf(b)
		if why != "" {
			unread = append(unread, b.ID)
			continue
		}
		k := fmt.Sprint(ls)
		v := seen[k]
		if v == nil {
			v = &variant{ls: ls, rules: make([]parsedRules, len(ls))}
			for i, l := range ls {
				if l.Rules != "" {
					v.rules[i] = rs.get(l.Rules)
				}
			}
			seen[k] = v
			out = append(out, v)
		}
		v.brokers = append(v.brokers, b.ID)
	}
	for _, topic := range t.Topics {
		for _, p := range topic.Partitions {
			for _, id := range p.Replicas {
				if !listed[id] {
					listed[id], unread = true, append(unread, id)
				}
			}
		}
	}
	slices.Sort(unread)
	return out, unread
}

// gives says what a listener does with a name. scram is whether the SCRAM accounts were read: a SASL listener that takes only
// SCRAM gives a name that is not one of them to no one.
func (v *variant) gives(i int, name string, scramRead bool) security.Possibility {
	l := v.ls[i]
	no := security.Possibility{Gives: security.GivesNo}
	unknown := func(why string) security.Possibility {
		return security.Possibility{Gives: security.GivesUnknown, Why: why}
	}
	switch {
	case l.Proto == "":
		return unknown("the protocol of the listener is not read")
	case l.Custom != "":
		return unknown(l.Custom)
	case l.Hidden:
		if l.Proto == "PLAINTEXT" {
			return no // the controllers name a client ANONYMOUS
		}
		return unknown("the listener of the controllers is not read")
	}
	switch l.Auth {
	case "certificate":
		if p := v.rules[i]; p.err != nil {
			return unknown("the rules are invalid: " + p.err.Error())
		} else {
			return p.rules.CanGive(name)
		}
	case "sasl":
		switch {
		case l.saslAny():
			return security.Possibility{Gives: security.GivesUnproven, Why: "SASL " + strings.Join(l.Mechanisms, ", ")}
		case !scramRead:
			return unknown("the SCRAM accounts are not read")
		}
	}
	return no
}

var givesRank = map[security.Gives]int{security.GivesNo: 0, security.GivesUnproven: 1, security.GivesUnknown: 2, security.GivesYes: 3}

// columnOf is what the variants say of one listener: the first variant that has it describes it.
type columnOf struct {
	out   listenerOut
	seen  int
	descr map[string]bool
	cell  security.Possibility
	has   bool
}

// combine keeps what one listener says over the brokers: "yes" if one of them can, "no" if all say no, else what is not proven.
func (c *columnOf) combine(p security.Possibility) {
	if !c.has || givesRank[p.Gives] > givesRank[c.cell.Gives] {
		c.cell, c.has = p, true
	}
}

// nameAccounts tells where each account comes from, and which name each listener gives it.
func nameAccounts(t *source.Topology, in namedInput, rs *ruleSets) *named {
	vs, unread := variantsOf(t, rs)
	out := &named{Unread: unread, rules: map[string][]rulesOf{}, Never: map[string]int{}, NeverACLs: map[string]int{}, Accounts: make(map[string]*accountNamed, len(in.Names)), Origins: map[string]int{originPassword: 0, originCertificate: 0, originUnknown: 0}}
	cols := map[string]*columnOf{}
	var order []string
	blocked := len(unread) > 0 || len(vs) == 0 || in.Stale // some listener may give any name: nothing is "never given"
	saslAny, asked := false, false
	for _, v := range vs {
		for _, l := range v.ls {
			saslAny, asked = saslAny || l.saslAny(), asked || l.Auth == "certificate"
			blocked = blocked || l.saslAny() || l.Custom != "" || l.Proto == "" || (l.Hidden && l.Proto != "PLAINTEXT")
			if l.Controller {
				continue
			}
			c := cols[l.key()]
			if c == nil {
				c = &columnOf{out: listenerOut{Name: l.Name, Auth: l.Auth, State: "ok"}}
				cols[l.key()], order = c, append(order, l.key())
			}
			c.seen++
			if c.descr == nil {
				c.descr = map[string]bool{}
			}
			c.descr[fmt.Sprint(l.Auth, l.Proto, l.Inter, l.Rules, l.ClientAuth, l.Mechanisms, l.Custom)] = true
			c.out.Inter = c.out.Inter || l.Inter
			if l.Auth == "certificate" {
				c.out.Auth, c.out.Rules = "certificate", cmp.Or(c.out.Rules, l.Rules)
			} else if l.Auth == "sasl" && c.out.Auth == "none" {
				c.out.Auth = "sasl"
			}
		}
		for i, l := range v.ls {
			if c := cols[l.key()]; c != nil && !l.Controller {
				out.rules[c.out.Name] = append(out.rules[c.out.Name], rulesOf{v.brokers, v.rules[i].rules, l.Auth == "certificate"})
			}
			if c := cols[l.key()]; c != nil && !l.Controller && c.out.State == "ok" {
				switch {
				case l.Proto == "":
					c.out.State, c.out.listenerWhy = "unknown", listenerWhy{Why: "the protocol of the listener is not read", WhyCode: lsnProtocol}
				case l.Custom != "":
					c.out.State, c.out.listenerWhy = "unknown", listenerWhy{Why: l.Custom, WhyCode: lsnClass}
				case v.rules[i].err != nil:
					c.out.State, c.out.listenerWhy = "unknown", listenerWhy{Why: "the rules are invalid: " + v.rules[i].err.Error(), WhyCode: lsnRules}
				case l.Rules != "":
					if n, why := v.rules[i].rules.Unreadable(); n > 0 {
						c.out.State, c.out.listenerWhy = "unknown", listenerWhy{fmt.Sprintf("rule %d: %s", n, why), lsnRule, &n}
					}
				}
				if c.out.State == "ok" && l.ClientAuth == "requested" {
					c.out.listenerWhy = listenerWhy{Why: "ssl.client.auth=requested: a client without certificate is named ANONYMOUS", WhyCode: lsnAnonymous}
				}
			}
		}
	}
	for _, k := range order {
		c := cols[k]
		c.out.Differs = c.seen < len(vs) || len(c.descr) > 1
		if c.out.State == "ok" && len(unread) > 0 {
			c.out.State, c.out.listenerWhy, c.out.partly = "unknown", unreadWhy(unread[0]), true
		}
		out.Listeners = append(out.Listeners, c.out)
	}
	if out.Listeners == nil {
		out.Listeners = []listenerOut{}
	}
	// A short name may be the one of a SCRAM account: without their list, those of an unknown origin are not judged.
	out.Judged = map[string]bool{originPassword: !blocked, originCertificate: !blocked, originUnknown: !blocked && in.SCRAMRead}
	doubt := func(origin string) { out.Judged[origin] = false } // a name that is neither given nor never given
	for _, name := range in.Names {
		a := &accountNamed{}
		out.Accounts[name] = a
		cert, shaped := certShape(name)
		if in.SCRAM[name] {
			a.Origin = originPassword
			out.Origins[a.Origin]++
			continue
		}
		var yes, doubted bool
		allNo := true
		for _, c := range cols {
			c.has = false
		}
		certListeners, refusing := 0, 0
		var broker security.Possibility
		if len(unread) > 0 {
			broker = security.Possibility{Gives: security.GivesUnknown, Why: unreadWhy(unread[0]).Why}
		}
		for _, v := range vs {
			for i, l := range v.ls {
				p := v.gives(i, name, in.SCRAMRead)
				allNo = allNo && p.Gives == security.GivesNo
				yes = yes || p.Gives == security.GivesYes
				doubted = doubted || (p.Gives != security.GivesYes && p.Gives != security.GivesNo) // unknown or unproven: nothing is proven
				if shaped && l.Auth == "certificate" && !l.Controller && !l.Hidden && l.Proto != "" && l.Custom == "" && v.rules[i].err == nil {
					certListeners++
					if v.rules[i].rules.Apply(cert.String()).Outcome == security.NameRefused {
						refusing++
					}
				}
				// A listener that one broker reads as a certificate's may be another thing on the next: what that one gives counts too.
				if c := cols[l.key()]; c != nil && !l.Controller && c.out.Auth == "certificate" {
					c.combine(p)
				}
			}
		}
		if len(unread) > 0 {
			for _, c := range cols {
				if c.out.Auth == "certificate" {
					c.combine(broker)
				}
			}
		}
		switch {
		case shaped:
			a.Origin, a.CN, a.OU = originCertificate, cert.Get("CN"), cert.Get("OU")
		case name == anonymousName:
			a.Origin, a.Why = originUnknown, whyAnonymous
		case !in.SCRAMRead:
			a.Origin, a.Why = originUnknown, whyScramUnread
		case yes && !saslAny:
			a.Origin = originCertificate
		default:
			a.Origin, a.Why = originUnknown, unknownWhy(saslAny, allNo, blocked, len(unread) > 0 || in.Stale)
		}
		if a.Origin == originCertificate {
			a.Names = []listenerGives{}
			for _, k := range order {
				if c := cols[k]; c.has {
					a.Names = append(a.Names, listenerGives{Listener: c.out.Name, Gives: c.cell.Gives, Rule: givenRule(c.cell, shaped, cert), Name: c.cell.Name})
				}
			}
		}
		// A short name may be the one of a SCRAM account: without their list, nothing is said of it.
		if allNo && !blocked && name != anonymousName && (shaped || in.SCRAMRead) {
			a.Never, a.NeverWhy = true, neverWhy(name, cert, shaped, asked, certListeners > 0 && refusing == certListeners)
			out.Never[a.Origin]++
			if in.ACLs != nil {
				out.NeverACLs[a.Origin] += in.ACLs(name)
			}
		} else if doubted && !yes {
			doubt(a.Origin) // an "unknown" kept the name from being judged: a count of none never given says nothing
		}
		out.Origins[a.Origin]++
	}
	return out
}

func unknownWhy(saslAny, allNo, blocked, unread bool) string {
	switch {
	case saslAny:
		return whySaslAny
	case unread:
		return whyNotRead
	case allNo && !blocked:
		return whyNoListener
	}
	return whyNotProven
}

// givenRule is the rule that gave the name. A certificate that a listener gives its own name whole has none (0), however the
// account writes it.
func givenRule(p security.Possibility, shaped bool, cert security.CertName) int {
	if shaped && p.Name == cert.String() {
		return 0
	}
	return p.Rule
}

// certShape reads a name that is the one of a certificate, written as Kafka writes it or not.
func certShape(name string) (security.CertName, bool) {
	if !strings.Contains(name, "=") {
		return security.CertName{}, false
	}
	n, err := security.ParseCertName(name)
	return n, err == nil
}

// neverWhy says why no listener gives a name. For the one of a certificate: no listener asks for a certificate; the rules of those
// that do give it no name at all (refused, which leaves nothing to copy the rights to); what Kafka writes
// differs by spaces, by case or otherwise (an attribute by its number); or nothing differs, and the rules give another name.
func neverWhy(name string, cert security.CertName, shaped, asked, refused bool) string {
	own, bare := cert.String(), func(s string) string { return strings.ReplaceAll(s, " ", "") }
	switch {
	case !shaped:
		return neverShort
	case !asked:
		return neverNoListener
	case refused:
		return neverRefused
	case name == own:
		return neverRule
	case bare(name) == bare(own):
		return neverSpaces
	case strings.EqualFold(bare(name), bare(own)):
		return neverCase
	}
	return neverWritten
}

// namedKey is what a computation rests on: the readings that it was made from, by their dates, and whether that of the SCRAM
// accounts tells the names that are none of them.
type namedKey struct {
	topo, acls, users, quotas int64
	settings                  int64 // when the settings of the brokers were read again for this judgement, -1 when they were not, -2 when that reading was not over
	told, stale               bool
}

// namedCache keeps the last computation of the names, with the rules that it read: the names of a cluster are computed once
// per set of readings, not at each request.
type namedCache struct {
	mu    sync.Mutex
	rules ruleSets
	key   namedKey
	val   *named
	runs  int // how many computations were made, for the test
}

func (n *namedCache) get(key namedKey, compute func(*ruleSets) *named) *named {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.val == nil || n.key != key {
		n.val, n.key = compute(&n.rules), key
		n.runs++
	}
	return n.val
}

// forget drops the computation, when the readings that it rests on are.
func (n *namedCache) forget() {
	n.mu.Lock()
	n.val = nil
	n.mu.Unlock()
}

func readingAt[T any](r reading[T]) int64 {
	if !r.usable() {
		return -1
	}
	return r.at.UnixNano()
}

// readNaming reads what names the accounts of the cluster. The SCRAM accounts come last, in a reading that began once the two others
// were over: an account made meanwhile would be in the ACLs and not among them, and its name taken for one that nobody has. They keep
// a part of the time: a page of accounts is drawn without its ACLs, which a slow cluster gives to the next call.
func (c *Cluster) readNaming(ctx context.Context) (acls reading[*security.Index], users reading[[]security.SCRAMUser], quotas reading[[]security.Quota]) {
	names, cancel := context.WithTimeout(ctx, readBudget*3/5)
	defer cancel()
	// The two readings share the delay, each for itself: slow ACLs do not make the quotas unread.
	done := make(chan reading[[]security.Quota], 1)
	go func() { done <- c.readQuotas(names) }()
	acls = c.readACLs(names)
	quotas = <-done
	since := usableDone(acls)
	if done := usableDone(quotas); done.After(since) {
		since = done
	}
	return acls, c.readUsersSince(ctx, since), quotas
}

// settingsSet is the settings that the brokers answered when they were asked again, by broker: a broker that did not answer has
// none, and err says why.
type settingsSet map[int32]brokerSettings

type brokerSettings struct {
	entries []source.ConfigEntry
	err     error
}

// settingsReaders is how many brokers are asked at once, and settingsStep how long each one has to answer (a variable so that a test
// shortens it).
const settingsReaders = 16

var settingsStep = 3 * time.Second

// settingsSince asks the brokers of the last topology for their settings, in a reading that began at since or later (a zero since
// takes the one that is not 30 s old). It gives a copy of the topology (the shared one is never changed) whose Settings and
// ConfigErr are what they answered, when the reading was made. A broker that did not answer is unread in it. over is false when the
// reading is not over or no broker answered: what the collection knows then says more than a copy where every broker is unread. The
// copy is nil without a topology. A broker that arrived since the last topology is not known yet.
func (c *Cluster) settingsSince(ctx context.Context, since time.Time) (cp *source.Topology, at time.Time, over bool) {
	t := c.coll.Latest().Topology
	if t == nil || len(t.Brokers) == 0 {
		return nil, time.Time{}, false
	}
	step := settingsStep // the reading outlives a caller that left
	r := c.sec.settings.getSince(ctx, since, c.clk.Now, func(ctx context.Context) (settingsSet, error) {
		set := make(settingsSet, len(t.Brokers))
		var mu sync.Mutex
		var wg sync.WaitGroup
		slot := make(chan struct{}, settingsReaders)
		for _, b := range t.Brokers {
			wg.Add(1)
			slot <- struct{}{}
			go func() {
				defer wg.Done()
				defer func() { <-slot }()
				ask, stop := context.WithTimeout(ctx, step)
				defer stop()
				entries, err := c.src.BrokerConfig(ask, b.ID)
				entries = slices.Clone(entries)
				for i := range entries {
					entries[i].Synonyms = nil // the judgement reads the keys and the values only
				}
				mu.Lock()
				set[b.ID] = brokerSettings{entries, err}
				mu.Unlock()
			}()
		}
		wg.Wait()
		return set, nil
	})
	over = r.err == nil && slices.ContainsFunc(slices.Collect(maps.Values(r.val)), func(s brokerSettings) bool { return s.err == nil })
	dup := *t
	dup.Brokers = make([]source.Broker, len(t.Brokers))
	for i, b := range t.Brokers {
		got, ok := r.val[b.ID]
		if over && ok && got.err == nil {
			b.Settings, b.ConfigErr = got.entries, nil
		} else {
			b.Settings, b.ConfigErr = nil, &source.ConfigFailure{Reason: "the settings were not read again", At: r.at.UnixMilli()}
		}
		dup.Brokers[i] = b
	}
	return &dup, r.at, over
}

// usableDone is when a reading that may be used was over.
func usableDone[T any](r reading[T]) time.Time {
	if !r.usable() {
		return time.Time{}
	}
	return r.done
}

// namedAccounts tells where the accounts of the cluster come from: those that the ACLs, the quotas and the SCRAM accounts name,
// as far as these were read. The collection says who could be accused of never being given a name; before anyone is, the brokers are
// asked for their settings again (after the readings that give the names), and the judgement is made on what they answered: a
// cluster where nobody could be accused asks nothing. A reading that is not over, or a topology that failed, accuses no one.
func (c *Cluster) namedAccounts(ctx context.Context, acls reading[*security.Index], users reading[[]security.SCRAMUser], quotas reading[[]security.Quota]) *named {
	t := c.coll.Latest().Topology
	// A list of the SCRAM accounts that is being read again, or from before the names, tells who is one and not who is none.
	told := users.err == nil && !users.at.Before(usableDone(acls)) && !users.at.Before(usableDone(quotas))
	// Settings of a collection that failed prove nothing, as its topics do not: no name is then never given.
	stale := t == nil || !c.coll.Health().LastTopologyOK
	key := namedKey{topo: -1, acls: readingAt(acls), users: readingAt(users), quotas: readingAt(quotas), settings: -1, told: told, stale: stale}
	if t != nil {
		key.topo = t.At
	}
	judge := func(t *source.Topology, stale bool) func(*ruleSets) *named {
		return func(rs *ruleSets) *named {
			in := namedInput{SCRAM: map[string]bool{}, SCRAMRead: told, Stale: stale}
			seen := map[string]bool{}
			add := func(name string) {
				if name != "" && name != "*" && !seen[name] {
					seen[name], in.Names = true, append(in.Names, name)
				}
			}
			if users.usable() {
				for _, u := range users.val {
					in.SCRAM[u.Name] = true
					add(u.Name)
				}
			}
			if acls.usable() {
				for _, p := range acls.val.Principals() {
					if name, ok := strings.CutPrefix(p, "User:"); ok {
						add(name)
					}
				}
				in.ACLs = func(name string) int { return acls.val.CountOf(security.Principal(name)) }
			}
			if quotas.usable() {
				for _, q := range quotas.val {
					for _, e := range q.Entity {
						if e.Type == security.QuotaUser {
							add(e.Name)
						}
					}
				}
			}
			slices.Sort(in.Names)
			return nameAccounts(t, in, rs)
		}
	}
	first := c.sec.named.get(key, judge(t, stale))
	if stale || len(first.Never) == 0 {
		return first
	}
	since := usableDone(acls)
	if done := usableDone(quotas); done.After(since) {
		since = done
	}
	cp, at, over := c.settingsSince(ctx, since)
	if cp == nil {
		return first
	}
	if !over {
		key.settings, key.stale = -2, true
		return c.sec.proven.get(key, judge(t, true))
	}
	key.settings = at.UnixNano()
	return c.sec.proven.get(key, judge(cp, false))
}
