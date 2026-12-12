package clusters

import (
	"encoding/json"
	"net/http"
	"slices"
	"sync"
	"time"
)

// What the memory of the analyses keeps of a reading, and how much: the structure of the last reading that asked for it, for the
// summary that a page or a tool gives without reading again. Never a form per message, nor a text of one.
const (
	memoEntries = 200      // analyses kept, the oldest forgotten first
	memoFields  = 200      // fields kept in one
	memoChanges = 20       // changes kept in one
	memoOdd     = 20       // positions kept in each list of the odd
	memoBytes   = 40 << 10 // the weight of one entry, as it is given: long names and retyped paths are not bounded by the counts above
)

// analysisKey is whose analysis it is: the topic (the cluster owns the memory), the account that read, and whether it read exempted from
// the masking. An analysis is given back only to the same account under the same exemption, read again at each request: an exemption
// withdrawn gives nothing.
type analysisKey struct {
	topic, account string
	exempt         bool
}

// analysisEntry is the summary of a structure. It holds no shape per message: Shapes is a count.
type analysisEntry struct {
	At        time.Time
	Messages  int // the messages of the reading
	Shapes    int
	Structure structureOut // Fields, Changes and Odd, bounded; Shapes and CutShapes empty
}

type analysisMemo struct {
	// beforeStore is called by putUnlessGone before it takes the lock: a test makes the masking change at that very point.
	beforeStore func()
	mu          sync.Mutex
	items       map[analysisKey]analysisEntry
	order       []analysisKey // oldest first
	keys        map[analysisKey]keysSummary
	keysOrder   []analysisKey // oldest first
}

// keysSummary is what is kept of a count of the keys: numbers only, never a key, a fingerprint, a text or a size (decision 12).
type keysSummary struct {
	At          time.Time `json:"at"`
	Window      string    `json:"window"`
	Partition   *int32    `json:"partition,omitempty"` // the one partition counted, when asked
	Stopped     bool      `json:"stopped,omitempty"`   // its author stopped it: what was counted is partial
	Messages    int       `json:"messages"`
	WithoutKey  int       `json:"without_key"`
	Distinct    int       `json:"distinct,omitempty"`
	TopShare    float64   `json:"top_share,omitempty"` // the share of the messages held by the first keys of the answer
	TopKeys     int       `json:"top_keys,omitempty"`
	CutParts    int       `json:"partitions_cut,omitempty"`
	UnreadParts int       `json:"partitions_unread,omitempty"`
}

