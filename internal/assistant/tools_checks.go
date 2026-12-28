package assistant

import (
	"cmp"
	"net/url"
	"slices"
)

// checkTools are the checks of the configuration, asked when wanted: the same answers as the routes of the checks, over what the
// collection holds. Reading only: nothing is asked of a cluster, nothing is written, no alert is raised.
func checkTools() []*Tool {
	return []*Tool{{
		Name: "config_checks",
		Description: "The configurations found abnormal on a cluster, from what the collection holds (nothing is read from the cluster): findings, each with its check, " +
			"severity (severe, warn, info), scope (cluster, broker, topic, family), the objects (50 at most, with their total) and structured fields so that nothing need be read from the texts: key (the setting), values (each value found that departs, with the objects that carry it and their count), majority_value, majority_count and of (objects compared), and for family_outlier family, declared, value_ms (the retention found, absent when without limit), majority_ms and excluded (dead-letter and retry topics left out, with excluded_total), for min_isr_one object_partitions (partitions of each topic); findings and skipped are bounded to 30 each (findings_total, skipped_total say how many there are), the most severe findings first, what was expected and what was found. " +
			"Checks: broker_config_differs (a setting of a broker differs from the majority of its peers), listeners_differ, unclean_election (unclean.leader.election.enable=true), " +
			"min_isr_one (min.insync.replicas=1 with 3 replicas or more), auto_create (auto.create.topics.enable=true), family_outlier (in a family of 5 topics or more, a setting that differs from the 80 % that share another). " +
			"`checks` gives the state of each of the six, in the order of the screen: found (with level), unjudged, partial (nothing found, but something unread or old, or no majority: never read it as clean), nothing (nothing to compare) or passed, " +
			"with what was judged, unread and old, in brokers or topics (unit), and for min_isr_one the topics under 3 replicas (few) and under reassignment (moving, not passed while there is one), for listeners_differ the brokers with no address to compare (no_address); answered_at is the clock of the server, to take the age of the reading `at` against. " +
			"With population, also what the checks look at: brokers (all, with config read, old or unread and the checks where each is apart), families (30 at most, the ones apart and without majority first, families_total says how many), copies (counts of the topics) and the topics with a risk on their copies or an unclean election (30 at most). " +
			"`skipped` lists the checks that could not be judged and why (configuration not read, replication factor not read, no broker read, no majority in a family): a skipped check is not a clean one, except a family without a majority, which only has no norm. " +
			"On the screen checks, open_screen takes lu=broker:<id>, topic:<name> or family:<name> to read one element. " +
			"Answers \"is anything misconfigured on this cluster?\", \"which topics of the family orders have another retention?\". Reading only.",
		Params: object(nil, map[string]any{
			"cluster":    argCluster,
			"population": prop("boolean", "Also list the brokers, families and topics that the checks look at."),
		}),
		run: configChecks,
	}, {
		Name: "morning_check",
		Description: "The check of the morning: for each cluster the caller may see (or for the one named), its state, level, problems, counts and last contact as the home screen has them, " +
			"the alerts going on, and the number of configuration findings by severity (config_checks gives the findings themselves). Read from what Koncierge already knows. " +
			"Answers \"what is wrong this morning?\". Lists are bounded: issues_total and alerts_total count what is not listed, clusters_total the clusters not listed. Reading only.",
		Params: object(nil, map[string]any{
			"cluster": prop("string", "Only this cluster; all those the caller may see when left out."),
			"limit":   prop("integer", "How many clusters at most; 30 by default."),
		}),
		run: morningCheck,
	}}
}

func configChecks(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if a.flag("population") {
		q.Set("population", "1")
	}
	var out map[string]any
	if err := x.get("/clusters/"+esc(id)+"/checks", q, &out); err != nil {
		return nil, err
	}
	boundChecks(out)
	if p, ok := out["population"].(map[string]any); ok {
		boundPopulation(p)
	}
	out["cluster"] = id
	out["link"] = x.link("/c/"+esc(id)+"/checks", nil)
	return out, nil
}

// checkListMax bounds the findings and the checks skipped that config_checks lists.
const checkListMax = 30

const (
	morningIssues = 5
	morningAlerts = 10
)

func morningCheck(x *exec, a args) (any, error) {
	q := url.Values{}
	if id := a.str("cluster"); id != "" {
		q.Set("cluster", id)
	}
	var out map[string]any
	if err := x.get("/checks/morning", q, &out); err != nil {
		return nil, err
	}
	list, _ := out["clusters"].([]any)
	total := len(list)
	if n := a.limit(30, 100); len(list) > n {
		list = list[:n]
	}
	for _, c := range list {
		m, ok := c.(map[string]any)
		if !ok {
			continue
		}
		for key, keep := range map[string]int{"issues": morningIssues, "alerts": morningAlerts} {
			if l, _ := m[key].([]any); l != nil {
				m[key+"_total"] = len(l)
				if len(l) > keep {
					m[key] = l[:keep]
				}
			}
		}
	}
	out["clusters"] = list
	out["clusters_total"] = total
	return out, nil
}

// boundPopulation keeps at most checkListMax families (those apart, then without majority, first) and as many topics,
// only those with a risk (the weak and the unclean first). The brokers and the counts are whole.
func boundPopulation(p map[string]any) {
	field := func(x any, name string) any {
		m, _ := x.(map[string]any)
		return m[name]
	}
	if list, ok := p["families"].([]any); ok {
		if _, told := p["families_total"]; !told {
			p["families_total"] = len(list)
		}
		rank := func(f any) int {
			switch field(f, "state") {
			case "apart":
				return 0
			case "no_majority":
				return 1
			}
			return 2
		}
		slices.SortStableFunc(list, func(a, b any) int { return cmp.Compare(rank(a), rank(b)) })
		p["families"] = list[:min(len(list), checkListMax)]
	}
	if list, ok := p["topics"].([]any); ok {
		risk := slices.DeleteFunc(slices.Clone(list), func(t any) bool { return field(t, "copies") == nil && field(t, "unclean") == nil })
		rank := func(t any) int {
			if field(t, "unclean") != nil || field(t, "copies") == "weak" {
				return 0
			}
			return 1
		}
		slices.SortStableFunc(risk, func(a, b any) int { return cmp.Compare(rank(a), rank(b)) })
		p["topics"] = risk[:min(len(risk), checkListMax)]
	}
}

// boundChecks keeps at most checkListMax findings (the most severe first, then the order of the report) and as many
// checks skipped, with their totals.
func boundChecks(out map[string]any) {
	if list, ok := out["findings"].([]any); ok {
		out["findings_total"] = len(list)
		if len(list) > checkListMax {
			rank := func(f any) int {
				m, _ := f.(map[string]any)
				switch m["severity"] {
				case "severe":
					return 0
				case "warn":
					return 1
				}
				return 2
			}
			slices.SortStableFunc(list, func(p, q any) int { return cmp.Compare(rank(p), rank(q)) })
			out["findings"] = list[:checkListMax]
		}
	}
	if list, ok := out["skipped"].([]any); ok {
		out["skipped_total"] = len(list)
		if len(list) > checkListMax {
			out["skipped"] = list[:checkListMax]
		}
	}
}
