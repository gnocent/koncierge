package assistant

import (
	"fmt"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/diag"
	"koncierge/internal/security"
)

// The lists that open_screen opens with their filters: the topics, the groups and the
// families of the organization, the ACLs, the accounts and the quotas of the security.
// The model gives typed filters; the server checks each one (a value that means
// nothing is an error that the model reads, never an address that opens an empty
// list), reads the list once with them (the cluster and the filters are the API's
// to accept, and the total says what the person will see), and writes the address
// from exactly the parameters that the screen reads, in a fixed order. The brokers
// have no list: they are on the map.

// listScreen is a list that open_screen opens.
type listScreen struct {
	path  string   // the screen, under /c/<cluster>
	tab   string   // its tab
	api   string   // its route, under /clusters/<cluster>
	takes []string // the filters it reads, in the order of its address
	// enums are the filters of a few values, each one with the values of this list.
	enums map[string][]string
	// rows says what the result of open_screen does not hold, and how to name the items.
	rows string
	// view is the view the list opens on, written after the filters (the table of the security: its lists are read there).
	view string
}

var (
	// The values of the health of a topic, and of a group or a family: those of the lists of the API.
	topicHealths = []string{"ok", "under_replicated", "under_min_isr", "offline"}
	stateHealths = []string{diag.StateOK, diag.StateWarn, diag.StateBad}
	// The states of a group in Kafka: the classic protocol's, those that the consumer protocol of Kafka 4 adds, NotReady (a streams
	// group) and Unknown, which also stands for any state that Koncierge does not list (the server's list, clusters/filters.go).
	groupStates     = []string{"Stable", "PreparingRebalance", "CompletingRebalance", "Empty", "Dead", "Assigning", "Reconciling", "NotReady", "Unknown"}
	groupStatesList = strings.Join(groupStates, ", ")
	// The slope of the lag of a group, and what a group is (an application, the group of a sink of Connect or of its workers, a Kafka
	// Streams application): the values of the lists of the API (the list of the topics has a nature of its own, with other values).
	groupTrends  = []string{"rising", "stable", "falling", "up_to_date"}
	groupNatures = []string{"app", "connect", "streams"}
	// How the load is shared between the members of a group (the filter balance of the list and of the topology of the consumers).
	groupBalances = []string{diag.BalanceBalanced, diag.BalanceUnbalanced, diag.BalanceIdle, diag.BalanceNoMember, diag.BalanceUnmeasured, diag.BalanceNotApplicable}
	quotaTypes    = []string{security.QuotaUser, security.QuotaClientID, security.QuotaIP}
)

var lists = map[string]listScreen{
	"topics": {path: "/org", tab: "topics", api: "/topics",
		takes: []string{"q", "family", "team", "tag", "health", "readers", "min_bytes", "min_lag", "min_partitions", "min_mean_size", "nature", "broker", "group", "split", "by", "as", "color"},
		enums: map[string][]string{"health": topicHealths, "readers": {"any", "none"}, "nature": topicNatures, "split": {"under", "over", "concentrated", "rule"}, "by": topicAxes, "as": topicViews, "color": topicColors}, rows: notIncluded("list_topics")},
	"groups": {path: "/org", tab: "groups", api: "/groups",
		takes: []string{"q", "family", "team", "topic", "state", "health", "min_lag", "trend", "nature", "host", "net", "coordinator", "broker", "balance", "by", "as"},
		enums: map[string][]string{"health": stateHealths, "state": groupStates, "trend": groupTrends, "nature": groupNatures, "balance": groupBalances, "by": groupListAxes, "as": groupListViews}, rows: notIncluded("list_groups")},
	"families": {path: "/org", tab: "families", api: "/families",
		takes: []string{"q", "health", "min_bytes", "min_lag", "by", "as"},
		enums: map[string][]string{"health": stateHealths, "by": familyAxes, "as": familyViews}, rows: notIncluded("families")},
	"acls": {path: "/security", tab: "acls", api: "/security/acls",
		takes: []string{"type", "permission", "operation", "host", "host_text", "principal", "account", "name", "exact", "team", "by", "open"},
		enums: map[string][]string{"type": resourceTypes(), "permission": {string(security.Allow), string(security.Deny)}, "operation": operationNames(), "by": {"resource", "account", "team"}}, rows: notIncluded("acls"), view: "table"},
	"accounts": {path: "/security", tab: "users", api: "/security/users",
		takes: []string{"q", "mechanism", "team", "no_acl", "origin", "review", "open"},
		enums: map[string][]string{"mechanism": {"SCRAM-SHA-256", "SCRAM-SHA-512"}, "origin": accountOrigins, "review": reviewReasons},
		rows:  notIncluded("accounts"), view: "table"},
	"quotas": {path: "/security", tab: "quotas", api: "/security/quotas",
		takes: []string{"q", "entity", "team", "as", "open"},
		enums: map[string][]string{"entity": quotaTypes, "as": {"table"}}, rows: notIncluded("quotas")},
}

