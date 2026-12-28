package selfwatch

import (
	"cmp"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"runtime/metrics"
	"slices"
)

// The disk is judged on the volume that holds the data directory (there is no ceiling of size of the base): orange from
// 85 % used or less than 30 days left, red from 95 % or less than 3 days left, and red for a write refused.
const (
	volumeWarn         = 0.85
	volumeBad          = 0.95
	projectionWarnDays = 30.0
	projectionBadDays  = 3.0
	day                = int64(86_400_000)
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
	// FirstMs is the date of the oldest capture kept (0 when it cannot be read), KeepMs how long a week is kept.
	FirstMs, KeepMs int64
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
	// ceiling is what the week files settle at once the purge runs (0: nothing bounds them), early that the history is
	// under a day old.
	ceiling int64
	early   bool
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
	MetaBytes   int64   `json:"meta_bytes,omitempty"`
	// PerDayBytes is what the history writes in a day, Growth7dBytes in 7 days, the purge not counted.
	PerDayBytes   int64 `json:"per_day_bytes"`
	Growth7dBytes int64 `json:"growth_7d_bytes"`
	// Projection is what can be said of the day the volume is full, the purge counted (empty when the volume cannot be
	// measured); ProjectionDays is how many days are left, -1 unless Projection is "days".
	Projection     string  `json:"projection,omitempty"`
	ProjectionDays float64 `json:"projection_days"`
	// ProjectionAtMost says that ProjectionDays is an upper bound: a cluster that writes is too young, or of an
	// unknown age, for its pace to be more than a floor.
	ProjectionAtMost bool `json:"projection_at_most,omitempty"`
	// SettlesBytes is what the history alone settles at (0 when nothing is written or it is too early to say).
	SettlesBytes int64 `json:"settles_bytes,omitempty"`
	// OwnBytes is what Koncierge keeps for the clusters held: history and marks, and meta.db when Scope is "all". Scope is
	// "all" for a caller who has a role by default and on every cluster, "yours" otherwise ("" outside the route).
	OwnBytes int64  `json:"own_bytes"`
	Scope    string `json:"scope,omitempty"`
	// VolumeLevel is the colour of the volume alone, without the writes refused.
	VolumeLevel Level          `json:"volume_level"`
	Clusters    []ClusterSizes `json:"clusters"`
	Level       Level          `json:"level"`
	// Reasons are the codes of what colours the level: volume_warn, volume_bad, projection_warn, projection, store_failing,
	// store_disk_full.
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
			r.Clusters = append(r.Clusters, SizesOf(now, st))
		}
	}
	growths := r.total()
	r.OwnBytes += r.MetaBytes
	if r.VolumeKnown {
		r.ProjectionDays, r.Projection = Project(int64(r.VolumeFree), growths)
		r.ProjectionAtMost = r.Projection == ProjectionDaysLeft && unsaid(growths) == ProjectionEarly
	}
	r.VolumeLevel = volumeLevel(r)
	r.Level, r.Reasons = JudgeResources(r)
	return r
}

// total adds up what depends on the clusters held, and gives their growths.
func (r *Resources) total() []Growth {
	r.PerDayBytes, r.SettlesBytes, r.OwnBytes = 0, 0, 0
	var growths []Growth
	for _, c := range r.Clusters {
		r.PerDayBytes += c.PerDayBytes
		r.OwnBytes += c.WeekBytes + c.MarksBytes
		growths = append(growths, c.growth())
	}
	r.Growth7dBytes = 7 * r.PerDayBytes
	if unsaid(growths) == "" {
		for _, g := range growths {
			r.SettlesBytes += max(g.CeilingBytes, g.HeldBytes)
		}
	}
	return growths
}

// Growth is what a projection needs of the history of a cluster.
type Growth struct {
	PerDayBytes, HeldBytes int64
	CeilingBytes           int64 // 0: nothing is purged, the history grows without end
	Early                  bool  // under a day of history
}

func (c ClusterSizes) growth() Growth {
	return Growth{PerDayBytes: c.PerDayBytes, HeldBytes: c.WeekBytes, CeilingBytes: c.ceiling, Early: c.early}
}

// What can be said of the day the volume is full.
const (
	ProjectionDaysLeft = "days"
	ProjectionEmpty    = "empty" // no cluster has written anything
	ProjectionEarly    = "early" // a cluster that writes has under a day of history
	ProjectionNever    = "never"
)

