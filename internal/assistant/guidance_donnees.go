package assistant

import (
	"fmt"
	"net/url"
	"slices"
)

// The parameters of open_screen proper to the domain of data (web/src/lib/tree/donnees.json): those that a
// single domain reads. The ones shared by several domains stay in guidance.go.
var paramsDonnees = map[string]any{
	"tab":            enum("The pane of a topic or of a broker. Topic: summary (the default: the Activity pane, the thread of the topic over time), description (who writes and reads, where it sits, its main settings), messages, partitions (the placement of the replicas on the brokers), consumers, config, activity (the History pane). The names of v33 are still accepted and open the pane that took them over: placement (partitions), history and curves (activity), schemas, access and masking (config). Broker (screen broker): description (the default: where it is, what it carries, its disks, its essential settings, its flow, its identity), summary (the Activity pane: the thread of the broker over time), replicas, health, restarts, config, activity (the History pane: events and notes). Screen settings: yaml (the expert text of the section; the form is the default). Screen courriers: sent (the mails sent; the draft is the default).", tabAccepted...),
	"partition":      prop("integer", "The partition, for the tabs messages, history and curves of a topic."),
	"mode":           enum("The screen messages, with a topic: read (the default) or produce (the form to write messages, which the person still previews and approves). The content of a message never goes through here.", messagesModes...),
	"tag":            prop("string", "List topics: only those with this tag."),
	"readers":        enum("List topics: none = read by no consumer group (unread, no reader), any = read by a consumer group.", "any", "none"),
	"min_partitions": prop("integer", "List topics: at least this many partitions."),
	"min_mean_size":  prop("integer", "List topics: messages of at least this many bytes on average."),
	"split":          enum("List topics: only the topics under partitioned, over partitioned, concentrated (held by half of the brokers or fewer) or that break the rule of the racks (rule): the verdicts of topics_partitioning, from the thresholds in force (alerts.partitioning).", "under", "over", "concentrated", "rule"),
	"as":             enum("Screen teams: portfolios = the portfolios of the teams, objects = the inventory of what the teams own; the flow is the default. Screen notes: subjects = the notes by subject, list = the list; the notes by keyword are the default. List topics or families: the view. map = the map of the surfaces (the view of office, same as no value), time = the rates over the period, table = the table; for the screen flow, only table = the list of its pairs; for the topics only, split = the view Découpage (the topics under and over partitioned, the heaviest partitions and the concentrated topics). Screen alerts: only table (the alerts in progress as a table). Screen events: only list (the table; the frieze is the default). Screen operations: only table (the history as a table). Screen moves: only table (the jobs as a table; the frieze is the default). Screen schemas: only table (the subjects as a table; the blocks are the default). Screens journal and audit: only table (the table; the frieze is the default). Screen replays: advance = the advance of the replays, table = the table; the flow is the default. Screen approvals: kinds = the requests by kind of gesture, table = the table; the requests due are the default. List groups: blocks = the blocks (the view of office, left out of the address), time, topology = the topology of the consumers, table. Screen connect: workers, table ; the tiles are the default. Screen cleanup: frieze, table; the map is the default.", slices.Concat(topicViews, []string{"list", "objects", "blocks", "topology", "workers", "advance", "kinds", "portfolios", "subjects", "frieze"})...),
	"color":          enum("List topics, view map: what the colour of a tile tells. throughput = the rates (no alarm), lag = the lag of the consumer groups, under_replicated = the replication, retention = how full the retention is, unread = the topics that no consumer group reads.", topicColors...),
}

// The values of as and of color for the topics and the families (the page reads them as they are).
var (
	topicViews    = []string{"map", "time", "split", "table"}
	familyViews   = []string{"map", "time", "table"}
	messagesModes = []string{"read", "produce"}
	topicColors   = []string{"throughput", "lag", "under_replicated", "retention", "unread"}
)

// topicViewsText describes, for the parameter view declared in guidance_consommation.go (shared with the groups).
const topicViewsText = " A broker (tab replicas): now, compare, time, rank. A topic: the view put forward in its pane. partitions: placement, balance, table; activity: history, curves, changes; consumers: table; config: schemas, access, masking; messages: table, raw. Screen schemas, with a subject: history, version, diff, usage."

