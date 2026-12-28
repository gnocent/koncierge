package assistant

import (
	"cmp"
	"fmt"
	"net/url"
	"slices"
	"strings"
)

// The regroupings of the lists that a model would otherwise add up by hand, wrongly: the brokers by rack (here)
// and the families of a team (families, in groupings.go).

// noRackName names, for the model, the brokers that declare no rack: they are a bucket of their own, never a
// rack that would have this name.
const noRackName = "(no rack)"

// brokerRate is what the API says of the rates of a broker (volume of GET /brokers).
type brokerRate struct {
	ID               int32    `json:"id"`
	BytesIn          *float64 `json:"bytes_in"`
	BytesInEstimated bool     `json:"bytes_in_estimated"`
	MsgsIn           *float64 `json:"msgs_in"`
	MsgsInEstimated  bool     `json:"msgs_in_estimated"`
	BytesInPartial   bool     `json:"bytes_in_partial"`
	MsgsInPartial    bool     `json:"msgs_in_partial"`
}

// rackGroup is a rack, or the bucket of the brokers with none, in the answer of list_brokers.
type rackGroup struct {
	Level     string  `json:"level,omitempty"`
	Cause     string  `json:"cause,omitempty"`
	Rack      string  `json:"rack"`
	NoRack    bool    `json:"no_rack,omitempty"`
	Brokers   int     `json:"brokers"`
	BrokerIDs []int32 `json:"broker_ids"`
	Lost      int     `json:"lost,omitempty"`
	OutOfISR  int     `json:"out_of_isr,omitempty"`
	Leaders   int     `json:"leaders"`
	Replicas  int     `json:"replicas"`
	// DiskUsed and DiskTotal add up the log directories of the brokers whose directories were all read.
	DiskUsed  int64 `json:"disk_used_bytes"`
	DiskTotal int64 `json:"disk_total_bytes"`
	// Produced and BytesIn add up the brokers that have a rate; absent when none has, or in the past.
	Produced  *float64 `json:"produced_msg_s,omitempty"`
	BytesIn   *float64 `json:"bytes_in_s,omitempty"`
	Share     *float64 `json:"produced_share_pct,omitempty"`
	Estimated bool     `json:"estimated,omitempty"`
	// Partial says that a rate of a broker is a floor: a partition it leads is left out of it.
	Partial     bool   `json:"partial,omitempty"`
	WithoutRate int    `json:"brokers_without_rate,omitempty"`
	Link        string `json:"link,omitempty"`
}

