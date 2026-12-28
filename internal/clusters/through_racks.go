package clusters

import (
	"context"
	"slices"
	"strconv"

	"koncierge/internal/brokermetrics"
	"koncierge/internal/diag"
)

// The states of throughRacks: only ok gives parts.
const (
	racksOK         = "ok"
	racksAlone      = "alone"      // the cluster has one rack
	racksUndeclared = "undeclared" // a broker has none
)

// throughRacks is the part of each rack in what is written; Expected is the part of the live brokers that the rack holds.
type throughRacks struct {
	State    string        `json:"state"`
	Expected *float64      `json:"expected,omitempty"`
	Rows     []throughRack `json:"rows,omitempty"`
	// PartialCols are the columns whose parts leave messages of unknown size out.
	PartialCols []int `json:"partial_cols,omitempty"`
}

type throughRack struct {
	Name  string     `json:"name"`
	Share []*float64 `json:"share"`
	// Usual is absent when a broker of the cluster has none.
	Usual []*float64 `json:"usual,omitempty"`
}

// throughCrossing is what the rack copies to and from the others, in bytes per second; By, with each of them, now.
type throughCrossing struct {
	Sent     []*float64    `json:"sent"`
	Received []*float64    `json:"received"`
	By       []throughPair `json:"by,omitempty"`
	// PartialCols are the columns where what is sent or received is a minimum.
	PartialCols []int `json:"partial_cols,omitempty"`
	// SentPartial says that the last column that has a sum of Sent leaves a broker out: it is a minimum.
	SentPartial bool `json:"sent_partial,omitempty"`
}

type throughPair struct {
	Rack     string   `json:"rack"`
	Sent     *float64 `json:"sent,omitempty"`
	Received *float64 `json:"received,omitempty"`
}

