package hostmetrics

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"

	"koncierge/internal/promtext"
)

// kinds gives the kind of a metric.
var kinds = func() map[Metric]Kind {
	m := map[Metric]Kind{}
	for _, d := range catalog {
		m[d.Metric] = d.Kind
	}
	return m
}()

// valid says whether a value can be kept: every metric here is a count, a size or a
// duration, so a negative or non-finite value is not one.
func valid(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 }

// builder gathers the series of a page.
type builder struct {
	s                 Sample
	cpus              map[string]struct{}
	cpuBusy, cpuTotal float64
	seen              map[Key]bool      // the items already taken: the first series wins
	volume            map[string]string // the device and type of a mount point, to spot the mounts of one file system
}

func newBuilder() *builder {
	return &builder{
		s:      Sample{Gauges: map[Key]float64{}, Counters: map[Key]float64{}},
		cpus:   map[string]struct{}{},
		seen:   map[Key]bool{},
		volume: map[string]string{},
	}
}

func (b *builder) problem(what string) {
	if b.s.Diag.FirstProblem == "" {
		b.s.Diag.FirstProblem = what
	}
}

func (b *builder) add(sm promtext.Sample) {
	switch sm.Name {
	case "node_cpu_seconds_total":
		if !b.check(sm) {
			return
		}
		cpu, _ := sm.Label("cpu")
		mode, _ := sm.Label("mode")
		b.cpus[cpu] = struct{}{}
		b.cpuTotal += sm.Value
		if mode != "idle" && mode != "iowait" {
			b.cpuBusy += sm.Value
		}
		return
	case "node_memory_MemTotal_bytes":
		b.set(Key{Metric: MemoryTotal}, sm)
		return
	case "node_memory_MemAvailable_bytes":
		b.set(Key{Metric: MemoryAvailable}, sm)
		return
	}
	spec, ok := perItem[sm.Name]
	if !ok {
		return
	}
	item, ok := sm.Label(spec.label)
	if !ok {
		return
	}
	if spec.exclude(sm, item) {
		b.s.Diag.Excluded++
		return
	}
	b.set(Key{spec.metric, item}, sm)
}

// check counts a value that cannot be kept.
func (b *builder) check(sm promtext.Sample) bool {
	if valid(sm.Value) {
		return true
	}
	b.s.Diag.NonNumeric++
	b.problem(fmt.Sprintf("%s: %v is not a usable value", sm.Name, sm.Value))
	return false
}

func (b *builder) set(k Key, sm promtext.Sample) {
	if !b.check(sm) || b.seen[k] {
		return
	}
	b.seen[k] = true
	if k.Metric == FSSize {
		device, _ := sm.Label("device")
		fstype, _ := sm.Label("fstype")
		b.volume[k.Item] = device + "|" + fstype
	}
	if kinds[k.Metric] == Gauge {
		b.s.Gauges[k] = sm.Value
	} else {
		b.s.Counters[k] = sm.Value
	}
}

// done derives the CPU values, keeps one mount point for each file system (the
// shortest path of those that share a device, a type and a size: the bind mounts
// and the subvolumes), drops the file systems that have no size (the pseudo ones
// that the type filter did not know) and lists what is missing.
func (b *builder) done() Sample {
	if len(b.cpus) > 0 {
		b.s.Counters[Key{Metric: CPUBusySeconds}] = b.cpuBusy
		b.s.Counters[Key{Metric: CPUTotalSeconds}] = b.cpuTotal
		b.s.Gauges[Key{Metric: CPUCores}] = float64(len(b.cpus))
	}
	b.dropMounts()
	b.dropDoubleCounted()
	// A metric is present when one of its items survived.
	present := map[Metric]bool{}
	for k := range b.s.Gauges {
		present[k.Metric] = true
	}
	for k := range b.s.Counters {
		present[k.Metric] = true
	}
	for _, d := range catalog {
		if !present[d.Metric] {
			b.s.Missing = append(b.s.Missing, d.Metric)
		}
	}
	return b.s
}

