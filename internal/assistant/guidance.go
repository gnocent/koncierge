package assistant

import (
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
)

// The guidance: the model names a screen and what to show on it with typed
// arguments, the server builds the address (the model never writes one),
// checks that the object exists, and the panel opens it. Over MCP the link
// is given to the person.

// screens are the screens that open_screen knows: their path, and what
// may be shown on them.
var screens = map[string]struct {
	needs   string   // the argument naming the object: topic, group, broker, rack, machine
	anchors []string // zones that ?hl= outlines (data-anchor in the UI)
	path    string   // the path after the cluster, for the screens with no object (its query is set in openScreen)
	global  bool     // a screen outside any cluster: path is the whole address
}{
	"overview": {anchors: []string{"problems", "map"}},
	"flow":     {},
	"topic":    {needs: "topic", anchors: []string{"flow"}},
	"group":    {needs: "group", anchors: []string{"flow"}},
	"broker":   {needs: "broker", anchors: []string{"figures", "disks", "curves"}},
	"rack":     {needs: "rack", anchors: []string{"map"}},
	"machine":  {needs: "machine", anchors: []string{"map"}},
	"events":   {},
	"journal":  {},
	"alerts":   {},
	"moves":    {},
	"note":     {needs: "note"},
	// The screens of a cluster without an object, by their path.
	"compare":    {path: "/compare"},
	"messages":   {path: "/messages"},
	"schemas":    {path: "/schemas"},
	"streams":    {path: "/streams"},
	"stream":     {needs: "app"},
	"connect":    {path: "/connect"},
	"connector":  {needs: "connector"},
	"operations": {path: "/operations"},
	"versions":   {path: "/versions"},
	"spread":     {path: "/spread"},
	"replays":    {path: "/replays"},
	"approvals":  {path: "/approvals"},
	"cleanup":    {path: "/cleanup"},
	"checks":     {path: "/checks"},
	"teams":      {path: "/org"},
	"notes":      {path: "/org"},
	// The screens of Koncierge itself, outside any cluster.
	"clusters":  {path: "/", global: true},
	"audit":     {path: "/audit", global: true},
	"settings":  {path: "/settings", global: true},
	"courriers": {path: "/courriers", global: true},
	"health":    {path: "/koncierge/health", global: true},
	"rights":    {path: "/koncierge/rights", global: true},
	// The lists, with their filters (guidance_lists.go).
	"topics":   {},
	"groups":   {},
	"families": {},
	"acls":     {},
	"accounts": {},
	"quotas":   {},
}

var (
	// The panes of a group (the six tabs of the page), then the values of before the tabs, which the page still reads (messages and time are
	// aliases of members and topics).
	groupViews = []string{"flow", "description", "topics", "members", "access", "activity", "messages", "time", "history", "retention", "rebalances"}
	// The sub-views the page reads under a pane (sub=): the lag of the topics and the members, the retention, the curves and the heatmap of the lag, the balance of the members.
	groupSubs = []string{"treemap", "machines", "time", "messages", "retention", "curves", "heatmap", "balance", "flow"}
	// The values of before the tabs that the page no longer reads as an alias, with the pane and the sub-view of v34 where their content lives.
	groupLegacyViews = map[string][2]string{"history": {"topics", "curves"}, "retention": {"topics", "retention"}, "rebalances": {"activity", ""}}
	// The panes of a Kafka Streams application; its health is the one of office, which needs no view.
	streamViews = []string{"summary", "members", "activity"}
)

func screenNames() []string { return sortedKeys(screens) }

