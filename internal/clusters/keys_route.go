package clusters

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"time"
	"unicode/utf8"

	"koncierge/internal/api"
	"koncierge/internal/masking"
)

// keysWindows are the windows of time that the sample of the keys may cover, the same for every partition.
var keysWindows = map[string]time.Duration{"1m": time.Minute, "10m": 10 * time.Minute, "1h": time.Hour, "24h": 24 * time.Hour}

// keysTimeout is the time budget of an analysis of the keys.
var keysTimeout = 5 * time.Second

const keyShownBytes = 256

// keysDecodeTimeout is the time budget of the decoding of the keys shown, once the reading is over.
const keysDecodeTimeout = 3 * time.Second

type keyItemOut struct {
	Key        string     `json:"key"`
	Size       *int       `json:"size,omitempty"` // never given when a rule hides the key
	Messages   int        `json:"messages"`
	Share      float64    `json:"share"`
	Partitions []keyAtOut `json:"partitions"`
	OnlyOn     *int32     `json:"only_on,omitempty"`
	Truncated  bool       `json:"truncated,omitempty"` // the text shown is the start of the key
}

type keyAtOut struct {
	Partition int32   `json:"partition"`
	Count     int     `json:"count"`
	Share     float64 `json:"share"`
}

type keyPartOut struct {
	Partition  int32  `json:"partition"`
	Offsets    int64  `json:"offsets"` // what the partition held in the window
	Read       int    `json:"read"`
	WithKey    int    `json:"with_key"`
	WithoutKey int    `json:"without_key"`
	State      string `json:"state"` // counted, cut, unread or failed
}

// keysOut is the sample told. KeyHidden: a rule hides the key from the caller, only the messages with and without a key are counted.
type keysOut struct {
	Window     string       `json:"window"`
	FromMs     int64        `json:"from_ms"`             // the start of the window read, by the clock of the server (the screen never computes it)
	ToMs       int64        `json:"to_ms"`               // its end: the moment the end of each partition was taken
	Partition  *int32       `json:"partition,omitempty"` // the one partition counted, when asked
	KeyHidden  bool         `json:"key_hidden"`
	KeyHashed  bool         `json:"key_hashed,omitempty"` // the keys are the fingerprints of the method hash
	Stopped    bool         `json:"stopped,omitempty"`    // its author stopped it: what was counted is told
	Messages   int          `json:"messages"`
	WithoutKey int          `json:"without_key"`
	Distinct   int          `json:"distinct,omitempty"`
	Keys       []keyItemOut `json:"keys"`
	RestShare  float64      `json:"rest_share,omitempty"`
	RestKeys   int          `json:"rest_keys,omitempty"`
	Partitions []keyPartOut `json:"partitions"`
}

