// Package dashboard holds the description of a custom dashboard: a document of blocks, each saying which
// information to show and under which form, and the catalogue of what is allowed.
package dashboard

// SchemaCurrent is the schema of the documents written now: 2 stores the cell of each block (1 had none, see Upgrade).
const SchemaCurrent = 2

// Doc is a dashboard document.
type Doc struct {
	Schema int     `json:"schema"`
	Blocks []Block `json:"blocks"`
}

// Block is one block of a dashboard: the information (object, selection, measure, reduce, window) and its form.
type Block struct {
	ID       string    `json:"id"`
	Form     string    `json:"form"`
	Title    string    `json:"title"` // plain text, 60 runes at most
	W        int       `json:"w"`     // in cells
	H        int       `json:"h"`
	Col      int       `json:"col"` // top-left cell on the grid, from 0 (schema 2)
	Row      int       `json:"row"`
	Clusters []string  `json:"clusters"` // one, except for the cluster_state form
	Object   string    `json:"object"`   // cluster|broker|rack|topic|group
	Select   Selection `json:"selection"`
	Measure  string    `json:"measure"`
	Reduce   string    `json:"reduce"`          // each|sum|max
	Window   string    `json:"window"`          // now|1h|6h|24h|72h|7d|15d
	Scale    string    `json:"scale,omitempty"` // multiples only: shared (default, empty) or own
	Usual    bool      `json:"usual,omitempty"` // line only: draws the usual range of the one series (24h or 7d)

	MeasureY    string `json:"measure_y,omitempty"`    // quadrant only: the measure of the vertical axis (Measure is the horizontal one)
	MeasureSize string `json:"measure_size,omitempty"` // quadrant only: the measure of the size of the points, optional

	Measures []string `json:"measures,omitempty"` // parallel only: the measures of the axes after the first one (Measure), 2 to 5
}

// Selection says which objects a block is about.
type Selection struct {
	Mode    string     `json:"mode"`              // names|pattern|top|readers|all
	Names   []string   `json:"names,omitempty"`   // 12 at most
	Pattern string     `json:"pattern,omitempty"` // a prefix and a trailing * only
	N       int        `json:"n,omitempty"`
	By      string     `json:"by,omitempty"` // the measure that ranks, for top
	Of      *Selection `json:"of,omitempty"` // for readers: the topics whose readers are wanted
}
