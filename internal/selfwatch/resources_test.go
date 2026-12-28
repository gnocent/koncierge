package selfwatch

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestJudgeResources(t *testing.T) {
	base := Resources{VolumeKnown: true, ProjectionDays: -1}
	cases := []struct {
		name  string
		edit  func(*Resources)
		level Level
		code  string
	}{
		{"calm", func(r *Resources) { r.UsedRatio = 0.5 }, LevelOK, ""},
		{"84 percent", func(r *Resources) { r.UsedRatio = 0.84 }, LevelOK, ""},
		{"85 percent", func(r *Resources) { r.UsedRatio = 0.85 }, LevelWarn, "volume_warn"},
		{"95 percent", func(r *Resources) { r.UsedRatio = 0.95 }, LevelBad, "volume_bad"},
		{"projection under a day", func(r *Resources) { r.ProjectionDays = 0.5 }, LevelBad, "projection"},
		{"projection of a week", func(r *Resources) { r.ProjectionDays = 7 }, LevelWarn, "projection_warn"},
		{"projection under three days", func(r *Resources) { r.ProjectionDays = 2.9 }, LevelBad, "projection"},
		{"projection of three days", func(r *Resources) { r.ProjectionDays = 3 }, LevelWarn, "projection_warn"},
		{"projection of thirty days", func(r *Resources) { r.ProjectionDays = 30 }, LevelOK, ""},
		{"88 percent taken by others", func(r *Resources) { r.UsedRatio = 0.88 }, LevelWarn, "volume_warn"},
		{"write refused", func(r *Resources) { r.Clusters = []ClusterSizes{{ID: "a", StoreError: "io"}} }, LevelBad, "store_failing"},
		{"disk full", func(r *Resources) { r.Clusters = []ClusterSizes{{ID: "a", StoreError: "x", DiskFull: true}} }, LevelBad, "store_disk_full"},
		{"unknown volume is not coloured", func(r *Resources) { r.VolumeKnown, r.UsedRatio = false, 0.99 }, LevelOK, ""},
	}
	for _, c := range cases {
		r := base
		c.edit(&r)
		got, why := JudgeResources(r)
		if got != c.level || (c.code != "" && (len(why) == 0 || why[0] != c.code)) {
			t.Errorf("%s: %v %v", c.name, got, why)
		}
	}
}