// notIncluded is the rows of a list that a tool reads.
func notIncluded(tool string) string {
	return "not included: only the total is given; call " + tool + " with the same filters to name the items"
}

func resourceTypes() []string {
	out := make([]string, len(security.ResourceTypes))
	for i, t := range security.ResourceTypes {
		out[i] = string(t)
	}
	return out
}

func operationNames() []string {
	out := make([]string, len(security.Operations))
	for i, o := range security.Operations {
		out[i] = string(o)
	}
	return out
}

// Thresholds are whole numbers of 0 or more; no_acl is a flag; the other filters are text or an enum.
var (
	thresholds = []string{"min_bytes", "min_lag", "min_partitions", "min_mean_size"}
	brokerList = regexp.MustCompile(`^\d+(,\d+)*$`)
	// maxText bounds a name or a text to find: a topic is 249 characters at most.
	maxText = 249
	// listFilters is every filter of every list, for refusing one on a screen that is no list.
	listFilters = []string{"q", "family", "team", "tag", "health", "readers", "state", "trend", "nature", "host", "net", "coordinator", "balance", "min_bytes", "min_lag", "min_partitions", "min_mean_size", "split", "as", "color", "type", "permission", "operation", "host_text", "principal", "account", "name", "exact", "mechanism", "no_acl", "entity", "class", "sort", "open", "review", "origin"}
)

