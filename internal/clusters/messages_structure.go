package clusters

import (
	"encoding/json"
	"slices"

	kshape "koncierge/internal/shape"
)

// maxStructureBytes bounds the structure of a page: past it the forms are not given (too_many), the page keeps what is odd.
const maxStructureBytes = 1 << 20

type fieldOut struct {
	Path  []string `json:"path"`
	Genre string   `json:"genre"`
}

type retypeOut struct {
	Path []string `json:"path"`
	From []string `json:"from"`
	To   []string `json:"to"`
}

type changeOut struct {
	Partition int32       `json:"partition"`
	Offset    int64       `json:"offset"`
	From      int         `json:"from"`
	To        int         `json:"to"`
	Added     []int       `json:"added,omitempty"`
	Removed   []int       `json:"removed,omitempty"`
	Retyped   []retypeOut `json:"retyped,omitempty"`
}

type posOut struct {
	Partition int32 `json:"partition"`
	Offset    int64 `json:"offset"`
}

type bigOut struct {
	posOut
	Size int `json:"size"`
}

type oddOut struct {
	Messages         int      `json:"messages"`
	Median           int      `json:"median"`
	Big              []bigOut `json:"big,omitempty"`
	BigCount         int      `json:"big_count,omitempty"`
	InvalidJSON      []posOut `json:"invalid_json,omitempty"`
	InvalidJSONCount int      `json:"invalid_json_count,omitempty"`
	KeyNull          int      `json:"key_null,omitempty"`
	ValueNull        int      `json:"value_null,omitempty"`
}

// structureOut is what a reading says of the forms of its messages: the fields met, the shapes (sets of fields, by index), where the shape
// changed in a partition, and what is odd. An item names its shape by index. It holds no value, and no text of one.
type structureOut struct {
	Fields      []fieldOut  `json:"fields"`
	Shapes      [][]int     `json:"shapes"`
	CutShapes   []int       `json:"cut_shapes,omitempty"`
	Changes     []changeOut `json:"changes"`
	ChangesMore int         `json:"changes_more,omitempty"`
	Odd         oddOut      `json:"odd"`
	// TooMany says that the forms are not given: they would weigh more than maxStructureBytes.
	TooMany bool `json:"too_many,omitempty"`
	// named says, for each field, whether a schema declares its name (see declaredNames): what the view without content of a message may
	// name. It is never written by the page.
	named []bool
}

// structureOf notes the forms of the messages kept, each partition in the order of its offsets (the order of the page is another), gives
// each message the index of its shape, and drops the forms. A message with no form (not JSON, null, hidden whole) has no shape; the sides
// the masking hid are said on the message.
func structureOf(items []messageOut) *structureOut {
	if len(items) == 0 {
		return nil
	}
	order := make([]int, len(items))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		if x, y := items[a], items[b]; x.Partition != y.Partition {
			return int(x.Partition - y.Partition)
		}
		return int(items[a].Offset - items[b].Offset)
	})
	sum, odds, names := kshape.NewSummary(), &kshape.Odds{}, declaredNames{}
	raw := make([]int, len(items))
	for _, i := range order {
		m := &items[i]
		raw[i] = -1
		if m.form != nil {
			raw[i] = sum.Add(m.Partition, m.Offset, *m.form)
			names.note(m.declared, *m.form)
		}
		m.form, m.declared = nil, nil
		odds.Add(kshape.Message{Pos: kshape.Pos{Partition: m.Partition, Offset: m.Offset}, Size: m.Value.Size,
			InvalidJSON: m.InvalidJSON != nil, KeyNull: m.KeyNull, ValueNull: m.ValueNull})
		m.ShapeMasked = m.sides.names()
	}
	st, smap := sum.StructureMapKeeping(func(p []string) bool { return names[pathText(p)] })
	out := &structureOut{Fields: []fieldOut{}, Shapes: [][]int{}, Changes: []changeOut{}, ChangesMore: st.ChangesMore, Odd: oddOf(odds.Result())}
	for _, f := range st.Fields {
		out.Fields = append(out.Fields, fieldOut{Path: f.Path, Genre: f.Genre.String()})
	}
	out.named = names.of(out.Fields)
	for i, sh := range st.Shapes {
		out.Shapes = append(out.Shapes, sh.Fields)
		if sh.Cut {
			out.CutShapes = append(out.CutShapes, i)
		}
	}
	for _, c := range st.Changes {
		co := changeOut{Partition: c.Partition, Offset: c.Offset, From: c.From, To: c.To, Added: c.Added, Removed: c.Removed}
		for _, r := range c.Retyped {
			co.Retyped = append(co.Retyped, retypeOut{Path: r.Path, From: genreNames(r.From), To: genreNames(r.To)})
		}
		out.Changes = append(out.Changes, co)
	}
	for i := range items {
		if raw[i] >= 0 {
			s := smap[raw[i]]
			items[i].Shape = &s
		}
	}
	if b, err := json.Marshal(out); err != nil || len(b) > maxStructureBytes {
		out = &structureOut{Fields: []fieldOut{}, Shapes: [][]int{}, Changes: []changeOut{}, Odd: out.Odd, TooMany: true}
		for i := range items {
			items[i].Shape = nil
		}
	}
	return out
}

func genreNames(gs []kshape.Genre) []string {
	out := make([]string, len(gs))
	for i, g := range gs {
		out[i] = g.String()
	}
	return out
}

func oddOf(o kshape.Odd) oddOut {
	r := oddOut{Messages: o.Messages, Median: o.Median, BigCount: o.BigCount, InvalidJSONCount: o.InvalidJSONCount, KeyNull: o.KeyNull, ValueNull: o.ValueNull}
	for _, b := range o.Big {
		r.Big = append(r.Big, bigOut{posOut{b.Partition, b.Offset}, b.Size})
	}
	for _, p := range o.InvalidJSON {
		r.InvalidJSON = append(r.InvalidJSON, posOut{p.Partition, p.Offset})
	}
	return r
}