func TestReadResourcesMeasuresTheFilesAndProjects(t *testing.T) {
	dir := t.TempDir()
	cdir := filepath.Join(dir, "clusters", "a")
	if err := os.MkdirAll(cdir, 0o755); err != nil {
		t.Fatal(err)
	}
	must := func(p string, n int) {
		if err := os.WriteFile(p, make([]byte, n), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	must(filepath.Join(dir, "meta.db"), 1000)
	must(filepath.Join(cdir, "marks.db"), 300)
	must(filepath.Join(cdir, "marks.db-wal"), 20)
	now := 10 * day
	r := ReadResources(now, StorageSource{DataDir: dir, Storage: func() []ClusterStorage {
		return []ClusterStorage{{ID: "a", Dir: cdir, Weeks: []WeekSize{{Key: "w1", FromMs: now - 4*day, Bytes: 4000}, {Key: "w2", FromMs: now - 2*day, Bytes: 2000}}}}
	}})
	if r.MetaBytes != 1000 || len(r.Clusters) != 1 {
		t.Fatalf("%+v", r)
	}
	c := r.Clusters[0]
	// 6000 bytes over 4 days: 1500 a day.
	if c.WeekBytes != 6000 || c.MarksBytes != 320 || c.PerDayBytes != 1500 || r.Growth7dBytes != 10500 {
		t.Errorf("%+v / %+v", c, r)
	}
	if r.Goroutines == 0 || r.HeapBytes == 0 {
		t.Errorf("no process figures: %+v", r)
	}
	if r.VolumeKnown && (r.ProjectionDays <= 0 || r.UsedRatio <= 0 || r.UsedRatio >= 1) {
		t.Errorf("volume: %+v", r)
	}
	// A history that began an hour ago does not project a full disk by the evening: the span is at least a day.
	young := SizesOf(now, ClusterStorage{ID: "b", Weeks: []WeekSize{{FromMs: now - 3_600_000, Bytes: 5000}}})
	if young.PerDayBytes != 5000 {
		t.Errorf("young: %+v", young)
	}
	// An error of the store that cites a URL does not carry it.
	if s := SizesOf(now, ClusterStorage{StoreError: "write https://x.example/p?k=1 failed"}); s.StoreError != "write https://x.example failed" {
		t.Errorf("%q", s.StoreError)
	}
}

func TestVolumeLevelIsTheVolumeAlone(t *testing.T) {
	for _, c := range []struct {
		r    Resources
		want Level
	}{
		{Resources{ProjectionDays: -1}, LevelNone},
		{Resources{VolumeKnown: true, ProjectionDays: -1, Clusters: []ClusterSizes{{StoreError: "io"}}}, LevelOK},
		{Resources{VolumeKnown: true, ProjectionDays: -1, UsedRatio: 0.88}, LevelWarn},
		{Resources{VolumeKnown: true, ProjectionDays: 2}, LevelBad},
	} {
		if got := volumeLevel(c.r); got != c.want {
			t.Errorf("%+v: %v, want %v", c.r, got, c.want)
		}
	}
}

func TestProjectCountsThePurge(t *testing.T) {
	const mib = int64(1 << 20)
	now, keep := 11*day, 15*day
	sized := func(first, bytes int64) Growth {
		return SizesOf(now, ClusterStorage{Weeks: []WeekSize{{FromMs: 4 * day, Bytes: bytes}}, FirstMs: first, KeepMs: keep}).growth()
	}
	cases := []struct {
		name string
		free int64
		in   []Growth
		want string
		days float64
	}{
		// Added yesterday, a Sunday: 7000 a day, not 7000 over the week since its Monday, which would settle and never fill.
		{"added yesterday", 100_000, []Growth{sized(now-day, 7000)}, ProjectionDaysLeft, 100_000.0 / 7000},
		{"added an hour ago", 1 << 40, []Growth{sized(now-3_600_000, 7000)}, ProjectionEarly, -1},
		{"first capture unreadable", 1 << 40, []Growth{sized(0, 7000)}, ProjectionEarly, -1},
		{"the demo", 31 << 30, []Growth{{PerDayBytes: 84*mib + mib/2, HeldBytes: 1 << 30, CeilingBytes: (84*mib + mib/2) * 22}}, ProjectionNever, -1},
		{"nothing written", 10, []Growth{sized(now-day, 0)}, ProjectionEmpty, -1},
		{"no cluster", 10, nil, ProjectionEmpty, -1},
		{"already above its ceiling", 10, []Growth{{PerDayBytes: 100, HeldBytes: 5000, CeilingBytes: 2200}}, ProjectionNever, -1},
		{"one settles before the volume is full", 1000, []Growth{
			{PerDayBytes: 100, HeldBytes: 0, CeilingBytes: 200},
			{PerDayBytes: 100, HeldBytes: 0, CeilingBytes: 10_000}}, ProjectionDaysLeft, 8},
	}
	for _, c := range cases {
		days, got := Project(c.free, c.in)
		if got != c.want || math.Abs(days-c.days) > 1e-9 {
			t.Errorf("%s: %q %v, want %q %v", c.name, got, days, c.want, c.days)
		}
	}
}

func TestSettlesBytesIsTheHistoryAtItsCeiling(t *testing.T) {
	now := 40 * day
	st := []ClusterStorage{
		{ID: "a", Weeks: []WeekSize{{FromMs: now - 4*day, Bytes: 4000}}, FirstMs: now - 4*day, KeepMs: 15 * day},
		{ID: "b", Weeks: []WeekSize{{FromMs: now - day, Bytes: 100}}, FirstMs: now - day, KeepMs: day},
	}
	r := ReadResources(now, StorageSource{Storage: func() []ClusterStorage { return st }})
	// a: 1000 a day over 22 days; b: 100 a day over 8 days.
	if r.SettlesBytes != 22_800 || r.Projection != "" || r.ProjectionDays != -1 {
		t.Errorf("%d %q %v", r.SettlesBytes, r.Projection, r.ProjectionDays)
	}
	st[1].FirstMs = now - 3_600_000
	if r := ReadResources(now, StorageSource{Storage: func() []ClusterStorage { return st }}); r.SettlesBytes != 0 {
		t.Errorf("early: %d", r.SettlesBytes)
	}
}

// With little room left and a history of an hour, the day is an upper bound, and the answer says it.
func TestTheDayOfAnEarlyHistoryIsAtMost(t *testing.T) {
	now := 40 * day
	of := func(first int64) map[string]any {
		r := ReadResources(now, StorageSource{DataDir: t.TempDir(), Storage: func() []ClusterStorage {
			return []ClusterStorage{{ID: "a", Weeks: []WeekSize{{FromMs: now - 3*day, Bytes: 1 << 60}}, FirstMs: first, KeepMs: 15 * day}}
		}})
		raw, _ := json.Marshal(r)
		out := map[string]any{}
		_ = json.Unmarshal(raw, &out)
		return out
	}
	for name, first := range map[string]int64{"an hour old": now - 3_600_000, "unreadable": 0} {
		if m := of(first); m["projection"] != ProjectionDaysLeft || m["projection_at_most"] != true {
			t.Errorf("%s: %v", name, m)
		}
	}
	if m := of(now - 3*day); m["projection"] != ProjectionDaysLeft || m["projection_at_most"] != nil {
		t.Errorf("three days old: %v", m)
	}
}
