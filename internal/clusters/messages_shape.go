package clusters

import (
	"strings"

	"koncierge/internal/masking"
	kshape "koncierge/internal/shape"
)

// shapeCover follows the cursor of the masking (masking.Cover) in the tree that shape walks. What it says
// is hidden has the same form whatever it holds.
type shapeCover struct{ c masking.Cover }

func (s shapeCover) Key(name string) kshape.Cover { return shapeCover{s.c.Key(name)} }
func (s shapeCover) Element() kshape.Cover        { return shapeCover{s.c.Element()} }
func (s shapeCover) HidesScalar() bool            { return s.c.HidesScalar() }
func (s shapeCover) HidesObject() bool            { return s.c.HidesObject() }
func (s shapeCover) HidesArray() bool             { return s.c.HidesArray() }

// maskedSides are the sides of a message that the masking hides, which a comparison does not judge: not the same, not different. A key
// that the masking changed in any way counts (a last-4 is neither equal nor different), a value hidden whole too (it has no form), and a
// named header; a value hidden field by field has a form, where the hidden fields are of the genre masked.
type maskedSides struct {
	key, value bool
	headers    []string
}

// names are the sides as the page says them: key, value, headers.<name>.
func (m maskedSides) names() []string {
	var out []string
	if m.key {
		out = append(out, "key")
	}
	if m.value {
		out = append(out, "value")
	}
	for _, h := range m.headers {
		out = append(out, "headers."+h)
	}
	return out
}

func (m maskedSides) any() bool { return m.key || m.value || len(m.headers) > 0 }

// sidesOf says which sides of a message the masking hid, from what was seen of them and the fields hidden in the headers.
func sidesOf(key, value seen, headers []masking.Field) maskedSides {
	m := maskedSides{key: key.hidden, value: value.hidden && value.whole}
	for _, f := range headers {
		if name, ok := strings.CutPrefix(f.Path, "headers."); ok {
			m.headers = append(m.headers, name)
		}
	}
	return m
}

// formOf gives the form of the value of a message as the caller reads it: from the tree that the caller sees (the masked one) and the
// cursor of the masking, so that a hidden field is of the genre masked whatever it holds. It says false when the value has no form: it is
// not JSON, it is hidden whole, or it is null. A value that the masking hides whole gives nothing, never a form of what it hid.
func formOf(value seen, mv *maskView) (kshape.Form, bool) {
	if value.hidden && value.whole {
		return kshape.Form{}, false
	}
	tree, ok := value.tree()
	if !ok {
		return kshape.Form{}, false
	}
	var c kshape.Cover
	if mv != nil && mv.value {
		c = shapeCover{mv.plan.ValueCover()}
	}
	return kshape.Of(tree, c), true
}