func guidanceTool() *Tool {
	return &Tool{
		Name: "open_screen",
		Description: "Opens a screen of Koncierge for the person, at the right place. The screens, by domain: physical view: overview (a cluster, with a problem " +
			"highlighted on the map of health cards), rack, machine, broker, moves (the reassignments), compare (two dates); " +
			"data: topics (list), families (list), topic (on one of its tabs), messages, schemas; consumption: flow, groups (list), " +
			"group (on one of its views), streams (list), stream (one application, app), connect (the list of the connectors), connector (one connector, on its flow, config or history); operations: alerts, events, " +
			"operations, replays, approvals, cleanup (the topics and consumer groups that no longer serve), checks (the settings that differ or are risky), journal; organization: teams, acls, accounts, quotas (lists of the security), notes (what is written of each topic and consumer group, or the notes by subject or keyword), note (a note " +
			"of the organization, from the guide); outside any cluster: settings, audit, courriers, health (of Koncierge), rights. " +
			"Use it when the person should look at " +
			"something, after answering. For the consumer groups that read a topic: screen topic, highlight flow (its producers, the topic " +
			"and its consumer groups). For the topics one consumer group reads: screen group, highlight flow (the producers, its topics and its " +
			"consumers). For one topic read by one consumer group: screen group with topic, highlight flow (the producers, the topic, its " +
			"partitions and the consumers of the consumer group); a flow asked for once a topic and a consumer group are named is that one. A topic " +
			"read by one consumer group only, or a consumer group reading one topic only, opens their reading by itself (zoomed says so). The panel " +
			"opens the screen itself; over MCP, give the link it returns. To let the person browse a selection rather than read it in " +
			"the answer, open a list with its filters: screen topics, groups or families (of the organization), acls, accounts or quotas " +
			"(of the security). Each screen takes only its own filters, and a value that means nothing is refused: " + listFiltersText() + ". " +
			"Topics that no consumer group reads (unread, no reader, no consumer, sans lecteur): screen topics with readers none. " +
			"The result says how many items the list holds. The brokers have no list: they are on the map (screen overview, rack or machine).",
		Params: object([]string{"screen"}, openScreenParams(map[string]any{
			"cluster":   argCluster,
			"screen":    enum("The screen.", screenNames()...),
			"topic":     prop("string", "The topic, for the screen topic, or to show only it on the flow or on the replicas of a broker (screen broker, tab replicas), or with group for the reading of that topic by that consumer group; for the list groups, only the consumer groups that read it."),
			"group":     prop("string", "The consumer group, for the screen group; with a topic (screen topic or group), the reading of that topic by that consumer group, or, on the screen topic with the tab consumers, that consumer group alone on that tab; or to show only it on the flow; on the list topics, only the topics that this consumer group has a position on."),
			"highlight": prop("string", "A zone of the screen to outline: problems or map on the overview; figures, disks or curves on a broker; flow on a topic, a consumer group, or the reading of a topic by a consumer group; or a zone that explain_screen names."),
			"at":        argAt,
			"steps": map[string]any{"type": "array", "maxItems": maxSteps, "description": "To show the person the zones of the screen one after the other, once explain_screen gave them: one step per zone worth showing, in the order to read them (six at most). Not with highlight; the screen must have an explanation.",
				"items": object([]string{"zone"}, map[string]any{
					"zone":   prop("string", "A zone as explain_screen names it."),
					"object": prop("string", "The whole name of one of the objects of the zone (a topic, a broker, a consumer group), when the zone has several and one is the point."),
					"say":    prop("string", "One short sentence, with the figures you read, in the language of the person; the explanation of the zone when left out."),
				})},
			// The filters of the lists (guidance_lists.go): each is a parameter of the screen and of the API.
			"q":         prop("string", "Lists topics, groups, families, accounts, quotas: only the names that hold this text. Screen connect: only the connectors whose name or class holds it. Screen notes: only the notes whose title, keywords or text hold it. Screen group: one topic, family, host or member shown alone, by its exact name (not with the view activity)."),
			"family":    prop("string", "Lists topics, groups: only those of this family. Screen broker, tab replicas: the replicas of this family alone."),
			"team":      prop("string", "Lists topics, groups, acls, accounts, quotas: only those of this team (by principal for acls, accounts, quotas); - for those that no team owns. Screen teams: the band of this team is opened, or with by=object only its objects (- for what no team owns)."),
			"health":    enum("Lists topics (ok, under_replicated, under_min_isr, offline; by inclusion: under_replicated also keeps the topics with a partition under min ISR or offline, under_min_isr those also offline, ok those with none of the three), groups and families (ok, warn, bad): only that health.", healthValues()...),
			"min_bytes": prop("integer", "Lists topics, families: at least this many bytes (1 Gio = 1073741824)."),
			"min_lag":   prop("integer", "Lists topics, groups, families: at least this many messages behind."),
			"nature":    enum("One set of values by list (a value of the other list is ignored). Groups: only the applications (app), the consumer groups of the sinks of Connect and of its workers (connect) or the Kafka Streams applications (streams). Topics: user (the topics of the applications, the default), kafka (Kafka's own), streams (Kafka Streams), connect (Connect and MirrorMaker 2), other (a name that starts with _), all. A search by name (q) without nature looks in all of them. Screens journal and audit: only the lines of this nature (actions: what people did in Koncierge, reads, changes: what the collection saw change on a cluster, denied; all, the default).", natureValues()...),
		})),
		run: openScreen,
	}
}

