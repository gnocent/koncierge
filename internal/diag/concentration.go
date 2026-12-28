package diag

import (
	"encoding/json"
	"math"
	"net/netip"
	"sort"
	"strconv"
)

// Where the lag of a group sits: for each axis the partitions can be grouped by, the share of each value in the load against
// its share in the lag (or, without lag, in the rate read). Pure functions: the sentence is worded elsewhere.
const (
	// ConcentrationExcess is the share (0 to 1) by which one value may hold more of the lag than of the load before the lag is
	// said to sit on it: 0.15 is 15 points, far over the noise of a few partitions yet reached by one slow machine of four.
	ConcentrationExcess = 0.15
	// concentrationEps absorbs the rounding of the floats when two excesses or gaps are compared.
	concentrationEps = 1e-9
)

// The axes of a Concentration, in the order they are listed.
const (
	AxisMember     = "member"
	AxisHost       = "host"
	AxisClientRack = "client_rack"
	AxisSubnet     = "subnet"
	AxisBroker     = "broker"
	AxisBrokerRack = "broker_rack"
	AxisTopic      = "topic"
)

// ConcentrationAxes is the order of the axes.
var ConcentrationAxes = []string{AxisMember, AxisHost, AxisClientRack, AxisSubnet, AxisBroker, AxisBrokerRack, AxisTopic}

// The conclusions of a Concentration.
const (
	ConcSpread    = "spread"     // the lag follows the load
	ConcOneValue  = "one_value"  // one value of an axis holds more lag than its load
	ConcAllOnOne  = "all_on_one" // all the members of the group run on one machine
	ConcUnbalance = "unbalanced" // without lag: one value reads more than its load
)

// The modes and the bases of the shares.
const (
	ConcModeLag  = "lag"
	ConcModeRead = "read"
)

// ConcNoiseSeconds: a lag under this many seconds of the flow of the group (produced, or read when the production is not known) is
// read as the noise of the commits.
const ConcNoiseSeconds = 60.0

// ConcNoiseMessages: with no rate known (a view at a past date: nothing produced, nothing read), the noise is judged in messages: a
// total lag of at most this many messages per partition is the noise of the commits.
const ConcNoiseMessages = 1000

const (
	ConcBaseProduced   = "produced"
	ConcBasePartitions = "partitions"
)

// ConcentrationPart is one partition with every axis it can be grouped by.
type ConcentrationPart struct {
	Topic      string  `json:"topic"`
	Partition  int     `json:"partition"`
	Member     string  `json:"member"`      // client_id, "" if not assigned
	Host       string  `json:"host"`        // address of the member
	ClientRack string  `json:"client_rack"` // rack of the member
	Broker     int     `json:"broker"`      // id of the leader
	BrokerRack string  `json:"broker_rack"`
	Lag        int64   `json:"lag"`      // messages
	Produced   float64 `json:"produced"` // messages per second
	Read       float64 `json:"read"`     // messages per second
	// Behind is the estimated age (ms) of the oldest message not read, nil when it is not dated.
	Behind *int64 `json:"behind,omitempty"`
	// NoProduced and NoRead say that the speed was not measured: a value of an axis with no part measured leaves it out.
	// Both false live, where the speeds are always served.
	NoProduced, NoRead bool `json:"-"`
}

// ConcentrationValue is one value of an axis.
type ConcentrationValue struct {
	Key        string  `json:"key"`
	Partitions int     `json:"partitions"`
	Lag        int64   `json:"lag"`
	Produced   float64 `json:"produced"`
	Read       float64 `json:"read"`
	Load       float64 `json:"load"`  // its share of the load
	Share      float64 `json:"share"` // its share of the lag (mode lag) or of the rate read (mode read)
	// Late and Beyond count the partitions whose oldest message not read has waited DelayWarn and DelayBad or more, Behind is the
	// worst age (ms). A partition without an age counts in neither; all three are nil when none of the value has one.
	Late   *int   `json:"late,omitempty"`
	Beyond *int   `json:"beyond,omitempty"`
	Behind *int64 `json:"behind,omitempty"`
	// producedSeen and readSeen say that a part gave the speed; unmeasured parts alone leave the field out.
	producedSeen, readSeen bool
}

