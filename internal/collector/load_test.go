package collector

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/sim"
	"koncierge/internal/store"
)

// logSeriesVolume prints the bytes of each kind of series, and what they
// reach once the retention is full (one more slice than retained is kept).
func logSeriesVolume(t *testing.T, hist *store.History, ret config.Retention, hours float64) {
	t.Helper()
	var steady, fresh float64
	for _, w := range hist.Weeks() { // not the glob: marks.db has no series
		f := filepath.Join(hist.Dir(), w.Key+".db")
		db, err := sql.Open("sqlite", f)
		if err != nil {
			t.Fatal(err)
		}
		rows, err := db.Query(`SELECT k.kind, b.step, COUNT(*), SUM(LENGTH(b.data)) FROM series_block b JOIN series_key k ON k.id = b.kid
			GROUP BY k.kind, b.step ORDER BY k.kind, b.step`)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var kind string
			var step, blocks int
			var bytes int64
			if err := rows.Scan(&kind, &step, &blocks, &bytes); err != nil {
				t.Fatal(err)
			}
			keep := ret.Aggregates.Hours() + 24
			switch int32(step) {
			case StepFine:
				keep = ret.Fine.Hours() + 1
			case StepCoarse:
				keep = ret.Coarse.Hours() + 1
			}
			full := float64(bytes) / min(hours, keep) * keep
			steady += full
			if slices.Contains(v28SeriesKinds, kind) {
				fresh += full
			}
			t.Logf("  %-13s step %3d: %7d blocks, %5d MiB, %.1f bytes per block, %6.0f MiB at full retention", kind, step, blocks, bytes>>20, float64(bytes)/float64(blocks), full/(1<<20))
		}
		rows.Close()
		db.Close()
	}
	t.Logf("  series at full retention: about %.1f GiB", steady/(1<<30))
	// The barrier of the v28 series (plan lot 6, step 4): at most 15 % of the series at full retention.
	t.Logf("  v28 series (%s) at full retention: %.0f MiB, %.1f %% of the series", strings.Join(v28SeriesKinds, ", "), fresh/(1<<20), 100*fresh/max(steady, 1))
}

// v28SeriesKinds are the kinds the lot 6 of the v28 adds; they read 0 on a binary that does not know them.
var v28SeriesKinds = []string{"part_bytes", "part_readers", "group_parts", "broker_est", "topic_est"}

// cpuSeconds is the CPU time (user and system) this process has used since it started.
func cpuSeconds() float64 {
	var ru syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &ru) != nil {
		return 0
	}
	return float64(ru.Utime.Sec+ru.Stime.Sec) + float64(ru.Utime.Usec+ru.Stime.Usec)/1e6
}

// diskSize adds up the files under dir.
// writtenBytes is what this process has had written to the storage since it started (write_bytes of
// /proc/self/io: the pages sent to the disk, the WAL and its checkpoints included), 0 where the system does not say.
// It is what the disk bears, which the size of the files does not tell: a page is written whole for a row of it.
func writtenBytes() int64 {
	raw, err := os.ReadFile("/proc/self/io")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if v, ok := strings.CutPrefix(line, "write_bytes: "); ok {
			n, _ := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
			return n
		}
	}
	return 0
}

// writerBytes adds up the bytes written (writtenBytes) by each writer of the history during a phase: the capture
// of the topology, the cycle of the offsets, the flush of the series, the purge. It tells which of them the volume
// of a phase is made of, where the total of writtenBytes does not.
type writerBytes struct {
	by    map[string]int64
	order []string
}

// around runs f and credits the bytes it had written to name.
func (w *writerBytes) around(name string, f func()) {
	before := writtenBytes()
	f()
	if w.by == nil {
		w.by = map[string]int64{}
	}
	if _, ok := w.by[name]; !ok {
		w.order = append(w.order, name)
	}
	w.by[name] += writtenBytes() - before
}

// line gives the bytes of each writer per simulated hour (MiB), over the hours of the phase, and their sum.
func (w *writerBytes) line(hours float64) string {
	var parts []string
	var total int64
	for _, name := range w.order {
		parts = append(parts, fmt.Sprintf("%s %.0f", name, float64(w.by[name])/(1<<20)/hours))
		total += w.by[name]
	}
	return fmt.Sprintf("%s, sum %.0f", strings.Join(parts, ", "), float64(total)/(1<<20)/hours)
}

func diskSize(dir string) int64 {
	var size int64
	filepath.Walk(dir, func(_ string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			size += info.Size()
		}
		return nil
	})
	return size
}

// logWeeks prints the file of each week and gives their total.
func logWeeks(t *testing.T, hist *store.History) map[string]int64 {
	t.Helper()
	sizes := map[string]int64{}
	for _, w := range hist.Weeks() {
		sizes[w.Key] = w.SizeBytes
		t.Logf("  %s: %d MiB", w.Key, w.SizeBytes>>20)
	}
	return sizes
}

