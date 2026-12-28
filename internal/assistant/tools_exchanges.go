package assistant

import (
	"encoding/json"
	"net/url"
)

// exchangeTools are the tools on who writes to a cluster and who reads it.
func exchangeTools() []*Tool {
	return []*Tool{{
		Name: "rack_exchanges",
		Description: "Who writes to a cluster, through which racks and brokers, and who reads it, now or at a date: the families of topics " +
			"and the consumer groups with their rate and state (late, stopped, ok), each rack with its brokers, what goes from a family to a " +
			"rack (to_rack) and from a rack to a consumer group (from_rack), and what the followers of a rack copy from another (copies, " +
			"estimated, with each link's copies count and out_of_sync, the replicas out of the ISR; a link without rate is \"not measured\", yet its copies are counted). \"What goes through rack B?\", \"who reads the most?\", \"how much is copied between racks?\". Rates are per second, " +
			"counted at the leader of each partition; 12 families and 12 consumer groups at most, the rest in a line with others. A rate " +
			"that is absent is not measured, never zero; unmeasured counts the partitions a sum lacks, and traffic not_kept says that the " +
			"date is too old for the rates. total.read_deduced says that some read is placed at the copy of the reader's rack, deduced and never " +
			"observed; a share group has no commit, so its rate is absent and its partitions are counted in unmeasured.",
		Params: object(nil, map[string]any{
			"cluster": argCluster,
			"unit":    enum("Bytes per second (the default, estimated from the mean size of a message) or messages per second.", "bytes", "msgs"),
			"family":  prop("string", "Only the topics of this family, as the answer names it; the families are then those topics one by one."),
			"topic":   prop("string", "Only this topic."),
			"group":   prop("string", "Only what this consumer group reads, and the racks where it reads it (no copies)."),
			"at":      argAt, "open": argOpen,
		}),
		run: rackExchanges,
	}}
}

func rackExchanges(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if err := x.at(a, q); err != nil {
		return nil, err
	}
	screen := url.Values{"by": {"exchanges"}}
	if v := q.Get("at"); v != "" {
		screen.Set("at", v)
	}
	if v := a.str("unit"); v != "" {
		q.Set("unit", v)
	}
	for _, k := range []string{"family", "topic", "group"} {
		if v := a.str(k); v != "" {
			q.Set(k, v)
			screen.Set(k, v)
		}
	}
	var ans map[string]any
	if err := x.get("/clusters/"+esc(id)+"/exchanges", q, &ans); err != nil {
		return nil, err
	}
	link := x.link("/c/"+esc(id), screen)
	ans["cluster"], ans["link"] = id, link
	// With many racks the flows between them are what grows: the families, the groups and the racks stay.
	for _, key := range []string{"copies", "from_rack", "to_rack"} {
		if b, err := json.Marshal(ans); err != nil || len(b) <= MaxResult-256 {
			break
		}
		if list, ok := ans[key].([]any); ok {
			ans = fit(ans, key, list)
		}
	}
	return opening(a, ans, link), nil
}
