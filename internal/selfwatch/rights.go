package selfwatch

import (
	"cmp"
	"slices"
	"strings"

	"koncierge/internal/security"
)

// The rights of Koncierge, as a calculation and nothing else: from what the brokers say that the account may do (the operations
// authorized, read rarely, see rights_loop.go) and from the refusals that the collection met, it says for each function of Koncierge
// whether it is complete, degraded, closed, or unknown. It tries no gesture and reads no ACL. A right that Koncierge cannot establish is
// "unknown", never "missing": "missing" needs a proof (an operation absent from the answer of a broker, or a refusal the collection met).

// NeedState is what is known of one right.
type NeedState string

const (
	NeedGranted NeedState = "granted"
	NeedMissing NeedState = "missing"
	// NeedPartial is a right that holds for some of the objects seen and not for others (or that a refusal met on a part).
	NeedPartial NeedState = "partial"
	NeedUnknown NeedState = "unknown"
)

// FunctionState is what is known of one function.
type FunctionState string

const (
	FnComplete FunctionState = "complete" // every right it asks is there
	FnDegraded FunctionState = "degraded" // a right is missing or partial: it works in part
	FnClosed   FunctionState = "closed"   // every right it asks is missing
	FnUnknown  FunctionState = "unknown"  // a right cannot be established, none is missing
	FnOff      FunctionState = "off"      // a service that the cluster does not use
	// FnShut is a gesture that the configuration of the cluster closed (actions.enabled off): on purpose, so it is no degradation. It is counted
	// apart, its rights are shown for information, and they enter neither "what is missing" nor the lines to copy.
	FnShut FunctionState = "shut"
)

// The evidence of a right that is not unknown.
const (
	EvidenceAuthorized = "authorized" // the brokers list the operation (or its absence) among the ones that they authorize
	EvidenceRefused    = "refused"    // the collection met a refusal
)

// AuthorizedReading is what the brokers said, as plain values: the operations authorized on the cluster, on the topics seen and on a
// sample of the groups. A part that was not reported is not known (its flag is false), which is not the same as an empty list.
type AuthorizedReading struct {
	// At is the date of the reading (ms).
	At int64 `json:"at"`
	// Err says why the reading is partial, or why nothing could be read ("" when all came): a part that the brokers did not answer in time.
	Err string `json:"err,omitempty"`
	// NoTopology says that the reading was made before the collection had a topology: it knew no group, and is made again when one comes.
	NoTopology bool `json:"-"`

	Cluster      []string            `json:"cluster,omitempty"`
	ClusterKnown bool                `json:"cluster_known"`
	Topics       map[string][]string `json:"-"`
	TopicsKnown  bool                `json:"topics_known"`
	Groups       map[string][]string `json:"-"`
	GroupsKnown  bool                `json:"groups_known"`
	// GroupsAsked is the size of the sample of groups, GroupsTotal how many groups the collection describes.
	GroupsAsked int `json:"groups_asked"`
	GroupsTotal int `json:"groups_total"`
}

// RightsInput is what the rights of one cluster are computed from.
type RightsInput struct {
	ID, Name string
	Sim      bool
	Started  bool
	// Actions says that the gestures are open on this cluster (the configuration).
	Actions bool
	// GesturesShut says that the configuration closed them: a gesture is then "shut" (on purpose), not degraded or closed for want of a right.
	GesturesShut bool
	// Reading is nil when the brokers were not asked (a simulator that does not answer, a cluster that did not start).
	Reading *AuthorizedReading
	// Account is the Kafka account of Koncierge ("" when not known), SuperUser whether it is in super.users (nil: the brokers do not say).
	// Both are for the session of a super administrator alone: see Rights.ForReader.
	Account   string
	SuperUser *bool
	// Refused are the rights that the collection met a refusal for (the cells of the health).
	Refused []Right
	// Cells give the state of the services that need no ACL (Connect, the registry).
	Cells []Cell
	// SchemaTopic is the topic of the registry that Koncierge reads to date the schemas (schema_registry.history_topic): the function
	// schema-history asks its rights on that one. Empty: none is read, and the function is off. SchemaDenied says that the reading of it
	// was refused, which proves both Describe and Read missing (Kafka answers the same refusal for a topic that does not exist).
	SchemaTopic  string
	SchemaDenied bool
}