// unsaid says why nothing can be told of where the history settles ("" when it can).
func unsaid(growths []Growth) string {
	why := ProjectionEmpty
	for _, g := range growths {
		if g.PerDayBytes > 0 {
			if g.Early {
				return ProjectionEarly
			}
			why = ""
		}
	}
	return why
}

// Project says when the free room of the volume is filled, the purge counted: each history grows at its pace until its
// ceiling. The days are -1 unless the word is "days".
func Project(free int64, growths []Growth) (float64, string) {
	type rise struct{ pace, room, days float64 }
	var rises []rise
	var pace float64
	for _, g := range growths {
		if g.PerDayBytes <= 0 {
			continue
		}
		room := math.Inf(1)
		if g.CeilingBytes > 0 {
			room = float64(max(g.CeilingBytes-g.HeldBytes, 0))
		}
		p := float64(g.PerDayBytes)
		rises = append(rises, rise{p, room, room / p})
		pace += p
	}
	slices.SortFunc(rises, func(a, b rise) int { return cmp.Compare(a.days, b.days) })
	// settled is what the histories that reached their ceiling have taken, pace what the others still write in a day.
	var settled float64
	for _, x := range rises {
		if settled+pace*x.days >= float64(free) {
			return max(float64(free)-settled, 0) / pace, ProjectionDaysLeft
		}
		settled += x.room
		pace -= x.pace
	}
	if why := unsaid(growths); why != "" {
		return -1, why
	}
	return -1, ProjectionNever
}

// SizesOf measures the storage of a cluster.
func SizesOf(now int64, st ClusterStorage) ClusterSizes {
	cs := ClusterSizes{ID: st.ID, Weeks: slices.Clone(st.Weeks), StoreError: Scrub(st.StoreError), DiskFull: st.DiskFull}
	oldest := now
	for _, w := range st.Weeks {
		cs.WeekBytes += w.Bytes
		oldest = min(oldest, w.FromMs)
	}
	// The first week is dated by its Monday: a cluster added on a Sunday would seem to write seven times less.
	oldest = max(oldest, st.FirstMs)
	if st.Dir != "" {
		cs.MarksBytes = sizeWithWAL(filepath.Join(st.Dir, "marks.db"))
	}
	// The files cover at least one day: a history that began an hour ago does not project a disk filled by the evening.
	if span := max(now-oldest, day); cs.WeekBytes > 0 {
		// In floating point: bytes times milliseconds leaves an int64 past 100 GB.
		cs.PerDayBytes = int64(float64(cs.WeekBytes) * float64(day) / float64(span))
		cs.early = st.FirstMs == 0 || now-st.FirstMs < day
	}
	// A week is deleted once wholly older than the retention: the one that has begun comes on top of it.
	if st.KeepMs > 0 {
		cs.ceiling = int64(float64(cs.PerDayBytes) * float64(st.KeepMs+7*day) / float64(day))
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

// volumeLevel colours the volume by what it holds and by the days the projection leaves of it.
func volumeLevel(r Resources) Level {
	level, _ := judgeVolume(r)
	return level
}

func judgeVolume(r Resources) (Level, []string) {
	if !r.VolumeKnown {
		return LevelNone, nil
	}
	level := LevelOK
	var why []string
	raise := func(l Level, code string) {
		level = max(level, l)
		why = append(why, code)
	}
	switch {
	case r.UsedRatio >= volumeBad:
		raise(LevelBad, "volume_bad")
	case r.UsedRatio >= volumeWarn:
		raise(LevelWarn, "volume_warn")
	}
	switch {
	case r.ProjectionDays < 0:
	case r.ProjectionDays < projectionBadDays:
		raise(LevelBad, "projection")
	case r.ProjectionDays < projectionWarnDays:
		raise(LevelWarn, "projection_warn")
	}
	return level, why
}

// JudgeResources colours the resources: the volume by what it holds, the store by what it refuses, the projection by what it
// leaves of room. Memory is told, never coloured.
func JudgeResources(r Resources) (Level, []string) {
	v, why := judgeVolume(r)
	level := max(LevelOK, v)
	raise := func(l Level, code string) {
		level = max(level, l)
		why = append(why, code)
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
