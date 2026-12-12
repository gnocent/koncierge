package clusters

import (
	"context"
	"strings"

	"koncierge/internal/registry/decode"
	kshape "koncierge/internal/shape"
)

// schemaDeclares gives what the schema of a value declares, to name fields. It gives nothing for a value without a schema, and for one that
// the masking changed in any way (the schema is not told of such a value, nor are the names it declares), nor for one read in a format that
// the caller forced, nor for any value under a rule on the value (a null or an empty list is not changed by it: naming its fields would
// tell it from a number, which the masking denies).
func (c *Cluster) schemaDeclares(ctx context.Context, value seen, mv *maskView) *decode.Declared {
	if mv != nil && mv.value {
		return nil
	}
	if c.decoder == nil || value.schema == nil || value.hidden || value.forced != nil {
		return nil
	}
	d, err := c.decoder.Declared(ctx, value.raw)
	if err != nil {
		return nil
	}
	return d
}

// declaredNames tells which paths of the forms of a reading are names that a schema declares. A path is named only when every message that
// holds it was decoded with a schema that declares it: one message that does not, and it is data (a key of a map, a field of a message
// without schema, a value changed by the masking).
type declaredNames map[string]bool

func pathText(path []string) string { return strings.Join(path, "\x00") }

// note adds the form of a message and what its schema declares (nil: nothing).
func (n declaredNames) note(d *decode.Declared, f kshape.Form) {
	for _, x := range f.Fields {
		k := pathText(x.Path)
		ok := d != nil && d.Named(x.Path)
		if prev, seen := n[k]; seen {
			ok = ok && prev
		}
		n[k] = ok
	}
}

// of gives, for each field, whether its name is declared; a path never noted (a path the structure folded) is not.
func (n declaredNames) of(fields []fieldOut) []bool {
	out := make([]bool, len(fields))
	for i, f := range fields {
		out[i] = n[pathText(f.Path)]
	}
	return out
}
