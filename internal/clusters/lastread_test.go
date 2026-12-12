package clusters

import "testing"

func pair(gone bool, m *writeMark) pairRead { return pairRead{gone: gone, mark: m} }

// The last read of a topic is the last rise of the position of a group on it; the latest of the groups wins,
// a live group over a gone one at the same instant; no rise in the data is "older than the data".
func TestTheLastReadOfATopic(t *testing.T) {
	for _, c := range []struct {
		name  string
		pairs []pairRead
		want  lastRead
	}{
		{"no group", nil, lastRead{None: true}},
		{"the latest of the groups", []pairRead{pair(false, mark(0, 900, 300, 4)), pair(false, mark(0, 900, 600, 4))}, lastRead{At: 600_000}},
		{"a group that is gone", []pairRead{pair(true, mark(0, 900, 600, 4)), pair(false, mark(0, 900, 300, 4))}, lastRead{At: 600_000, Gone: true}},
		{"a live group wins a tie", []pairRead{pair(true, mark(0, 900, 600, 4)), pair(false, mark(0, 900, 600, 4))}, lastRead{At: 600_000}},
		{"a position put back is not a read", []pairRead{pair(false, mark(0, 900, 0, 4))}, lastRead{At: 0, Open: true}},
		{"older than the data: open at the first point", []pairRead{pair(false, mark(300, 900, 0, 3)), pair(false, mark(0, 900, 0, 4))}, lastRead{At: 0, Open: true}},
		{"a single point shows nothing", []pairRead{pair(false, mark(900, 900, 0, 1))}, lastRead{}},
		{"a gap in the series does not hide a rise", []pairRead{pair(false, mark(0, 900, 300, 2))}, lastRead{At: 300_000}},
	} {
		if got := resolveRead(c.pairs); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}
