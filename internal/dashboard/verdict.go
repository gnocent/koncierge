package dashboard

// Verdict says whether a form can draw the block being written, and under which reductions.
type Verdict struct {
	Form    string   `json:"form"`
	OK      bool     `json:"ok"`      // at least one reduction admits the form
	Reduces []string `json:"reduces"` // the reductions that admit it, never nil
	Code    string   `json:"code"`    // the code of the refusal under the reduction of the block; empty if it admits the form
	Min     int      `json:"min,omitempty"`
	Max     int      `json:"max,omitempty"`
	Bare    bool     `json:"bare,omitempty"` // admitted only without a measure: the block is kept with none
	N       int      `json:"n,omitempty"`    // Min, Max and N: set when the refusal is about the number of objects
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
		if !v.OK && v.Code == CodeMeasure && b.Measure != "" {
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
		out = append(out, v)
	}
	return out
}

// formAxes gives b as form would be judged: the other axes of a quadrant belong to it alone, so another form is judged
// without them; and a quadrant not yet given its vertical axis is judged with the first measure it could take there,
// the one the menu proposes, so that it is not refused for a choice the writer has not been asked yet.
func formAxes(form string, b Block) Block {
	if form != "quadrant" {
		b.MeasureY, b.MeasureSize = "", ""
		return b
	}
	if b.MeasureY != "" || b.Measure == "" {
		return b
	}
	for _, m := range Measures {
		if m.Name != b.Measure && m.Object == b.Object && Allowed("quadrant", b.Object, m.Name, b.Window) == nil {
			b.MeasureY = m.Name
			break
		}
	}
	return b
}
