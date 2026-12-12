// Command decale makes a saved simulation history end "now", to replay demos and tests on a history with no gap.
//
// It copies <from>/clusters to <to>/clusters (the original is only read), opens the copy through the store (which
// converts every week file to the current format), shifts every date it holds by a whole number of weeks, then,
// last, cuts what falls after the instant of the cut. A shift by whole weeks keeps what the files align on without
// touching a keyframe: the Monday 00:00 UTC of the week files and of their names, the hour and the day of the
// blocks of series, the grid of 300 s. The cut comes last so that the time the tool takes is not a gap: the
// instant it cuts at is read when everything else is done.
//
//	go run ./recette/decale -from <folder with clusters/> -to <empty folder>
//
// It is a tool of the acceptance tests, not a command of koncierge: the data it reads are those of a simulation,
// never those of a server (it refuses a folder that holds a meta.db).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

const (
	day  = 24 * time.Hour
	week = 7 * day
	// skipAfter is how far past now a shifted week may begin and still be kept: such a file is only needed if the
	// tool takes that long, and the cut says so when it did. Past it, the file is not even converted or shifted.
	skipAfter = time.Hour
)

func main() {
	from := flag.String("from", "", "folder that holds clusters/<id>/ (only read)")
	to := flag.String("to", "", "folder to write, empty or absent")
	k := flag.Int("k", -1, "weeks to shift by (default: the fewest that bring the end of the history to now or after)")
	back := flag.Duration("back", 0, "end the history this long before now (a server that replays the simulation, sim_replay, writes what is missing)")
	flag.Parse()
	if *from == "" || *to == "" || flag.NArg() > 0 {
		fmt.Fprintln(os.Stderr, "usage: decale -from <folder with clusters/> -to <folder> [-k weeks] [-back duration]")
		os.Exit(2)
	}
	err := run(context.Background(), options{From: *from, To: *to, Weeks: *k, Back: *back, Now: time.Now, Out: os.Stdout})
	if err != nil {
		fmt.Fprintln(os.Stderr, "decale:", err)
		os.Exit(1)
	}
}

type options struct {
	From, To string
	Weeks    int              // weeks to shift by; negative: computed
	Back     time.Duration    // the history ends this long before the instants of Now (the shift and the cut are sized on them)
	Now      func() time.Time // read twice: to size the shift, then, last, for the instant of the cut
	Out      io.Writer
}

// result is what one cluster ended with.
type result struct {
	ID        string
	Weeks     int
	Shift     int64 // ms
	First     int64 // first capture kept (ms)
	End       int64 // last capture kept (ms)
	Cut       int64 // instant of the cut (ms)
	Before    int64 // end of the history once shifted, before the cut
	LostMs    int64 // Before minus the cut: what was thrown away at the end of the history
	WeekFiles []string
}

var weekFile = regexp.MustCompile(`^(\d{4})-W(\d{2})\.db$`)

// weekFileInfo is a week file of a cluster folder.
type weekFileInfo struct {
	name string
	wk   store.Week
}

