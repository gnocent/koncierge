package clusters

import (
	"encoding/json"
	"slices"
	"unicode/utf8"

	"koncierge/internal/masking"
)

// The bounds of the table: a table of 1,000 lines on 200 columns is already slow to draw, and a
// message that is a thousand fields wide is not a table.
const (
	maxColumns = 200
	// maxCell cuts the text of a cell; the JSON view has the whole value.
	maxCell = 512
)

// cellOut is a field of the decoded value of a message, as a cell of the table.
type cellOut struct {
	// Kind is string, number, bool, null, array (a summary: Count) or object (an empty one, {}).
	Kind string `json:"kind"`
	// Text is the scalar as JSON writes it, a string as it is; empty for null and array.
	Text      string `json:"text,omitempty"`
	Count     *int   `json:"count,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
}

// columnOut is a column of the table: the path of a field in dotted notation, as the masking rules write
// it, and how many of the messages read have it.
type columnOut struct {
	Path  string `json:"path"`
	Count int    `json:"count"`
}

// cellsOf draws the cells of a message from the tree of its value as the caller reads it (the masked
// one, so what is hidden is not in a cell): the leaves of the objects, an array being one leaf. It gives
// them with their paths in the order of the tree; the first of a name that an object holds twice wins, and
// the first maxColumns are kept. A value that is not an object has none.
func cellsOf(tree any) (map[string]cellOut, []string) {
	o, ok := tree.(masking.Object)
	if !ok {
		return nil, nil
	}
	cells := map[string]cellOut{}
	var order []string
	var leaf func(path string, n any)
	var dive func(prefix string, o masking.Object)
	dive = func(prefix string, o masking.Object) {
		for _, m := range o {
			path := prefix + m.Key
			if sub, ok := m.Value.(masking.Object); ok && len(sub) > 0 {
				dive(path+".", sub)
				continue
			}
			leaf(path, m.Value)
		}
	}
	leaf = func(path string, n any) {
		if len(order) >= maxColumns {
			return
		}
		if _, seen := cells[path]; seen {
			return
		}
		var c cellOut
		switch t := n.(type) {
		case masking.Object:
			c = cellOut{Kind: "object", Text: "{}"}
		case []any:
			count := len(t)
			c = cellOut{Kind: "array", Count: &count}
		case string:
			c = cellOut{Kind: "string", Text: t}
		case json.Number:
			c = cellOut{Kind: "number", Text: t.String()}
		case bool:
			c = cellOut{Kind: "bool", Text: map[bool]string{true: "true", false: "false"}[t]}
		default:
			c = cellOut{Kind: "null"}
		}
		if len(c.Text) > maxCell {
			k := maxCell
			for k > 0 && !utf8.RuneStart(c.Text[k]) {
				k--
			}
			c.Text, c.Truncated = c.Text[:k], true
		}
		cells[path] = c
		order = append(order, path)
	}
	dive("", o)
	return cells, order
}

// drawCells gives a message the cells of its value as the caller reads it; none when it is cut for the display.
func (m *messageOut) drawCells(value seen) {
	if m.Value.Truncated {
		return
	}
	if tree, ok := value.tree(); ok {
		m.Cells, m.cellOrder = cellsOf(tree)
	}
}

// columnsOf gives the columns of the messages of a reading: the paths of their cells, the most frequent
// first and, among the equals, in the order they appear in (which is the order of the schema where each
// message has each field). It says whether more than maxColumns were left out.
func columnsOf(items []messageOut) (cols []columnOut, cut bool) {
	index := map[string]int{}
	for _, m := range items {
		for _, path := range m.cellOrder {
			i, ok := index[path]
			if !ok {
				i = len(cols)
				index[path] = i
				cols = append(cols, columnOut{Path: path})
			}
			cols[i].Count++
		}
	}
	slices.SortStableFunc(cols, func(a, b columnOut) int { return b.Count - a.Count })
	if len(cols) > maxColumns {
		cols, cut = cols[:maxColumns], true
	}
	return cols, cut
}