// stepBytes adds up, by step (the tier of a series), the bytes of the blocks of
// every week file.
func stepBytes(t *testing.T, hist *store.History) map[int]int64 {
	t.Helper()
	out := map[int]int64{}
	for _, w := range hist.Weeks() {
		db, err := sql.Open("sqlite", filepath.Join(hist.Dir(), w.Key+".db"))
		if err != nil {
			t.Fatal(err)
		}
		rows, err := db.Query(`SELECT step, SUM(LENGTH(data)) FROM series_block GROUP BY step`)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var step int
			var bytes int64
			if err := rows.Scan(&step, &bytes); err != nil {
				t.Fatal(err)
			}
			out[step] += bytes
		}
		rows.Close()
		db.Close()
	}
	return out
}

// weekSizes is the size of the file of each week (the database and its WAL), by
// week key.
func weekSizes(hist *store.History) map[string]int64 {
	sizes := map[string]int64{}
	for _, w := range hist.Weeks() {
		sizes[w.Key] = w.SizeBytes
	}
	return sizes
}

// volumeLine is the reading of the directory at one moment, the fields of the
// "daily" and "steady" lines:
//
//	disk=123456 weeks=2026-W44:1234,2026-W45:5678 blocks=15:111,60:222
//
// The sizes are in bytes (the database and its WAL for a week); blocks gives
// the bytes of series blocks by step, in seconds.
func volumeLine(t *testing.T, hist *store.History, disk int64) string {
	t.Helper()
	var weeks, blocks []string
	sizes := weekSizes(hist)
	for _, key := range slices.Sorted(maps.Keys(sizes)) {
		weeks = append(weeks, fmt.Sprintf("%s:%d", key, sizes[key]))
	}
	byStep := stepBytes(t, hist)
	for _, step := range slices.Sorted(maps.Keys(byStep)) {
		blocks = append(blocks, fmt.Sprintf("%d:%d", step, byStep[step]))
	}
	return fmt.Sprintf("disk=%d weeks=%s blocks=%s", disk, strings.Join(weeks, ","), strings.Join(blocks, ","))
}

// eventLine counts, over the week files, the events by type and their bytes (the details and the strings, an
// estimate of the rows without the indexes), then the size of marks.db and the rows of its last_activity table
// (absent before the lot I2, then 0): the lines of the measure of the lot I2.
func eventLine(t *testing.T, hist *store.History) string {
	t.Helper()
	counts, bytes := map[string]int64{}, map[string]int64{}
	for _, w := range hist.Weeks() {
		db, err := sql.Open("sqlite", filepath.Join(hist.Dir(), w.Key+".db"))
		if err != nil {
			t.Fatal(err)
		}
		rows, err := db.Query(`SELECT type, COUNT(*), SUM(LENGTH(type) + LENGTH(subject) + LENGTH(severity) + LENGTH(COALESCE(details_json, '')) + 24) FROM event GROUP BY type`)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var typ string
			var n, b int64
			if err := rows.Scan(&typ, &n, &b); err != nil {
				t.Fatal(err)
			}
			counts[typ] += n
			bytes[typ] += b
		}
		rows.Close()
		db.Close()
	}
	var parts []string
	var total int64
	for _, typ := range slices.Sorted(maps.Keys(counts)) {
		parts = append(parts, fmt.Sprintf("%s:%d/%dB", typ, counts[typ], bytes[typ]))
		total += counts[typ]
	}
	var marks, activity int64
	for _, suffix := range []string{"", "-wal"} {
		if info, err := os.Stat(filepath.Join(hist.Dir(), "marks.db"+suffix)); err == nil {
			marks += info.Size()
		}
	}
	if db, err := sql.Open("sqlite", filepath.Join(hist.Dir(), "marks.db")); err == nil {
		_ = db.QueryRow(`SELECT COUNT(*) FROM last_activity`).Scan(&activity) // no such table before the lot I2
		db.Close()
	}
	return fmt.Sprintf("events=%d [%s] marks_db=%d last_activity_rows=%d", total, strings.Join(parts, " "), marks, activity)
}