// NeedView is one right of a function, as it is known.
type NeedView struct {
	Need
	State NeedState `json:"state"`
	// Evidence says how a granted, missing or partial right is known: authorized or refused ("" when unknown).
	Evidence string `json:"evidence,omitempty"`
	// Have and Of say, for a right on a set of objects (topics, groups), how many of the objects seen hold it.
	Have int `json:"have,omitempty"`
	Of   int `json:"of,omitempty"`
}

// FunctionRights is one function of Koncierge with the state of each right it asks.
type FunctionRights struct {
	ID    string        `json:"id"`
	Group string        `json:"group"`
	State FunctionState `json:"state"`
	Needs []NeedView    `json:"needs"`
	// Copy are the lines of kafka-acls that grant what is missing or partial, to copy: the account of Koncierge is a placeholder.
	Copy []string `json:"copy,omitempty"`
}

// RightView is one distinct right of a cluster, with the functions that ask it.
type RightView struct {
	NeedView
	// Functions are the ids of the functions that ask this right, in the order of the table.
	Functions []string `json:"functions"`
	// Copy are the lines of kafka-acls that grant it, when it is among the rights that are missing on the cluster.
	Copy []string `json:"copy,omitempty"`
}

// needOrder ranks the states: what is lacking first, what is held last.
var needOrder = map[NeedState]int{NeedMissing: 0, NeedPartial: 1, NeedUnknown: 2, NeedGranted: 3}

// distinctRights turns the rights of the functions round: each right once, with its functions, what is lacking first and then what
// touches the most functions. missing are the rights that get a line to copy (those of a gesture shut on purpose are not among them).
func distinctRights(functions []FunctionRights, missing []Need) []RightView {
	out := []RightView{}
	at := map[Need]int{}
	for _, f := range functions {
		for _, n := range f.Needs {
			i, seen := at[n.Need]
			if !seen {
				i = len(out)
				at[n.Need] = i
				v := RightView{NeedView: n, Functions: []string{}}
				if slices.Contains(missing, n.Need) {
					v.Copy = ACLLines([]Need{n.Need})
				}
				out = append(out, v)
			}
			out[i].Functions = append(out[i].Functions, f.ID)
		}
	}
	slices.SortStableFunc(out, func(a, b RightView) int {
		return cmp.Or(cmp.Compare(needOrder[a.State], needOrder[b.State]), cmp.Compare(len(b.Functions), len(a.Functions)))
	})
	return out
}

// RightsCounts counts the functions of a cluster by state.
type RightsCounts struct {
	Complete int `json:"complete"`
	Degraded int `json:"degraded"`
	Closed   int `json:"closed"`
	Unknown  int `json:"unknown"`
	// Shut counts the gestures that the configuration closed: on purpose, not a lack of right.
	Shut int `json:"shut"`
}