// groupRacks adds up the brokers of the map by rack: the filters of the list (a rack, a part of a machine or host)
// narrow it, the rates (when read) are added up over the brokers that have one and said estimated as soon as one
// is. The busiest rack comes first, the brokers with no rack last.
func groupRacks(racks []mapRack, rack, sub string, rates map[int32]brokerRate, haveRates bool) []rackGroup {
	out := []rackGroup{}
	for _, r := range racks {
		if rack != "" && !strings.EqualFold(r.Name, rack) {
			continue
		}
		g := rackGroup{Rack: r.Name, BrokerIDs: []int32{}}
		g.Level, g.Cause = levelOfRow(r.Level)
		if r.Name == "" {
			g.Rack, g.NoRack = noRackName, true
		}
		var msgs, bytes float64
		var withMsgs, withBytes int
		for _, mc := range r.Machines {
			for _, b := range mc.Brokers {
				if sub != "" && !strings.Contains(strings.ToLower(mc.Name), sub) && !strings.Contains(strings.ToLower(b.Host), sub) {
					continue
				}
				g.Brokers++
				g.BrokerIDs = append(g.BrokerIDs, b.ID)
				g.Leaders += b.Leaders
				g.Replicas += b.Replicas
				g.OutOfISR += b.OutOfISR
				if b.Lost {
					g.Lost++
				}
				g.DiskTotal += b.DiskSize
				g.DiskUsed += b.DiskUsed
				if !haveRates {
					continue
				}
				v := rates[b.ID]
				if v.MsgsIn == nil {
					g.WithoutRate++
				} else {
					msgs += *v.MsgsIn
					withMsgs++
					g.Estimated = g.Estimated || v.MsgsInEstimated
					g.Partial = g.Partial || v.MsgsInPartial
				}
				if v.BytesIn != nil {
					bytes += *v.BytesIn
					withBytes++
					g.Estimated = g.Estimated || v.BytesInEstimated
					g.Partial = g.Partial || v.BytesInPartial
				}
			}
		}
		if g.Brokers == 0 {
			continue
		}
		slices.Sort(g.BrokerIDs)
		if withMsgs > 0 {
			m := round(msgs)
			g.Produced = &m
		}
		if withBytes > 0 {
			b := round(bytes)
			g.BytesIn = &b
		}
		out = append(out, g)
	}
	total := 0.0
	for _, g := range out {
		if g.Produced != nil {
			total += *g.Produced
		}
	}
	for i := range out {
		if out[i].Produced != nil && total > 0 {
			s := round(*out[i].Produced / total * 100)
			out[i].Share = &s
		}
	}
	slices.SortStableFunc(out, func(a, b rackGroup) int {
		rate := func(g rackGroup) float64 {
			if g.Produced == nil {
				return -1
			}
			return *g.Produced
		}
		return cmp.Or(cmp.Compare(boolInt(a.NoRack), boolInt(b.NoRack)), cmp.Compare(rate(b), rate(a)), cmp.Compare(b.Leaders, a.Leaders), cmp.Compare(a.Rack, b.Rack))
	})
	return out
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// brokersByRack is list_brokers with group_by rack: a line per rack, and the chart of what each is produced.
func brokersByRack(x *exec, id string, a args, q url.Values, at int64, racks []mapRack) (any, error) {
	// The rates are those of the live reading: GET /brokers gives none at a date in the past.
	var live struct {
		Live   bool         `json:"live"`
		Volume []brokerRate `json:"volume"`
	}
	if err := x.get("/clusters/"+esc(id)+"/brokers", q, &live); err != nil {
		return nil, err
	}
	rates := map[int32]brokerRate{}
	for _, v := range live.Volume {
		rates[v.ID] = v
	}
	haveRates := live.Live && len(live.Volume) > 0
	groups := groupRacks(racks, a.str("rack"), strings.ToLower(a.str("q")), rates, haveRates)
	brokers, estimated := 0, false
	var bars []ChartItem
	for i := range groups {
		g := &groups[i]
		brokers += g.Brokers
		estimated = estimated || g.Estimated
		if !g.NoRack {
			g.Link = x.link("/c/"+esc(id)+"/rack/"+esc(g.Rack), q)
		}
		if g.Produced != nil {
			members := make([]string, len(g.BrokerIDs))
			for j, b := range g.BrokerIDs {
				members[j] = fmt.Sprint(b)
			}
			it := ChartItem{Label: g.Rack, Value: *g.Produced, Link: g.Link, Members: members}
			if g.NoRack {
				it.Label, it.Unnamed = "", true
			}
			bars = append(bars, it)
		}
	}
	if at == 0 {
		at = x.env.Now.UnixMilli()
	}
	ans := map[string]any{"cluster": id, "at": x.date(at), "grouped_by": "rack", "brokers_matched": brokers, "racks": groups}
	notes := []string{"A line per rack; the brokers that declare no rack are the line " + noRackName + ", not a rack."}
	switch {
	case !haveRates:
		notes = append(notes, "No rate is read for a date in the past or a cluster Koncierge cannot read the volume of: produced_msg_s and bytes_in_s are left out, not zero.")
	case estimated:
		notes = append(notes, "estimated: true says that a broker of the rack has no agent that answers, so its rates are estimated from the partitions it leads (their rate over the last 6 minutes), not measured: give the order of the racks, not the last digit. partial: true says a rate is a floor (a compacted topic, or a size not known, is left out of the bytes).")
	}
	ans["note"] = strings.Join(notes, " ")
	if len(bars) > 0 {
		c := barsChart("racks_rate", "messages/s", id, 0, at, at, bars, len(bars))
		c.Estimated = estimated
		if cid := x.deposit(c); cid != "" {
			ans["chart_id"] = cid
		}
	}
	return ans, nil
}