func run(ctx context.Context, o options) error {
	began := time.Now()
	if read := o.Now; o.Back > 0 {
		o.Now = func() time.Time { return read().Add(-o.Back) }
	}
	if o.Out == nil {
		o.Out = io.Discard
	}
	ids, err := checkFolders(o.From, o.To)
	if err != nil {
		return err
	}
	t0 := o.Now().UnixMilli()
	if err := copyTree(filepath.Join(o.From, "clusters"), filepath.Join(o.To, "clusters")); err != nil {
		return err
	}
	copied := time.Since(began)

	type job struct {
		id      string
		dir     string
		last    int64 // last_ts of the newest file, before the shift
		skipped []weekFileInfo
	}
	var jobs []*job
	for _, id := range ids {
		dir := filepath.Join(o.To, "clusters", id)
		files, err := listWeeks(dir)
		if err != nil {
			return err
		}
		last, err := lastTs(ctx, dir, files)
		if err != nil {
			return fmt.Errorf("%s: %w", id, err)
		}
		j := &job{id: id, dir: dir, last: last}
		// Files that the shift sends past now do not need the work: removed before the conversion.
		d := shiftOf(o.Weeks, t0, last)
		for _, f := range files {
			if f.wk.FromMs+d > t0+skipAfter.Milliseconds() {
				j.skipped = append(j.skipped, f)
				if err := removeWeek(dir, f.name); err != nil {
					return err
				}
			}
		}
		jobs = append(jobs, j)
	}

	// The copy is opened through the store: it converts each week file to the current format and the marks to
	// theirs. It comes before the instant of the cut, that it does not count in.
	for _, j := range jobs {
		if err := convert(ctx, o.To, j.id); err != nil {
			return fmt.Errorf("%s: %w", j.id, err)
		}
	}
	converted := time.Since(began)

	// The weeks to shift by are sized again: the conversion took its time since the first reading of the clock.
	var results []*result
	for _, j := range jobs {
		r := &result{ID: j.id}
		d := shiftOf(o.Weeks, o.Now().UnixMilli(), j.last)
		r.Shift, r.Weeks = d, int(d/week.Milliseconds())
		if err := shiftCluster(ctx, j.dir, d); err != nil {
			return fmt.Errorf("%s: %w", j.id, err)
		}
		r.Before = j.last + d
		results = append(results, r)
	}
	shifted := time.Since(began)

	// Last: the instant of the cut, read now, so that the time of all the above is not a gap.
	cut := o.Now().UnixMilli()
	for i, j := range jobs {
		r := results[i]
		r.Cut = cut
		for _, f := range j.skipped {
			if f.wk.FromMs+r.Shift <= cut {
				return fmt.Errorf("%s: the tool took longer than %s: %s, set aside, was needed", j.id, skipAfter, f.name)
			}
		}
		if err := cutCluster(ctx, j.dir, cut, r); err != nil {
			return fmt.Errorf("%s: %w", j.id, err)
		}
		r.LostMs = max(0, r.Before-cut)
	}
	end := time.Since(began)

	for _, r := range results {
		fmt.Fprintf(o.Out, "cluster %s: shifted by %d weeks (%d days), cut at %s\n", r.ID, r.Weeks, r.Weeks*7, utc(r.Cut))
		fmt.Fprintf(o.Out, "  history from %s to %s, %s of its end thrown away, weeks %s\n", utc(r.First), utc(r.End), round(time.Duration(r.LostMs)*time.Millisecond), strings.Join(r.WeekFiles, " "))
	}
	fmt.Fprintf(o.Out, "duration %s (copy %s, conversion %s, shift %s, cut %s)\n", round(end), round(copied), round(converted-copied), round(shifted-converted), round(end-shifted))
	// For the scripts: one line per cluster, in ms.
	for _, r := range results {
		fmt.Fprintf(o.Out, "shift_ms %s %d\nfirst_ms %s %d\nend_ms %s %d\nlost_ms %s %d\n", r.ID, r.Shift, r.ID, r.First, r.ID, r.End, r.ID, r.LostMs)
	}
	return nil
}

func utc(ms int64) string { return time.UnixMilli(ms).UTC().Format("2006-01-02 15:04:05 UTC") }

func round(d time.Duration) time.Duration {
	if d >= time.Minute {
		return d.Round(time.Second)
	}
	return d.Round(10 * time.Millisecond)
}

// shiftOf gives the shift in ms: weeks whole weeks when it is given, else the fewest that bring last to now or
// after (none when it is already there).
func shiftOf(weeks int, now, last int64) int64 {
	if weeks >= 0 {
		return int64(weeks) * week.Milliseconds()
	}
	if now <= last {
		return 0
	}
	w := week.Milliseconds()
	return (now - last + w - 1) / w * w
}