// ClusterRights is the state of the rights of Koncierge on a cluster.
type ClusterRights struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Sim     bool   `json:"sim,omitempty"`
	Actions bool   `json:"actions"`
	// ReadAt is the date of the last reading of the authorized operations (ms), 0 when never; Err why the last attempt failed;
	// Readable says whether this cluster can be asked at all (a simulator that does not answer cannot).
	ReadAt int64  `json:"read_at"`
	Err    string `json:"err,omitempty"`
	// ErrKind says what kind of failure Err is, for the screen to word it: "timeout" (the brokers did not answer in time) or "partial" (a part
	// of the answer is missing: the reading kept is the last complete one, or this partial one when there is none).
	ErrKind  string `json:"err_kind,omitempty"`
	Readable bool   `json:"readable"`
	// NextAt is when the next reading is due (ms), 0 when not planned; RefreshAt when "recheck now" is allowed again.
	NextAt    int64 `json:"next_at,omitempty"`
	RefreshAt int64 `json:"refresh_at,omitempty"`
	// Sample says how many groups the authorized operations were asked of, out of how many the collection describes (0, 0 when none).
	GroupsAsked int `json:"groups_asked"`
	GroupsTotal int `json:"groups_total"`
	// Topics is how many topics the brokers reported with their operations.
	Topics    int              `json:"topics"`
	Counts    RightsCounts     `json:"counts"`
	Functions []FunctionRights `json:"functions"`
	// Missing lists, once each, the rights that are missing or partial on the cluster; Copy the lines of kafka-acls that grant all of them.
	Missing []Need   `json:"missing"`
	Copy    []string `json:"copy"`
	// Rights are the same rights the other way round: each distinct one with the functions that ask it, sorted for the screen.
	Rights []RightView `json:"rights"`
	// Account and SuperUser are set by Rights.ForReader only, from what is kept out of the JSON: nothing else that writes these rights
	// (the diagnostic bundle) can tell them.
	Account   string `json:"account,omitempty"`
	SuperUser *bool  `json:"super_user,omitempty"`
	account   string
	superUser *bool
}

// ComputeRights says, from what the brokers and the collection said, the state of every function of Koncierge on a cluster.
func ComputeRights(in RightsInput) ClusterRights {
	out := ClusterRights{ID: in.ID, Name: in.Name, Sim: in.Sim, Actions: in.Actions, Functions: []FunctionRights{}, Missing: []Need{}, Copy: []string{}, Rights: []RightView{}, account: in.Account, superUser: in.SuperUser}
	rd := in.Reading
	if rd != nil {
		out.ReadAt, out.Err = rd.At, rd.Err
		out.GroupsAsked, out.GroupsTotal, out.Topics = rd.GroupsAsked, rd.GroupsTotal, len(rd.Topics)
	}
	cells := map[Source]Cell{}
	for _, c := range in.Cells {
		cells[c.Source] = c
	}
	var missing []Need
	for _, f := range Functions {
		fr := FunctionRights{ID: f.ID, Group: f.Group, Needs: []NeedView{}}
		shut := in.GesturesShut && f.Group == "write"
		refused := in.Refused
		fneeds := f.Needs
		if f.ID == "schema-history" {
			if in.SchemaTopic == "" {
				fr.State = FnOff
				out.Functions = append(out.Functions, fr)
				continue
			}
			fneeds = slices.Clone(f.Needs)
			for i := range fneeds {
				fneeds[i].Name = in.SchemaTopic
			}
			if in.SchemaDenied {
				refused = append(slices.Clone(refused), Right{Operation: "Describe", Resource: "Topic " + in.SchemaTopic}, Right{Operation: "Read", Resource: "Topic " + in.SchemaTopic})
			}
		}
		for _, n := range fneeds {
			nv := resolveNeed(n, rd, refused)
			fr.Needs = append(fr.Needs, nv)
			if !shut && (nv.State == NeedMissing || nv.State == NeedPartial) {
				missing = append(missing, n)
			}
		}
		fr.State = functionState(f, fr.Needs, cells, in.Started)
		if shut {
			fr.State = FnShut
		}
		fr.Copy = ACLLines(func() []Need {
			if shut {
				return nil
			}
			var ns []Need
			for _, nv := range fr.Needs {
				if nv.State == NeedMissing || nv.State == NeedPartial {
					ns = append(ns, nv.Need)
				}
			}
			return ns
		}())
		switch fr.State {
		case FnComplete:
			out.Counts.Complete++
		case FnDegraded:
			out.Counts.Degraded++
		case FnClosed:
			out.Counts.Closed++
		case FnUnknown:
			out.Counts.Unknown++
		case FnShut:
			out.Counts.Shut++
		}
		out.Functions = append(out.Functions, fr)
	}
	for _, n := range missing {
		if !slices.Contains(out.Missing, n) {
			out.Missing = append(out.Missing, n)
		}
	}
	out.Rights = distinctRights(out.Functions, out.Missing)
	out.Copy = ACLLines(out.Missing)
	if out.Copy == nil {
		out.Copy = []string{}
	}
	return out
}