// MarshalJSON leaves out produced and read when no partition of the value has them measured.
func (v ConcentrationValue) MarshalJSON() ([]byte, error) {
	out := struct {
		Key        string   `json:"key"`
		Partitions int      `json:"partitions"`
		Lag        int64    `json:"lag"`
		Produced   *float64 `json:"produced,omitempty"`
		Read       *float64 `json:"read,omitempty"`
		Load       float64  `json:"load"`
		Share      float64  `json:"share"`
		Late       *int     `json:"late,omitempty"`
		Beyond     *int     `json:"beyond,omitempty"`
		Behind     *int64   `json:"behind,omitempty"`
	}{Key: v.Key, Partitions: v.Partitions, Lag: v.Lag, Load: v.Load, Share: v.Share, Late: v.Late, Beyond: v.Beyond, Behind: v.Behind}
	if v.producedSeen {
		out.Produced = &v.Produced
	}
	if v.readSeen {
		out.Read = &v.Read
	}
	return json.Marshal(out)
}

// addAge counts the age (ms) of one partition of the value.
func (v *ConcentrationValue) addAge(behind int64) {
	if v.Behind == nil {
		v.Late, v.Beyond, v.Behind = new(int), new(int), new(int64)
	}
	if behind >= DelayWarn*1000 {
		*v.Late++
	}
	if behind >= DelayBad*1000 {
		*v.Beyond++
	}
	*v.Behind = max(*v.Behind, behind)
}

// CrossRack counts, over the Known partitions whose rack of the member and rack of the leader are both known, those where they differ.
type CrossRack struct {
	Count int `json:"count"`
	Known int `json:"known"`
}

func crossRack(parts []ConcentrationPart) *CrossRack {
	var x CrossRack
	for _, p := range parts {
		if p.ClientRack == "" || p.BrokerRack == "" {
			continue
		}
		x.Known++
		if p.ClientRack != p.BrokerRack {
			x.Count++
		}
	}
	if x.Known == 0 {
		return nil
	}
	return &x
}

// ConcentrationAxis is the shares of the values of one axis.
type ConcentrationAxis struct {
	Axis   string               `json:"axis"`
	Values []ConcentrationValue `json:"values"` // by share, highest first
	// Excess is the most a value holds over its load; Top is that value; Gap is the half distance between the two shares.
	Excess float64 `json:"excess"`
	Top    string  `json:"top"`
	Gap    float64 `json:"gap"`
	Common bool    `json:"common,omitempty"` // a single value: the common denominator of the partitions
}

// Concentration is the radiography of a group.
type Concentration struct {
	Mode            string              `json:"mode,omitempty"` // ConcModeLag or ConcModeRead
	Base            string              `json:"base,omitempty"` // ConcBaseProduced or ConcBasePartitions
	Axes            []ConcentrationAxis `json:"axes"`           // the common ones first, then the best ranked first
	Conclusion      string              `json:"conclusion"`
	ConclusionAxis  string              `json:"conclusion_axis,omitempty"`
	ConclusionValue string              `json:"conclusion_value,omitempty"`
	DefaultAxis     string              `json:"default_axis"`
	CrossRack       *CrossRack          `json:"cross_rack,omitempty"` // nil when no partition has both racks known
	// Sentence is the lead sentence of the radiography (see Say), set by Concentrate; nil when there is nothing to say.
	Sentence *Sentence `json:"sentence,omitempty"`
}

func subnet24(host string) string {
	a, err := netip.ParseAddr(host)
	if err != nil || !a.Is4() {
		return ""
	}
	b := a.As4()
	return strconv.Itoa(int(b[0])) + "." + strconv.Itoa(int(b[1])) + "." + strconv.Itoa(int(b[2])) + ".0/24"
}

func axisKey(p ConcentrationPart, axis string) string {
	switch axis {
	case AxisMember:
		return p.Member
	case AxisHost:
		return p.Host
	case AxisClientRack:
		return p.ClientRack
	case AxisSubnet:
		return subnet24(p.Host)
	case AxisBroker:
		return strconv.Itoa(p.Broker)
	case AxisBrokerRack:
		return p.BrokerRack
	}
	return p.Topic
}

// Concentrate computes where the lag of a group sits. producedKnown is false for a view at a past date, where the production is not
// known: the load is then the share of the partitions.
func Concentrate(parts []ConcentrationPart, producedKnown bool) Concentration {
	res := concentrate(parts, producedKnown)
	members := map[string]bool{}
	for _, p := range parts {
		if p.Member != "" {
			members[p.Member] = true
		}
	}
	if s := res.Say(len(members)); s.FR != "" {
		res.Sentence = &s
	}
	return res
}

