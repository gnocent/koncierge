package dashboard

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Limits of a dashboard.
const (
	MaxBlocks     = 12
	MaxRows       = 16
	MaxTitleRunes = 60
	MaxNames      = 12
)

// Check gathers what the server knows about a dashboard.
type Check struct {
	Scope     string                                       // "" for the global dashboard, else the cluster of a cluster dashboard
	MaxWindow func(cluster string) time.Duration           // the longest window a cluster keeps; nil: not checked
	Count     func(b Block) (n int, known bool, err error) // number of objects the block resolves to; nil: not checked; not known: not checked, default size
}

var windowLen = map[string]time.Duration{
	"now": 0, "1h": time.Hour, "24h": 24 * time.Hour, "7d": 7 * 24 * time.Hour, "15d": 15 * 24 * time.Hour,
}

// WindowLen is the length of a window; "now" is not a span, it is 0 (so is a name that is not a window).
func WindowLen(window string) time.Duration { return windowLen[window] }

// Doc checks a whole document.
func (c Check) Doc(d Doc) error {
	if len(d.Blocks) > MaxBlocks {
		return errTooMany()
	}
	var done []Block
	for _, b := range d.Blocks {
		nb, err := c.Block(b, done)
		if err != nil {
			return fmt.Errorf("block %q: %w", b.ID, err)
		}
		done = append(done, nb)
	}
	return nil
}

func errTooMany() error {
	return fmt.Errorf("the dashboard already has %d blocks: replace or remove one", MaxBlocks)
}

// Block checks a block against the others of the dashboard and returns it normalised (sizes filled and bounded).
func (c Check) Block(b Block, others []Block) (Block, error) {
	if len(others) >= MaxBlocks {
		return b, errTooMany()
	}
	if b.ID == "" {
		return b, fmt.Errorf("the block needs an id")
	}
	for _, o := range others {
		if o.ID == b.ID {
			return b, fmt.Errorf("the id %q is already used by another block", b.ID)
		}
	}
	f, ok := FormByName(b.Form)
	if !ok {
		return b, fmt.Errorf("unknown form %q: use one of %s", b.Form, formNames())
	}
	if err := Allowed(b.Form, b.Object, b.Measure, b.Window); err != nil {
		return b, err
	}
	folds, err := checkReduce(b, f)
	if err != nil {
		return b, err
	}
	b.Reduce = max2(b.Reduce, "each")
	if utf8.RuneCountInString(b.Title) > MaxTitleRunes {
		return b, fmt.Errorf("the title is longer than %d characters", MaxTitleRunes)
	}
	for _, r := range b.Title {
		if unicode.IsControl(r) {
			return b, fmt.Errorf("the title must be plain text, without control characters")
		}
	}
	if err := c.clusters(b, f); err != nil {
		return b, err
	}
	if err := checkScale(b); err != nil {
		return b, err
	}
	if b.Object != ObjCluster {
		if err := checkSelection(b.Select, b.Object, b.Measure); err != nil {
			return b, err
		}
		if err := checkAll(b); err != nil {
			return b, err
		}
	}
	n, known := len(b.Clusters), true
	all := b.Select.Mode == "all"
	if all {
		known = false // every broker or rack of the cluster: counted when the block is drawn
	}
	if b.Form != "cluster_state" && !all && c.Count != nil {
		var err error
		if n, known, err = c.Count(b); err != nil {
			return b, err
		}
	}
	if known && (c.Count != nil || b.Form == "cluster_state") {
		if folds {
			if n < 1 || n > MaxSelection {
				return b, fmt.Errorf("a %s over a selection takes 1 to %d objects, got %d", b.Reduce, MaxSelection, n)
			}
		} else if err := CheckObjects(b.Form, n); err != nil {
			return b, err
		}
	}
	if b.W == 0 && b.H == 0 {
		b.W, b.H = f.Default.W, f.Default.H
		if known && !folds {
			switch b.Form {
			case "bars":
				b.H = 1 + (n+2)/3
			case "heat":
				b.H = 1 + (n+4)/5
			}
		}
	}
	b.W = max(f.Min.W, min(f.Max.W, b.W))
	b.H = max(f.Min.H, min(f.Max.H, b.H))
	// The height is checked on the cells (CheckCells), not here: a block has no cell until it is placed.
	return b, nil
}