// listFiltersText says which filters go with which list, in the order of the lists that
// open_screen opens, from what each list reads.
func listFiltersText() string {
	var parts []string
	for _, name := range []string{"topics", "groups", "families", "acls", "accounts", "quotas"} {
		parts = append(parts, name+": "+strings.Join(lists[name].takes, ", "))
	}
	return strings.Join(parts, "; ")
}

// openScreen builds the address of the screen; with steps, or a highlight that is a zone of the explanation of the screen, it
// also checks the zones against that explanation and answers with the guide to give the panel (explain.go).
func openScreen(x *exec, a args) (any, error) {
	steps, err := parseSteps(a)
	if err != nil {
		return nil, err
	}
	if steps != nil && a.given("highlight") {
		return nil, fmt.Errorf("steps does not go with highlight: steps outline each zone in turn")
	}
	res, err := openScreenAddress(x, a)
	if err != nil {
		return nil, err
	}
	out, _ := res.(map[string]any)
	hl := a.str("highlight")
	shown, _ := out["screen"].(string)
	if out != nil && (steps != nil || (hl != "" && !slices.Contains(screens[shown].anchors, hl) && slices.Contains(zoneNames(shown), hl))) {
		if err := withGuide(shown, steps, hl, x.env.page, out); err != nil {
			return nil, err
		}
	}
	return res, nil
}

