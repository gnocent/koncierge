package diag

import (
	"reflect"
	"testing"

	"koncierge/internal/source"
)

func TestMapDirs(t *testing.T) {
	got := mapDirs(&source.Topology{}, []source.LogDir{
		{Dir: "/c", Total: -1, Usable: -1, Offline: true},
		{Dir: "/b", Total: 100, Usable: 40},
		{Dir: "/a", Total: 100, Usable: 40},
		{Dir: "/e", Total: -1, Usable: -1},
		{Dir: "/d", Total: -1, Usable: -1, Err: "refused"},
	})
	want := []MapDir{
		{Dir: "/a", Total: 100, Used: 60, SameDisk: true},
		{Dir: "/b", Total: 100, Used: 60, SameDisk: true},
		{Dir: "/c", Total: -1, Used: -1, Offline: true},
		{Dir: "/e", Total: -1, Used: -1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("dirs: %+v", got)
	}
	if got := mapDirs(&source.Topology{}, []source.LogDir{{Dir: "/a", Err: "refused"}}); got != nil {
		t.Errorf("not read is absent: %+v", got)
	}
}
