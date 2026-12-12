package operations

import (
	"slices"
	"strconv"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// UnitDef is a unit of an operation: a broker, a machine or a rack, with the brokers of the scope that it holds.
type UnitDef struct {
	ID      string  `json:"id"` // the broker id, the name of the machine or of the rack
	Kind    string  `json:"kind"`
	Brokers []int32 `json:"brokers"`
	Rack    string  `json:"rack"`
	Machine string  `json:"machine,omitempty"`
}

// maxUnits bounds the units evaluated at each capture (Evaluate and Advise); the units of a declaration are not cut.
const maxUnits = 50

// Units arranges the brokers of a scope in units of the given kind (store.Operation.Unit: broker, machine, rack), by id.
func Units(in diag.Input, kind string, scope []int32) []UnitDef {
	m := diag.BuildMap(in)
	var out []UnitDef
	byID := map[string]int{}
	for _, r := range m.Racks {
		for _, mc := range r.Machines {
			for _, b := range mc.Brokers {
				if !slices.Contains(scope, b.ID) {
					continue
				}
				id := strconv.Itoa(int(b.ID))
				switch kind {
				case diag.ScopeMachine:
					id = mc.Name
				case diag.ScopeRack:
					id = r.Name
				}
				i, ok := byID[id]
				if !ok {
					i = len(out)
					byID[id] = i
					out = append(out, UnitDef{ID: id, Kind: kind, Rack: r.Name, Machine: mc.Name})
				}
				out[i].Brokers = append(out[i].Brokers, b.ID)
			}
		}
	}
	for i := range out {
		slices.Sort(out[i].Brokers)
	}
	slices.SortFunc(out, func(a, b UnitDef) int {
		if x, y := a.Brokers[0], b.Brokers[0]; x != y {
			return int(x) - int(y)
		}
		return 0
	})
	return out
}

// Running gives the units in progress (down or catching up) that the declared parallelism covers, and those beyond it: the
// units go by the moment they went down, then by id, and one is beyond when more than parallel units are in progress or when
// it is not in the rack of the first.
func Running(units []store.OperationUnit, defs []UnitDef, parallel int) (within, beyond []string) {
	rack := map[string]string{}
	for _, d := range defs {
		rack[d.ID] = d.Rack
	}
	var run []store.OperationUnit
	for _, u := range units {
		if u.State == store.UnitDown || u.State == store.UnitCatchingUp {
			run = append(run, u)
		}
	}
	slices.SortFunc(run, func(a, b store.OperationUnit) int {
		if a.Down != b.Down {
			return int(a.Down - b.Down)
		}
		return compareIDs(a.Unit, b.Unit)
	})
	for _, u := range run {
		if len(within) < max(parallel, 1) && (len(within) == 0 || rack[u.Unit] == rack[within[0]]) {
			within = append(within, u.Unit)
		} else {
			beyond = append(beyond, u.Unit)
		}
	}
	return within, beyond
}

// compareIDs orders ids as numbers when they are, as text otherwise.
func compareIDs(a, b string) int {
	x, e1 := strconv.Atoi(a)
	y, e2 := strconv.Atoi(b)
	if e1 == nil && e2 == nil {
		return x - y
	}
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}