func openScreenAddress(x *exec, a args) (any, error) {
	name := a.str("screen")
	sc, ok := screens[name]
	if !ok {
		return nil, fmt.Errorf("screen must be one of: %v", screenNames())
	}
	// The screens of Koncierge itself are under no cluster.
	if sc.global {
		if err := noListFilters(a, name); err != nil {
			return nil, err
		}
		for _, f := range []string{"highlight", "problem", "at"} {
			// A zone of the explanation of the screen (the fleet has one) is outlined, as on the other screens.
			if f == "highlight" && slices.Contains(zoneNames(name), a.str(f)) {
				continue
			}
			if a.given(f) {
				return nil, fmt.Errorf("%s does not go with the screen %s, which is under no cluster", f, name)
			}
		}
		// The journal of Koncierge itself takes the same address as the journal of a cluster; cluster stays ignored here, except on clusters, health and rights.
		var q url.Values
		if name == "audit" {
			q = url.Values{}
			if err := journalAddress(a, q, true); err != nil {
				return nil, err
			}
		}
		if name == "clusters" {
			q = url.Values{}
			if err := parcAddress(x, a, q); err != nil {
				return nil, err
			}
		}
		switch name {
		case "settings":
			q = url.Values{}
			if err := settingsAddress(a, q); err != nil {
				return nil, err
			}
		case "courriers":
			q = url.Values{}
			if err := courriersAddress(a, q); err != nil {
				return nil, err
			}
		case "health":
			q = url.Values{}
			if err := healthAddress(x, a, q); err != nil {
				return nil, err
			}
		case "rights":
			q = url.Values{}
			if err := rightsViewAddress(x, a, q); err != nil {
				return nil, err
			}
		}
		if hl := a.str("highlight"); hl != "" {
			if q == nil {
				q = url.Values{}
			}
			q.Set("hl", hl)
		}
		return map[string]any{"screen": name, "link": x.link(sc.path, q), "opened": true}, nil
	}
	id, err := x.cluster(a)
	// A general note is under any cluster the person sees: the cluster may be left out.
	if err != nil && name != "note" {
		return nil, err
	}
	if _, ok := lists[name]; ok {
		return openList(x, a, id, name)
	}
	if err := noListFilters(a, name); err != nil {
		return nil, err
	}
	q := url.Values{}
	if err := x.at(a, q); err != nil {
		return nil, err
	}
	// base is the API of the cluster, path the screen.
	base := "/clusters/" + esc(id)
	path := "/c/" + esc(id)
	topic, group := a.str("topic"), a.str("group")
	// A flow is shown at the closest zoom: the flow of a topic read by one
	// group only, or of a group reading one topic only, is that of their
	// reading, down to the partitions and the consumers.
	flow := a.str("highlight") == "flow"
	zoomed := ""
	shareGroup := false
	switch name {
	case "topic":
		if topic == "" {
			return nil, fmt.Errorf("topic is required for the screen topic")
		}
		if err := x.get(base+"/topics/"+esc(topic), q, nil); err != nil {
			return nil, err
		}
		path += "/t/" + esc(topic)
		// A topic named with a group: their reading, the pair.
		if group != "" {
			if err := x.get(base+"/groups/"+esc(group), onePosition(q), nil); err != nil {
				return nil, err
			}
			// The tab Consumers asked for keeps the topic: that consumer group alone on it.
			if a.str("tab") != "consumers" {
				name = "group"
				path = "/c/" + esc(id) + "/g/" + esc(group) + "/t/" + esc(topic)
				break
			}
		}
		if flow && group == "" {
			var readers struct {
				Items []struct {
					Group string `json:"group"`
				} `json:"items"`
			}
			if x.get(base+"/topics/"+esc(topic)+"/groups", q, &readers) == nil && len(readers.Items) == 1 {
				name, group = "group", readers.Items[0].Group
				path = "/c/" + esc(id) + "/g/" + esc(group) + "/t/" + esc(topic)
				zoomed = fmt.Sprintf("only %s reads %s: its reading, the closest view of this flow", group, topic)
				break
			}
		}
		partition := -1
		if p, ok := a.num("partition"); ok {
			partition = int(p)
		}
		params, err := topicParams(a.str("tab"), a.str("view"), partition)
		if err != nil {
			return nil, err
		}
		for k, v := range params {
			q[k] = v
		}
		if group != "" {
			q.Set("group", group)
			q.Set("lu", "group:"+group)
		}
		if a.given("broker") {
			if q.Get("tab") != "partitions" {
				return nil, fmt.Errorf("broker of the screen topic goes with the tab partitions")
			}
			broker, err := oneBroker(a)
			if err != nil {
				return nil, err
			}
			q.Set("broker", broker)
			// A partition asked for stays chosen.
			if !q.Has("lu") {
				q.Set("lu", "broker:"+broker)
			}
		}
	case "group":
		if group == "" {
			return nil, fmt.Errorf("group is required for the screen group")
		}
		var g struct {
			Summary struct {
				Type string `json:"type"`
			} `json:"summary"`
			Readings []struct {
				Topic string `json:"topic"`
			} `json:"readings"`
		}
		if err := x.get(base+"/groups/"+esc(group), onePosition(q), &g); err != nil {
			return nil, err
		}
		shareGroup = g.Summary.Type == "share"
		path += "/g/" + esc(group)
		if topic == "" && flow && !shareGroup && len(g.Readings) == 1 {
			topic = g.Readings[0].Topic
			zoomed = fmt.Sprintf("%s reads only %s: its reading, the closest view of this flow", group, topic)
		}
		if topic != "" {
			path += "/t/" + esc(topic)
		}
		if v := a.str("view"); v != "" {
			if !slices.Contains(groupViews, v) {
				return nil, fmt.Errorf("view must be one of %v", groupViews)
			}
			// Under a topic, the flow is a place of the Lag pane (the crossing), not the group's flow pane.
			if v == "flow" && topic != "" {
				v = "topics"
				q.Set("sub", "flow")
			}
			// The values of before the tabs that the page no longer reads open the pane where their content lives now.
			if to, ok := groupLegacyViews[v]; ok {
				v = to[0]
				if to[1] != "" {
					q.Set("sub", to[1])
				}
			}
			q.Set("view", v)
		}
		if sub := a.str("sub"); sub != "" {
			if !slices.Contains(groupSubs, sub) {
				return nil, fmt.Errorf("sub must be one of %v", groupSubs)
			}
			q.Set("sub", sub)
		}
		// The curves and the heatmap of the lag moved from the Activity pane to the Lag pane (the page answers with a share group).
		if q.Get("view") == "activity" && (q.Get("sub") == "curves" || q.Get("sub") == "heatmap") {
			q.Set("view", "topics")
		}
		// A sub-view without its view opens the pane that holds it, not the summary of the group.
		if s := q.Get("sub"); s != "" && q.Get("view") == "" {
			if s == "balance" || s == "machines" {
				q.Set("view", "members")
			} else {
				q.Set("view", "topics")
			}
		}
		if a.given("q") {
			if q.Get("view") == "activity" {
				return nil, fmt.Errorf("q of the screen group does not go with the view activity, which shows nothing alone")
			}
			v, err := text(a, "q")
			if err != nil {
				return nil, err
			}
			q.Set("q", v)
		}
	case "broker":
		n, ok := a.num("broker")
		if !ok {
			return nil, fmt.Errorf("broker is required for the screen broker")
		}
		if strings.Contains(a.str("broker"), ",") {
			return nil, fmt.Errorf("the screen broker shows one broker: several go with the list topics")
		}
		var b struct {
			LogDirs []logDirOut `json:"log_dirs"`
		}
		if err := x.get(fmt.Sprintf("%s/brokers/%d", base, int(n)), q, &b); err != nil {
			return nil, err
		}
		tab, view, lu := a.str("tab"), a.str("view"), a.str("lu")
		if err := brokerAddress(tab, view); err != nil {
			return nil, err
		}
		if tab != "" {
			q.Set("tab", tab)
		}
		if tab != "activity" && (a.str("show") != "" || a.flag("near")) {
			return nil, fmt.Errorf("show and near are of the tab activity of the screen broker")
		}
		switch tab {
		case "health":
			dirs := []string{}
			for _, d := range b.LogDirs {
				dirs = append(dirs, d.Dir)
			}
			if err := objectHealthAddress(name, view, lu, dirs, q); err != nil {
				return nil, err
			}
		case "activity":
			if err := historyAddress(a, q); err != nil {
				return nil, err
			}
		default:
			if lu != "" {
				return nil, fmt.Errorf("lu of the screen broker goes with the tab health or activity")
			}
			if view != "" {
				q.Set("view", view)
			}
		}
		for _, kind := range []string{"family", "topic"} {
			if !a.given(kind) {
				continue
			}
			if tab != "replicas" {
				return nil, fmt.Errorf("%s of the screen broker goes with the tab replicas", kind)
			}
			v, err := text(a, kind)
			if err != nil {
				return nil, err
			}
			if kind == "topic" {
				if err := x.get(base+"/topics/"+esc(v), onePosition(q), nil); err != nil {
					return nil, err
				}
			}
			q.Set(kind, v)
			q.Set("lu", kind+":"+v)
		}
		path += fmt.Sprintf("/b/%d", int(n))
	case "rack", "machine":
		place := a.str(name)
		if place == "" {
			return nil, fmt.Errorf("%s is required for the screen %s", name, name)
		}
		var m struct {
			Racks []struct {
				Name     string `json:"name"`
				Machines []struct {
					Name string `json:"name"`
				} `json:"machines"`
			} `json:"racks"`
		}
		if err := x.get(base+"/map", q, &m); err != nil {
			return nil, err
		}
		var known []string
		for _, r := range m.Racks {
			if name == "rack" {
				known = append(known, r.Name)
			}
			for _, mc := range r.Machines {
				if name == "machine" {
					known = append(known, mc.Name)
				}
			}
		}
		if !slices.Contains(known, place) {
			return nil, fmt.Errorf("no %s %q in %s: %v", name, place, id, top(known, 30))
		}
		seg := map[string]string{"rack": "/rack/", "machine": "/m/"}[name]
		path += seg + esc(place)
		if v := a.str("pane"); v != "" {
			panes := rackPanes
			if name == "machine" {
				panes = machinePanes
			}
			if !slices.Contains(panes, v) {
				return nil, fmt.Errorf("pane of the screen %s must be one of %v (map, the Description, is the default)", name, panes)
			}
			q.Set("pane", v)
		}
		view, lu := a.str("view"), a.str("lu")
		health := name == "machine" && a.str("pane") == "health"
		if view != "" && !health {
			return nil, fmt.Errorf("view of the screen %s goes with the pane health of a machine", name)
		}
		if health && (view != "" || lu != "") {
			if err := objectHealthAddress(name, view, lu, nil, q); err != nil {
				return nil, err
			}
		}
	case "flow":
		path += "/flow"
		if topic != "" {
			q.Set("topic", topic)
		}
		if group != "" {
			q.Set("group", group)
		}
		if a.given("broker") {
			brokers, err := brokersOf(a)
			if err != nil {
				return nil, err
			}
			// Only the physical view reads the brokers; one alone stays chosen.
			q.Set("view", "physical")
			q.Set("broker", strings.Join(brokers, ","))
			if len(brokers) == 1 {
				q.Set("lu", "broker:"+brokers[0])
			}
		}
		switch v := a.str("view"); {
		case v == "path":
			if a.flag("physical") {
				return nil, fmt.Errorf("physical and view=path are two axes of the flow: give one")
			}
			q.Set("view", "path")
		case v != "":
			return nil, fmt.Errorf("view of the screen flow must be path (the end to end axis); omit it for the other axes")
		case a.flag("physical"):
			q.Set("view", "physical")
		}
		if m := a.str("member"); m != "" {
			if q.Get("view") != "path" {
				return nil, fmt.Errorf("member of the screen flow goes with view=path")
			}
			if !strings.Contains(m, "/") {
				return nil, fmt.Errorf("member must be <consumer group>/<member id>")
			}
			q.Set("member", m)
		}
		if a.flag("members") {
			q.Set("members", "1")
		}
		if v := a.str("as"); v != "" {
			if v != "table" {
				return nil, fmt.Errorf("as must be table for the screen flow (the list of its pairs); omit it for the drawing")
			}
			q.Set("as", v)
		}
	case "note":
		n, ok := a.num("note")
		if !ok {
			return nil, fmt.Errorf("note is required for the screen note")
		}
		// The route says whether the person may read it; a note about a cluster opens under that cluster.
		var note struct {
			Cluster string `json:"cluster"`
		}
		if err := x.get(fmt.Sprintf("/notes/%d", int64(n)), nil, &note); err != nil {
			return nil, err
		}
		if note.Cluster != "" {
			id = note.Cluster
		} else {
			// A general note opens under a cluster of the person: the one named, else the first.
			var list struct {
				Items []struct{ ID string }
			}
			if err := x.get("/clusters", nil, &list); err != nil {
				return nil, err
			}
			ids := make([]string, len(list.Items))
			for i, c := range list.Items {
				ids[i] = c.ID
			}
			switch {
			case id == "" && len(ids) > 0:
				id = ids[0]
			case !slices.Contains(ids, id):
				return nil, fmt.Errorf("unknown cluster")
			}
		}
		return map[string]any{"screen": name, "link": x.noteLink(id, int64(n)), "opened": true}, nil
	case "alerts":
		path += "/alerts"
		if err := alertsAddress(a, q); err != nil {
			return nil, err
		}
	case "events":
		path += "/events"
		if err := eventsAddress(a, q); err != nil {
			return nil, err
		}
	case "operations":
		path += "/operations"
		if err := operationsAddress(a, q); err != nil {
			return nil, err
		}
		// The v33 pane versions moved to its own screen: the name stays accepted and opens it.
		if q.Get("block") == "versions" {
			path = strings.TrimSuffix(path, "/operations") + "/versions"
			q.Del("block")
		}
	case "versions":
		path += "/versions"
		if err := versionsAddress(a, q); err != nil {
			return nil, err
		}
	case "compare":
		path += sc.path
		if err := compareAddress(x, a, q); err != nil {
			return nil, err
		}
	case "spread":
		path += "/spread"
		if err := spreadAddress(a, q); err != nil {
			return nil, err
		}
	case "connect":
		path += "/connect"
		if err := connectAddress(x, a, id, q); err != nil {
			return nil, err
		}
		if err := connectClusters(x, a, id, q); err != nil {
			return nil, err
		}
	case "connector":
		cpath, err := connectorAddress(x, a, id, q)
		if err != nil {
			return nil, err
		}
		path += cpath
	case "replays":
		path += "/replays"
		if err := replaysAddress(a, q); err != nil {
			return nil, err
		}
	case "cleanup":
		path += "/cleanup"
		if err := cleanupAddress(a, q); err != nil {
			return nil, err
		}
	case "approvals":
		path += "/approvals"
		if err := approvalsAddress(a, q); err != nil {
			return nil, err
		}
	case "checks":
		path += "/checks"
		if err := checksAddress(a, q); err != nil {
			return nil, err
		}
	case "journal":
		path += "/" + name
		if err := journalAddress(a, q, false); err != nil {
			return nil, err
		}
	case "moves":
		path += "/" + name
		if err := movesAddress(a, q); err != nil {
			return nil, err
		}
	case "schemas":
		path += sc.path
		if subject := a.str("subject"); subject != "" {
			if len(subject) > maxText {
				return nil, fmt.Errorf("subject is too long")
			}
			if err := x.get(base+"/schemas/"+esc(subject), q, nil); err != nil {
				return nil, err
			}
			q.Set("subject", subject)
		}
		if err := schemasAddress(a, q); err != nil {
			return nil, err
		}
	case "messages":
		// The screen names a topic and what to do with it; no content of a message goes through here.
		path += sc.path
		if topic != "" {
			if err := x.get(base+"/topics/"+esc(topic), q, nil); err != nil {
				return nil, err
			}
			q.Set("topic", topic)
		}
		if m := a.str("mode"); m != "" {
			if !slices.Contains(messagesModes, m) {
				return nil, fmt.Errorf("mode must be one of %v for the screen messages", messagesModes)
			}
			if topic == "" {
				return nil, fmt.Errorf("mode of the screen messages needs a topic")
			}
			// The page reads the mode read as no value.
			if m == "produce" {
				q.Set("mode", m)
			}
		}
		if v := a.str("view"); v != "" {
			if !slices.Contains(messagesViews, v) {
				return nil, fmt.Errorf("view must be one of %v for the screen messages (omit it to let the screen choose)", messagesViews)
			}
			if topic == "" || a.str("mode") == "produce" {
				return nil, fmt.Errorf("view of the screen messages needs a topic, in mode read")
			}
			q.Set("view", v)
		}
	case "teams":
		path += sc.path
		q.Set("tab", "teams")
		if err := teamsAddress(a, q); err != nil {
			return nil, err
		}
	case "notes":
		path += sc.path
		q.Set("tab", "notes")
		if err := notesAddress(a, q); err != nil {
			return nil, err
		}
	case "stream":
		app := a.str("app")
		if app == "" {
			return nil, fmt.Errorf("app is required for the screen stream")
		}
		if err := x.get(base+"/streams/"+esc(app), onePosition(q), nil); err != nil {
			return nil, err
		}
		path += "/streams/" + esc(app)
		if v := a.str("view"); v != "" {
			if !slices.Contains(streamViews, v) {
				return nil, fmt.Errorf("view must be one of %v for the screen stream (omit it for the health)", streamViews)
			}
			q.Set("view", v)
		}
	default:
		path += sc.path
	}
	if a.str("mode") != "" && name != "messages" {
		return nil, fmt.Errorf("mode goes with the screen messages")
	}
	if p := a.str("problem"); p != "" {
		if name != "overview" {
			return nil, fmt.Errorf("problem goes with the screen overview")
		}
		q.Set("focus", p)
	}
	if err := physicalAddress(name, a, q); err != nil {
		return nil, err
	}
	if name == "overview" && a.str("map") == "spread" {
		path += "/spread"
	}
	if name != "spread" {
		for _, n := range []string{"measure", "by"} {
			if a.str(n) != "" && !(n == "by" && slices.Contains([]string{"moves", "compare", "teams", "notes", "overview", "rack", "machine"}, name)) {
				return nil, fmt.Errorf("%s goes with the screen spread", n)
			}
		}
	}
	if hl := a.str("highlight"); hl != "" {
		if !slices.Contains(sc.anchors, hl) && !slices.Contains(zoneNames(name), hl) {
			return nil, fmt.Errorf("highlight on the screen %s: one of %v", name, slices.Concat(sc.anchors, zoneNames(name)))
		}
		// The flow of a topic is on its consumers tab; that of a group, on its
		// Description; that of its reading of one topic, on the crossing. A
		// share group has no flow of members: no anchor, its first view is its Activity.
		switch {
		case hl == "flow" && name == "topic":
			q.Set("tab", "consumers")
		case hl == "flow" && name == "group" && topic != "":
			q.Set("view", "topics")
			q.Set("sub", "flow")
		case hl == "flow" && name == "group" && shareGroup:
			q.Set("view", "topics")
		case hl == "flow" && name == "group":
			q.Set("view", "description")
		case hl == "curves" && name == "broker" && !q.Has("tab"):
			// The curves of a broker are on its health, not on its Description.
			q.Set("tab", "health")
			q.Set("view", "curves")
		}
		q.Set("hl", hl)
	}
	link := x.link(path, q)
	out := map[string]any{"screen": name, "link": link, "opened": true}
	if zoomed != "" {
		out["zoomed"] = zoomed
	}
	if name == "connect" {
		out["rows"] = "not included: call connectors with the same filters (q, state, type, class, sort, connect) to name the connectors"
	}
	return out, nil
}

// navigation is the address an answer opens: that of the last screen the
// model opened, with open_screen or with the open of a detail.
func navigation(name string, out json.RawMessage) string {
	var r struct {
		Link   string `json:"link"`
		Opened string `json:"opened_link"`
	}
	json.Unmarshal(out, &r)
	if name == "open_screen" {
		return r.Link
	}
	return r.Opened
}

// onePosition is the query of a screen, for a detail of a group read only for
// its existence or its readings: one position, not a page of thousands. The
// query of the link itself is left as it is.
func onePosition(q url.Values) url.Values {
	out := url.Values{}
	for k, v := range q {
		out[k] = v
	}
	out.Set("limit", "1")
	return out
}