func (b *builder) dropMounts() {
	best := map[string]string{} // file system -> its mount point
	for mount := range b.volume {
		size := b.s.Gauges[Key{FSSize, mount}]
		if size <= 0 {
			continue
		}
		id := b.volume[mount] + "|" + strconv.FormatFloat(size, 'f', -1, 64)
		if cur, ok := best[id]; !ok || len(mount) < len(cur) || (len(mount) == len(cur) && mount < cur) {
			best[id] = mount
		}
	}
	keep := map[string]bool{}
	for _, mount := range best {
		keep[mount] = true
	}
	for mount := range b.volume {
		if keep[mount] {
			continue
		}
		b.s.Diag.Excluded++
		for _, m := range [...]Metric{FSSize, FSFree, FSAvail} {
			delete(b.s.Gauges, Key{m, mount})
		}
	}
	// Free and available space mean nothing without the size.
	for k := range b.s.Gauges {
		if k.Metric == FSFree || k.Metric == FSAvail {
			if _, ok := b.s.Gauges[Key{FSSize, k.Item}]; !ok {
				delete(b.s.Gauges, k)
			}
		}
	}
}

// Read fetches the page of the node_exporter and extracts the metrics. The error
// is that of the call (network, status, timeout, a page that is too large or cut
// short), or ErrNoMetric when the page holds none of the metrics.
func (n *NodeExporter) Read(ctx context.Context, e Endpoint) (Sample, error) {
	if e.Path == "" {
		e.Path = DefaultPath
	}
	limit := n.opts.MaxBytes
	if limit <= 0 {
		limit = promtext.DefaultMaxBytes
	}
	start := n.now()
	b := newBuilder()
	var st promtext.Stats
	err := n.fetch.Do(ctx, e, promtext.Request{Accept: "text/plain;version=0.0.4;q=1,*/*;q=0.1"}, func(body io.Reader) error {
		var err error
		st, err = promtext.Scan(body, limit, b.add)
		return err
	})
	end := n.now()
	b.s.At = end
	d := &b.s.Diag
	d.Duration, d.Bytes, d.Series, d.Skipped, d.Truncated = end.Sub(start), st.Bytes, st.Samples, st.Skipped, st.Truncated
	if d.FirstProblem == "" {
		d.FirstProblem = st.FirstSkipped
	}
	if err != nil {
		if errors.Is(err, promtext.ErrTooLarge) {
			err = fmt.Errorf("the page is larger than %d MiB: %w", limit>>20, err)
		}
		return Sample{At: end, Diag: *d}, err
	}
	s := b.done()
	if len(s.Missing) == len(catalog) {
		s.Gauges, s.Counters = nil, nil
		more := ""
		if s.Diag.FirstProblem != "" {
			more = ", first: " + s.Diag.FirstProblem
		}
		return s, fmt.Errorf("%w (%d series, %d invalid lines%s)", ErrNoMetric, st.Samples, st.Skipped, more)
	}
	if st.Truncated {
		return s, fmt.Errorf("%w: the last line has no line feed", ErrTruncated)
	}
	return s, nil
}

// dropDoubleCounted keeps one count of the bytes that pass a machine: the sums of the network and of the
// disks would count twice what an aggregate, a LVM volume, a RAID or a partition carries over the devices
// under it. With a bond or a team, only they stay; a stacked device or a partition goes when a physical
// disk is read.
func (b *builder) dropDoubleCounted() {
	var aggregate bool
	physical := map[string]bool{}
	scan := func(k Key) {
		switch k.Metric {
		case NetReceived, NetTransmitted:
			aggregate = aggregate || aggregateNet.MatchString(k.Item)
		case DiskRead, DiskWritten, DiskIOTime:
			if !stackedDisk.MatchString(k.Item) {
				physical[k.Item] = true
			}
		}
	}
	for k := range b.s.Counters {
		scan(k)
	}
	drop := func(k Key) bool {
		switch k.Metric {
		case NetReceived, NetTransmitted:
			return aggregate && !aggregateNet.MatchString(k.Item)
		case DiskRead, DiskWritten, DiskIOTime:
			if stackedDisk.MatchString(k.Item) {
				return len(physical) > 0
			}
			if m := partitionDisk.FindStringSubmatch(k.Item); m != nil {
				return physical[m[1]]
			}
		}
		return false
	}
	for k := range b.s.Counters {
		if drop(k) {
			delete(b.s.Counters, k)
			b.s.Diag.Excluded++
		}
	}
}
