package assistant

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"

	"koncierge/internal/dashboard"
)

// dashboardTools read and write the dashboard of the person, through the same routes as the screen.
func dashboardTools() []*Tool {
	return []*Tool{
		{
			Name: "dashboard_read",
			Description: "The dashboard of the person: its blocks (what each shows and under which form), their layout and the forms with their sizes. " +
				"Without cluster, the global dashboard; with a cluster, the dashboard of that cluster.",
			Params: object(nil, map[string]any{"cluster": prop("string", "Id of the cluster; the global dashboard when left out.")}),
			run: func(x *exec, a args) (any, error) {
				var out map[string]any
				return out, x.call("GET", dashboardPath(a, ""), nil, nil, &out)
			},
		},
		{
			Name:        "dashboard_set_block",
			Description: dashboardSetDescription(),
			Params:      dashboardSetParams(),
			writes:      true,
			run: func(x *exec, a args) (any, error) {
				b, _ := a["block"].(map[string]any)
				if b == nil {
					return nil, fmt.Errorf("block is required: an object describing the block")
				}
				body := map[string]any{}
				for k, v := range b {
					body[k] = v
				}
				id, _ := body["id"].(string)
				if id == "" {
					raw := make([]byte, 6)
					rand.Read(raw)
					id = hex.EncodeToString(raw)
				}
				delete(body, "id")
				if f, _ := body["form"].(string); f == "flow" || f == "cluster_state" {
					delete(body, "measure") // these forms have none: a model that gives one anyway is not refused for it
				}
				var out map[string]any
				if err := x.call("PUT", dashboardPath(a, "/blocks/"+esc(id)), nil, body, &out); err != nil {
					return nil, err
				}
				out["block_id"] = id
				return out, nil
			},
		},
		{
			Name:        "dashboard_move",
			Description: "Moves a block to another place in the order of the dashboard.",
			Params: dashboardBlockParams(map[string]any{
				"to": prop("integer", "New position in the order of the blocks, from 0."),
			}, "to"),
			writes: true,
			run: func(x *exec, a args) (any, error) {
				to, ok := a.num("to")
				if !ok {
					return nil, fmt.Errorf("to is required: the new position, from 0")
				}
				var out map[string]any
				return out, x.call("POST", dashboardPath(a, "/blocks/"+esc(a.str("block_id"))+"/move"), nil, map[string]any{"to": int(to)}, &out)
			},
		},
		{
			Name:        "dashboard_resize",
			Description: "Resizes a block, in cells; the sizes are brought within the bounds of its form.",
			Params: dashboardBlockParams(map[string]any{
				"w": prop("integer", "Width in cells."),
				"h": prop("integer", "Height in cells."),
			}, "w", "h"),
			writes: true,
			run: func(x *exec, a args) (any, error) {
				w, okW := a.num("w")
				h, okH := a.num("h")
				if !okW || !okH {
					return nil, fmt.Errorf("w and h are required: the size in cells")
				}
				var out map[string]any
				return out, x.call("POST", dashboardPath(a, "/blocks/"+esc(a.str("block_id"))+"/resize"), nil, map[string]any{"w": int(w), "h": int(h)}, &out)
			},
		},
		{
			Name:        "dashboard_remove",
			Description: "Removes a block from the dashboard of the person.",
			Params:      dashboardBlockParams(nil),
			writes:      true,
			run: func(x *exec, a args) (any, error) {
				var out map[string]any
				return out, x.call("DELETE", dashboardPath(a, "/blocks/"+esc(a.str("block_id"))), nil, nil, &out)
			},
		},
		{
			Name:        "dashboard_undo",
			Description: "Undoes the last set of changes not yet undone: all the changes of one message to the assistant, or one gesture made in the page.",
			Params:      object(nil, map[string]any{"cluster": prop("string", "Id of the cluster; the global dashboard when left out.")}),
			writes:      true,
			run: func(x *exec, a args) (any, error) {
				var out map[string]any
				return out, x.call("POST", dashboardPath(a, "/undo"), nil, nil, &out)
			},
		},
	}
}