// judgeSteady gives the two verdicts of a pass at steady state from the size of
// the data directory (disk[day]) and of each week file (weeks[day]) at the end
// of each simulated day. The steady state is a weekly sawtooth, not a plateau: the
// week in progress grows by about a hundred MiB a day, then the detail of a
// closed week is purged and its file rewritten to a fraction of its size; week
// files go whole, so between 15 and 22 days of history are kept.
//
//   - period: for each of the last 7 days of the spaced phase, the directory is
//     within 5% of its size 7 days earlier. Judged only when those 7 days are all
//     past day 22 (15 days of retention and the first week of the pass, which is
//     partial, whatever the day it starts): 36 spaced days at least. The line
//     "cycle" gives the minimum and the maximum of those days, the maximum is
//     what sizes a disk.
//   - week: the size of a week file at the first daily reading after its rewrite
//     (the first day it falls under 60% of its size of the day before), the first
//     week of the pass being left out as partial; two full weeks in a row are
//     within 10% of each other. That size over 7 is the cost of a day of history.
//
// The pass reads every 5 minutes for its first spacedDays days, then at the real
// pace (the 15 s cycle fills the fine and coarse tiers, the spaced reading leaves
// them sparse): a verdict looks at days of the spaced phase only, never two
// regimes. A verdict not judged says why. lines are the sentences to print,
// failed those of the verdicts judged false.
func judgeSteady(disk map[int]int64, weeks map[int]map[string]int64, spacedDays int) (lines []string, failed []string) {
	const retentionDays, weekDays = 15, 7
	mib := func(b int64) float64 { return float64(b) / (1 << 20) }
	judged := func(line string, ok bool) {
		if ok {
			line += ": ok"
		} else {
			failed = append(failed, line)
			line += ": FAILED"
		}
		lines = append(lines, line)
	}

	// Period.
	first := spacedDays - weekDays + 1 // the first of the 7 days
	why := ""
	if first-weekDays <= retentionDays+weekDays {
		why = fmt.Sprintf("it needs %d spaced days (the retention, the first week and a week to compare to), the pass has %d", retentionDays+weekDays+2*weekDays, spacedDays)
	}
	for d := first - weekDays; why == "" && d <= spacedDays; d++ {
		if _, ok := disk[d]; !ok {
			why = fmt.Sprintf("the pass has no day %d", d)
		}
	}
	if why != "" {
		lines = append(lines, "verdict period (the last 7 spaced days within 5% of 7 days before): not judged, "+why)
	} else {
		var worst float64
		worstDay, lo, hi, loDay, hiDay := first, disk[first], disk[first], first, first
		for d := first; d <= spacedDays; d++ {
			gap := float64(disk[d]-disk[d-weekDays]) / float64(disk[d-weekDays]) * 100
			if math.Abs(gap) > math.Abs(worst) {
				worst, worstDay = gap, d
			}
			if disk[d] < lo {
				lo, loDay = disk[d], d
			}
			if disk[d] > hi {
				hi, hiDay = disk[d], d
			}
		}
		judged(fmt.Sprintf("verdict period: worst gap %+.1f%% at day %d (%.1f MiB against %.1f MiB on day %d), days %d to %d (limit 5%%)",
			worst, worstDay, mib(disk[worstDay]), mib(disk[worstDay-weekDays]), worstDay-weekDays, first, spacedDays), math.Abs(worst) <= 5)
		lines = append(lines, fmt.Sprintf("cycle days %d to %d: min %.1f MiB (day %d), max %.1f MiB (day %d)", first, spacedDays, mib(lo), loDay, mib(hi), hiDay))
	}

	// Week.
	var days []int
	for d := range weeks {
		if d <= spacedDays {
			days = append(days, d)
		}
	}
	slices.Sort(days)
	type closedWeek struct {
		key  string
		day  int
		size int64
	}
	var closed []closedWeek
	if len(days) > 0 {
		firstWeek := slices.Min(slices.Collect(maps.Keys(weeks[days[0]])))
		seen := map[string]bool{}
		for _, d := range days {
			for key, size := range weeks[d] {
				before, ok := weeks[d-1][key]
				if !seen[key] && ok && key != firstWeek && float64(size) < 0.6*float64(before) {
					seen[key] = true
					closed = append(closed, closedWeek{key, d, size})
				}
			}
		}
	}
	slices.SortFunc(closed, func(a, b closedWeek) int { return cmp.Compare(a.key, b.key) })
	if len(closed) < 2 {
		lines = append(lines, fmt.Sprintf("verdict week (two full weeks in a row within 10%%): not judged, the pass has %d full week(s) rewritten in the spaced phase, it needs 2", len(closed)))
		return lines, failed
	}
	var worst float64
	var sum int64
	var each []string
	for i, w := range closed {
		sum += w.size
		each = append(each, fmt.Sprintf("%s %.1f MiB (day %d)", w.key, mib(w.size), w.day))
		if i > 0 {
			if gap := float64(w.size-closed[i-1].size) / float64(closed[i-1].size) * 100; math.Abs(gap) > math.Abs(worst) {
				worst = gap
			}
		}
	}
	judged(fmt.Sprintf("verdict week: %s, worst gap %+.1f%% (limit 10%%), %.1f MiB per day of history",
		strings.Join(each, ", "), worst, mib(sum)/float64(len(closed))/weekDays), math.Abs(worst) <= 10)
	return lines, failed
}

