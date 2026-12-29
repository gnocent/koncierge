package assistant

import (
	"cmp"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"koncierge/internal/diag"
)

// The parameters of open_screen proper to the domain of data (web/src/lib/tree/donnees.json): those that a
// single domain reads. The ones shared by several domains stay in guidance.go.
var paramsDonnees = map[string]any{
	"show":           prop("string", "Screen broker, tab activity: the types of change shown, separated by commas, among stop, config, moved, isr, disk and note; all of them without it."),
	"near":           prop("boolean", "Screen broker, tab activity: unfold every neighbour of the broker."),
	"tab":            enum("The pane of a topic or of a broker. Topic: summary (the default: the Activity pane, the thread of the topic over time), description (who writes and reads, where it sits, its main settings), messages, partitions (the placement of the replicas on the brokers), consumers, config, activity (the History pane). The names of v33 are still accepted and open the pane that took them over: placement (partitions), history and curves (activity), schemas, access and masking (config). Broker (screen broker): description (the default: where it is, what it carries, its disks, its essential settings, its flow, its identity), summary (the Activity pane: the thread of the broker over time), replicas, health, restarts, config, activity (the History pane: events and notes). Screen settings: yaml (the expert text of the section; the form is the default). Screen courriers: draft (the mail being written; sent, what left, is the default).", tabAccepted...),
	"partition":      prop("integer", "The partition of a topic: chosen on the tabs partitions and activity, read on the tab messages, its curves with view=curves."),
	"mode":           enum("The screen messages, with a topic: read (the default) or produce (the form to write messages, which the person still previews and approves). The content of a message never goes through here.", messagesModes...),
	"tag":            prop("string", "List topics: only those with this tag."),
	"readers":        enum("List topics: none = read by no consumer group (unread, no reader), any = read by a consumer group.", "any", "none"),
	"min_partitions": prop("integer", "List topics: at least this many partitions."),
	"min_mean_size":  prop("integer", "List topics: messages of at least this many bytes on average."),
	"split":          enum("List topics: only the topics under partitioned, over partitioned, concentrated (held by half of the brokers or fewer) or that break the rule of the racks (rule): the verdicts of topics_partitioning, from the thresholds in force (alerts.partitioning).", "under", "over", "concentrated", "rule"),
	"as":             enum("Screens teams and notes: only table; the drawing is the default (see by for the axis). List topics or families: the view: time = over the period, table = the table; the drawing is the default (see by for its axis; map is still accepted and opens it; for the topics, split is still accepted and opens by=split). Screens rights, spread and versions: only table. Screen alerts: only table (the alerts in progress as a table). Screen events: only list (the table; the frieze is the default). Screen operations: only table (the work in progress as a table, or the history with panel=history). Screen moves: only table (the jobs as a table; the frieze is the default). Screen schemas: only table (the subjects as a table; the blocks are the default). Screens journal and audit: only table (the table; the frieze is the default). Screen replays: advance = the advance of the replays, table = the table; the flow is the default. Screen approvals: kinds = the requests by kind of gesture, table = the table; the requests due are the default. List quotas: only table; the drawing is the default. List groups: only table; the drawing is the default (see by for its axis). Screen connect: workers, table ; the tiles are the default. Screen cleanup: frieze, table; the map is the default.", slices.Concat(topicViews, []string{"list", "objects", "blocks", "topology", "workers", "advance", "kinds", "portfolios", "subjects", "frieze"})...),
	"color":          enum("List topics, former parameter, translated into an axis or a filter by the screen: prefer by. throughput = the rates (no alarm), lag = the lag of the consumer groups, under_replicated = the replication, retention = how full the retention is, unread = the topics that no consumer group reads.", topicColors...),
}

// The values of as and of color for the topics and the families (the page reads them as they are).
var (
	topicViews    = []string{"map", "time", "split", "table"}
	topicAxes     = []string{"size", "produced", "read", "lag", "retention", "split", "batches"}
	familyAxes    = []string{"size", "produced", "read", "lag"}
	familyViews   = []string{"map", "time", "table"}
	messagesModes = []string{"read", "produce"}
	// The two readings of the values, on the screen messages.
	messagesViews = []string{"columns", "json"}
	topicColors   = []string{"throughput", "lag", "under_replicated", "retention", "unread"}
)

