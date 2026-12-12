package masking

// Cover is a cursor on the value of a message that says, for a place in the tree,
// whether the masking replaces what is there, whatever it holds. It follows what
// the masking does (walk, entry and leaf): the members by name (a name with a dot
// is one name, a path is never written as text), the star, the rule that covers
// what lies under it, none that stops it deeper, the arrays that a path crosses and
// the one that hash hides whole.
//
// A caller that tells the form of a value (not its content) asks the cursor, not
// the rules: what it says is hidden has the same form whatever it holds, a null and
// a number alike. The zero Cover covers nothing.
type Cover struct {
	n *node
	// r is the rule that applies here: the one of the node, or the one inherited.
	r *rule
}

// ValueCover is the cursor at the root of the value. A nil plan covers nothing.
func (p *Plan) ValueCover() Cover {
	if p == nil || p.value == nil {
		return Cover{}
	}
	return Cover{n: p.value, r: p.value.rule}
}

func (c Cover) hides() bool { return c.r != nil && c.r.kind != kNone }

func (c Cover) deeper() bool { return c.n != nil && (len(c.n.kids) > 0 || c.n.star != nil) }

// Key is the cursor on the member name of an object.
func (c Cover) Key(name string) Cover {
	if c.n == nil {
		// Under a rule that covers what it holds: still covered.
		return c
	}
	child := c.n.kids[name]
	if child == nil {
		child = c.n.star
	}
	switch {
	case child != nil:
		r := c.r
		if child.rule != nil {
			r = child.rule
		}
		return Cover{n: child, r: r}
	case c.r != nil:
		return Cover{r: c.r}
	}
	return Cover{}
}

// Element is the cursor on the elements of an array: the path goes on in each.
func (c Cover) Element() Cover { return c }

// HidesScalar says that a scalar here (or a null) is replaced.
func (c Cover) HidesScalar() bool { return c.hides() }

// HidesObject says that an object here is replaced whole: a rule covers it and no
// path goes inside it. With one, the members decide, by Key.
func (c Cover) HidesObject() bool { return c.hides() && !c.deeper() }

// HidesArray says that an array here is hidden whole, whatever the method (the value says nothing of the list: not its length, nor what it
// holds), when no path goes inside it. Otherwise the elements decide, by Element.
func (c Cover) HidesArray() bool { return c.hides() && !c.deeper() }
