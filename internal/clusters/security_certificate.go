package clusters

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"koncierge/internal/api"
	"koncierge/internal/security"
	"koncierge/internal/store"
)

// A pasted certificate is tried here: what name each listener gives it, and what that name may read and write. It is a test, not a
// change: nothing is kept, nothing goes to the journal, and a private key is refused without being repeated, in the answer, the
// error or the trace.

// maxCertificateBody bounds the body of the route: ten certificates are far under it.
const maxCertificateBody = 64 << 10

// maxCertificateName bounds a name given by hand, in bytes, and maxShortName one that is not written as the name of a certificate, in
// characters.
const (
	maxCertificateName = 1024
	maxShortName       = 64
)

// errPrivateKey is the only text of a refusal for a key: it says nothing of what was sent.
var errPrivateKey = api.Error(http.StatusBadRequest, "private_key", "a private key is in the text: it was not read, and nothing of it is kept")

// CertificateIn is what is tried: a certificate (PEM) or a name, one of them.
type CertificateIn struct {
	Certificate string `json:"certificate,omitempty"`
	Name        string `json:"name,omitempty"`
}

// CertificateBrokers is what some brokers make of a certificate that the others do not read the same way.
type CertificateBrokers struct {
	Brokers   []int32 `json:"brokers"`
	State     string  `json:"state"`
	Principal string  `json:"principal,omitempty"`
	listenerWhy
}

// CertificateAccess is what a name may do among the topics that Koncierge sees: as the authorizer of Kafka answers for each.
type CertificateAccess struct {
	// Computed is false when the time ran out: only the count of ACLs is then told.
	Computed  bool  `json:"computed"`
	ACLCount  int   `json:"acl_count"`
	SuperUser *bool `json:"super_user,omitempty"`
	// Reads and Writes count the topics permitted from a machine that no ACL names; those permitted from some machines only (Hosts)
	// come apart, and Except counts, among the first, those that are refused from the machines it names.
	Reads          int      `json:"reads"`
	ReadsHosts     int      `json:"reads_hosts"`
	ReadHosts      []string `json:"read_hosts"`
	ReadsExcept    int      `json:"reads_except"`
	ReadExcept     []string `json:"read_except"`
	Writes         int      `json:"writes"`
	WritesHosts    int      `json:"writes_hosts"`
	WriteHosts     []string `json:"write_hosts"`
	WritesExcept   int      `json:"writes_except"`
	WriteExcept    []string `json:"write_except"`
	ReadsEveryone  int      `json:"reads_everyone"`
	WritesEveryone int      `json:"writes_everyone"`
	// Unknown counts the topics that no ACL covers when the brokers do not say what the default is.
	Unknown int `json:"unknown"`
}

// CertificateListener is what a listener that asks for a certificate does with it. State is named (Principal is the name), refused
// (no rule covers it), not_given (a short name was asked about, and no certificate gets it here) or unknown (Why says what cannot
// be computed, or that the brokers do not agree). Access is absent when the certificate cannot connect, or the ACLs or the topics are not read.
type CertificateListener struct {
	Name    string `json:"name"`
	Auth    string `json:"auth"`
	Inter   bool   `json:"inter"`
	Differs bool   `json:"differs"`
	State   string `json:"state"`
	listenerWhy
	ByBroker  []CertificateBrokers `json:"by_broker,omitempty"`
	Rule      int                  `json:"rule,omitempty"`
	RuleText  string               `json:"rule_text,omitempty"`
	Principal string               `json:"principal,omitempty"`
	Access    *CertificateAccess   `json:"access,omitempty"`
}

// CertificateOut is the answer.
type CertificateOut struct {
	// At is the time of the server, that the dates of the certificate are judged by (Unix ms).
	At int64 `json:"at"`
	// Certificate is absent when a name was given.
	Certificate *security.Certificate `json:"certificate,omitempty"`
	// Name is what the rules were given: the subject of the certificate, or the name as it was written.
	Name string `json:"name"`
	// ListenersRead is false when the settings of every broker could not be read again: a listener or a rule may be missing then.
	ListenersRead bool                  `json:"listeners_read"`
	Listeners     []CertificateListener `json:"listeners"`
	// Topics counts the topics that the access is worked out among, TopicsRead is false when they are not read.
	Topics     int   `json:"topics"`
	TopicsRead bool  `json:"topics_read"`
	TopologyAt int64 `json:"topology_at,omitempty"`
	// AllTopics says that no topic is hidden from Koncierge, null when its account is not known.
	AllTopics *bool         `json:"all_topics"`
	ACLs      readState     `json:"acls"`
	Settings  shownSettings `json:"settings"`
}