// natureValues are the values of `nature` on every list: the parameter has one set of values by list.
func natureValues() []string {
	out := slices.Clone(topicNatures)
	for _, v := range append(slices.Clone(groupNatures), journalNatures...) {
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

// stateValues are the values of `state`: the states of a group (the lists of the groups), of a request (the screen approvals) and of a connector (the screen connect).
func stateValues() []string {
	out := slices.Clone(groupStates)
	for _, v := range slices.Concat(approvalStates, connectStates) {
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

func listNames() []string { return sortedKeys(lists) }

// given says whether the model gave the argument: absent, null, empty and false give nothing.
func (a args) given(name string) bool {
	switch v := a[name].(type) {
	case nil:
		return false
	case string:
		return strings.TrimSpace(v) != ""
	case bool:
		return v
	}
	return true
}

// noListFilters refuses a filter of the lists on a screen that is none.
// screenOwnFilters are the filters of the lists that a screen reads for itself: the alerts, connect and the flow read as (?as=table, checked
// where each is opened).
var screenOwnFilters = map[string][]string{"alerts": {"as"}, "approvals": {"state", "as"}, "cleanup": {"as", "idle"}, "audit": {"nature", "as", "by"}, "clusters": {"q", "sort"}, "connect": {"as", "q", "state", "type", "class", "sort"}, "events": {"as"}, "broker": {"family"}, "flow": {"as"}, "group": {"q"}, "journal": {"nature", "as"}, "moves": {"as"}, "operations": {"as"}, "replays": {"as"}, "schemas": {"as"}, "spread": {"as"}, "versions": {"as"}, "teams": {"as", "team", "open", "type"}, "notes": {"as", "q"}, "overview": {"as", "by"}, "rack": {"by"}, "machine": {"by"}}

func noListFilters(a args, screen string) error {
	for _, f := range listFilters {
		if a.given(f) && !slices.Contains(screenOwnFilters[screen], f) {
			return fmt.Errorf("%s is a filter of the lists (%s), not of the screen %s", f, strings.Join(listNames(), ", "), screen)
		}
	}
	return nil
}

// flag reads a boolean, given as one or as its words: "true", "false", "1", "0", "yes", "no".
func flag(v any) (on, ok bool) {
	switch v := v.(type) {
	case bool:
		return v, true
	case string:
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "true", "1", "yes":
			return true, true
		case "false", "0", "no":
			return false, true
		}
	}
	return false, false
}

// whole reads a threshold: a whole number of 0 or more, given as a number or as the digits of one.
func whole(a args, name string) (int64, error) {
	bad := fmt.Errorf("%s: expected a whole number, 0 or more", name)
	var f float64
	switch v := a[name].(type) {
	case float64:
		f = v
	case string:
		var err error
		if f, err = strconv.ParseFloat(strings.TrimSpace(v), 64); err != nil {
			return 0, bad
		}
	default:
		return 0, bad
	}
	if f < 0 || f != math.Trunc(f) || f > 1<<53 {
		return 0, bad
	}
	return int64(f), nil
}

// text reads a name or a text: bounded, without a line break.
func text(a args, name string) (string, error) {
	switch a[name].(type) {
	case string, float64:
	default:
		return "", fmt.Errorf("%s must be text", name)
	}
	v := strings.TrimSpace(a.str(name))
	if len(v) > maxText {
		return "", fmt.Errorf("%s is too long (%d characters at most)", name, maxText)
	}
	if strings.ContainsAny(v, "\r\n") {
		return "", fmt.Errorf("%s must be on one line", name)
	}
	return v, nil
}

// openList builds the address of a list with its filters, after reading it with them.
func openList(x *exec, a args, id, name string) (any, error) {
	l := lists[name]
	// An argument that the tool does not know is not dropped: the model would open a list without the filter it meant.
	props := guidanceTool().Params["properties"].(map[string]any)
	var unknown []string
	for k, v := range a {
		if _, ok := props[k]; !ok && a.given(k) && v != nil {
			unknown = append(unknown, k)
		}
	}
	if len(unknown) > 0 {
		slices.Sort(unknown)
		return nil, fmt.Errorf("unknown argument %s: the list %s takes %s (and cluster, at)", strings.Join(unknown, ", "), name, strings.Join(l.takes, ", "))
	}
	for _, f := range append([]string{"topic"}, listFilters...) {
		if a.given(f) && !slices.Contains(l.takes, f) {
			return nil, fmt.Errorf("%s is not a filter of the list %s (it takes %s)%s", f, name, strings.Join(l.takes, ", "), listHint(f))
		}
	}
	// A group is found by its name, with q: the list of the groups is not reduced to one.
	if a.given("group") && !slices.Contains(l.takes, "group") {
		return nil, fmt.Errorf("group is not a filter of the list %s: q finds a name (screen group opens one consumer group)", name)
	}
	// The other arguments of the tool (tab, highlight, partition...) belong to other screens: dropped, they would
	// open the list without the filter that the model meant.
	var foreign []string
	// steps and a highlight that is a zone of the explanation of the list are read by open_screen, with the guide.
	hl := ""
	if a.given("highlight") {
		if hl = a.str("highlight"); !slices.Contains(zoneNames(name), hl) {
			return nil, fmt.Errorf("highlight is not an argument of the list %s: it takes %s (and cluster, at), and as highlight a zone of its explanation: %v", name, strings.Join(l.takes, ", "), zoneNames(name))
		}
	}
	for k := range props {
		if k != "cluster" && k != "screen" && k != "at" && k != "steps" && k != "highlight" && !slices.Contains(l.takes, k) && a.given(k) {
			foreign = append(foreign, k)
		}
	}
	if len(foreign) > 0 {
		slices.Sort(foreign)
		return nil, fmt.Errorf("%s is not an argument of the list %s: it takes %s (and cluster, at)", strings.Join(foreign, ", "), name, strings.Join(l.takes, ", "))
	}
	base := "/clusters/" + esc(id)
	atQ := url.Values{}
	if err := x.at(a, atQ); err != nil {
		return nil, err
	}
	// pairs are the parameters of the screen, apiQ those of the same list in the API.
	var pairs [][2]string
	apiQ := url.Values{"limit": {"1"}}
	for k, v := range atQ {
		apiQ[k] = v
	}
	add := func(screenKey, apiKey, v string) {
		pairs = append(pairs, [2]string{screenKey, v})
		apiQ.Set(apiKey, v)
	}
	for _, f := range l.takes {
		if !a.given(f) {
			continue
		}
		switch {
		case slices.Contains(thresholds, f):
			n, err := whole(a, f)
			if err != nil {
				return nil, err
			}
			if n > 0 {
				add(f, apiName(f), strconv.FormatInt(n, 10))
			}
		case f == "open":
			v, err := text(a, f)
			if err != nil {
				return nil, err
			}
			inTeams := name == "acls" && strings.EqualFold(strings.TrimSpace(a.str("by")), "team")
			if v != "settings" && v != "who" && !((strings.HasPrefix(v, "p:") || strings.HasPrefix(v, "q:") || inTeams && strings.HasPrefix(v, "team:")) && len(v) > strings.Index(v, ":")+1) {
				return nil, fmt.Errorf("open must be p:<principal>, q:<entity>, settings or who, or with by=team on acls, team:<name> (team:- for no team, team:* for User:*)")
			}
			pairs = append(pairs, [2]string{"open", v})
		case f == "no_acl":
			on, ok := flag(a[f])
			if !ok {
				return nil, fmt.Errorf("no_acl must be true or false")
			}
			if on {
				add(f, apiName(f), "1")
			}
		case f == "broker":
			v, err := text(a, f)
			if err != nil {
				return nil, err
			}
			if v = strings.ReplaceAll(v, " ", ""); !brokerList.MatchString(v) {
				return nil, fmt.Errorf("broker must be a broker number, or several separated by commas")
			}
			add(f, apiName(f), v)
		case l.enums[f] != nil:
			v, ok := a[f].(string)
			is := func(e string) bool { return strings.EqualFold(e, strings.TrimSpace(v)) }
			if name == "groups" && f == "as" && ok {
				if old := slices.IndexFunc(groupListFormerViews, is); old >= 0 {
					// The topology is now the axis of the machines, unless another one is asked.
					if groupListFormerViews[old] == "topology" && !a.given("by") {
						pairs = append(pairs, [2]string{"by", "host"})
					}
					continue
				}
			}
			// Découpage was a view of the topics: it is an axis now.
			if name == "topics" && f == "as" && ok && is("split") {
				if !a.given("by") {
					pairs = append(pairs, [2]string{"by", "split"})
				}
				continue
			}
			i := slices.IndexFunc(l.enums[f], is)
			if !ok || i < 0 {
				return nil, fmt.Errorf("%s must be one of %v", f, l.enums[f])
			}
			// The drawing of the ACLs by resource is the address with no axis.
			if name == "acls" && f == "by" && l.enums[f][i] == "resource" {
				continue
			}
			// The axis, the reason to review and the view of the quotas are of the screen only: the API of the list has none.
			if f == "by" || f == "review" || name == "quotas" && f == "as" {
				pairs = append(pairs, [2]string{f, l.enums[f][i]})
				continue
			}
			add(f, apiName(f), l.enums[f][i])
		default:
			v, err := text(a, f)
			if err != nil {
				return nil, err
			}
			add(f, apiName(f), v)
		}
	}
	// The consumer group that reduces the topics, like the topic that the groups read, is one that exists.
	if g := a.str("group"); a.given("group") && name == "topics" {
		if err := x.get(base+"/groups/"+esc(g), onePosition(atQ), nil); err != nil {
			return nil, err
		}
	}
	// The topic that the groups read is one that exists.
	if t := a.str("topic"); a.given("topic") && name == "groups" {
		if err := x.get(base+"/topics/"+esc(t), nil, nil); err != nil {
			return nil, err
		}
	}
	// The lists of the security carry the state of their reading; the others say nothing of it.
	var page struct {
		securityRead
		Total        int  `json:"total"`
		WildcardACLs *int `json:"wildcard_acls"`
		// What a count by reason to review needs.
		ACLs  *securityRead `json:"acls"`
		Items []struct {
			Review []security.Review `json:"review"`
		} `json:"items"`
		Summary *struct {
			Review *security.ReviewCounts `json:"review"`
		} `json:"summary"`
	}
	reason := ""
	if name == "accounts" && a.given("review") {
		reason = strings.ToLower(strings.TrimSpace(a.str("review")))
		apiQ.Set("limit", "1000")
		apiQ.Set("quotas", "0")
	}
	if err := x.get(base+l.api, apiQ, &page); err != nil {
		return nil, err
	}
	// The tab first, then the filters in the order of the list, the date last.
	query := "tab=" + l.tab
	for _, p := range pairs {
		query += "&" + p[0] + "=" + url.QueryEscape(p[1])
	}
	// An axis asks for the drawing: the table of the ACLs is always by account.
	if l.view != "" && !(name == "acls" && a.given("by")) {
		query += "&as=" + l.view
	}
	if hl != "" {
		query += "&hl=" + url.QueryEscape(hl)
	}
	if ms := atQ.Get("at"); ms != "" {
		query += "&at=" + ms
	}
	link := x.env.Base + "/c/" + esc(id) + l.path + "?" + query
	// A part of the security that was not read has no total: the zero of an empty answer would be taken for "none".
	// The screen opens all the same, where the person reads why.
	if page.State != "" && page.unreadable() != "" {
		return x.withState(map[string]any{"screen": name, "link": link, "opened": true}, page.securityRead), nil
	}
	// The result holds the count and not the rows: the model must not name what it has not read.
	ans := map[string]any{"screen": name, "link": link, "opened": true, "total": page.Total, "rows": l.rows}
	// The accounts without ACL are named by none, but the ACLs on User:* (everyone) apply to them too: said, so that "no ACL" is not told as "no rights".
	if page.WildcardACLs != nil && *page.WildcardACLs > 0 {
		ans["wildcard_acls"] = *page.WildcardACLs
		ans["note"] = fmt.Sprintf("The accounts listed have no ACL of their own, but the %d ACLs on User:* (everyone) apply to them too.", *page.WildcardACLs)
	}
	if reason != "" {
		countReview(ans, reason, page.ACLs, page.Summary != nil && page.Summary.Review != nil && page.Summary.Review.GoneTopic != nil, page.Items, page.Total)
	}
	return ans, nil
}

// countReview replaces the total of the accounts by that of the accounts to review for a reason, or takes it away when
// it cannot be told: a zero would be taken for "nothing to review".
func countReview(ans map[string]any, reason string, acls *securityRead, goneTold bool, items []struct {
	Review []security.Review `json:"review"`
}, total int) {
	n, reviewed := 0, false
	for _, it := range items {
		reviewed = reviewed || it.Review != nil
		if slices.ContainsFunc(it.Review, func(v security.Review) bool { return string(v.Reason) == reason }) {
			n++
		}
	}
	delete(ans, "total")
	switch {
	case acls != nil && acls.unreadable() != "" && !reviewed:
		ans["total_not_known"] = "The ACLs are not read: " + acls.unreadable()
	case reason == string(security.ReviewGoneTopic) && !goneTold:
		ans["total_not_known"] = "Koncierge cannot tell which ACLs name a topic that is gone."
	case total > len(items):
		ans["total_not_known"] = fmt.Sprintf("Only %d of %d accounts were looked at.", len(items), total)
	default:
		ans["total"] = n
	}
}

// apiName is the parameter of the API for a filter of the screen: the quotas are filtered on
// the screen by entity, and in the API by type.
func apiName(filter string) string {
	if filter == "entity" {
		return "type"
	}
	return filter
}

// listHint says what to use when a filter that a list does not take is the one asked for.
func listHint(f string) string {
	if f == "topic" {
		return "; q finds a topic by its name"
	}
	return ""
}

// healthValues are the values that health takes, over the lists: each list takes its own.
func healthValues() []string {
	return append(slices.Clone(topicHealths), diag.StateWarn, diag.StateBad)
}

// teamsAddress reads what the screen teams takes: the axis (by team is the default), the table, the band opened or the teams kept
// (- for what no team owns), the type of the objects and the object chosen. The former views are translated.
func teamsAddress(a args, q url.Values) error {
	by, view := "", ""
	if a.given("by") {
		v, err := text(a, "by")
		if err != nil {
			return err
		}
		switch by = strings.ToLower(v); by {
		case "team", "object", "":
		default:
			return fmt.Errorf("by must be team or object for the screen teams")
		}
	}
	if a.given("as") {
		v, err := text(a, "as")
		if err != nil {
			return err
		}
		switch strings.ToLower(v) {
		case "table", "portfolios": // the portfolios are the table of the teams
			view = "table"
		case "objects", "list":
			by = "object"
		case "flow", "":
		default:
			return fmt.Errorf("as must be table for the screen teams (the drawing is the default)")
		}
	}
	// The objects are a table: the view is written only by team.
	if by == "object" {
		q.Set("by", by)
	} else if view != "" {
		q.Set("as", view)
	}
	if a.given("type") {
		v, err := text(a, "type")
		if err != nil {
			return err
		}
		v = strings.ToLower(v)
		if by != "object" {
			return fmt.Errorf("type is read by the screen teams only with by=object")
		}
		if v != "topic" && v != "group" {
			return fmt.Errorf("type must be topic or group for the objects of the screen teams (the accounts of a team are on the screen accounts, with team)")
		}
		q.Set("type", v)
	}
	if a.given("team") {
		v, err := text(a, "team")
		if err != nil {
			return err
		}
		if v != "" {
			q.Set("team", v)
		}
	}
	if a.given("open") {
		v, err := text(a, "open")
		if err != nil {
			return err
		}
		kind, name, _ := strings.Cut(v, ":")
		full := map[string]string{"team": "team", "t": "topic", "g": "group"}[kind]
		if full == "" || name == "" {
			return fmt.Errorf("open must be team:<name>, t:<topic> or g:<group> for the screen teams")
		}
		q.Set("lu", full+":"+name)
	}
	return nil
}

// notesAddress reads the axis (by object is the default), the table, the search, the subject and the keyword of the screen
// notes: about and kw are filters of the screen, not of the lists. The former views are translated.
func notesAddress(a args, q url.Values) error {
	if a.given("by") {
		v, err := text(a, "by")
		if err != nil {
			return err
		}
		switch strings.ToLower(v) {
		case "subject", "keyword":
			q.Set("by", strings.ToLower(v))
		case "object", "":
		default:
			return fmt.Errorf("by must be object, subject or keyword for the screen notes")
		}
	}
	if a.given("as") {
		v, err := text(a, "as")
		if err != nil {
			return err
		}
		switch strings.ToLower(v) {
		case "table":
			q.Set("as", "table")
		case "subjects":
			q.Set("by", "subject")
		case "list":
			q.Set("by", "subject")
			q.Set("as", "table")
		case "keywords":
			q.Set("by", "keyword")
		case "":
		default:
			return fmt.Errorf("as must be table for the screen notes (the drawing is the default)")
		}
	}
	for _, name := range []string{"q", "about", "kw"} {
		if !a.given(name) {
			continue
		}
		v, err := text(a, name)
		if err != nil {
			return err
		}
		if name == "about" && v != "general" && !(strings.HasPrefix(v, "team:") || strings.HasPrefix(v, "cluster:")) || strings.HasSuffix(v, ":") {
			return fmt.Errorf("about must be general, team:<name> or cluster:<id> for the screen notes")
		}
		if v != "" {
			q.Set(name, v)
		}
	}
	return nil
}
