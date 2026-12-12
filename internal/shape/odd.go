package shape

import (
	"slices"
)

const (
	// OddMinMessages is how many messages a reading needs before a size is called
	// abnormal.
	OddMinMessages = 20
	// OddFactor is how many times the median a message must weigh to be abnormal.
	OddFactor = 10
	// MaxOdd is how many messages of a kind are listed.
	MaxOdd = 20
	// MaxNames is the number of distinct names an object may have in a reading
	// before they are shown as one: for readability only, it protects nothing.
	MaxNames = 50
	// VariableNames stands for the names of such an object (neutral: the screen says it in its words).
	VariableNames = "{*}"
)

// Pos is a message.
type Pos struct {
	Partition int32
	Offset    int64
}

// Message is what the collector notes of a message: its size, and what is odd about
// its sides, as the reading says it.
type Message struct {
	Pos
	// Size is the bytes of the value (what the screen shows as its size).
	Size        int
	InvalidJSON bool
	KeyNull     bool
	ValueNull   bool
}

// Big is a message that weighs OddFactor times the median or more.
type Big struct {
	Pos
	Size int
}

// Odd is what stands out in a reading. Sizes are hidden to a reader who may not
// have them: the caller leaves Big and Median out then (a size would give what a
// masking rule on a side hides, by subtraction).
type Odd struct {
	Messages    int
	Median      int
	Big         []Big
	BigCount    int
	InvalidJSON []Pos
	// InvalidJSONCount is the messages listed or not.
	InvalidJSONCount int
	KeyNull          int
	ValueNull        int
}

// Odds collects the messages of a reading.
type Odds struct {
	msgs []Message
}

func (o *Odds) Add(m Message) { o.msgs = append(o.msgs, m) }

// Merge adds the messages of another collector.
func (o *Odds) Merge(p *Odds) { o.msgs = append(o.msgs, p.msgs...) }

// Result tells what is odd. The abnormal sizes need OddMinMessages messages at
// least and a median above zero; they come biggest first, then by place.
func (o *Odds) Result() Odd {
	r := Odd{Messages: len(o.msgs)}
	sizes := make([]int, len(o.msgs))
	for i, m := range o.msgs {
		sizes[i] = m.Size
		if m.InvalidJSON {
			r.InvalidJSONCount++
			if len(r.InvalidJSON) < MaxOdd {
				r.InvalidJSON = append(r.InvalidJSON, m.Pos)
			}
		}
		if m.KeyNull {
			r.KeyNull++
		}
		if m.ValueNull {
			r.ValueNull++
		}
	}
	if len(sizes) < OddMinMessages {
		return r
	}
	slices.Sort(sizes)
	r.Median = sizes[len(sizes)/2]
	if r.Median == 0 {
		return r
	}
	var big []Big
	for _, m := range o.msgs {
		if m.Size >= OddFactor*r.Median {
			big = append(big, Big{m.Pos, m.Size})
		}
	}
	slices.SortFunc(big, func(a, b Big) int {
		if a.Size != b.Size {
			return b.Size - a.Size
		}
		if a.Partition != b.Partition {
			return int(a.Partition - b.Partition)
		}
		return int(a.Offset - b.Offset)
	})
	r.BigCount = len(big)
	r.Big = big[:min(len(big), MaxOdd)]
	return r
}

// variable lists the parents whose children have more than MaxNames names and that keep is not sure of: keep says whether the name of
// a path is declared (by a schema), and an object whose children are all declared is a record, not a bag of keys, so it is not folded.
func (s *Summary) variable(keep func(path []string) bool) map[string]bool {
	names := map[string]map[string]bool{}
	for _, f := range s.fields {
		n := len(f.Path)
		if n == 0 || f.Path[n-1] == Elements {
			continue
		}
		k := pathKey(f.Path[:n-1])
		if names[k] == nil {
			names[k] = map[string]bool{}
		}
		names[k][f.Path[n-1]] = true
	}
	v := map[string]bool{}
	for k, set := range names {
		if len(set) > MaxNames {
			v[k] = true
		}
	}
	if keep != nil {
		undeclared := map[string]bool{}
		for _, f := range s.fields {
			if n := len(f.Path); n > 0 && f.Path[n-1] != Elements && !keep(f.Path) {
				undeclared[pathKey(f.Path[:n-1])] = true
			}
		}
		for k := range v {
			if !undeclared[k] {
				delete(v, k)
			}
		}
	}
	return v
}

// collapsed is the summary with the names of the variable objects folded into
// VariableNames, or s itself when there is none. Shapes that become the same are
// one, and a change that was only the names is gone. It gives with it where each
// shape of s went (nil when nothing was folded: they stay where they are).
func (s *Summary) collapsed(keep func(path []string) bool) (*Summary, []int) {
	v := s.variable(keep)
	if len(v) == 0 {
		return s, nil
	}
	o := NewSummary()
	fmap := make([]int, len(s.fields))
	for i, f := range s.fields {
		p := slices.Clone(f.Path)
		for j := range p {
			if p[j] != Elements && v[pathKey(f.Path[:j])] {
				p[j] = VariableNames
			}
		}
		fmap[i] = o.field(Field{Path: p, Genre: f.Genre})
	}
	smap := make([]int, len(s.shapes))
	for i, sh := range s.shapes {
		ids := make([]int, len(sh.Fields))
		for j, f := range sh.Fields {
			ids[j] = fmap[f]
		}
		slices.Sort(ids)
		ids = slices.Compact(ids)
		smap[i] = o.shape(ids, sh.Cut)
	}
	for _, t := range s.trans {
		if from, to := smap[t.From], smap[t.To]; from != to {
			o.trans = append(o.trans, Transition{t.Partition, t.Offset, from, to})
		}
	}
	return o, smap
}