func concentrate(parts []ConcentrationPart, producedKnown bool) Concentration {
	res := Concentration{Axes: []ConcentrationAxis{}}
	if len(parts) == 0 {
		return res
	}
	var totLag int64
	var totProd, totRead float64
	members := map[string]bool{}
	for _, p := range parts {
		totLag += p.Lag
		totProd += p.Produced
		totRead += p.Read
		if p.Member != "" {
			members[p.Member] = true
		}
	}
	// A lag of less than ConcNoiseSeconds of the flow is the noise of the commits, not a lag to locate: the axes then read the rate.
	res.Mode = ConcModeRead
	if flow := max(totProd, totRead); flow > 0 {
		if float64(totLag) > ConcNoiseSeconds*flow {
			res.Mode = ConcModeLag
		}
	} else if totLag > ConcNoiseMessages*int64(len(parts)) {
		res.Mode = ConcModeLag
	}
	res.Base = ConcBasePartitions
	if res.Mode == ConcModeLag && producedKnown && totProd > 0 {
		res.Base = ConcBaseProduced
	}
	n := float64(len(parts))
	res.CrossRack = crossRack(parts)
	for _, axis := range ConcentrationAxes {
		idx := map[string]int{}
		var vals []ConcentrationValue
		for _, p := range parts {
			k := axisKey(p, axis)
			i, ok := idx[k]
			if !ok {
				i = len(vals)
				idx[k] = i
				vals = append(vals, ConcentrationValue{Key: k})
			}
			v := &vals[i]
			v.Partitions++
			v.Lag += p.Lag
			v.Produced += p.Produced
			v.Read += p.Read
			v.producedSeen = v.producedSeen || !p.NoProduced
			v.readSeen = v.readSeen || !p.NoRead
			if p.Behind != nil {
				v.addAge(*p.Behind)
			}
		}
		a := ConcentrationAxis{Axis: axis, Common: len(vals) == 1}
		for i := range vals {
			v := &vals[i]
			parts := float64(v.Partitions) / n
			switch {
			case res.Mode == ConcModeLag:
				v.Load = parts
				if res.Base == ConcBaseProduced {
					v.Load = v.Produced / totProd
				}
				v.Share = float64(v.Lag) / float64(totLag)
			default:
				v.Load = parts
				if totRead > 0 {
					v.Share = v.Read / totRead
				}
			}
		}
		sort.SliceStable(vals, func(i, j int) bool { return vals[i].Share > vals[j].Share })
		a.Excess = math.Inf(-1)
		for _, v := range vals {
			d := v.Share - v.Load
			a.Gap += math.Abs(d) / 2
			if d > a.Excess+concentrationEps {
				a.Excess, a.Top = d, v.Key
			}
		}
		a.Values = vals
		res.Axes = append(res.Axes, a)
	}
	sort.SliceStable(res.Axes, func(i, j int) bool {
		x, y := res.Axes[i], res.Axes[j]
		if x.Common != y.Common {
			return x.Common // the common denominators first
		}
		if math.Abs(x.Excess-y.Excess) > concentrationEps {
			return x.Excess > y.Excess
		}
		if math.Abs(x.Gap-y.Gap) > concentrationEps {
			return x.Gap > y.Gap
		}
		return false
	})
	var first ConcentrationAxis // the best ranked axis that has several values
	for _, a := range res.Axes {
		if !a.Common {
			first = a
			break
		}
	}
	if !first.Common && first.Axis != "" {
		res.DefaultAxis = first.Axis
	}
	res.Conclusion = ConcSpread
	for _, a := range res.Axes {
		if a.Axis == AxisHost && a.Common && a.Values[0].Key != "" && len(members) >= 2 { // an unknown address is no machine
			res.Conclusion, res.ConclusionAxis, res.ConclusionValue = ConcAllOnOne, AxisHost, a.Values[0].Key
			res.DefaultAxis = AxisHost
			return res
		}
	}
	if first.Axis != "" && first.Excess >= ConcentrationExcess {
		switch res.Mode {
		case ConcModeLag:
			res.Conclusion = ConcOneValue
		default:
			res.Conclusion = ConcUnbalance
		}
		res.ConclusionAxis, res.ConclusionValue = first.Axis, first.Top
		return res
	}
	// Nothing stands out: the machine, whatever the noise ranks first, so that the map does not change axis from one read to the next.
	res.DefaultAxis = AxisHost
	return res
}
