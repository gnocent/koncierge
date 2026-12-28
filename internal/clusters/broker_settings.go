package clusters

import (
	"cmp"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

type brokerSettingsAnswer struct {
	At   int64 `json:"at"`
	Live bool  `json:"live"`
	// ReadAt is the last reading of the configuration of the broker that succeeded, absent without one.
	ReadAt int64          `json:"read_at,omitempty"`
	Failed *settingFailed `json:"failed,omitempty"`
	Right  string         `json:"right,omitempty"`
	Counts map[string]int `json:"counts"`
	// Complete is false when the settings are only some of those of the broker: a past date, or no reading.
	Complete bool     `json:"complete"`
	Unsure   []string `json:"unsure,omitempty"`
	// Compared are the brokers whose configuration was read: what the states compare.
	Compared []int32         `json:"compared"`
	Settings []brokerSetting `json:"settings"`
}

type settingFailed struct {
	Reason string `json:"reason"`
	At     int64  `json:"at"`
}

type brokerSetting struct {
	Key      string    `json:"key"`
	Domain   string    `json:"domain"`
	Value    *string   `json:"value,omitempty"`
	Readable *Readable `json:"readable,omitempty"`
	Source   string    `json:"source,omitempty"`
	State    string    `json:"state"`
	Path     bool      `json:"path,omitempty"`
	Hot      *bool     `json:"hot,omitempty"`
	Default  *string   `json:"default,omitempty"`
	// Synonyms is what could give the value, from what applies to what would without it: absent with a single origin.
	Synonyms []settingSynonym `json:"synonyms,omitempty"`
	// SetAt is when the broker took this value, WaitsSince when the others took the one it waits for a restart to take
	// (ms): absent when the history does not prove it.
	SetAt      int64         `json:"set_at,omitempty"`
	WaitsSince int64         `json:"waits_since,omitempty"`
	Held       []settingHeld `json:"held,omitempty"`
}

// settingSynonym is one origin of a value. Name is the key it is read under when it is not the key of the setting, whose
// unit is then its own (log.retention.hours under log.retention.ms). A secret has no value.
type settingSynonym struct {
	Source string  `json:"source"`
	Name   string  `json:"name,omitempty"`
	Value  *string `json:"value,omitempty"`
}

func synonymsOf(e source.ConfigEntry) []settingSynonym {
	if len(e.Synonyms) < 2 {
		return nil
	}
	secret := source.Kind(e.Key, e.Sensitive) == source.KindSecret
	out := make([]settingSynonym, len(e.Synonyms))
	for i, sy := range e.Synonyms {
		out[i].Source = sy.Source
		if sy.Name != e.Key {
			out[i].Name = sy.Name
		}
		if !secret {
			out[i].Value = &sy.Value
		}
	}
	return out
}

// settingHeld is one of the values the brokers hold of a key, and who holds it.
type settingHeld struct {
	Value   string  `json:"value"`
	Absent  bool    `json:"absent,omitempty"`
	Brokers []int32 `json:"brokers"`
}

// brokerSettings gives every setting of a broker, from the view: the latest reading, or the keys kept at `at`. It never
// asks the cluster. The only route that shows the path of a key store; a secret has no value.
func (h *handlers) brokerSettings(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("broker"), 10, 32)
	if err != nil {
		h.s.Fail(w, r, api.BadRequest("the broker is a number"))
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	brokers := v.Topology.Brokers
	var peers diag.ConfigPeers
	if v.Live {
		peers = diag.ComparePeers(brokers, v.Topology.At)
	} else {
		brokers = c.coll.FillDefaults(r.Context(), brokers, v.At)
		peers = diag.ComparePastPeers(brokers, v.Topology.At)
	}
	i := slices.IndexFunc(brokers, func(b source.Broker) bool { return b.ID == int32(id) })
	if i < 0 {
		h.s.Fail(w, r, api.Error(http.StatusNotFound, "not_found", "no such broker in this reading"))
		return
	}
	rows, started, err := c.configPast(r.Context(), v.At)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	diag.MarkWaits(&peers, brokers, rows, started)
	api.WriteJSON(w, http.StatusOK, settingsAnswer(v, peers, brokers[i], rows))
}

func settingsAnswer(v *view, peers diag.ConfigPeers, b source.Broker, rows []diag.ConfigRow) brokerSettingsAnswer {
	a := brokerSettingsAnswer{At: v.At, Live: v.Live, Unsure: peers.Unsure, Compared: peers.Compared,
		Counts: map[string]int{}, Complete: v.Live && len(b.Settings) > 0, Settings: []brokerSetting{}}
	if len(b.Settings) > 0 || len(b.Config) > 0 { // a source that dates no reading reads at each capture
		a.ReadAt = cmp.Or(b.ConfigAt, v.Topology.At)
	}
	if e := b.ConfigErr; e != nil {
		a.Failed = &settingFailed{Reason: e.Reason, At: e.At}
		if e.Reason == source.ConfigDenied {
			a.Right = "DescribeConfigs"
		}
	}
	entries := b.Settings
	if len(entries) == 0 {
		for k, val := range b.Config {
			entries = append(entries, source.ConfigEntry{Key: k, Value: val})
		}
	}
	gaps := map[string]diag.ConfigGap{}
	for _, g := range peers.Gaps {
		gaps[g.Key] = g
	}
	states := diag.ConfigStates(peers, b)
	for _, e := range entries {
		s := brokerSetting{Key: e.Key, Domain: diag.ConfigDomain(e.Key), Source: e.Source, State: states[e.Key], Synonyms: synonymsOf(e)}
		def, known := b.Defaults[e.Key]
		switch {
		case len(b.Settings) > 0:
			hot := e.Hot()
			s.Hot = &hot
		case known:
			hot := !def.ReadOnly
			s.Hot = &hot
		}
		switch source.Kind(e.Key, e.Sensitive) {
		case source.KindSecret:
		case source.KindPath:
			s.Path, s.Value = true, &e.Value
		default:
			s.Value, s.Default = &e.Value, def.Value
			s.Readable = readableValue(e.Key, def.Type, e.Value, false)
			if e.Source != source.ConfigDefault && (def.Value == nil || *def.Value != e.Value) {
				s.SetAt = diag.SetAt(rows, b, e.Key, e.Value)
			}
			if g, ok := gaps[e.Key]; ok && (s.State == diag.ConfigApart || s.State == diag.ConfigWaiting) {
				s.Held = heldValues(peers.Compared, g)
				if i := slices.IndexFunc(g.Differ, func(x diag.PeerValue) bool { return x.Broker == b.ID }); i >= 0 {
					s.WaitsSince = g.Differ[i].WaitsSince
				}
			}
		}
		a.Counts[s.State]++
		a.Settings = append(a.Settings, s)
	}
	slices.SortFunc(a.Settings, func(x, y brokerSetting) int { return strings.Compare(x.Key, y.Key) })
	return a
}

// heldValues is the values of a gap, the majority first: the brokers compared that do not differ hold it.
func heldValues(compared []int32, g diag.ConfigGap) []settingHeld {
	var out []settingHeld
	differ := map[int32]bool{}
	others := slices.Concat(g.Differ, g.AtDefault)
	for _, v := range others {
		differ[v.Broker] = true
	}
	if !g.Tie {
		major := settingHeld{Value: g.Majority, Absent: g.MajorityAbsent}
		for _, id := range compared {
			if !differ[id] {
				major.Brokers = append(major.Brokers, id)
			}
		}
		out = append(out, major)
	}
	for _, v := range others {
		i := slices.IndexFunc(out, func(h settingHeld) bool { return h.Value == v.Value && h.Absent == v.Absent })
		if i < 0 {
			i, out = len(out), append(out, settingHeld{Value: v.Value, Absent: v.Absent})
		}
		out[i].Brokers = append(out[i].Brokers, v.Broker)
	}
	return out
}
