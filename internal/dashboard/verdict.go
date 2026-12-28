package dashboard

import "slices"

// Verdict says whether a form can draw the block being written, and under which reductions.
type Verdict struct {
	Form    string   `json:"form"`
	OK      bool     `json:"ok"`      // at least one reduction admits the form
	Reduces []string `json:"reduces"` // the reductions that admit it, never nil
	Code    string   `json:"code"`    // the code of the refusal under the reduction of the block; empty if it admits the form
	Min     int      `json:"min,omitempty"`
	Max     int      `json:"max,omitempty"`
	Bare    bool     `json:"bare,omitempty"`    // admitted only without a measure: the block is kept with none
	N       int      `json:"n,omitempty"`       // Min, Max and N: set when the refusal is about the number of objects
	Windows []string `json:"windows,omitempty"` // set when the refusal is about the window: those the form takes for this measure
}

// Verdicts replays the whole validation (Check.Block) for each form of the catalogue, with the object, the measure,
// the selection and the window of b, under each of the three reductions. The title is left out: it does not depend on
// the form. The number of objects does not depend on the form either: c.Count is asked once.
func Verdicts(c Check, b Block) []Verdict {
	if b.ID == "" {
		b.ID = "draft"
	}
	b.Title = ""
	if c.Count != nil {
		count, done := c.Count, false
		var n int
		var known bool
		var cerr error
		c.Count = func(x Block) (int, bool, error) {
			if !done {
				n, known, cerr = count(x)
				done = true
			}
			return n, known, cerr
		}
	}
	own := max2(b.Reduce, "each")
	out := make([]Verdict, 0, len(Forms))
	for _, f := range Forms {
		v := Verdict{Form: f.Name, Reduces: []string{}}
		axes := formAxes(f.Name, b)
		for _, r := range Reduces {
			x := axes
			x.Form, x.Reduce = f.Name, r
			_, err := c.Block(x, nil)
			if err == nil {
				v.Reduces = append(v.Reduces, r)
				continue
			}
			if r == own {
				ref := CodeOf(err)
				v.Code = ref.Code
				if ref.Code == CodeObjects {
					v.Min, v.Max, v.N = ref.Min, ref.Max, ref.N
				}
			}
		}
		v.OK = len(v.Reduces) > 0
		// A form can take the measure over some windows only, and draw the others without one (the partitions, now).
		if !v.OK && (v.Code == CodeMeasure || v.Code == CodeWindow) && b.Measure != "" {
			var bare Refusal
			for _, r := range Reduces {
				x := axes
				x.Form, x.Reduce, x.Measure = f.Name, r, ""
				_, err := c.Block(x, nil)
				if err == nil {
					v.Reduces = append(v.Reduces, r)
				} else if r == own {
					bare = CodeOf(err)
				}
			}
			if len(v.Reduces) > 0 {
				v.OK, v.Code, v.Bare = true, "", true
			} else if bare.Code != "" && bare.Code != CodeMeasure {
				// The form takes no measure, and refuses the block for another reason: say that one.
				v.Code = bare.Code
				if bare.Code == CodeObjects {
					v.Min, v.Max, v.N = bare.Min, bare.Max, bare.N
				}
			}
		}
		if v.Code == CodeWindow {
			v.Windows = windowsFor(f.Name, b)
		}
		out = append(out, v)
	}
	return out
}

// windowsFor lists the windows over which form draws the object of b, with its measure or with none; nil when the
// window of b is one of them (what refuses it is then not the form).
func windowsFor(form string, b Block) []string {
	var out []string
	for _, w := range Windows {
		if form == "line" && b.Usual && !has(usualWindows, w) {
			continue
		}
		if Allowed(form, b.Object, b.Measure, w) == nil || Allowed(form, b.Object, "", w) == nil {
			out = append(out, w)
		}
	}
	if has(out, b.Window) {
		return nil
	}
	return out
}

// formAxes gives b as form would be judged: the other axes of a quadrant and of the parallel coordinates, the usual range of a
// line and the scale of small multiples belong to their form alone, so another form is judged without them; and a form not yet given the axes it needs is judged with
// the first measures it could take there, those the menu proposes, so that it is not refused for a choice the writer
// has not been asked yet. The measures of the block given are never changed.
func formAxes(form string, b Block) Block {
	if form != "quadrant" {
		b.MeasureY, b.MeasureSize = "", ""
	}
	if form != "parallel" {
		b.Measures = nil
	}
	if form != "line" {
		b.Usual = false
	}
	if form != "multiples" {
		b.Scale = ""
	}
	if b.Measure == "" {
		return b
	}
	switch {
	case form == "quadrant" && b.MeasureY == "":
		for _, m := range Measures {
			if m.Name != b.Measure && m.Object == b.Object && Allowed(form, b.Object, m.Name, b.Window) == nil {
				b.MeasureY = m.Name
				break
			}
		}
	case form == "parallel" && len(b.Measures) < minAxes:
		axes := slices.Clone(b.Measures)
		for _, m := range Measures {
			if len(axes) == minAxes {
				break
			}
			if m.Name != b.Measure && !has(axes, m.Name) && m.Object == b.Object && Allowed(form, b.Object, m.Name, b.Window) == nil {
				axes = append(axes, m.Name)
			}
		}
		b.Measures = axes
	}
	return b
}