// functionState folds the state of the rights of a function into its own. A function that asks no ACL (the connection, the REST services)
// is judged by what its source says.
//
// Nothing is "complete" that nothing proves: a cluster that was never joined has no connection to speak of, and a simulated cluster has no
// Connect or registry that answered (its cells are simulated), so those are "unknown".
func functionState(f Function, needs []NeedView, cells map[Source]Cell, started bool) FunctionState {
	if len(needs) == 0 {
		src := map[string]Source{"connect": SrcConnect, "registry": SrcRegistry}[f.ID]
		if src == "" {
			if !started {
				return FnUnknown
			}
			return FnComplete // the connection asks nothing
		}
		c, ok := cells[src]
		switch {
		case !ok || c.State == StateOff:
			return FnOff
		case c.State == StateDenied:
			return FnClosed
		case !started:
			return FnUnknown
		case c.State == StateOK || c.State == StateLate || c.State == StatePartial:
			return FnComplete
		}
		return FnUnknown
	}
	var granted, missing, partial, unknown int
	for _, n := range needs {
		switch n.State {
		case NeedGranted:
			granted++
		case NeedMissing:
			missing++
		case NeedPartial:
			partial++
		default:
			unknown++
		}
	}
	switch {
	case missing == len(needs):
		return FnClosed
	case missing > 0 || partial > 0:
		return FnDegraded
	case unknown > 0:
		return FnUnknown
	}
	return FnComplete
}

// alternatives are the rights that stand for another: Kafka authorizes CreateTopics on Create on the cluster first, then on Create on the topic,
// so that the right on the cluster is enough (the plan: "Create on Topic, or on Cluster").
var alternatives = map[Need]Need{
	need("Create", "Topic"): need("Create", "Cluster"),
}

// resolveNeed says what is known of one right, counting the right that may stand for it.
func resolveNeed(n Need, rd *AuthorizedReading, refused []Right) NeedView {
	v := resolveOne(n, rd, refused)
	alt, ok := alternatives[n]
	if !ok || v.State == NeedGranted {
		return v
	}
	a := resolveOne(alt, rd, refused)
	switch {
	case a.State == NeedGranted:
		v.State, v.Evidence, v.Have, v.Of = NeedGranted, a.Evidence, 0, 0
	case a.State == NeedUnknown && (v.State == NeedMissing || v.State == NeedPartial):
		// The right on the cluster may be held: what is lacking on the topics is not a proof.
		v.State, v.Evidence, v.Have, v.Of = NeedUnknown, "", 0, 0
	}
	return v
}

// resolveOne says what is known of one right. A refusal met by the collection is a proof that the right is missing (partial when the
// brokers list it for the objects they gave); otherwise only the operations that the brokers authorize can say.
func resolveOne(n Need, rd *AuthorizedReading, refused []Right) NeedView {
	v := NeedView{Need: n, State: NeedUnknown}
	if rd != nil {
		switch n.Resource {
		case "Cluster":
			if rd.ClusterKnown {
				v.State, v.Evidence = clusterState(rd.Cluster, n.Operation), EvidenceAuthorized
				if v.State == NeedUnknown {
					v.Evidence = ""
				}
			}
		case "Topic":
			if !rd.TopicsKnown {
				break
			}
			if n.Name != "" && n.Name != "*" {
				// A named topic that the brokers do not list is not described: nothing is known of it.
				if ops, ok := rd.Topics[n.Name]; ok {
					v.State, v.Evidence = stateOf(slices.Contains(ops, n.Operation)), EvidenceAuthorized
				}
				break
			}
			v.State, v.Have, v.Of = countOps(rd.Topics, n.Operation, true)
			if v.State != NeedUnknown {
				v.Evidence = EvidenceAuthorized
			}
		case "Group":
			if !rd.GroupsKnown {
				break
			}
			// A group that was described is not thereby known to hold Describe when the collection met refusals on others: no shortcut.
			v.State, v.Have, v.Of = countOps(rd.Groups, n.Operation, false)
			if v.State != NeedUnknown {
				v.Evidence = EvidenceAuthorized
			}
		}
	}
	for _, r := range refused {
		if r.Operation != n.Operation || !sameResource(r.Resource, n) {
			continue
		}
		switch v.State {
		case NeedGranted:
			v.State, v.Evidence = NeedPartial, EvidenceRefused
			if v.Have == v.Of {
				// Held by every object that was asked, refused on others that were not: no count to give ("198 of 198" is no part).
				v.Have, v.Of = 0, 0
			}
		case NeedUnknown:
			v.State, v.Evidence = NeedMissing, EvidenceRefused
		}
		break
	}
	return v
}