// realDays is the first 23 days of the pass at a tenth of the scale (17
// November 2026, 22 spaced days then the real pace): "daily" lines without their
// blocks.
const realDays = `
day=1 disk=149033864 weeks=2026-W43:131455928
day=2 disk=245805120 weeks=2026-W43:228079392
day=3 disk=354335552 weeks=2026-W43:313038560,2026-W44:23538496
day=4 disk=469628176 weeks=2026-W43:313038560,2026-W44:138540304
day=5 disk=564101560 weeks=2026-W43:313038560,2026-W44:232980920
day=6 disk=658176824 weeks=2026-W43:313038560,2026-W44:326904632
day=7 disk=444507224 weeks=2026-W43:76038144,2026-W44:350104376
day=8 disk=466773080 weeks=2026-W43:76038144,2026-W44:372370232
day=9 disk=488805464 weeks=2026-W43:76038144,2026-W44:394369848
day=10 disk=533278000 weeks=2026-W43:76038144,2026-W44:414739256,2026-W45:24004824
day=11 disk=646829696 weeks=2026-W43:76038144,2026-W44:414739256,2026-W45:137523752
day=12 disk=741028552 weeks=2026-W43:76038144,2026-W44:414739256,2026-W45:231689840
day=13 disk=835183392 weeks=2026-W43:76038144,2026-W44:414739256,2026-W45:325844680
day=14 disk=595224552 weeks=2026-W43:76038144,2026-W44:152752128,2026-W45:347643592
day=15 disk=616396776 weeks=2026-W43:76038144,2026-W44:152752128,2026-W45:368815816
day=16 disk=644663264 weeks=2026-W43:83062776,2026-W44:152752128,2026-W45:389926600
day=17 disk=688738488 weeks=2026-W43:83062776,2026-W44:152752128,2026-W45:409964232,2026-W46:24004824
day=18 disk=719359536 weeks=2026-W44:152752128,2026-W45:409964232,2026-W46:137819720
day=19 disk=823826688 weeks=2026-W44:163134560,2026-W45:409964232,2026-W46:231604688
day=20 disk=920590440 weeks=2026-W44:165289320,2026-W45:409964232,2026-W46:326213680
day=21 disk=680398512 weeks=2026-W44:165511800,2026-W45:147718144,2026-W46:347848752
day=22 disk=701652776 weeks=2026-W44:165511800,2026-W45:147718144,2026-W46:369082416
day=23 disk=919158976 weeks=2026-W44:165511800,2026-W45:147718144,2026-W46:586109384
`

// TestJudgeSteady keeps the verdicts of the long pass honest without running it.
func TestJudgeSteady(t *testing.T) {
	const mib = 1 << 20
	// sawtooth is a pass of days spaced days that starts on the 4th day of its
	// first week. Week w grows by rate(w) MiB a day; once it is closed it keeps its
	// size 4 more days, then its file is rewritten to closed(w); the files of the
	// two weeks before the current one are kept, 5 MiB of other files are added.
	sawtooth := func(days int, rate, closed func(w int) int64) (map[int]int64, map[int]map[string]int64) {
		disk, weeks := map[int]int64{}, map[int]map[string]int64{}
		for d := 1; d <= days; d++ {
			cur := (d + 2) / 7
			weeks[d] = map[string]int64{}
			total := int64(5 * mib)
			for w := max(cur-2, 0); w <= cur; w++ {
				start, end := max(7*w-2, 1), 7*w+4
				size := rate(w) * mib * int64(min(d, end)-start+1)
				if w < cur && d-end > 4 {
					size = closed(w) * mib
				}
				weeks[d][fmt.Sprintf("2026-W%02d", 40+w)] = size
				total += size
			}
			disk[d] = total
		}
		return disk, weeks
	}
	constant := func(n int64) func(int) int64 { return func(int) int64 { return n } }
	// find gives the line that starts with the prefix.
	find := func(lines []string, prefix string) string {
		for _, l := range lines {
			if strings.HasPrefix(l, prefix) {
				return l
			}
		}
		return ""
	}

	disk, weeks := sawtooth(40, constant(90), constant(150))
	lines, failed := judgeSteady(disk, weeks, 40)
	if len(failed) != 0 || !strings.HasSuffix(find(lines, "verdict period"), ": ok") || !strings.HasSuffix(find(lines, "verdict week"), ": ok") || find(lines, "cycle") == "" {
		t.Errorf("a regular sawtooth must pass: %q %q", lines, failed)
	}
	if l := find(lines, "verdict week"); !strings.Contains(l, "150.0 MiB") || !strings.Contains(l, "21.4 MiB per day") {
		t.Errorf("the week verdict gives the size and the cost of a day: %q", l)
	}
	if l := find(lines, "cycle"); !strings.Contains(l, "days 34 to 40") {
		t.Errorf("the cycle is the last 7 days: %q", l)
	}

	// The week in progress grows a little faster every week: the weeks rewritten
	// are the same, the directory is not.
	disk, weeks = sawtooth(40, func(w int) int64 { return 90 + 10*int64(w) }, constant(150))
	if lines, failed := judgeSteady(disk, weeks, 40); len(failed) != 1 || !strings.Contains(failed[0], "verdict period") || !strings.HasSuffix(find(lines, "verdict week"), ": ok") {
		t.Errorf("a size that drifts from week to week must fail the period only: %q %q", lines, failed)
	}

	// Closed weeks that cost 150 then 250 MiB.
	disk, weeks = sawtooth(40, constant(90), func(w int) int64 { return 150 + 100*int64(w%2) })
	if _, failed := judgeSteady(disk, weeks, 40); !slices.ContainsFunc(failed, func(l string) bool { return strings.HasPrefix(l, "verdict week") }) {
		t.Errorf("closed weeks of unequal sizes must fail the week verdict: %q", failed)
	}

	// Too short: 2 days, 16 days (two weeks rewritten, the first of the pass is left
	// out as partial: one is not enough), 35 days (the period needs 36).
	disk, weeks = sawtooth(2, constant(90), constant(150))
	lines, failed = judgeSteady(disk, weeks, 2)
	if len(failed) != 0 || len(lines) != 2 || !strings.Contains(find(lines, "verdict period"), "not judged, it needs 36 spaced days") || !strings.Contains(find(lines, "verdict week"), "not judged, the pass has 0 full week(s)") {
		t.Errorf("a pass of 2 days must not be judged: %q %q", lines, failed)
	}
	disk, weeks = sawtooth(16, constant(90), constant(150))
	lines, failed = judgeSteady(disk, weeks, 16)
	if len(failed) != 0 || !strings.Contains(find(lines, "verdict period"), "not judged") || !strings.Contains(find(lines, "verdict week"), "not judged, the pass has 1 full week(s)") {
		t.Errorf("the first week of the pass is partial and left out: %q %q", lines, failed)
	}
	disk, weeks = sawtooth(40, constant(90), constant(150))
	lines, failed = judgeSteady(disk, weeks, 35)
	if len(failed) != 0 || !strings.Contains(find(lines, "verdict period"), "not judged, it needs 36 spaced days") || !strings.Contains(find(lines, "verdict period"), "the pass has 35") || !strings.HasSuffix(find(lines, "verdict week"), ": ok") || find(lines, "cycle") != "" {
		t.Errorf("35 spaced days are one short for the period: %q %q", lines, failed)
	}

	// The days at the real pace (here 37 to 40) are another regime: they must not
	// weigh on the verdicts.
	disk, weeks = sawtooth(40, constant(90), constant(150))
	for d := 37; d <= 40; d++ {
		disk[d] *= 3
		for k := range weeks[d] {
			weeks[d][k] *= 3
		}
	}
	if lines, failed := judgeSteady(disk, weeks, 36); len(failed) != 0 || !strings.HasSuffix(find(lines, "verdict period"), ": ok") || !strings.HasSuffix(find(lines, "verdict week"), ": ok") {
		t.Errorf("the days at the real pace must not be judged: %q %q", lines, failed)
	}

	// The pass at a tenth of the scale up to day 23 (22 spaced days): the period
	// has not the days for a verdict, and the two weeks rewritten, 152.8 then 147.7
	// MB, are 3.3% apart.
	disk, weeks = map[int]int64{}, map[int]map[string]int64{}
	for line := range strings.Lines(realDays) {
		var day int
		var size int64
		var list string
		if n, _ := fmt.Sscanf(line, "day=%d disk=%d weeks=%s", &day, &size, &list); n != 3 {
			continue
		}
		disk[day], weeks[day] = size, map[string]int64{}
		for _, w := range strings.Split(list, ",") {
			key, bytes, _ := strings.Cut(w, ":")
			weeks[day][key], _ = strconv.ParseInt(bytes, 10, 64)
		}
	}
	lines, failed = judgeSteady(disk, weeks, 22)
	if len(disk) != 23 || len(failed) != 0 || !strings.Contains(find(lines, "verdict period"), "not judged") ||
		!strings.Contains(find(lines, "verdict week"), "2026-W44 145.7 MiB (day 14), 2026-W45 140.9 MiB (day 21), worst gap -3.3%") || !strings.HasSuffix(find(lines, "verdict week"), ": ok") {
		t.Errorf("the real pass at a tenth of the scale: %q %q", lines, failed)
	}
}

