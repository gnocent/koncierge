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
	AgentsOn  func(cluster string) (broker, host bool)     // which agents a cluster reads; nil: not checked
	Count     func(b Block) (n int, known bool, err error) // number of objects the block resolves to; nil: not checked; not known: not checked, default size
}

var windowLen = map[string]time.Duration{
	"now": 0, "1h": time.Hour, "6h": 6 * time.Hour, "24h": 24 * time.Hour, "72h": 72 * time.Hour, "7d": 7 * 24 * time.Hour, "15d": 15 * 24 * time.Hour,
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
	return refuse(CodeOther, "the dashboard already has %d blocks: replace or remove one", MaxBlocks)
}

// Block checks a block against the others of the dashboard and returns it normalised (sizes filled and bounded).
func (c Check) Block(b Block, others []Block) (Block, error) {
	if len(others) >= MaxBlocks {
		return b, errTooMany()
	}
	if b.ID == "" {
		return b, refuse(CodeOther, "the block needs an id")
	}
	for _, o := range others {
		if o.ID == b.ID {
			return b, refuse(CodeOther, "the id %q is already used by another block", b.ID)
		}
	}
	f, ok := FormByName(b.Form)
	if !ok {
		return b, refuse(CodeOther, "unknown form %q: use one of %s", b.Form, formNames())
	}
	if b.Form == "cluster_state" {
		// The form has neither measure nor window: what the menu keeps for the other forms is dropped, not refused.
		b.Measure, b.Window = "", "now"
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
		return b, refuse(CodeOther, "the title is longer than %d characters", MaxTitleRunes)
	}
	for _, r := range b.Title {
		if unicode.IsControl(r) {
			return b, refuse(CodeOther, "the title must be plain text, without control characters")
		}
	}
	if err := c.clusters(b, f); err != nil {
		return b, err
	}
	// After the clusters: a cluster out of the scope is refused before its agents are told.
	if err := c.agent(b); err != nil {
		return b, err
	}
	if err := checkScale(b); err != nil {
		return b, err
	}
	if err := checkAxes(b); err != nil {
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
				return b, refuseObjects(1, MaxSelection, n, "a %s over a selection takes 1 to %d objects, got %d", b.Reduce, MaxSelection, n)
			}
		} else if err := CheckObjects(b.Form, n); err != nil {
			return b, err
		}
	}
	if err := checkUsual(b, n, known && c.Count != nil); err != nil {
		return b, err
	}
	if b.W == 0 && b.H == 0 {
		b.W, b.H = f.Default.W, f.Default.H
		if known && !folds {
			switch b.Form {
			case "bars":
				b.H = 1 + (n+2)/3
			case "heat", "peaks":
				b.H = 1 + (n+4)/5
			}
		}
	}
	// A single dimension asked ("half the width"): the other is the default one of the form, not its minimum.
	if b.W == 0 {
		b.W = f.Default.W
	}
	if b.H == 0 {
		b.H = f.Default.H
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
			return refuse(CodeOther, "the id %q is already used by another block", b.ID)
		}
		seen[b.ID] = true
		if b.Col < 0 || b.Row < 0 || b.Col+b.W > Columns {
			return refuse(CodeOther, "block %q is outside the grid of %d columns", b.ID, Columns)
		}
		for _, o := range blocks[:i] {
			if hit(b, o) {
				return refuse(CodeOther, "blocks %q and %q overlap", o.ID, b.ID)
			}
		}
	}
	if rows := Rows(blocks); rows > MaxRows {
		return refuse(CodeOther, "the dashboard would be %d rows high, %d at most: make a block smaller or group several", rows, MaxRows)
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
			return false, refuse(CodeReduce, "%s does not take %s: use indicator or line", f.Name, b.Reduce)
		}
		m, ok := MeasureByName(b.Measure)
		if !ok {
			return false, refuse(CodeReduce, "%s needs a numeric measure", b.Reduce)
		}
		if b.Reduce == "sum" && !m.Additive {
			return false, refuse(CodeReduce, "%s does not add up (a share, a latency, an age or a fill): use max, the worst of the selection", m.Name)
		}
		return true, nil
	}
	return false, refuse(CodeReduce, "unknown reduce %q: use one of %s", b.Reduce, strings.Join(Reduces, ", "))
}

func (c Check) clusters(b Block, f Form) error {
	if len(b.Clusters) == 0 || (f.Name != "cluster_state" && len(b.Clusters) != 1) {
		if f.Name == "cluster_state" {
			return refuseObjects(1, 1<<10, len(b.Clusters), "cluster_state takes at least one cluster")
		}
		return refuseObjects(1, 1, len(b.Clusters), "a block takes exactly one cluster, got %d", len(b.Clusters))
	}
	for _, cl := range b.Clusters {
		if cl == "" {
			return refuse(CodeOther, "a cluster name is empty")
		}
		if c.Scope != "" && cl != c.Scope {
			return refuse(CodeOther, "this dashboard belongs to the cluster %q: the block cannot use %q", c.Scope, cl)
		}
		if c.MaxWindow != nil {
			if keep := c.MaxWindow(cl); windowLen[b.Window] > keep {
				return refuse(CodeRetention, "the cluster %q keeps %s of history, less than the window %s", cl, keep, b.Window)
			}
		}
	}
	return nil
}