// The panes of a topic (decision 1 of the v34 plan) and the names of v33 that open one of them.
var (
	topicPanes       = []string{"summary", "description", "messages", "partitions", "consumers", "config", "activity"}
	topicTabAccepted = append(slices.Clone(topicPanes), "placement", "history", "curves", "schemas", "access", "masking")
	// The v33 tab, its pane and the view it shows there.
	topicTabRedirect = map[string][2]string{
		"placement": {"partitions", ""},
		"history":   {"activity", "history"},
		"curves":    {"activity", "curves"},
		"schemas":   {"config", "schemas"},
		"access":    {"config", "access"},
		"masking":   {"config", "masking"},
	}
	// The panes of a broker (web/src/lib/tree/physique.json) and the views of those that have some (Réplicas, Santé, Réglages).
	brokerPanes     = []string{"description", "summary", "replicas", "health", "restarts", "config", "activity"}
	brokerPaneViews = map[string][]string{
		"replicas": {"now", "compare", "time", "rank"},
		"health":   {"disk", "rate", "sat", "repl"},
		"config":   {"all"},
	}
	// tabAccepted is every value of tab, topic or broker.
	tabAccepted    = append(slices.Concat(topicTabAccepted, []string{"replicas", "health", "restarts"}), horsTabs...)
	topicPaneViews = map[string][]string{
		"summary":     nil,
		"description": nil,
		"messages":    {"table", "raw"},
		"partitions":  {"placement", "balance", "table"},
		"consumers":   {"table"},
		"config":      {"schemas", "access", "masking"},
		"activity":    {"history", "curves", "changes"},
	}
)

// topicAddress gives the pane and the view of a topic address: a v33 name is redirected as donnees.json does, a view
// asked for wins over the one the redirection implies.
func topicAddress(tab, view string) (string, string, error) {
	if r, ok := topicTabRedirect[tab]; ok {
		tab = r[0]
		if view == "" {
			view = r[1]
		}
	}
	views, ok := topicPaneViews[tab]
	if !ok {
		return "", "", fmt.Errorf("tab must be one of %v", topicTabAccepted)
	}
	if view != "" && !slices.Contains(views, view) {
		return "", "", fmt.Errorf("view of the tab %s must be one of %v", tab, views)
	}
	return tab, view, nil
}

// allViews are the values of view for a group or a topic.
func allViews() []string {
	v := slices.Clone(groupViews)
	for _, x := range streamViews {
		if !slices.Contains(v, x) {
			v = append(v, x)
		}
	}
	for _, views := range topicPaneViews {
		for _, x := range views {
			if !slices.Contains(v, x) {
				v = append(v, x)
			}
		}
	}
	for _, views := range brokerPaneViews {
		for _, x := range views {
			if !slices.Contains(v, x) {
				v = append(v, x)
			}
		}
	}
	for _, x := range movesViews {
		if !slices.Contains(v, x) {
			v = append(v, x)
		}
	}
	for _, x := range compareViews {
		if !slices.Contains(v, x) {
			v = append(v, x)
		}
	}
	for _, x := range versionsViews {
		if !slices.Contains(v, x) {
			v = append(v, x)
		}
	}
	for _, x := range settingsViews {
		if !slices.Contains(v, x) {
			v = append(v, x)
		}
	}
	for _, x := range parcViews {
		if !slices.Contains(v, x) {
			v = append(v, x)
		}
	}
	for _, x := range schemaViews {
		if !slices.Contains(v, x) {
			v = append(v, x)
		}
	}
	for _, x := range connectorPanes {
		if !slices.Contains(v, x) {
			v = append(v, x)
		}
	}
	slices.Sort(v)
	return v
}

// brokerAddress checks the pane and the view of a broker address.
func brokerAddress(tab, view string) error {
	if tab == "" {
		if view != "" {
			return fmt.Errorf("view %q of the screen broker needs a tab: one of %v", view, brokerPanes)
		}
		return nil
	}
	if !slices.Contains(brokerPanes, tab) {
		return fmt.Errorf("tab of the screen broker must be one of %v", brokerPanes)
	}
	if view != "" && !slices.Contains(brokerPaneViews[tab], view) {
		return fmt.Errorf("view of the tab %s of the screen broker must be one of %v", tab, brokerPaneViews[tab])
	}
	return nil
}

// schemaViews are the views of a subject of the screen schemas (the sub-views of its page).
var schemaViews = []string{"history", "version", "diff", "usage"}

// schemasAddress checks the view and the as of the screen schemas and writes them in the address. A view is the sub-view of
// a subject, so it needs one; as is table (the blocks are the default and have no value).
func schemasAddress(a args, q url.Values) error {
	if v := a.str("view"); v != "" {
		if !slices.Contains(schemaViews, v) {
			return fmt.Errorf("view of the screen schemas must be one of %v", schemaViews)
		}
		if a.str("subject") == "" {
			return fmt.Errorf("view of the screen schemas needs a subject")
		}
		q.Set("view", v)
	}
	if v := a.str("as"); v != "" {
		if v != "table" {
			return fmt.Errorf("as of the screen schemas must be table (the blocks are the default)")
		}
		q.Set("as", v)
	}
	return nil
}