// peakRSS is the highest resident memory of this process so far: what SQLite
// allocates is not in the runtime statistics.
func peakRSS() string {
	status, _ := os.ReadFile("/proc/self/status")
	for line := range strings.Lines(string(status)) {
		if strings.HasPrefix(line, "VmHWM:") {
			return strings.Join(strings.Fields(line)[1:], " ")
		}
	}
	return "unknown"
}

// loadConfig is the cluster of the load tests, under KONCIERGE_LOAD_ID when a
// server must read its history under another name.
func loadConfig(preset string) config.Cluster {
	return config.Cluster{
		ID: cmp.Or(os.Getenv("KONCIERGE_LOAD_ID"), preset), Sim: preset,
		Collect:   config.Collect{TopologyInterval: 30 * time.Second, OffsetsInterval: 15 * time.Second},
		Retention: config.Retention{Fine: 3 * time.Hour, Coarse: 72 * time.Hour, Aggregates: 360 * time.Hour, Topology: 360 * time.Hour},
	}
}

// TestLoadLarge drives the collection on the large simulated cluster (25,000
// topics, 100,000 partitions) over KONCIERGE_LOAD_MINUTES simulated minutes
// (60 by default) and checks criterion 7 for the collection: a topology
// capture under 30 s, an offsets cycle under 15 s. The durations are wall
// clock; the memory and the volume are printed for the storage decision.
// Run with: KONCIERGE_LOAD=1 go test -run TestLoadLarge -v -timeout 60m ./internal/collector/
//
// With KONCIERGE_LOAD_DIR the history stays in that data directory and ends
// now, so that a server can open it and be measured on a full database.
// KONCIERGE_LOAD_PRESET names another preset, pessimistic for the worst case.
// The first KONCIERGE_LOAD_SPARSE_HOURS are read once every 5 minutes and
// flushed once an hour: 15 days at the real pace take 22 hours for a detail
// pruned before the end. The rest, KONCIERGE_LOAD_MINUTES minus those hours, is
// read at the real pace (every 15 s). recette/pass-storage.sh gives the night run.
//
// At the end of each simulated day it prints a "daily" line (the size of the
// directory, of each week file, the bytes of blocks by step). At the end it
// prints a "steady" line of the same fields after the real pace phase, and
// judges the steady state: see judgeSteady, which compares days of the spaced
// phase only. The steady state is a weekly sawtooth, not a plateau: its two
// verdicts are the period (the last 7 spaced days within 5% of 7 days before, with
// a "cycle" line for the minimum and the maximum of those days) and the cost of a
// closed week (the size of a week file after its rewrite, within 10% from one
// week to the next, and that size over 7 is the cost of a day of history). 36
// days then 72 h at the real pace are KONCIERGE_LOAD_MINUTES=56160 and
// SPARSE_HOURS=864: the fine and coarse tiers are full in the "steady" line and
// sparse in the "daily" line of day 36, the difference is what they add.
//
// KONCIERGE_LOAD_RETENTION (a duration, 8760h) is the retention of the aggregates and of the topology instead of the 15
// days of the pass, for a history that is longer and kept: the history of the demo of the v25 is 16 days of the preset
// cycle-calm (KONCIERGE_LOAD_PRESET), a cluster of a few hundred partitions that the pass of the large cluster does not
// ask the size of (recette/demo-v25.sh).
//
// KONCIERGE_LOAD_TOPICS sets the number of topics of a generated preset (large: 25,000, 100,000 partitions) and its
// total rate in proportion: 18750 gives about 75,000 partitions, the size of the measures of the v28. The size guard
// below follows it. It is not combined with KONCIERGE_LOAD_SCALE.
//
// KONCIERGE_LOAD_SCALE divides the size of a generated preset (its topics, its groups and its total rate): 10
// gives a tenth of the cluster. The cost of the maintenance grows with the files, and a disk that writes 150 MB/s
// does not carry 39 simulated days of 100,000 partitions in a day: the verdicts of the steady state are about the
// shape of the curve (the sawtooth repeats from week to week), which the size does not change; the cost of a day
// at full size is read on the first days of a full pass.
func TestLoadLarge(t *testing.T) {
	if os.Getenv("KONCIERGE_LOAD") == "" {
		t.Skip("KONCIERGE_LOAD not set")
	}
	minutes := 60
	if v, err := strconv.Atoi(os.Getenv("KONCIERGE_LOAD_MINUTES")); err == nil && v > 0 {
		minutes = v
	}
	sparse, _ := strconv.Atoi(os.Getenv("KONCIERGE_LOAD_SPARSE_HOURS"))
	preset := cmp.Or(os.Getenv("KONCIERGE_LOAD_PRESET"), "large")
	scale := 1
	if v, err := strconv.Atoi(os.Getenv("KONCIERGE_LOAD_SCALE")); err == nil && v > 1 {
		scale = v
	}
	ctx := context.Background()
	begins, dir := start, os.Getenv("KONCIERGE_LOAD_DIR")
	if dir == "" {
		dir = t.TempDir()
	} else {
		begins = time.Now().Add(-time.Duration(minutes) * time.Minute)
	}
	clk := clock.NewManual(begins)
	spec, err := sim.Preset(preset)
	if err != nil {
		t.Fatal(err)
	}
	if scale > 1 {
		if spec, err = sim.Scaled(spec, scale); err != nil {
			t.Fatalf("KONCIERGE_LOAD_SCALE: %v (%s)", err, preset)
		}
		t.Logf("scale: a %dth of the preset %s", scale, preset)
	}
	ratio := 1.0 // the share of the preset that KONCIERGE_LOAD_TOPICS keeps
	if v, err := strconv.Atoi(os.Getenv("KONCIERGE_LOAD_TOPICS")); err == nil && v > 0 {
		if scale > 1 || spec.Generate == nil || v > spec.Generate.TopicCount {
			t.Fatalf("KONCIERGE_LOAD_TOPICS=%d: needs a generated preset with at least that many topics, and no KONCIERGE_LOAD_SCALE", v)
		}
		g := *spec.Generate
		ratio = float64(v) / float64(g.TopicCount)
		g.TopicCount, g.RateMsgsPerSec = v, g.RateMsgsPerSec*ratio
		spec.Generate = &g
		t.Logf("topics: %d, a %.0f %% share of the preset %s", v, 100*ratio, preset)
	}
	src := sim.NewSpec(spec, clk)
	cfg := loadConfig(preset)
	// A history of more than the 15 days of the aggregates (the demo of the v25, preset cycle-calm: recette/demo-v25.sh).
	if v, err := time.ParseDuration(os.Getenv("KONCIERGE_LOAD_RETENTION")); err == nil && v > 0 {
		cfg.Retention.Aggregates, cfg.Retention.Topology = v, v
	}
	hist, err := store.OpenHistory(ctx, dir, cfg.ID, clk, cfg.Retention)
	if err != nil {
		t.Fatal(err)
	}
	defer hist.Close()
	c := New(cfg, src, hist, Options{Clock: clk})

	begin := time.Now()
	c.CollectTopology(ctx)
	first := time.Since(begin)
	topo := c.Latest().Topology
	counts := topo.Counts()
	t.Logf("cluster: %d brokers, %d topics, %d partitions, %d replicas, %d groups", counts.Brokers, counts.Topics, counts.Partitions, counts.Replicas, counts.Groups)
	t.Logf("first topology capture: %s", first.Round(time.Millisecond))
	// The size of the large cluster is a condition of its pass; a small preset (cycle-calm) is there for its history.
	if big := preset == "large" || strings.HasPrefix(preset, "pessimistic"); big && (float64(counts.Partitions) < 98000*ratio/float64(scale) || float64(counts.Topics) < 24500*ratio/float64(scale)) {
		t.Fatalf("the preset is too small: %+v", counts)
	}
	if first > 30*time.Second {
		t.Errorf("first capture took %s", first)
	}

	var topoMax, offMax, offSum, topoSum, flushMax, flushSum, windowOff, windowFlush, windowFlushMax time.Duration
	var diskPeak int64
	disk := map[int]int64{}             // size of the data directory at the end of each simulated day
	weeks := map[int]map[string]int64{} // size of each week file at the end of each simulated day
	topoN, offN, flushN, windowOffN, windowFlushN := 0, 0, 0, 0, 0
	var writers writerBytes // the real pace phase only: it is the regime of the product
	counting := false
	around := func(name string, f func()) {
		if counting {
			writers.around(name, f)
		} else {
			f()
		}
	}
	topology := func() {
		b := time.Now()
		around("topology", func() { c.CollectTopology(ctx) })
		d := time.Since(b)
		topoSum += d
		topoN++
		topoMax = max(topoMax, d)
	}
	offsets := func() {
		b := time.Now()
		around("offsets", func() { c.CollectOffsets(ctx) })
		d := time.Since(b)
		offSum += d
		offN++
		offMax = max(offMax, d)
		windowOff += d
		windowOffN++
	}
	maintain := func() {
		b := time.Now()
		around("activity", func() { c.flushLastActivity(ctx, false) }) // the hourly write of the last activity, apart from the flush
		around("flush", func() { c.flush(ctx) })                       // what maintain does, in two parts
		around("purge", func() { c.pruneDue(ctx) })
		d := time.Since(b)
		flushSum += d
		flushN++
		flushMax = max(flushMax, d)
		windowFlush += d
		windowFlushN++
		windowFlushMax = max(windowFlushMax, d)
		diskPeak = max(diskPeak, diskSize(dir))
	}
	windowWritten := writtenBytes()
	report := func(hours int) { // does a filling database slow the writes?
		t.Logf("after %3d h: offsets mean %s, maintenance mean %s max %s, disk %d MiB, written %d MiB", hours,
			(windowOff / time.Duration(max(windowOffN, 1))).Round(time.Millisecond), (windowFlush / time.Duration(max(windowFlushN, 1))).Round(time.Millisecond), windowFlushMax.Round(time.Millisecond), diskSize(dir)>>20, (writtenBytes()-windowWritten)>>20)
		windowWritten = writtenBytes()
		windowOff, windowFlush, windowFlushMax, windowOffN, windowFlushN = 0, 0, 0, 0, 0
	}
	daily := func(minute int) { // one line per simulated day, once the maintenance has persisted it
		if minute%1440 != 0 {
			return
		}
		day := minute / 1440
		disk[day], weeks[day] = diskSize(dir), weekSizes(hist)
		t.Logf("daily day=%d %s", day, volumeLine(t, hist, disk[day]))
	}
	spacedBegin := time.Now()
	for i := range sparse * 12 {
		clk.Advance(5 * time.Minute)
		topology()
		offsets()
		if (i+1)%12 == 0 {
			maintain()
		}
		daily((i + 1) * 5)
		if (i+1)%(6*12) == 0 {
			report((i + 1) / 12)
		}
	}
	realBegin, realWritten, realCPU := time.Now(), writtenBytes(), cpuSeconds()
	counting = true
	if sparse > 0 {
		t.Logf("spaced phase done: %d h read every 5 minutes in %s, %d MiB written", sparse, realBegin.Sub(spacedBegin).Round(time.Second), realWritten>>20)
		// The series have a page of history to stand on only after hours of it in the week file: the history of the
		// pass ends now, and a pass played early in the week (Monday, Tuesday) lands in a nearly empty file, where
		// the blocks in progress share their pages: the volume reads low (1,631 MiB an hour against 5,493 on the
		// full file, plan v18).
		if age := clk.Now().Sub(time.UnixMilli(store.WeekOf(clk.Now().UnixMilli()).FromMs)); os.Getenv("KONCIERGE_LOAD_DIR") != "" && age < 48*time.Hour {
			t.Logf("WARNING: the week file of today holds %s of history: the volume of this pass reads low, play it from Wednesday to Sunday", age.Round(time.Hour))
		}
	}
	for i := range (minutes - sparse*60) * 4 {
		clk.Advance(15 * time.Second)
		if i%2 == 1 {
			topology()
		}
		offsets()
		if (i+1)%20 == 0 { // every 5 simulated minutes, as Run does
			maintain()
			daily(sparse*60 + (i+1)/4)
		}
		if (i+1)%(6*60*4) == 0 {
			report(sparse + (i+1)/240)
		}
	}
	c.flush(ctx)
	// Indicative only (the machine is shared): CPU seconds per simulated hour, the whole pass and the real pace phase.
	t.Logf("cpu per simulated hour: %.1f s over the pass, %.1f s at the real pace", cpuSeconds()/(float64(minutes)/60), (cpuSeconds()-realCPU)/(float64(max(minutes-sparse*60, 1))/60))
	if minutes > sparse*60 {
		t.Logf("real pace phase done: %d minutes in %s, %d MiB written, %.0f MiB a simulated hour", minutes-sparse*60, time.Since(realBegin).Round(time.Second), (writtenBytes()-realWritten)>>20, float64((writtenBytes()-realWritten)>>20)*60/float64(minutes-sparse*60))
		// The measure to compare before and after a change of the writes: MiB written a simulated hour, by writer, with
		// the size of the week files; the maintenance durations are the "maintenance" line below.
		t.Logf("written per simulated hour at the real pace, by writer (MiB): %s; %d partitions", writers.line(float64(minutes-sparse*60)/60), counts.Partitions)
		// The regime of the full fine and coarse tiers: read it next to the last
		// "daily" line of the spaced phase (day sparse/24) to see what they add.
		t.Logf("steady %s", volumeLine(t, hist, diskSize(dir)))
	}
	t.Logf("history of the pass: %s", eventLine(t, hist))
	t.Logf("topology captures: %d, mean %s, max %s", topoN, (topoSum / time.Duration(max(topoN, 1))).Round(time.Millisecond), topoMax.Round(time.Millisecond))
	t.Logf("offsets cycles: %d, mean %s, max %s", offN, (offSum / time.Duration(max(offN, 1))).Round(time.Millisecond), offMax.Round(time.Millisecond))
	t.Logf("maintenance (series persisted, own loop): %d, mean %s, max %s", flushN, (flushSum / time.Duration(max(flushN, 1))).Round(time.Millisecond), flushMax.Round(time.Millisecond))
	if topoMax > 30*time.Second {
		t.Errorf("a topology capture took %s", topoMax)
	}
	if offMax > 15*time.Second {
		t.Errorf("an offsets cycle took %s", offMax)
	}

	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	t.Logf("heap after GC: %d MiB (sys %d MiB), peak resident %s", ms.HeapAlloc>>20, ms.Sys>>20, peakRSS())
	runtime.KeepAlive(c)

	t.Logf("disk after %d simulated minutes: %d MiB, at most %d MiB", minutes, diskSize(dir)>>20, diskPeak>>20)
	if diskPeak > 50<<30 {
		t.Errorf("past the budget of 50 GiB: %d MiB", diskPeak>>20)
	}
	logWeeks(t, hist)
	logSeriesVolume(t, hist, cfg.Retention, float64(minutes)/60)

	lines, failed := judgeSteady(disk, weeks, sparse/24)
	for _, l := range lines {
		t.Log(l)
	}
	for _, l := range failed {
		t.Error(l)
	}

	b := time.Now()
	got, _, err := hist.StateAt(ctx, clk.Now().Add(-10*time.Minute).UnixMilli())
	if err != nil || got == nil {
		t.Fatalf("StateAt: %v %v", got, err)
	}
	t.Logf("StateAt 10 min ago: %s, %d partitions", time.Since(b).Round(time.Millisecond), got.Counts().Partitions)
}