// dashboardBlockParams are the parameters of the tools that act on one block.
func dashboardBlockParams(more map[string]any, required ...string) map[string]any {
	props := map[string]any{
		"cluster":  prop("string", "Id of the cluster whose dashboard is changed; the global dashboard when left out."),
		"block_id": prop("string", "Id of the block (dashboard_read)."),
	}
	for k, v := range more {
		props[k] = v
	}
	return object(append([]string{"block_id"}, required...), props)
}

func dashboardPath(a args, rest string) string {
	if id := a.str("cluster"); id != "" {
		return "/clusters/" + esc(id) + "/dashboard" + rest
	}
	return "/dashboard" + rest
}

func formNames() []string {
	out := make([]string, len(dashboard.Forms))
	for i, f := range dashboard.Forms {
		out[i] = f.Name
	}
	return out
}

func measureNames() []string {
	out := make([]string, len(dashboard.Measures))
	for i, m := range dashboard.Measures {
		out[i] = m.Name
	}
	return out
}

func dashboardSetDescription() string {
	var forms, measures []string
	for _, f := range dashboard.Forms {
		n := fmt.Sprintf("%d object", f.MinObjects)
		switch {
		case f.MaxObjects >= 1<<10:
			n = "any number of clusters"
		case f.MinObjects != f.MaxObjects:
			n = fmt.Sprintf("%d to %d objects", f.MinObjects, f.MaxObjects)
		case f.MinObjects > 1:
			n = fmt.Sprintf("%d objects", f.MinObjects)
		}
		forms = append(forms, fmt.Sprintf("%s (%s, default %dx%d cells)", f.Name, n, f.Default.W, f.Default.H))
	}
	for _, m := range dashboard.Measures {
		measures = append(measures, fmt.Sprintf("%s (%s, in %s)", m.Name, m.Object, m.Unit))
	}
	return "Adds a block to the dashboard of the person, or replaces the one with the same id. Forms: " + strings.Join(forms, "; ") +
		". Measures (object, unit): " + strings.Join(measures, "; ") +
		". Rules: a form shows only the number of objects it takes (use reduce sum or max to fold a selection into one); the window is now for the flow form and for the measures of a cluster; " +
		"a block is about one cluster, except cluster_state. Read the dashboard first (dashboard_read) to change an existing block. A refusal says the admitted values."
}

func dashboardSetParams() map[string]any {
	sel := map[string]any{
		"type": "object", "description": "Which objects: mode names (names, 12 at most), pattern (a prefix and a trailing *), top (n objects ranked by the measure by), readers (of: the topics whose consumer groups are wanted).",
		"properties": map[string]any{
			"mode":    enum("How the objects are chosen.", dashboard.Selections...),
			"names":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "For names."},
			"pattern": prop("string", "For pattern."),
			"n":       prop("integer", "For top: how many."),
			"by":      prop("string", "For top: the measure that ranks."),
			"of":      map[string]any{"type": "object", "description": "For readers: a selection of topics."},
		},
		"required": []string{"mode"},
	}
	block := object([]string{"form", "clusters", "object", "selection", "reduce", "window"}, map[string]any{
		"id":        prop("string", "Id of the block; to replace a block, its id; a new one when left out."),
		"form":      enum("How the block is drawn.", formNames()...),
		"title":     prop("string", "Plain text, 60 characters at most."),
		"w":         prop("integer", "Width in cells; the default of the form when left out."),
		"h":         prop("integer", "Height in cells; the default of the form when left out."),
		"clusters":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Ids of the cluster (one, except for cluster_state)."},
		"object":    enum("The kind of object shown.", dashboard.Objects...),
		"selection": sel,
		"measure":   enum("The measure; left out for the forms flow and cluster_state, which have none.", measureNames()...),
		"reduce":    enum("each: one per object; sum or max: fold the selection into one.", dashboard.Reduces...),
		"window":    enum("The period.", dashboard.Windows...),
	})
	return object([]string{"block"}, map[string]any{
		"cluster": prop("string", "Id of the cluster whose dashboard is changed; the global dashboard when left out."),
		"block":   block,
	})
}