func max2(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// CheckCells checks a layout of cells: the number of blocks, the unicity of the ids, each block inside the 12
// columns, no overlap and the height.
func CheckCells(blocks []Block) error {
	if len(blocks) > MaxBlocks {
		return errTooMany()
	}
	seen := map[string]bool{}
	for i, b := range blocks {
		if seen[b.ID] {
			return fmt.Errorf("the id %q is already used by another block", b.ID)
		}
		seen[b.ID] = true
		if b.Col < 0 || b.Row < 0 || b.Col+b.W > Columns {
			return fmt.Errorf("block %q is outside the grid of %d columns", b.ID, Columns)
		}
		for _, o := range blocks[:i] {
			if hit(b, o) {
				return fmt.Errorf("blocks %q and %q overlap", o.ID, b.ID)
			}
		}
	}
	if rows := Rows(blocks); rows > MaxRows {
		return fmt.Errorf("the dashboard would be %d rows high, %d at most: make a block smaller or group several", rows, MaxRows)
	}
	return nil
}

// checkReduce validates the reduction of a block and says whether it folds a selection into one value (sum or max).
func checkReduce(b Block, f Form) (bool, error) {
	switch b.Reduce {
	case "", "each":
		return false, nil
	case "sum", "max":
		if !f.Sum {
			return false, fmt.Errorf("%s does not take %s: use indicator or line", f.Name, b.Reduce)
		}
		if _, ok := MeasureByName(b.Measure); !ok {
			return false, fmt.Errorf("%s needs a numeric measure", b.Reduce)
		}
		return true, nil
	}
	return false, fmt.Errorf("unknown reduce %q: use one of %s", b.Reduce, strings.Join(Reduces, ", "))
}

func (c Check) clusters(b Block, f Form) error {
	if len(b.Clusters) == 0 || (f.Name != "cluster_state" && len(b.Clusters) != 1) {
		if f.Name == "cluster_state" {
			return fmt.Errorf("cluster_state takes at least one cluster")
		}
		return fmt.Errorf("a block takes exactly one cluster, got %d", len(b.Clusters))
	}
	for _, cl := range b.Clusters {
		if cl == "" {
			return fmt.Errorf("a cluster name is empty")
		}
		if c.Scope != "" && cl != c.Scope {
			return fmt.Errorf("this dashboard belongs to the cluster %q: the block cannot use %q", c.Scope, cl)
		}
		if c.MaxWindow != nil {
			if keep := c.MaxWindow(cl); windowLen[b.Window] > keep {
				return fmt.Errorf("the cluster %q keeps %s of history, less than the window %s", cl, keep, b.Window)
			}
		}
	}
	return nil
}

// checkScale refuses a scale on a form that has no small multiples.
func checkScale(b Block) error {
	switch b.Scale {
	case "", "shared", "own":
	default:
		return fmt.Errorf("unknown scale %q: use shared or own", b.Scale)
	}
	if b.Scale != "" && b.Form != "multiples" {
		return fmt.Errorf("%s has no scale: only multiples takes shared or own", b.Form)
	}
	return nil
}

// checkAll holds the selection all (every broker or rack of the cluster) to the forms and objects that take it, and the
// topology to that selection.
func checkAll(b Block) error {
	if b.Select.Mode == "all" {
		if b.Form != "multiples" && b.Form != "topology" && b.Form != "saturation" {
			return fmt.Errorf("the selection all is for multiples, topology and saturation, not %s", b.Form)
		}
		if b.Object != ObjBroker && b.Object != ObjRack && b.Object != ObjHost {
			return fmt.Errorf("the selection all takes every broker, rack or host, not %s objects", b.Object)
		}
	}
	switch b.Form {
	case "thread":
		if b.Select.Mode != "names" || len(b.Select.Names) != 1 {
			return fmt.Errorf("thread draws one topic or one group: use a names selection with exactly one name")
		}
	case "saturation":
		if m := b.Select.Mode; m != "all" && m != "names" && m != "pattern" {
			return fmt.Errorf("saturation takes the selection all, names or pattern, not %s", m)
		}
	}
	if b.Form == "topology" && b.Select.Mode != "all" {
		return fmt.Errorf("topology draws every broker of the cluster: use the selection all")
	}
	return nil
}

func checkSelection(s Selection, object, measure string) error {
	switch s.Mode {
	case "all":
		// the forms and objects that take it are checked on the block (checkAll)
	case "names":
		if len(s.Names) < 1 || len(s.Names) > MaxNames {
			return fmt.Errorf("a names selection takes 1 to %d names, got %d", MaxNames, len(s.Names))
		}
		for _, n := range s.Names {
			if n == "" {
				return fmt.Errorf("a name of the selection is empty")
			}
		}
	case "pattern":
		p := s.Pattern
		if p == "" || p == "*" {
			return fmt.Errorf("a pattern needs a prefix before the final *")
		}
		if i := strings.Index(p, "*"); i >= 0 && i != len(p)-1 {
			return fmt.Errorf("a pattern is a prefix and a single * at the end, or an exact name")
		}
	case "top":
		if s.N < 1 {
			return fmt.Errorf("a top selection needs N of at least 1")
		}
		if s.By == "" {
			return fmt.Errorf("a top selection needs By, the measure that ranks")
		}
		m, ok := MeasureByName(s.By)
		if !ok || m.Object != object {
			return fmt.Errorf("the measure %q cannot rank %s objects", s.By, object)
		}
	case "readers":
		if object != ObjGroup {
			return fmt.Errorf("readers selects groups: the object must be group, not %s", object)
		}
		if s.Of == nil || s.Of.Mode == "readers" {
			return fmt.Errorf("readers needs Of, a selection of topics (names, pattern or top)")
		}
		return checkSelection(*s.Of, ObjTopic, "")
	default:
		return fmt.Errorf("unknown selection mode %q: use one of names, pattern, top, readers, all", s.Mode)
	}
	return nil
}