func (h *handlers) securityCertificate(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	var in CertificateIn
	if err := api.DecodeJSONMax(r, &in, maxCertificateBody); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	out, err := c.tryCertificate(r.Context(), h.s.Store(), in)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// tryCertificate says what each listener of the cluster makes of the certificate or the name, and what that name may do. An error
// is a refusal of the input (400) that never repeats it.
func (c *Cluster) tryCertificate(ctx context.Context, st *store.Store, in CertificateIn) (*CertificateOut, error) {
	hasCert, hasName := strings.TrimSpace(in.Certificate) != "", strings.TrimSpace(in.Name) != ""
	if hasCert == hasName {
		return nil, api.BadRequest("give a certificate or a name, one of them")
	}
	out := &CertificateOut{At: c.clk.Now().UnixMilli()}
	// A name that is not one of a certificate goes through no rule: what counts is whether a listener gives it.
	valid, short := true, false
	if hasCert {
		cert, err := security.ReadCertificate(in.Certificate, c.clk.Now())
		switch {
		case err == nil:
		case errors.Is(err, security.ErrPrivateKey):
			return nil, errPrivateKey
		default:
			return nil, api.BadRequest(err.Error())
		}
		out.Certificate, out.Name, valid = &cert, cert.Subject, cert.Connects()
	} else {
		name := strings.TrimSpace(in.Name)
		if security.HasPrivateKey(name) || security.LooksLikeKey(name) {
			return nil, errPrivateKey
		}
		n, shaped := certShape(name)
		switch {
		case len(name) > maxCertificateName || !utf8.ValidString(name) || strings.ContainsAny(name, "\r\n"):
			return nil, api.BadRequest("a name is one line of text, of 1,024 bytes at most")
		case shaped:
			name = n.String() // as Kafka writes it
		case len(name) >= minKeyLine && isAlnum(name):
			// A line of the middle of a key, without its header: a short name this long and this plain is refused as a key, not repeated.
			return nil, errPrivateKey
		case utf8.RuneCountInString(name) > maxShortName || strings.ContainsAny(name, "+/="):
			// What is left may be anything, a line of a file of properties included: it goes no further.
			return nil, api.BadRequest("this is neither the name of a certificate (CN=app,OU=Team,O=Example) nor a short name (64 characters at most, none of them + / or =)")
		default:
			short = true
		}
		out.Name = name
	}

	budget, cancel := context.WithTimeout(ctx, readBudget)
	defer cancel()
	acls := c.readACLs(budget)
	out.ACLs = stateOf(acls.err, acls.at)
	out.Settings, _ = c.shownSettings(ctx, st)
	t := c.coll.Latest().Topology
	var topics []string
	if t != nil {
		topics, _ = splitTopics(t)
		out.Topics, out.TopicsRead, out.TopologyAt = len(topics), true, t.At
	}
	if acls.usable() {
		out.AllTopics = c.seesAllTopics(acls.val)
	}

	// The name that Kafka gives is judged on settings asked for again, as those of the list of the accounts are; on those of the
	// collection when the brokers take too long, and the answer says so.
	named, again := t, false
	if cp, _, over := c.settingsSince(budget, time.Time{}); over {
		named, again = cp, true
	}
	reach, stop := context.WithTimeout(ctx, readBudget)
	defer stop()
	cols := nameAccounts(named, namedInput{}, &c.sec.named.rules)
	out.Listeners = []CertificateListener{}
	out.ListenersRead = again && len(cols.Unread) == 0 && len(cols.Listeners) > 0
	reached := map[string]*CertificateAccess{} // a name that two listeners give is worked out once
	for _, l := range cols.Listeners {
		if l.State == "unknown" && l.Auth != "certificate" {
			out.ListenersRead = false
		}
		if l.Auth != "certificate" {
			continue
		}
		cl := CertificateListener{Name: l.Name, Auth: l.Auth, Inter: l.Inter, Differs: l.Differs, State: "unknown", listenerWhy: l.listenerWhy}
		// A broker that is down or silent leaves what the others make of the certificate: ListenersRead says that it is missing. That
		// none of them gives a short name does not prove that it does not. Settings that are not read again prove neither an absence nor a
		// disagreement: a rule written since may give the name.
		if l.State == "ok" || l.partly {
			tried := triedOn(cl, cols.rules[l.Name], out.Name, short)
			switch {
			case !again && (tried.State == "not_given" || tried.State == "refused" || tried.WhyCode == lsnDisagree):
				cl.listenerWhy = listenerWhy{Why: "the settings of the brokers were not read again", WhyCode: lsnStale}
			case tried.State != "not_given" || !l.partly:
				cl = tried
			}
		}
		if cl.State == "named" && valid && acls.usable() && t != nil {
			p := security.Principal(cl.Principal)
			if reached[p] == nil {
				reached[p] = reachOf(acls.val.TopicReach(reach, p, topics, out.Settings.Settings))
			}
			cl.Access = reached[p]
		}
		out.Listeners = append(out.Listeners, cl)
	}
	return out, nil
}

// triedOn says what the brokers of a listener make of a certificate, or of a short name. They may not read it the same way (a
// change that is being rolled out, a broker that was left aside): a certificate is then named only when they all give the same
// name, since what it may do would hang on the broker that answers. Brokers that are all stopped, each by a rule of its own, do not
// disagree: each then says what stops it. A short name is given as soon as one of them can, as in the list of the accounts.
func triedOn(cl CertificateListener, by []rulesOf, name string, short bool) CertificateListener {
	rank := map[string]int{"not_given": 0, "unknown": 1, "named": 2}
	var kept CertificateListener
	var told []string
	var each []CertificateBrokers
	agree := true
	for i, b := range by {
		one, said := b.try(cl, name, short)
		if i == 0 || short && rank[one.State] > rank[kept.State] {
			kept = one
		}
		agree = agree && one.State == kept.State && one.Principal == kept.Principal && one.WhyCode == kept.WhyCode
		// Two groups that differ elsewhere, on another listener or by a rule that gives the same name, are one here.
		k := slices.IndexFunc(each, func(e CertificateBrokers) bool {
			return e.State == one.State && e.Principal == one.Principal && reflect.DeepEqual(e.listenerWhy, one.listenerWhy)
		})
		if k < 0 {
			k, told, each = len(each), append(told, said), append(each, CertificateBrokers{nil, one.State, one.Principal, one.listenerWhy})
		}
		each[k].Brokers = append(each[k].Brokers, b.brokers...)
	}
	if len(each) > 1 && !short {
		for i, e := range each {
			slices.Sort(e.Brokers)
			who := fmt.Sprintf("broker %d ", e.Brokers[0])
			if n := len(e.Brokers) - 1; n > 0 {
				who += fmt.Sprintf("(and %d alike) ", n)
			}
			told[i] = who + told[i]
		}
		cl.State, cl.ByBroker, cl.listenerWhy = "unknown", each, listenerWhy{Why: strings.Join(told, ", "), WhyCode: kept.WhyCode}
		if !agree {
			cl.listenerWhy = listenerWhy{Why: "the brokers do not agree: " + cl.Why, WhyCode: lsnDisagree}
		}
		return cl
	}
	return kept
}

// try is what one group of brokers makes of it, and the same in words.
func (b rulesOf) try(cl CertificateListener, name string, short bool) (CertificateListener, string) {
	cl.State, cl.listenerWhy = "unknown", listenerWhy{}
	switch {
	case !b.asks:
		cl.listenerWhy = listenerWhy{Why: "asks for no certificate", WhyCode: lsnNoCert}
		return cl, cl.Why
	case short:
		switch p := b.rules.CanGive(name); p.Gives {
		case security.GivesYes:
			cl.State, cl.Principal, cl.Rule = "named", name, p.Rule
		case security.GivesNo:
			cl.State = "not_given"
		default:
			cl.listenerWhy = listenerWhy{Why: "no certificate was found that gets this name, and nothing proves that there is none", WhyCode: lsnUnproven}
			if p.Why != "" {
				cl.listenerWhy = listenerWhy{p.Why, lsnRule, &p.Rule}
			}
		}
	default:
		res := b.rules.Apply(name)
		cl.Rule = res.Rule
		switch res.Outcome {
		case security.NameGiven:
			cl.State, cl.Principal = "named", res.Name
		case security.NameRefused:
			cl.State = "refused"
		default:
			cl.listenerWhy = listenerWhy{cmp.Or(res.Why, "its rules cannot be computed"), lsnRule, &res.Rule}
		}
	}
	cl.RuleText = b.rules.RuleText(cl.Rule)
	switch cl.State {
	case "named":
		return cl, fmt.Sprintf("names it %q", cl.Principal)
	case "refused":
		return cl, "refuses it"
	}
	return cl, fmt.Sprintf("does not tell (rule %d: %s)", cl.Rule, cl.Why)
}

func reachOf(n security.NameReach) *CertificateAccess {
	return &CertificateAccess{Computed: n.Computed, ACLCount: n.ACLs, SuperUser: n.SuperUser,
		Reads: n.Read.Topics, ReadsHosts: n.Read.HostsTopics, ReadHosts: n.Read.Hosts, ReadsExcept: n.Read.ExceptTopics, ReadExcept: n.Read.Except, ReadsEveryone: n.Read.Everyone,
		Writes: n.Write.Topics, WritesHosts: n.Write.HostsTopics, WriteHosts: n.Write.Hosts, WritesExcept: n.Write.ExceptTopics, WriteExcept: n.Write.Except, WritesEveryone: n.Write.Everyone,
		Unknown: n.Unknown}
}

// minKeyLine is the length from which a short name of letters and digits only may be a line of a key.
const minKeyLine = 40

func isAlnum(s string) bool {
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}
