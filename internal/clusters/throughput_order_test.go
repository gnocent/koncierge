package clusters

import (
	"fmt"
	"math/rand"
	"slices"
	"testing"

	"koncierge/internal/series"
)

// The peaks are those of the blocks of each key, whatever the order in which the blocks of
// different keys come: key by key, slice by slice, or mixed with a key that misses a slice.
func TestThePeaksDoNotDependOnTheOrderOfTheBlocks(t *testing.T) {
	type block struct {
		key string
		b   series.Block
	}
	const keys, slices_, per, step = 7, 5, 4, 60
	from, to := int64(0), int64(slices_*per*step)
	var all [slices_][]block // by slice, the keys in the same order
	for s := range slices_ {
		for k := range keys {
			if k == 3 && s == 1 || k == 5 && s < 2 { // a key missing from a slice, one that appears later
				continue
			}
			vals := make([]int64, per)
			for i := range vals {
				n := int64(s*per + i)
				vals[i] = 1000 + n*int64(10+k) + n*n*int64(k+1) // rates that differ by key and rise
			}
			all[s] = append(all[s], block{fmt.Sprintf("t%d/%d", k%3, k), series.Block{Start: int64(s * per * step), Step: step, Vals: vals}})
		}
	}
	read := func(blocks []block) map[string]*peak {
		set := newPeakSet()
		for _, x := range blocks {
			set.take(x.key, x.b, from, to)
		}
		return set.byKey
	}
	var bySlice, byKey, mixed []block
	for s := range all {
		bySlice = append(bySlice, all[s]...)
	}
	names := map[string]bool{}
	for _, x := range bySlice {
		names[x.key] = true
	}
	for _, name := range slices.Sorted(func(yield func(string) bool) {
		for n := range names {
			if !yield(n) {
				return
			}
		}
	}) {
		for _, x := range bySlice {
			if x.key == name {
				byKey = append(byKey, x)
			}
		}
	}
	rnd := rand.New(rand.NewSource(1))
	for s := range all {
		part := slices.Clone(all[s])
		rnd.Shuffle(len(part), func(i, j int) { part[i], part[j] = part[j], part[i] })
		mixed = append(mixed, part...)
	}
	want := read(byKey)
	if len(want) != keys {
		t.Fatalf("%d keys, want %d", len(want), keys)
	}
	for name, got := range map[string]map[string]*peak{"by slice": read(bySlice), "mixed": read(mixed)} {
		if len(got) != len(want) {
			t.Errorf("%s: %d keys, want %d", name, len(got), len(want))
		}
		for key, w := range want {
			g := got[key]
			if g == nil {
				t.Errorf("%s: %s missing", name, key)
				continue
			}
			if g.n != w.n || g.t != w.t || g.v != w.v || g.value() != w.value() ||
				!slices.Equal(slices.Sorted(slices.Values(g.top)), slices.Sorted(slices.Values(w.top))) {
				t.Errorf("%s: %s is %+v, want %+v", name, key, *g, *w)
			}
		}
	}
	if want["t0/0"].n == 0 || want["t0/0"].value() == 0 {
		t.Errorf("no rate read: %+v", *want["t0/0"])
	}
}