// keysPost counts the keys of the messages of a window of time, on every partition: one analysis at a time on a cluster, journaled before
// anything is read, stoppable (id), and given up if the masking changes while it reads.
func (h *handlers) keysPost(w http.ResponseWriter, r *http.Request) {
	c, topic, ok := h.messageAccess(w, r)
	if !ok {
		return
	}
	gone := h.reg.MaskingWatch() // before the masking of the reading (see remember)
	mv := h.maskView(r, topic)
	win := r.URL.Query().Get("window")
	if win == "" {
		win = "10m"
	}
	span, ok := keysWindows[win]
	if !ok {
		h.s.Fail(w, r, api.BadRequest("window is 1m, 10m, 1h or 24h"))
		return
	}
	topo := c.coll.Latest().Topology
	if topo == nil {
		h.s.Fail(w, r, api.Error(http.StatusServiceUnavailable, "no_reading", "no reading of this cluster yet"))
		return
	}
	tp := topo.Topic(topic)
	if tp == nil {
		h.s.Fail(w, r, api.NotFound("unknown topic"))
		return
	}
	if !c.keysBusy.CompareAndSwap(false, true) {
		h.s.Fail(w, r, api.Error(http.StatusConflict, "keys_running", "an analysis of the keys is already running on this cluster"))
		return
	}
	defer c.keysBusy.Store(false)
	// A key under the method hash is counted by its fingerprint (the decision 11 exception): the keys are told as the fingerprints a
	// reading of the messages shows, never in clear. Any other rule on the key (hash without its key too) says only with or without.
	hashed := mv != nil && mv.key
	if hashed {
		_, hashed = mv.plan.KeyFingerprint([]byte{})
	}
	hidden := mv != nil && mv.key && !hashed
	ids := make([]int32, len(tp.Partitions))
	for i := range tp.Partitions {
		ids[i] = tp.Partitions[i].ID
	}
	slices.Sort(ids)
	var only *int32
	if q := r.URL.Query().Get("partition"); q != "" {
		n, err := strconv.ParseInt(q, 10, 32)
		if err != nil || !slices.Contains(ids, int32(n)) {
			h.s.Fail(w, r, api.BadRequest("partition is a partition of the topic"))
			return
		}
		id := int32(n)
		only, ids = &id, []int32{id}
	}
	details := map[string]any{"window": win, "key_hidden": hidden}
	if only != nil {
		details["partition"] = *only
	}
	if _, err := h.s.AuditBegin(r, "messages.keys", c.Cfg.ID+"/"+topic, details); err != nil {
		h.s.Fail(w, r, errJournal)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), keysTimeout)
	defer cancel()
	ctx, _, end, ok := h.watch(w, r, c, topic, ctx)
	if !ok {
		return
	}
	defer end()
	from := h.reg.clk.Now().Add(-span)
	wd, err := resolveAll(ctx, c, topic, ids, allCursor{From: from.UnixMilli()})
	if err != nil {
		switch {
		case stoppedByAuthor(ctx): // stopped before it began: nothing found, nothing kept
			api.WriteJSON(w, http.StatusOK, keysOut{Window: win, FromMs: from.UnixMilli(), ToMs: h.reg.clk.Now().UnixMilli(), Partition: only, KeyHidden: hidden, KeyHashed: hashed, Stopped: true, Keys: []keyItemOut{}, Partitions: []keyPartOut{}})
		case r.Context().Err() == nil: // the client is still there to be told
			h.s.Fail(w, r, api.Error(http.StatusBadGateway, "cluster_unreachable", err.Error()))
		}
		return
	}
	to := h.reg.clk.Now()
	kc := newKeyCount()
	switch {
	case hashed:
		// What the reading shows of the key is what is counted: a scalar gives its fingerprint, anything the masking turns into the mark
		// (an object, a record) counts as one and the same key, as the reading tells no more.
		kc.fold = func(k []byte) []byte {
			s := mv.onKey(c.seeKey(ctx, k, topic, filters{}, mv))
			if s.hidden && s.whole && s.hiddenText != masking.Mark {
				return []byte(s.hiddenText)
			}
			return []byte(masking.Mark)
		}
	case hidden:
		kc.fold = func([]byte) []byte { return []byte{1} }
	}
	var ranges []keyRange
	var cause error
	failed := map[int32]bool{}
	for _, id := range ids {
		from, hasFrom := wd.from[id]
		to, hasEnd := wd.end[id]
		if wd.lost[id] != nil || !hasFrom || !hasEnd {
			failed[id] = true
			if wd.lost[id] != nil {
				cause = wd.lost[id]
			}
			kc.Unread(id)
			continue
		}
		kr := keyRange{Partition: id, Start: from, End: to}
		ranges = append(ranges, kr)
		if kr.offsets() == 0 { // nothing in the window: read, and counted for nothing
			kc.Window(id, 0)
		}
	}
	for id, err := range h.readKeysWith(ctx, c, topic, ranges, kc, wd.open) {
		failed[id] = true
		cause = err
	}
	if maskingChanged(gone) {
		h.s.Fail(w, r, api.Error(http.StatusConflict, "masking_changed", maskingMessage))
		return
	}
	res := kc.Result(keysShown)
	// Nothing read and every partition that holds messages failed: the cause is told (a refused Read, a broker that is down), no analysis is made of it.
	nothing := res.Messages == 0 && len(failed) > 0
	for _, id := range ids {
		if kp := kc.parts[id]; !failed[id] && kp != nil && kp.window > 0 { // a window with messages that was not refused
			nothing = false
		}
	}
	if nothing && cause != nil && ctx.Err() == nil {
		h.s.Fail(w, r, api.Error(http.StatusBadGateway, "cluster_unreachable", cause.Error()))
		return
	}
	out := keysOut{Window: win, FromMs: from.UnixMilli(), ToMs: to.UnixMilli(), Partition: only, KeyHidden: hidden, KeyHashed: hashed, Stopped: stoppedByAuthor(ctx), Messages: res.Messages, WithoutKey: res.NullKeys, Distinct: res.Distinct, Keys: []keyItemOut{},
		RestShare: res.RestShare, RestKeys: res.RestKeys, Partitions: []keyPartOut{}}
	if hidden {
		out.Distinct, out.RestShare, out.RestKeys = 0, 0, 0
	} else {
		// The keys shown are decoded with a context of their own: the one of the reading may be spent (time) or stopped, and a key never
		// decoded would then be told as bytes.
		dctx, dcancel := context.WithTimeout(r.Context(), keysDecodeTimeout)
		defer dcancel()
		for _, k := range res.Keys {
			var text string
			if hashed {
				text = string(k.Key)
			} else {
				text = mv.onKey(c.seeKey(dctx, k.Key, topic, filters{}, mv)).show().Text
			}
			cut := len(text) > keyShownBytes
			if cut {
				n := keyShownBytes
				for n > 0 && !utf8.RuneStart(text[n]) {
					n--
				}
				text = text[:n]
			}
			item := keyItemOut{Key: text, Truncated: cut, Messages: k.Messages, Share: k.Share, OnlyOn: k.OnlyOn, Partitions: []keyAtOut{}}
			if !hashed {
				size := k.Size
				item.Size = &size
			}
			for _, a := range k.Partitions {
				item.Partitions = append(item.Partitions, keyAtOut{a.Partition, a.Count, a.Share})
			}
			out.Keys = append(out.Keys, item)
		}
	}
	for _, id := range ids {
		kp := kc.parts[id]
		po := keyPartOut{Partition: id, State: "unread"}
		switch {
		case failed[id]:
			po.State = "failed"
		case kp == nil:
		default:
			po.Offsets, po.Read, po.WithoutKey, po.WithKey = kp.window, kp.read, kp.nullKeys, kp.read-kp.nullKeys
			switch {
			case kp.unread:
			case kp.cut:
				po.State = "cut"
			default:
				po.State = "counted"
			}
		}
		out.Partitions = append(out.Partitions, po)
	}
	sum := keysSummary{At: h.s.Now(), Window: win, Partition: only, Stopped: out.Stopped, Messages: out.Messages, WithoutKey: out.WithoutKey, Distinct: out.Distinct}
	for _, k := range out.Keys {
		sum.TopShare += k.Share
	}
	sum.TopKeys = len(out.Keys)
	for _, p := range out.Partitions {
		switch p.State {
		case "cut":
			sum.CutParts++
		case "unread", "failed":
			sum.UnreadParts++
		}
	}
	u := h.s.User(r)
	if !(nothing && out.Stopped) && r.Context().Err() == nil { // an analysis stopped before anything was read, or whose client left, is not kept
		c.analyses.putKeysUnlessGone(gone, analysisKey{topic: topic, account: u.Name, exempt: u.Unmasked}, sum)
	}
	api.WriteJSON(w, http.StatusOK, out)
}