// TestLoadPurge goes on from the history TestLoadLarge kept in
// KONCIERGE_LOAD_DIR, after the detail of its weeks is due to go: their files
// must shrink, the highest one too, what a pass of 15 days does not reach.
func TestLoadPurge(t *testing.T) {
	dir := os.Getenv("KONCIERGE_LOAD_DIR")
	if os.Getenv("KONCIERGE_LOAD") == "" || dir == "" {
		t.Skip("KONCIERGE_LOAD or KONCIERGE_LOAD_DIR not set")
	}
	ctx := context.Background()
	clk := clock.NewManual(time.Now())
	preset := cmp.Or(os.Getenv("KONCIERGE_LOAD_PRESET"), "large")
	cfg := loadConfig(preset)
	hist, err := store.OpenHistory(ctx, dir, cfg.ID, clk, cfg.Retention)
	if err != nil {
		t.Fatal(err)
	}
	defer hist.Close()
	weeks := hist.Weeks()
	if len(weeks) == 0 {
		t.Fatal("no history")
	}
	src, err := sim.New(preset, clk)
	if err != nil {
		t.Fatal(err)
	}
	c := New(cfg, src, hist, Options{Clock: clk})
	clk.Set(time.UnixMilli(weeks[len(weeks)-1].ToMs).Add(cfg.Retention.Coarse + 3*time.Hour))

	t.Logf("before, disk %d MiB:", diskSize(dir)>>20)
	before := logWeeks(t, hist)
	b := time.Now()
	c.prune(ctx, clk.Now())
	t.Logf("pruned and compacted in %s, peak resident %s", time.Since(b).Round(time.Second), peakRSS())
	t.Logf("after, disk %d MiB:", diskSize(dir)>>20)
	after := logWeeks(t, hist)
	var highest string
	for key, size := range before {
		if size > before[highest] {
			highest = key
		}
	}
	if got, kept := after[highest], before[highest]; kept > 0 && got >= kept {
		t.Errorf("the highest file, %s, stays at %d MiB", highest, got>>20)
	}
}
