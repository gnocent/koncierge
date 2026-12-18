package selfwatch

import (
	"os"
	"path/filepath"
	"runtime"
	"runtime/metrics"
	"slices"
)

// The disk is judged on the volume that holds the data directory (there is no ceiling of size of the base): orange from
// 85 % used, red from 95 %, red as well for a write refused or a projection that fills the volume within a day.
const (
	volumeWarn        = 0.85
	volumeBad         = 0.95
	projectionBadDays = 1.0
	day               = int64(86_400_000)
)

// WeekSize is the size on disk of one week file of the history of a cluster.
type WeekSize struct {
	Key    string `json:"key"`
	FromMs int64  `json:"from_ms"`
	Bytes  int64  `json:"bytes"`
}

// ClusterStorage is what the history of a cluster says of itself: where it lives, its week files, and whether it takes writes.
type ClusterStorage struct {
	ID    string
	Dir   string // the directory of the cluster, which holds marks.db
	Weeks []WeekSize
	// StoreError is why the history takes no write ("" when it does), DiskFull says that it is for want of room.
	StoreError string
	DiskFull   bool
}

// StorageSource tells where the data lives and gives the storage of every cluster.
type StorageSource struct {
	DataDir string
	Storage func() []ClusterStorage
}

// ClusterSizes is the storage of a cluster, measured.
type ClusterSizes struct {
	ID         string `json:"id"`
	WeekBytes  int64  `json:"week_bytes"`
	MarksBytes int64  `json:"marks_bytes"`
	// PerDayBytes is what its week files grow by in a day, as the files kept say it: their size over the days they cover.
	PerDayBytes int64      `json:"per_day_bytes"`
	Weeks       []WeekSize `json:"weeks,omitempty"`
	StoreError  string     `json:"store_error,omitempty"`
	DiskFull    bool       `json:"disk_full,omitempty"`
}

// Resources is what Koncierge uses: memory, goroutines, the volume of its data, and the size of what it keeps there.
type Resources struct {
	At         int64  `json:"at"`
	HeapBytes  uint64 `json:"heap_bytes"`
	SysBytes   uint64 `json:"sys_bytes"`
	Goroutines int    `json:"goroutines"`
	// Volume is what holds the data directory; VolumeKnown is false where it cannot be measured.
	VolumeKnown bool    `json:"volume_known"`
	VolumeTotal uint64  `json:"volume_total"`
	VolumeFree  uint64  `json:"volume_free"`
	UsedRatio   float64 `json:"used_ratio"`
	MetaBytes   int64   `json:"meta_bytes"`
	// Growth7dBytes is what the whole history grows by in 7 days, PerDayBytes in one day; ProjectionDays is how many days
	// the free room lasts at that pace (-1 when it cannot be told).
	PerDayBytes    int64          `json:"per_day_bytes"`
	Growth7dBytes  int64          `json:"growth_7d_bytes"`
	ProjectionDays float64        `json:"projection_days"`
	Clusters       []ClusterSizes `json:"clusters"`
	Level          Level          `json:"level"`
	// Reasons are the codes of what colours the level: volume_warn, volume_bad, store_failing, store_disk_full, projection.
	Reasons []string `json:"reasons,omitempty"`
}

// ReadResources measures the resources at the date now (ms).
func ReadResources(now int64, src StorageSource) Resources {
	samples := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}, {Name: "/memory/classes/total:bytes"}}
	metrics.Read(samples)
	r := Resources{At: now, HeapBytes: samples[0].Value.Uint64(), SysBytes: samples[1].Value.Uint64(), Goroutines: runtime.NumGoroutine(), ProjectionDays: -1}
	if src.DataDir != "" {
		r.VolumeTotal, r.VolumeFree, r.VolumeKnown = volumeOf(src.DataDir)
		r.MetaBytes = sizeWithWAL(filepath.Join(src.DataDir, "meta.db"))
	}
	if r.VolumeKnown && r.VolumeTotal > 0 {
		r.UsedRatio = 1 - float64(r.VolumeFree)/float64(r.VolumeTotal)
	}
	if src.Storage != nil {
		for _, st := range src.Storage() {
			cs := SizesOf(now, st)
			r.PerDayBytes += cs.PerDayBytes
			r.Clusters = append(r.Clusters, cs)
		}
	}
	r.Growth7dBytes = 7 * r.PerDayBytes
	if r.VolumeKnown && r.PerDayBytes > 0 {
		r.ProjectionDays = float64(r.VolumeFree) / float64(r.PerDayBytes)
	}
	r.Level, r.Reasons = JudgeResources(r)
	return r
}

// SizesOf measures the storage of a cluster.
func SizesOf(now int64, st ClusterStorage) ClusterSizes {
	cs := ClusterSizes{ID: st.ID, Weeks: slices.Clone(st.Weeks), StoreError: Scrub(st.StoreError), DiskFull: st.DiskFull}
	oldest := now
	for _, w := range st.Weeks {
		cs.WeekBytes += w.Bytes
		oldest = min(oldest, w.FromMs)
	}
	if st.Dir != "" {
		cs.MarksBytes = sizeWithWAL(filepath.Join(st.Dir, "marks.db"))
	}
	// The files cover at least one day: a history that began an hour ago does not project a disk filled by the evening.
	if span := max(now-oldest, day); cs.WeekBytes > 0 {
		cs.PerDayBytes = cs.WeekBytes * day / span
	}
	return cs
}

func sizeWithWAL(path string) int64 {
	var n int64
	for _, f := range []string{path, path + "-wal"} {
		if st, err := os.Stat(f); err == nil {
			n += st.Size()
		}
	}
	return n
}

// JudgeResources colours the resources: the volume by what it holds, the store by what it refuses, the projection by what it
// leaves of room. Memory is told, never coloured.
func JudgeResources(r Resources) (Level, []string) {
	level := LevelOK
	var why []string
	raise := func(l Level, code string) {
		level = max(level, l)
		why = append(why, code)
	}
	if r.VolumeKnown {
		switch {
		case r.UsedRatio >= volumeBad:
			raise(LevelBad, "volume_bad")
		case r.UsedRatio >= volumeWarn:
			raise(LevelWarn, "volume_warn")
		}
		if r.ProjectionDays >= 0 && r.ProjectionDays < projectionBadDays {
			raise(LevelBad, "projection")
		}
	}
	for _, c := range r.Clusters {
		switch {
		case c.DiskFull:
			raise(LevelBad, "store_disk_full")
		case c.StoreError != "":
			raise(LevelBad, "store_failing")
		}
	}
	return level, why
}
