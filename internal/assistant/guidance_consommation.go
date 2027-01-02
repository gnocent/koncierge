package assistant

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
)

// The parameters of open_screen proper to the domain of consumption (web/src/lib/tree/consommation.json): those that a
// single domain reads. The ones shared by several domains stay in guidance.go.
var paramsConsommation = map[string]any{
	"app":            prop("string", "The Kafka Streams application, for the screen stream."),
	"view":           enum("Screen moves: time, table (the partitions; with by=past the jobs); the drawing is the default. Screen compare: table; the drawing is the default. Screen versions: table; the drawing is the default, without a value. Screen settings: versions (the versions of the settings) or exchange (export and import); the sections are the default. Screen clusters: dense (the Compacte) or table (the Table); the blocks are the default. Screen flow: path (the end to end axis: producers, topics, brokers, consumers and consumer groups in one chain; the drawing by family is the default). Screen connector: the pane of its sheet (flow, config or history; none for its summary). The view of a consumer group, six panes: flow (Activity, the thread of the group, the default), description (Description: what the group is, its identity, flow, roles and clients, assignment and essential settings), topics (Retard, the lag of the topics read), members (Membres), access (Réglages, the settings), activity (History, the changes over time); messages and time, of before the tabs, open members and topics; of a Kafka Streams application (screen stream): summary or members, none (or activity) for its health."+topicViewsText, append(allViews(), "path")...),
	"sub":            enum("The sub-view of a consumer group under its view. View topics (Retard): treemap (the view 'Par topic', by default), time (the lag in time), retention (the corridor of the retention), curves and heatmap (the lag over time), messages (the table). View members (Membres): balance (the balance, the default when the distribution has an object), treemap, machines, time, messages. The others fall back on the one of office.", groupSubs...),
	"member":         prop("string", "Screen flow with view=path: one consumer shown alone, written <consumer group>/<member id> (the member ids are those of the screen group, view members)."),
	"physical":       prop("boolean", "The physical view of the flow: its middle stage is the brokers (by rack at the level of the cluster) instead of the partitions of the topic zoomed (logical view)."),
	"members":        prop("boolean", "The members of the consumer groups in the flow (the switch « Détail des consommateurs »): a column of members before the consumer groups; on by default when the flow is zoomed on a consumer group."),
	"state":          enum("List groups: their state in Kafka. Screen approvals: the state of the requests (pending is the default, then running, executed, failed, refused, withdrawn, expired, all). Screen connect: only the connectors in this state (FAILED: the connector or one of its tasks).", stateValues()...),
	"trend":          enum("List groups: only those whose lag rises, stays (within 5 % of what is produced) or falls, or that are up to date.", groupTrends...),
	"host":           prop("string", "List groups: those with a member on this client address (10.20.3.14). List acls: only the ACLs limited to this address, to the letter; * for those with no limit of machine."),
	"net":            prop("string", "List groups: those with a member in this sub-network (10.20.3.0/24, fd00:10:5::/48)."),
	"coordinator":    prop("string", "List groups: those that this broker coordinates, by its identifier (7)."),
	"connect":        prop("string", "Screen connect: the Kafka Connect cluster whose connectors the list keeps (in= in the address), by its name as connectors gives it. Screen connector: the Kafka Connect cluster of the connector; may be left out when the connector name is found in one cluster only. Screen connect with peek: idem."),
	"connector":      prop("string", "Screen connector: the connector, by its exact name as connectors gives it; its sheet opens (the view: flow, config or history; none for its summary)."),
	"peek":           prop("string", "Screen connect: the connector whose summary opens on the right of the list, by its exact name as connectors gives it (connect then says which Connect cluster, when two have the name); the list stays."),
	"connect_health": prop("string", "Screen connect: the Kafka Connect cluster whose health opens on the right (health= in the address), by its name as connectors gives it. Not health, which is the level of the lists."),
	"class":          prop("string", "Screen connect: only the connectors of this class (connector.class), as connectors takes it."),
	"sort":           enum("Screen connect: the order of the list; health (what is wrong first) is the default and sets nothing. lag is the lag of the consumer group of a sink. Screen clusters: sick (the sickest first, the default and sets nothing), env, name, activity.", sortValues()...),
	"balance":        enum("List groups: how the load is shared between the members: balanced, unbalanced, idle (a member has no partition), no_member, unmeasured (the rates are not known), not_applicable (a share or manual group).", groupBalances...),
}

// The list of the groups is a drawing, the view of office, or the table; by is the axis of the drawing, absent for one row a consumer group.
var (
	groupListViews = []string{"table"}
	groupListAxes  = []string{"host", "subnet", "broker", "topic", "size"}
	// The views that the list had before: still accepted, written as the page now reads them.
	groupListFormerViews = []string{"blocks", "time", "topology"}
)

// connectStates are the states of a connector that the tool connectors and the screen connect filter on.
var connectStates = []string{"FAILED", "PAUSED", "RUNNING", "OTHER"}

// connectSorts are the orders of the connectors that the tool connectors and the screen connect share; health is the one of office.
var connectSorts = []string{"health", "failed_tasks", "failures", "lag", "name"}

// sortValues are the values of sort: those of connect and those of the screen clusters, without a duplicate.
func sortValues() []string {
	v := slices.Clone(connectSorts)
	for _, x := range parcSorts {
		if !slices.Contains(v, x) {
			v = append(v, x)
		}
	}
	return v
}

// connectorPanes are the panes of the sheet of a connector besides its summary (the one of office, no view).
var connectorPanes = []string{"flow", "config", "history"}