// checkFolders refuses what the tool must not touch and lists the clusters of the source.
func checkFolders(from, to string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(from, "clusters"))
	if err != nil {
		return nil, fmt.Errorf("-from must hold a clusters folder: %w", err)
	}
	var ids []string
	for _, e := range entries {
		if e.IsDir() {
			ids = append(ids, e.Name())
		}
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("no cluster in %s", filepath.Join(from, "clusters"))
	}
	// A server's database is not a simulation's: the accounts, sessions and audit it holds have dates it would not shift.
	found := []string{filepath.Join(from, "meta.db")}
	for _, id := range ids {
		found = append(found, filepath.Join(from, "clusters", id, "meta.db"))
	}
	for _, p := range found {
		if _, err := os.Stat(p); err == nil {
			return nil, fmt.Errorf("%s exists: that is the data of a server, not of a simulation", p)
		}
	}
	if st, err := os.Stat(to); err == nil {
		if !st.IsDir() {
			return nil, fmt.Errorf("%s is not a folder", to)
		}
		left, err := os.ReadDir(to)
		if err != nil {
			return nil, err
		}
		if len(left) > 0 {
			return nil, fmt.Errorf("%s is not empty", to)
		}
	}
	if a, b := abs(from), abs(to); a == b || strings.HasPrefix(b, a+string(filepath.Separator)) {
		return nil, errors.New("-to must be outside -from")
	}
	sort.Strings(ids)
	return ids, nil
}

func abs(p string) string {
	a, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	return a
}

// copyTree copies the regular files of src into dst, with modes of their own (the original is read only).
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		switch {
		case d.IsDir():
			return os.MkdirAll(target, 0o750)
		case d.Type().IsRegular():
			in, err := os.Open(p)
			if err != nil {
				return err
			}
			defer in.Close()
			out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, in); err != nil {
				out.Close()
				return err
			}
			return out.Close()
		}
		return nil
	})
}

// listWeeks lists the week files of a cluster folder, oldest first.
func listWeeks(dir string) ([]weekFileInfo, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []weekFileInfo
	for _, e := range entries {
		m := weekFile.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		y, _ := strconv.Atoi(m[1])
		w, _ := strconv.Atoi(m[2])
		jan4 := time.Date(y, 1, 4, 0, 0, 0, 0, time.UTC) // January 4 is always in week 1
		monday := jan4.AddDate(0, 0, -((int(jan4.Weekday())+6)%7)).AddDate(0, 0, (w-1)*7)
		out = append(out, weekFileInfo{name: e.Name(), wk: store.WeekOf(monday.UnixMilli())})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].wk.FromMs < out[j].wk.FromMs })
	return out, nil
}

func removeWeek(dir, name string) error {
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Remove(filepath.Join(dir, name+suffix)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// lastTs is the last_ts of the newest week file that has one: the end of the history. It is read as written, before
// the conversion (the meta table does not change with the format).
func lastTs(ctx context.Context, dir string, files []weekFileInfo) (int64, error) {
	for i := len(files) - 1; i >= 0; i-- {
		db, err := store.OpenDB(filepath.Join(dir, files[i].name), false)
		if err != nil {
			return 0, err
		}
		var v string
		err = db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'last_ts'`).Scan(&v)
		db.Close()
		if err != nil {
			continue
		}
		return strconv.ParseInt(v, 10, 64)
	}
	return 0, errors.New("no week file with a last_ts: the history is empty")
}

// convert opens the history of a cluster through the store, which migrates the marks and each week file it opens,
// and opens every week by one read.
func convert(ctx context.Context, data, id string) error {
	year := 365 * day
	h, err := store.OpenHistory(ctx, data, id, clock.Real{}, config.Retention{Fine: year, Coarse: year, Aggregates: year, Topology: year})
	if err != nil {
		return err
	}
	if _, err := h.Captures(ctx, 0, math.MaxInt64/2, 1); err != nil {
		h.Close()
		return err
	}
	return h.Close()
}