// topicViewsText describes, for the parameter view declared in guidance_consommation.go (shared with the groups).
const topicViewsText = " A broker (tab replicas): now, compare, time, rank; (tab health, and the pane health of a machine): curves (the curves of the broker or of the host), repl (broker only: catching up and reassignments), none for the drawing; disk, rate and sat are still accepted and open what took them over. A topic: the view put forward in its pane. partitions: placement, balance, table; activity: history, curves, changes; consumers: table; config: schemas, access, masking; messages: table, raw, json, columns (json: the values as coloured JSON text; columns: one column for each field; none: the screen chooses from what it reads). Screen messages: json or columns, the same. Screen schemas, with a subject: diff (the difference of its two last versions, the default), full (the whole schema, with who uses the subject), text, history; version and usage are still accepted and open text and full."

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
		"health":   {"curves", "repl", "disk", "rate", "sat"},
		"config":   {"all"},
	}
	// tabAccepted is every value of tab, topic or broker.
	tabAccepted    = append(slices.Concat(topicTabAccepted, []string{"replicas", "health", "restarts"}), horsTabs...)
	topicPaneViews = map[string][]string{
		"summary":     nil,
		"description": nil,
		"messages":    {"table", "raw", "json", "columns"},
		"partitions":  {"placement", "balance", "size", "rate", "read", "lag", "table"},
		"consumers":   {"table"},
		"config":      {"table", "schemas", "access", "masking", "batches"},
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

// topicParams writes the query of a topic address as the panes read it today. No tab: none asked; partition < 0: none asked.
func topicParams(tab, view string, partition int) (url.Values, error) {
	q := url.Values{}
	if tab == "" {
		if view != "" {
			return nil, fmt.Errorf("view %q of the screen topic needs a tab: one of %v", view, topicTabAccepted)
		}
	} else {
		var err error
		if tab, view, err = topicAddress(tab, view); err != nil {
			return nil, err
		}
		q.Set("tab", tab)
		switch {
		case view == "table" && (tab == "partitions" || tab == "config" || tab == "consumers"):
			q.Set("form", "table")
		case tab == "partitions" && view == "balance":
			q.Set("by", "size")
		case tab == "partitions" && view != "" && view != "placement":
			q.Set("by", view)
		case tab == "activity" && view == "history":
			q.Set("parts", "1")
		case tab == "partitions" || view == "changes" || view == "":
		default:
			q.Set("view", view)
		}
	}
	switch {
	case partition < 0:
	case tab == "partitions" || tab == "activity" && view != "curves":
		q.Set("lu", fmt.Sprintf("partition:%d", partition))
		if tab == "activity" {
			q.Set("parts", "1")
		}
	default:
		q.Set("partition", fmt.Sprint(partition))
	}
	return q, nil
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

// The bands of the health screens that lu chooses, a disk being disk:<directory or mount point> (web/src/pages/health/address.ts),
// and the types of change that show keeps on the history of a broker (web/src/pages/broker/history/address.ts).
var (
	healthBands = map[string][]string{
		"broker":  {"kafka", "replication", "leaders", "cpu", "disk"},
		"machine": {"kafka", "cpu", "io", "net"},
	}
	historyTypes = []string{diag.ChangeStop, diag.ChangeConfig, diag.ChangeMoved, diag.ChangeISR, diag.ChangeDisk, "note"}
)

// objectHealthAddress writes the view and the lu of the health of a broker or of a machine, the old views translated as the screen
// does. dirs are the log directories of the broker, nil for a machine whose mount points only its agent knows.
func objectHealthAddress(subject, view, lu string, dirs []string, q url.Values) error {
	switch view {
	case "":
	case "curves", "sat", "rate":
		q.Set("view", "curves")
	case "repl":
		if subject != "broker" {
			return fmt.Errorf("view repl is of the health of a broker")
		}
		q.Set("view", view)
	case "disk":
		if subject == "broker" && lu == "" {
			lu = "disk"
		}
	default:
		return fmt.Errorf("view of the health of a %s must be curves%s (none for the drawing)", subject, map[string]string{"broker": " or repl"}[subject])
	}
	if lu == "" {
		return nil
	}
	dir, isDisk := strings.CutPrefix(lu, "disk:")
	if !slices.Contains(healthBands[subject], lu) && (!isDisk || dir == "" || dirs != nil && !slices.Contains(dirs, dir)) {
		return fmt.Errorf("lu of the health of a %s must be one of %v or disk:<directory>", subject, healthBands[subject])
	}
	q.Set("lu", lu)
	return nil
}

// historyAddress writes what the history of a broker shows: the change chosen, the types kept and the neighbours unfolded.
func historyAddress(a args, q url.Values) error {
	if lu := a.str("lu"); lu != "" {
		if id, ok := strings.CutPrefix(lu, "change:"); !ok || id == "" {
			return fmt.Errorf("lu of the history of a broker must be change:<id>, an id of the changes of broker_detail")
		}
		q.Set("lu", lu)
	}
	if v := a.str("show"); v != "" {
		asked := strings.Split(v, ",")
		for _, t := range asked {
			if !slices.Contains(historyTypes, t) {
				return fmt.Errorf("show must be a list, separated by commas, of %v", historyTypes)
			}
		}
		// All of them is what the screen shows without it.
		kept := slices.DeleteFunc(slices.Clone(historyTypes), func(t string) bool { return !slices.Contains(asked, t) })
		if len(kept) < len(historyTypes) {
			q.Set("show", strings.Join(kept, ","))
		}
	}
	if a.flag("near") {
		q.Set("near", "1")
	}
	return nil
}

// schemaViews are the views of a subject of the screen schemas (the sub-views of its page).
var schemaViews = []string{"history", "version", "diff", "usage", "full", "text"}

// schemaViewNow are the views under another name since: the page writes the new one.
var schemaViewNow = map[string]string{"version": "text", "usage": "full"}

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
		q.Set("view", cmp.Or(schemaViewNow[v], v))
	}
	if v := a.str("as"); v != "" {
		if v != "table" {
			return fmt.Errorf("as of the screen schemas must be table (the blocks are the default)")
		}
		q.Set("as", v)
	}
	return nil
}