// usualWindows are the windows over which the usual range is drawn.
var usualWindows = []string{"24h", "7d"}

// checkUsual holds the usual range to what can draw it: a line of one object read as it is (no sum, no maximum), over
// 24h or 7d, of a measure that has one. counted says that n is the number of objects the block resolves to.
func checkUsual(b Block, n int, counted bool) error {
	if !b.Usual {
		return nil
	}
	if b.Form != "line" {
		return refuse(CodeOther, "the usual range is only drawn by line, not %s", b.Form)
	}
	if !has(usualWindows, b.Window) {
		return refuse(CodeWindow, "the usual range is drawn over 24h or 7d, not %s", b.Window)
	}
	if m, ok := MeasureByName(b.Measure); !ok || !m.Usual {
		return refuse(CodeMeasure, "the measure %s has no usual range", b.Measure)
	}
	if b.Reduce == "sum" || b.Reduce == "max" {
		return refuse(CodeReduce, "the usual range is that of one object read as it is, not of a %s", b.Reduce)
	}
	series := 0
	switch {
	case b.Select.Mode == "names":
		series = len(b.Select.Names)
	case counted:
		series = n
	}
	if series != 1 {
		return refuseObjects(1, 1, series, "the usual range needs a single series: one object")
	}
	return nil
}

// checkScale refuses a scale on a form that has no small multiples.
func checkScale(b Block) error {
	switch b.Scale {
	case "", "shared", "own":
	default:
		return refuse(CodeOther, "unknown scale %q: use shared or own", b.Scale)
	}
	if b.Scale != "" && b.Form != "multiples" {
		return refuse(CodeOther, "%s has no scale: only multiples takes shared or own", b.Form)
	}
	return nil
}

// checkAxes holds the other axes of the quadrant and of the parallel coordinates: each belongs to its form alone, and
// each one is a measure the form can place, different from the others.
func checkAxes(b Block) error {
	if b.Form == "parallel" {
		if b.MeasureY != "" || b.MeasureSize != "" {
			return refuse(CodeMeasure, "parallel takes its other axes in measures: measure_y and measure_size belong to quadrant only")
		}
		return checkParallel(b)
	}
	if len(b.Measures) > 0 {
		return refuse(CodeMeasure, "measures belongs to parallel only")
	}
	if b.Form != "quadrant" {
		if b.MeasureY != "" || b.MeasureSize != "" {
			return refuse(CodeMeasure, "%s has one measure: measure_y and measure_size belong to quadrant only", b.Form)
		}
		return nil
	}
	if b.MeasureY == "" {
		return refuse(CodeMeasure, "quadrant needs measure_y, the measure of the vertical axis, besides measure for the horizontal one")
	}
	if b.MeasureY == b.Measure {
		return refuse(CodeMeasure, "measure_y must differ from measure: the quadrant crosses two measures")
	}
	if err := Allowed("quadrant", b.Object, b.MeasureY, b.Window); err != nil {
		return err
	}
	if b.MeasureSize == "" {
		return nil
	}
	if b.MeasureSize == b.Measure || b.MeasureSize == b.MeasureY {
		return refuse(CodeMeasure, "measure_size must differ from measure and measure_y: the size of the points is a third measure")
	}
	return Allowed("quadrant", b.Object, b.MeasureSize, b.Window)
}

// The number of measures the parallel coordinates take besides the first one.
const minAxes, maxAxes = 2, 5

// checkParallel holds the axes after the first one. When some are missing, the refusal lists the measures of the object
// that are admitted, so that a model can complete the block without guessing.
func checkParallel(b Block) error {
	if n := len(b.Measures); n < minAxes || n > maxAxes {
		var admitted []string
		for _, m := range Measures {
			if m.Object == b.Object && Allowed("parallel", b.Object, m.Name, b.Window) == nil {
				admitted = append(admitted, m.Name)
			}
		}
		return refuse(CodeMeasure, "parallel takes %d to %d names in measures, besides measure, got %d: for %s use %s",
			minAxes, maxAxes, n, b.Object, strings.Join(admitted, ", "))
	}
	seen := map[string]bool{b.Measure: true}
	for _, name := range b.Measures {
		if seen[name] {
			return refuse(CodeMeasure, "%s is named twice: each axis of parallel is a different measure, in measure and in measures", name)
		}
		seen[name] = true
		if err := Allowed("parallel", b.Object, name, b.Window); err != nil {
			return err
		}
	}
	return nil
}