// clusterState says whether an operation is held on the cluster, from what DescribeCluster listed. A broker answers an empty list to an account
// that may not Describe the cluster: then an operation absent from the list is no proof of anything (the account may hold DescribeConfigs and
// nothing else), so it is unknown; Describe itself is missing.
func clusterState(ops []string, op string) NeedState {
	switch {
	case slices.Contains(ops, op):
		return NeedGranted
	case op == "Describe" || slices.Contains(ops, "Describe"):
		return NeedMissing
	}
	return NeedUnknown
}

// sameResource says whether a refusal ("Topic", "Topic __consumer_offsets") is about the resource of a right.
func sameResource(res string, n Need) bool {
	kind, name, _ := strings.Cut(res, " ")
	if kind != n.Resource {
		return false
	}
	return name == "" || name == n.Name || (n.Name == "" || n.Name == "*") && name == "*"
}

func stateOf(has bool) NeedState {
	if has {
		return NeedGranted
	}
	return NeedMissing
}

// countOps says, over the objects seen, how many hold an operation: all (granted), none (missing), some (partial); unknown when none was seen.
func countOps(by map[string][]string, op string, describeIsHeld bool) (NeedState, int, int) {
	if len(by) == 0 {
		return NeedUnknown, 0, 0
	}
	have := 0
	for _, ops := range by {
		if slices.Contains(ops, op) {
			have++
		}
	}
	// A topic that is listed has been described: Describe is held by every one that is seen.
	if op == "Describe" && describeIsHeld {
		have = len(by)
	}
	switch {
	case have == len(by):
		return NeedGranted, have, len(by)
	case have == 0:
		return NeedMissing, 0, len(by)
	}
	return NeedPartial, have, len(by)
}

// ACLPlaceholder is the account of Koncierge in the lines to copy: the health of Koncierge does not know the principal that the brokers see.
const ACLPlaceholder = "User:<koncierge-account>"

// ACLLines writes the lines of kafka-acls that grant the rights given: one line per resource, the operations together, each a
// command as security.ACLCommands writes it (the admin account of the tool, the names between apostrophes). The bootstrap address is a
// placeholder; the principal too.
func ACLLines(needs []Need) []string {
	order := map[security.ResourceType]int{security.Cluster: 0, security.Topic: 1, security.Group: 2}
	var acls []security.ACL
	for _, n := range needs {
		a := security.ACL{Pattern: security.Literal, Principal: ACLPlaceholder, Host: security.Wildcard,
			Operation: security.Operation(n.Operation), Permission: security.Allow}
		switch n.Resource {
		case "Cluster":
			a.ResourceType, a.Name = security.Cluster, security.ClusterName
		case "Topic":
			a.ResourceType, a.Name = security.Topic, n.Name
			if n.Name == "" {
				a.Name = security.Wildcard
			}
		case "Group":
			a.ResourceType, a.Name = security.Group, security.Wildcard
		}
		acls = append(acls, a)
	}
	slices.SortStableFunc(acls, func(a, b security.ACL) int {
		return cmp.Or(order[a.ResourceType]-order[b.ResourceType], strings.Compare(a.Name, b.Name), strings.Compare(string(a.Operation), string(b.Operation)))
	})
	var out []string
	for _, c := range security.ACLCommands(ACLBroker, acls, false) {
		out = append(out, security.OneLine(c))
	}
	return out
}

// ACLBroker is the address of the brokers in the lines to copy: Koncierge does not write the one of the cluster there.
const ACLBroker = "<broker:port>"