// putKeysUnlessGone keeps the numbers of a count of the keys under the same rule as putUnlessGone.
func (m *analysisMemo) putKeysUnlessGone(gone <-chan struct{}, k analysisKey, e keysSummary) {
	if m.beforeStore != nil {
		m.beforeStore()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if maskingChanged(gone) {
		return
	}
	if m.keys == nil {
		m.keys = map[analysisKey]keysSummary{}
	}
	if _, ok := m.keys[k]; ok {
		m.keysOrder = slices.DeleteFunc(m.keysOrder, func(o analysisKey) bool { return o == k })
	}
	m.keys[k] = e
	m.keysOrder = append(m.keysOrder, k)
	for len(m.keysOrder) > memoEntries {
		delete(m.keys, m.keysOrder[0])
		m.keysOrder = m.keysOrder[1:]
	}
}

func (m *analysisMemo) getKeys(k analysisKey) (keysSummary, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.keys[k]
	return e, ok
}

// summaryOf bounds a structure to what is kept.
func summaryOf(st *structureOut, at time.Time, messages int) analysisEntry {
	e := analysisEntry{At: at, Messages: messages, Shapes: len(st.Shapes)}
	s := &e.Structure
	s.Fields, s.Shapes, s.Changes, s.ChangesMore, s.Odd, s.TooMany = []fieldOut{}, [][]int{}, []changeOut{}, st.ChangesMore, st.Odd, st.TooMany
	s.Fields = append(s.Fields, st.Fields[:min(len(st.Fields), memoFields)]...)
	s.named = append([]bool(nil), st.named[:min(len(st.named), memoFields)]...)
	for _, c := range st.Changes {
		if len(s.Changes) == memoChanges {
			s.ChangesMore += len(st.Changes) - memoChanges
			break
		}
		c.Added, c.Removed = below(c.Added, len(s.Fields)), below(c.Removed, len(s.Fields))
		s.Changes = append(s.Changes, c)
	}
	// copies: a cut slice would hold the whole of the array behind it
	s.Odd.Big = slices.Clone(s.Odd.Big[:min(len(s.Odd.Big), memoOdd)])
	s.Odd.InvalidJSON = slices.Clone(s.Odd.InvalidJSON[:min(len(s.Odd.InvalidJSON), memoOdd)])
	if b, _ := json.Marshal(e); len(b) > memoBytes {
		// Too heavy to keep: the fields and the changes are not kept (said, as the page says it), the numbers stay.
		s.Fields, s.named, s.Changes, s.ChangesMore, s.TooMany = []fieldOut{}, nil, []changeOut{}, 0, true
	}
	return e
}

// below keeps the indexes of the fields that were kept.
func below(in []int, n int) []int {
	var out []int
	for _, i := range in {
		if i < n {
			out = append(out, i)
		}
	}
	return out
}

// put keeps an analysis, in the place of the one of the same key.
func (m *analysisMemo) put(k analysisKey, e analysisEntry) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.store(k, e)
}

// putUnlessGone keeps an analysis unless the masking changed: the channel is looked at under the lock that clear takes, and SetMasking
// closes the channel before it clears, so an analysis is either refused here or forgotten by the clear that follows. Never kept after it.
func (m *analysisMemo) putUnlessGone(gone <-chan struct{}, k analysisKey, e analysisEntry) {
	if m.beforeStore != nil {
		m.beforeStore()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if maskingChanged(gone) {
		return
	}
	m.store(k, e)
}

// store is put under the lock.
func (m *analysisMemo) store(k analysisKey, e analysisEntry) {
	if m.items == nil {
		m.items = map[analysisKey]analysisEntry{}
	}
	if _, ok := m.items[k]; ok {
		for i, o := range m.order {
			if o == k {
				m.order = append(m.order[:i], m.order[i+1:]...)
				break
			}
		}
	}
	m.items[k] = e
	m.order = append(m.order, k)
	for len(m.order) > memoEntries {
		delete(m.items, m.order[0])
		m.order = m.order[1:]
	}
}

// clear forgets every analysis: what was kept under rules that are gone says the form of what they hid.
func (m *analysisMemo) clear() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.items, m.order = nil, nil
	m.keys, m.keysOrder = nil, nil
}

func (m *analysisMemo) forget(k analysisKey) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.items, k)
	m.order = slices.DeleteFunc(m.order, func(o analysisKey) bool { return o == k })
}

func (m *analysisMemo) get(k analysisKey) (analysisEntry, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.items[k]
	return e, ok
}

// remember keeps the structure that a reading gave, for the account that read it, unless the masking changed since gone (the channel of
// MaskingWatch, taken before the masking of the reading): what was read under a rule that has gone is not kept, whatever the new rule is.
func (h *handlers) remember(r *http.Request, c *Cluster, topic string, gone <-chan struct{}, st *structureOut, messages int) {
	u := h.s.User(r)
	c.keep(gone, analysisKey{topic: topic, account: u.Name, exempt: u.Unmasked}, st, h.s.Now(), messages)
}

func (c *Cluster) keep(gone <-chan struct{}, k analysisKey, st *structureOut, at time.Time, messages int) {
	if maskingChanged(gone) {
		return
	}
	if st == nil { // a reading without a message has no structure: the older one is not "the last reading" any more
		c.analyses.forget(k)
		return
	}
	c.analyses.putUnlessGone(gone, k, summaryOf(st, at, messages))
}