// checkAll holds the selection all (every broker or rack of the cluster) to the forms and objects that take it, and the
// topology to that selection.
func checkAll(b Block) error {
	if b.Select.Mode == "all" {
		if b.Form != "multiples" && b.Form != "topology" && b.Form != "saturation" && b.Form != "balance" {
			return refuse(CodeSelection, "the selection all is for multiples, topology, saturation and balance, not %s", b.Form)
		}
		if b.Object != ObjBroker && b.Object != ObjRack && b.Object != ObjHost {
			return refuse(CodeObject, "the selection all takes every broker, rack or host, not %s objects", b.Object)
		}
	}
	switch b.Form {
	case "partitions", "calendar", "cumulative", "candles", "ridges":
		if b.Select.Mode != "names" || len(b.Select.Names) != 1 {
			return refuse(CodeSelection, "%s draws one object: use a names selection with exactly one name", b.Form)
		}
	case "matrix":
		if m := b.Select.Mode; m != "top" && m != "names" && m != "pattern" {
			return refuse(CodeSelection, "matrix takes the selection top, names or pattern, not %s", m)
		}
	case "thread":
		if b.Select.Mode != "names" || len(b.Select.Names) != 1 {
			return refuse(CodeSelection, "thread draws one topic or one group: use a names selection with exactly one name")
		}
	case "saturation":
		if m := b.Select.Mode; m != "all" && m != "names" && m != "pattern" {
			return refuse(CodeSelection, "saturation takes the selection all, names or pattern, not %s", m)
		}
	}
	if b.Form == "topology" && b.Select.Mode != "all" {
		return refuse(CodeSelection, "topology draws every broker of the cluster: use the selection all")
	}
	return nil
}

func checkSelection(s Selection, object, measure string) error {
	switch s.Mode {
	case "all":
		// the forms and objects that take it are checked on the block (checkAll)
	case "names":
		if len(s.Names) < 1 || len(s.Names) > MaxNames {
			return refuseObjects(1, MaxNames, len(s.Names), "a names selection takes 1 to %d names, got %d", MaxNames, len(s.Names))
		}
		for _, n := range s.Names {
			if n == "" {
				return refuse(CodeSelection, "a name of the selection is empty")
			}
		}
	case "pattern":
		p := s.Pattern
		if p == "" || p == "*" {
			return refuse(CodeSelection, "a pattern needs a prefix before the final *")
		}
		if i := strings.Index(p, "*"); i >= 0 && i != len(p)-1 {
			return refuse(CodeSelection, "a pattern is a prefix and a single * at the end, or an exact name")
		}
	case "top":
		if s.N < 1 {
			return refuse(CodeSelection, "a top selection needs N of at least 1")
		}
		if s.By == "" {
			return refuse(CodeSelection, "a top selection needs By, the measure that ranks")
		}
		m, ok := MeasureByName(s.By)
		if !ok || m.Object != object {
			return refuse(CodeMeasure, "the measure %q cannot rank %s objects", s.By, object)
		}
	case "readers":
		if object != ObjGroup {
			return refuse(CodeObject, "readers selects groups: the object must be group, not %s", object)
		}
		if s.Of == nil || s.Of.Mode == "readers" {
			return refuse(CodeSelection, "readers needs Of, a selection of topics (names, pattern or top)")
		}
		return checkSelection(*s.Of, ObjTopic, "")
	default:
		return refuse(CodeSelection, "unknown selection mode %q: use one of names, pattern, top, readers, all", s.Mode)
	}
	return nil
}

// agent refuses a measure that an agent provides on a cluster that reads no such agent. An agent that is plugged in but
// silent is not refused: the block shows that it has no measure yet. It runs before any resolution of the names.
// Every axis is judged: the other axes of a quadrant and of the parallel coordinates come from an agent as the first
// one may. An unknown measure, or one of another object, is left to checkAxes, whose message says what is wrong.
func (c Check) agent(b Block) error {
	if c.AgentsOn == nil {
		return nil
	}
	names := []string{b.Measure}
	switch b.Form {
	case "quadrant":
		names = append(names, b.MeasureY, b.MeasureSize)
	case "parallel":
		names = append(names, b.Measures...)
	}
	for i, name := range names {
		m, ok := MeasureByName(name)
		if !ok || m.Agent == "" || (i > 0 && m.Object != b.Object) {
			continue
		}
		for _, cl := range b.Clusters {
			broker, host := c.AgentsOn(cl)
			switch {
			case m.Agent == AgentBroker && !broker:
				return refuse(CodeAgent, "%s comes from the agent of the brokers, and the cluster %s has none plugged in", m.Name, cl)
			case m.Agent == AgentHost && !host:
				return refuse(CodeAgent, "%s comes from the agent of the machines, and the cluster %s has none plugged in", m.Name, cl)
			}
		}
	}
	return nil
}
