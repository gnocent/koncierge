package selfwatch

import (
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
		{"projection of a week", func(r *Resources) { r.ProjectionDays = 7 }, LevelOK, ""},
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