// connectorAddress checks and writes the screen connector: the sheet of a connector (view = flow, config or history, none for its
// summary), found in the collection under its Connect cluster. It gives the path after the cluster.
func connectorAddress(x *exec, a args, id string, q url.Values) (string, error) {
	connector, connectName := strings.TrimSpace(a.str("connector")), strings.TrimSpace(a.str("connect"))
	if connector == "" {
		return "", fmt.Errorf("connector is required for the screen connector (its name, as connectors gives it)")
	}
	if v := a.str("view"); v != "" {
		if !slices.Contains(connectorPanes, v) {
			return "", fmt.Errorf("view must be one of %v for the screen connector (omit it for the summary)", connectorPanes)
		}
		q.Set("view", v)
	}
	connectName, err := resolveConnect(x, id, connectName, connector)
	if err != nil {
		return "", err
	}
	return "/connect/" + esc(connectName) + "/" + esc(connector), nil
}

// resolveConnect checks a connector in the collection and gives its Kafka Connect cluster: the one named, or, when none is, the only
// cluster that has a connector of this name (several: refused with their names; none: not_found with how to find the connectors).
func resolveConnect(x *exec, id, connectName, connector string) (string, error) {
	if connectName == "" {
		var r connectList
		if err := x.get("/clusters/"+esc(id)+"/connect", url.Values{"q": {connector}, "limit": {"1000"}}, &r); err != nil {
			return "", err
		}
		var within []string
		for _, it := range r.Items {
			if it.Name == connector && !slices.Contains(within, it.Connect) {
				within = append(within, it.Connect)
			}
		}
		switch len(within) {
		case 0:
			text := fmt.Sprintf("not_found: no connector named %s in the Kafka Connect of %s: connectors without connector lists them (q filters them)", connector, id)
			return "", &apiFailure{code: "not_found", msg: "unknown connector", text: text}
		case 1:
			connectName = within[0]
		default:
			return "", fmt.Errorf("a connector named %s exists in several Kafka Connect clusters (%s): give connect", connector, strings.Join(within, ", "))
		}
	}
	if err := x.get("/clusters/"+esc(id)+"/connect/"+esc(connectName)+"/"+esc(connector), nil, nil); err != nil {
		return "", hint(err, "connectors without connector lists the connectors and their Kafka Connect cluster")
	}
	return connectName, nil
}

// connectAddress writes the address of the screen connect: as is workers or table (the tiles are the default and set nothing),
// then the filters of the list, with the names and the values of the tool connectors: q, state, type.
func connectAddress(x *exec, a args, id string, q url.Values) error {
	if v := a.str("as"); v != "" {
		if v != "table" && v != "workers" {
			return fmt.Errorf("as of the screen connect must be workers or table (the tiles are the default)")
		}
		q.Set("as", v)
	}
	if a.given("q") {
		v, err := text(a, "q")
		if err != nil {
			return err
		}
		q.Set("q", v)
	}
	if a.given("state") {
		v := strings.ToUpper(strings.TrimSpace(a.str("state")))
		if !slices.Contains(connectStates, v) {
			return fmt.Errorf("state of the screen connect must be one of %v", connectStates)
		}
		q.Set("state", v)
	}
	if a.given("type") {
		v := strings.ToLower(strings.TrimSpace(a.str("type")))
		if v != "source" && v != "sink" {
			return fmt.Errorf("type of the screen connect must be one of [source sink]")
		}
		q.Set("type", v)
	}
	if a.given("class") {
		v, err := text(a, "class")
		if err != nil {
			return err
		}
		q.Set("class", v)
	}
	if v := strings.TrimSpace(a.str("peek")); v != "" {
		if strings.TrimSpace(a.str("connect_health")) != "" {
			return fmt.Errorf("peek and connect_health cannot go together on the screen connect: the summary of a connector would hide the health of the Kafka Connect cluster")
		}
		// The connector is checked like the one of the screen connector; connect= is always written, the one of the connector
		// (in= already narrows the list).
		c, err := resolveConnect(x, id, strings.TrimSpace(a.str("connect")), v)
		if err != nil {
			return err
		}
		q.Set("peek", v)
		q.Set("connect", c)
	}
	if a.given("sort") {
		v := strings.ToLower(strings.TrimSpace(a.str("sort")))
		if !slices.Contains(connectSorts, v) {
			return fmt.Errorf("sort of the screen connect must be one of %v", connectSorts)
		}
		if v != "health" {
			q.Set("sort", v)
		}
	}
	return nil
}

// connectClusters writes in= and health= of the screen connect: the Kafka Connect clusters that the collection knows, the same that
// the tool connectors names. A name it does not know is refused with the ones it knows.
func connectClusters(x *exec, a args, id string, q url.Values) error {
	for _, f := range []struct{ arg, param string }{{"connect", "in"}, {"connect_health", "health"}} {
		name := strings.TrimSpace(a.str(f.arg))
		if name == "" {
			continue
		}
		var r connectList
		if err := x.get("/clusters/"+esc(id)+"/connect", url.Values{"limit": {"1"}}, &r); err != nil {
			return err
		}
		var known []string
		for _, c := range r.Clusters {
			known = append(known, c.Name)
		}
		if !slices.Contains(known, name) {
			if len(known) == 0 {
				return fmt.Errorf("%s: %s declares no Kafka Connect, or none is read yet", f.arg, id)
			}
			return fmt.Errorf("%s: no Kafka Connect named %q in %s: %s", f.arg, name, id, strings.Join(known, ", "))
		}
		q.Set(f.param, name)
	}
	return nil
}