// throughRacksOf fills the racks and the crossing of out, for the rack name whose brokers are members.
func (h *handlers) throughRacksOf(ctx context.Context, c *Cluster, v *view, out *throughOut, placed diag.Map, name string, members []*throughMember, away brokersAway, past bool) error {
	out.Racks = &throughRacks{State: racksOK}
	switch {
	case slices.ContainsFunc(placed.Racks, func(r diag.MapRack) bool { return r.Name == "" }):
		out.Racks.State = racksUndeclared
	case len(placed.Racks) < 2:
		out.Racks.State = racksAlone
	}
	if out.Racks.State != racksOK {
		return nil
	}

	byID := make(map[int32]*throughMember, len(members))
	var rateKeys []string
	silent := map[string]int64{}
	for _, m := range members {
		byID[m.ID] = m
		rateKeys = append(rateKeys, strconv.Itoa(int(m.ID))+"|bytes_served")
	}
	for _, rack := range placed.Racks {
		for _, machine := range rack.Machines {
			for _, b := range machine.Brokers {
				if b.StaleSince > 0 {
					silent[strconv.Itoa(int(b.ID))] = b.StaleSince
				}
				if byID[b.ID] == nil {
					rateKeys = append(rateKeys, strconv.Itoa(int(b.ID))+"|bytes_in")
				}
			}
		}
	}
	cols, from, to := out.Cols, out.From/1000, out.To/1000
	rates, err := h.brokerRates(ctx, c, away, rateKeys, from, to, cols, past, silent)
	if err != nil {
		return err
	}
	column := func(i int) (int64, int64) {
		return out.From + (out.To-out.From)*int64(i)/int64(cols), out.From + (out.To-out.From)*int64(i+1)/int64(cols)
	}
	// rate is the row of a rate of a broker (brokerRates).
	rate := func(id int32, name string) *rateRow { return rates[strconv.Itoa(int(id))+"|"+name] }
	estimate := func(b diag.MapBroker, series string, i int) *float64 { return rate(b.ID, series).Cells[i] }
	// add sums the brokers in a column; one that was out of the cluster carried nothing then. complete is false when none
	// of those that were in it has a value, short when one of them has none.
	add := func(brokers []diag.MapBroker, i int, of func(diag.MapBroker) *float64) (total float64, complete, short bool) {
		a, b := column(i)
		counted, missing := false, false
		for _, m := range brokers {
			id := strconv.Itoa(int(m.ID))
			if x := of(m); x != nil {
				total, counted = total+*x, true
			} else if !away.during(id, a, b) && !(m.Lost && len(away[id]) == 0) {
				missing = true
			}
		}
		return total, counted || !missing, missing
	}

	written := func(i int) func(diag.MapBroker) *float64 {
		return func(b diag.MapBroker) *float64 {
			if m := byID[b.ID]; m != nil {
				return m.written[i]
			}
			return estimate(b, "bytes_in", i)
		}
	}
	live, mine := 0, 0
	brokers := make([][]diag.MapBroker, len(placed.Racks))
	for r, rack := range placed.Racks {
		out.Racks.Rows = append(out.Racks.Rows, throughRack{Name: rack.Name, Share: make([]*float64, cols)})
		for _, machine := range rack.Machines {
			for _, b := range machine.Brokers {
				brokers[r] = append(brokers[r], b)
				if !b.Lost {
					live++
					if rack.Name == name {
						mine++
					}
				}
			}
		}
	}
	if mine > 0 {
		expected := float64(mine) / float64(live)
		shortRate(&expected)
		out.Racks.Expected = &expected
	}
	sums := make([]float64, len(brokers))
	for i := range cols {
		all, known := 0.0, true
		for r := range brokers {
			total, _, short := add(brokers[r], i, written(i))
			sums[r], all, known = total, all+total, known && !short
		}
		// A rack that is not known leaves every part unknown, and nothing written has no parts.
		if !known || all == 0 {
			continue
		}
		if slices.ContainsFunc(brokers, func(rack []diag.MapBroker) bool {
			return slices.ContainsFunc(rack, func(b diag.MapBroker) bool {
				if m := byID[b.ID]; m != nil {
					return slices.Contains(m.shortWritten, i)
				}
				return slices.Contains(rate(b.ID, "bytes_in").Partial, i)
			})
		}) {
			out.Racks.PartialCols = append(out.Racks.PartialCols, i)
		}
		for r := range brokers {
			share := sums[r] / all
			shortRate(&share)
			out.Racks.Rows[r].Share[i] = &share
		}
	}

	// The usual part of a rack is that of the usual of its brokers in that of all of them, from the same series.
	agents := map[int32]bool{}
	for r := range brokers {
		for _, b := range brokers[r] {
			m := byID[b.ID]
			agents[b.ID] = m != nil && m.agentIn || m == nil && rate(b.ID, "bytes_in").Measured
		}
	}
	traits, _, err := c.brokerTraits(ctx, brokermetrics.BytesIn, agents, out.From, out.To, cols)
	if err != nil {
		return err
	}
	usual, total, whole := make([][][]*float64, len(brokers)), [][]*float64{}, true
	for r := range brokers {
		// A lost broker counts in the usual of its rack, unless the whole rack is lost.
		gone := !slices.ContainsFunc(brokers[r], func(b diag.MapBroker) bool { return !b.Lost })
		for _, b := range brokers[r] {
			if gone {
				continue
			}
			if traits[b.ID] == nil {
				whole = whole && b.Lost
				continue
			}
			usual[r], total = append(usual[r], traits[b.ID]), append(total, traits[b.ID])
		}
	}
	if whole && len(total) > 0 {
		all := sumWhole(cols, total)
		for r := range brokers {
			rack := sumWhole(cols, usual[r])
			share := make([]*float64, cols)
			for i := range share {
				if rack != nil && all != nil && rack[i] != nil && all[i] != nil && *all[i] > 0 {
					x := *rack[i] / *all[i]
					shortRate(&x)
					share[i] = &x
				}
			}
			out.Racks.Rows[r].Usual = share
		}
	}

	// The series of the copies count those inside the rack as well: the exchanges say which part of them leaves it, and
	// with which rack.
	exchanges, err := h.exchangesNow(ctx, c, v)
	if err != nil {
		return err
	}
	sentTo, receivedFrom := map[string]float64{}, map[string]float64{}
	var sentAll, receivedAll, sentAway, receivedAway float64
	for _, x := range exchanges.Copies {
		// A link with no measured rate adds nothing.
		rate := 0.0
		if x.Rate != nil {
			rate = *x.Rate
		}
		if x.From == name {
			sentAll += rate
			if x.To != name {
				sentTo[x.To], sentAway = rate, sentAway+rate
			}
		}
		if x.To == name {
			receivedAll += rate
			if x.From != name {
				receivedFrom[x.From], receivedAway = rate, receivedAway+rate
			}
		}
	}
	// leaving is the part of a total that goes to or comes from another rack; unknown without a copy that says it.
	leaving := func(total float64, part, all float64) *float64 {
		if total != 0 {
			if all == 0 {
				return nil
			}
			total *= part / all
		}
		shortRate(&total)
		return &total
	}
	x := &throughCrossing{Sent: make([]*float64, cols), Received: make([]*float64, cols)}
	var served, copied float64 // those of the last column
	var servedKnown, copiedKnown bool
	for i := range cols {
		a, b := column(i)
		var rack []diag.MapBroker
		for _, m := range members {
			rack = append(rack, m.MapBroker)
		}
		total, complete, short := add(rack, i, func(m diag.MapBroker) *float64 { return estimate(m, "bytes_served", i) })
		gone := !slices.ContainsFunc(rack, func(m diag.MapBroker) bool {
			id := strconv.Itoa(int(m.ID))
			return !away.during(id, a, b) && !(m.Lost && len(away[id]) == 0)
		})
		if complete && !gone {
			if x.Sent[i] = leaving(total, sentAway, sentAll); x.Sent[i] != nil {
				x.SentPartial = short
			}
		}
		copies, all, lacking := add(rack, i, func(m diag.MapBroker) *float64 { return byID[m.ID].copied[i] })
		if y := out.Flow.Copied[i]; y != nil && all {
			x.Received[i] = leaving(copies, receivedAway, receivedAll)
		}
		if x.Sent[i] != nil && (short || slices.ContainsFunc(members, func(m *throughMember) bool { return slices.Contains(rate(m.ID, "bytes_served").Partial, i) })) ||
			x.Received[i] != nil && (lacking || slices.ContainsFunc(members, func(m *throughMember) bool { return slices.Contains(m.shortCopied, i) })) {
			x.PartialCols = append(x.PartialCols, i)
		}
		if i == cols-1 {
			served, servedKnown = total, x.Sent[i] != nil
			if y := out.Flow.Copied[i]; y != nil {
				copied, copiedKnown = *y, x.Received[i] != nil
			}
		}
	}
	if v.Live && (servedKnown || copiedKnown) {
		for _, rack := range placed.Racks {
			if rack.Name == name {
				continue
			}
			pair := throughPair{Rack: rack.Name}
			if servedKnown {
				pair.Sent = leaving(served, sentTo[rack.Name], sentAll)
			}
			if copiedKnown {
				pair.Received = leaving(copied, receivedFrom[rack.Name], receivedAll)
			}
			x.By = append(x.By, pair)
		}
	}
	out.Crossing = x
	return nil
}

// exchangesNow are the exchanges of the view in bytes, those of the exchanges route: live, they share its memory.
func (h *handlers) exchangesNow(ctx context.Context, c *Cluster, v *view) (exchangesOut, error) {
	var offAt int64
	if v.Live && v.Snapshot.Offsets != nil {
		offAt = v.Snapshot.Offsets.At
		if got, ok := c.exchangeMemo.get(unitBytes, v.Topology, offAt); ok {
			return got.(exchangesOut), nil
		}
	}
	out, err := h.exchangesOf(ctx, c, v, unitBytes, diag.ExchangeOnly{})
	if err == nil && offAt != 0 {
		c.exchangeMemo.put(unitBytes, v.Topology, offAt, out)
	}
	return out, err
}
