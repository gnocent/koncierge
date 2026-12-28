// Package hostmetrics reads the metrics of a machine from its node_exporter (the
// Prometheus page of the node_exporter project): CPU, memory, file systems, disks
// and network interfaces. It has the shape of internal/brokermetrics: a reader
// that returns a Sample with normalized names, Rates that turns two samples into
// rates, ReadAll that reads many machines at a bounded concurrency. It has no
// loop and no storage.
//
// A machine has several disks, mount points and interfaces: a value is addressed
// by a Key, the metric and the item it is about ("" for the machine as a whole,
// the mount point, the device, the interface). The pseudo file systems (tmpfs,
// overlay, squashfs, proc, sysfs...), the loop and RAM disks, and the loopback and
// obviously virtual interfaces (veth*, docker*, br-*...) are left out: they are
// noise in a view of a machine's capacity.
package hostmetrics

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/promtext"
)

// Endpoint is where the node_exporter of a machine listens (see
// promtext.Endpoint); the default path is "/metrics" and the node_exporter's own
// port is 9100.
type Endpoint = promtext.Endpoint

// DefaultPath is where the node_exporter serves its page.
const DefaultPath = "/metrics"

// Metric is a normalized name.
type Metric string

// The normalized metrics. Counters are cumulative: Rates turns them into rates.
const (
	// CPUBusySeconds and CPUTotalSeconds are the seconds the CPUs of the machine
	// spent working (every mode but idle and iowait) and in total, summed over the
	// CPUs; Rates gives their ratio under CPUBusy.
	CPUBusySeconds  Metric = "cpu_busy_seconds"
	CPUTotalSeconds Metric = "cpu_total_seconds"
	CPUCores        Metric = "cpu_cores"

	MemoryTotal     Metric = "memory_total_bytes"
	MemoryAvailable Metric = "memory_available_bytes"

	FSSize  Metric = "fs_size_bytes"  // by mount point
	FSFree  Metric = "fs_free_bytes"  // free blocks, with the ones reserved for root
	FSAvail Metric = "fs_avail_bytes" // blocks free for a user: what df shows as Available

	DiskRead    Metric = "disk_read_bytes"    // by device
	DiskWritten Metric = "disk_written_bytes" // by device
	DiskIOTime  Metric = "disk_io_seconds"    // by device

	NetReceived    Metric = "net_receive_bytes"  // by interface
	NetTransmitted Metric = "net_transmit_bytes" // by interface

	// CPUBusy exists in the RateSet only: the fraction of the CPU time that was
	// busy between two samples.
	CPUBusy Metric = "cpu_busy"
)

// Kind says how a metric is read.
type Kind int

const (
	Gauge   Kind = iota // a value as read, in Sample.Gauges
	Counter             // a cumulative count, in Sample.Counters; Rates gives its rate per second
)

// Def describes a normalized metric.
type Def struct {
	Metric Metric
	Kind   Kind
	// Unit is that of the value that the caller shows: the gauge as read, or the
	// rate that Rates makes.
	Unit string
	Doc  string
	// Series are the node_exporter series that give it.
	Series []string
}

var catalog = []Def{
	{CPUBusySeconds, Counter, "ratio", "Seconds the CPUs spent in every mode but idle and iowait, summed over the CPUs. Rates: see CPUBusy.", []string{"node_cpu_seconds_total"}},
	{CPUTotalSeconds, Counter, "ratio", "Seconds the CPUs spent in every mode, summed over the CPUs. Rates: see CPUBusy.", []string{"node_cpu_seconds_total"}},
	{CPUCores, Gauge, "cores", "Number of CPUs seen by the node_exporter.", []string{"node_cpu_seconds_total"}},
	{MemoryTotal, Gauge, "bytes", "Memory of the machine.", []string{"node_memory_MemTotal_bytes"}},
	{MemoryAvailable, Gauge, "bytes", "Memory that can be given to a process without swapping.", []string{"node_memory_MemAvailable_bytes"}},
	{FSSize, Gauge, "bytes", "Size of a file system, by mount point.", []string{"node_filesystem_size_bytes"}},
	{FSFree, Gauge, "bytes", "Free space of a file system, the blocks reserved for root included.", []string{"node_filesystem_free_bytes"}},
	{FSAvail, Gauge, "bytes", "Space of a file system that a user can still use.", []string{"node_filesystem_avail_bytes"}},
	{DiskRead, Counter, "bytes/s", "Bytes read from a disk.", []string{"node_disk_read_bytes_total"}},
	{DiskWritten, Counter, "bytes/s", "Bytes written to a disk.", []string{"node_disk_written_bytes_total"}},
	{DiskIOTime, Counter, "ratio", "Seconds a disk spent doing I/O; the rate is the fraction of the time it was busy (it can pass 1 for a disk that serves requests in parallel).", []string{"node_disk_io_time_seconds_total"}},
	{NetReceived, Counter, "bytes/s", "Bytes received by an interface.", []string{"node_network_receive_bytes_total"}},
	{NetTransmitted, Counter, "bytes/s", "Bytes sent by an interface.", []string{"node_network_transmit_bytes_total"}},
}

// IsRate says that a metric is a rate that a column and a sum over machines mean: bytes per second of the network and
// of the disks. The rest (processor, memory, disk space, time spent in I/O) is read at its worst.
func IsRate(m Metric) bool {
	switch m {
	case NetReceived, NetTransmitted, DiskRead, DiskWritten:
		return true
	}
	return false
}

// Catalog lists the normalized metrics, in a stable order.
func Catalog() []Def { return slices.Clone(catalog) }

// Key addresses a value: the metric and the item it is about.
type Key struct {
	Metric Metric
	// Item is "" for the machine as a whole, else the mount point, the disk device
	// or the interface.
	Item string
}

// Sample is what one node_exporter said at one moment.
type Sample struct {
	// At is the moment the answer was complete, by the clock of the reader.
	At       time.Time
	Gauges   map[Key]float64
	Counters map[Key]float64
	// Missing lists the metrics for which the page had no value at all (no CPU, no
	// disk after the filters...): never invented. A node_exporter started without
	// a collector (--no-collector.diskstats) lacks its metrics for good.
	Missing []Metric
	Diag    Diag
}

// Diag says how the read went.
type Diag struct {
	Bytes        int64
	Duration     time.Duration
	Series       int // series read
	Skipped      int // invalid lines
	NonNumeric   int // values of known series ignored: NaN, infinite or negative
	Excluded     int // series of file systems, disks and interfaces left out by the filters
	Truncated    bool
	FirstProblem string
}

var (
	// ErrNoMetric is the error of a page in which no known metric was found: not a
	// node_exporter, or one with every collector off.
	ErrNoMetric = errors.New("no known host metric in the answer")
	// ErrTruncated is the error of a page that ends in the middle of a line. The
	// Sample that comes with it holds what the complete lines said.
	ErrTruncated = errors.New("the answer is cut short")
)

// Options tune the reader; the zero value is right.
type Options struct {
	// Clock gives the time of the samples (the real one when nil).
	Clock clock.Clock
	// MaxBytes bounds a page (promtext.DefaultMaxBytes, 16 MiB, when not positive).
	MaxBytes int64
}

// Reader reads the metrics of a machine.
type Reader interface {
	Read(ctx context.Context, e Endpoint) (Sample, error)
}

// NodeExporter reads the page of a node_exporter. It is safe for concurrent use.
type NodeExporter struct {
	opts  Options
	fetch promtext.Fetcher
}

// NewNodeExporter returns a reader of node_exporters.
func NewNodeExporter(o Options) *NodeExporter { return &NodeExporter{opts: o} }

// Close drops the idle connections.
func (n *NodeExporter) Close() { n.fetch.Close() }

func (n *NodeExporter) now() time.Time {
	if n.opts.Clock == nil {
		return clock.Real{}.Now()
	}
	return n.opts.Clock.Now()
}

var (
	// Types of file systems that say nothing about a machine's storage.
	excludedFS = regexp.MustCompile(`^(tmpfs|devtmpfs|devpts|overlay|squashfs|proc|procfs|sysfs|cgroup2?|ramfs|rootfs|autofs|binfmt_misc|bpf|configfs|debugfs|efivarfs|fusectl|hugetlbfs|iso9660|mqueue|nsfs|pstore|rpc_pipefs|securityfs|selinuxfs|tracefs|fuse\.lxcfs|fuse\.snapfuse)$`)
	// Disks that are not storage.
	excludedDisk = regexp.MustCompile(`^(loop|ram|zram)\d*$`)
	// The loopback, the interfaces of containers and bridges, and the VLANs (a name with a dot), whose
	// bytes the interface below them has counted already.
	excludedNet = regexp.MustCompile(`^(lo|veth.*|docker.*|br-.*|br\d*|virbr.*|cni.*|flannel.*|cali.*|.*\..*)$`)
	// An aggregate of interfaces: when one exists, its slaves are left out, their bytes are its own.
	aggregateNet = regexp.MustCompile(`^(bond|team)\d*$`)
	// Devices that stack on others (LVM, RAID), and the partitions of a disk: their bytes pass the physical disk.
	stackedDisk   = regexp.MustCompile(`^(dm-\d+|md\d*)$`)
	partitionDisk = regexp.MustCompile(`^((?:sd|vd|xvd|hd)[a-z]+|(?:nvme\d+n\d+|mmcblk\d+))p?\d+$`)
)

// perItem lists the series that are read for each item, with the label that names
// the item and its filter.
var perItem = map[string]struct {
	metric  Metric
	label   string
	exclude func(s promtext.Sample, item string) bool
}{
	"node_filesystem_size_bytes":        {FSSize, "mountpoint", excludeFS},
	"node_filesystem_free_bytes":        {FSFree, "mountpoint", excludeFS},
	"node_filesystem_avail_bytes":       {FSAvail, "mountpoint", excludeFS},
	"node_disk_read_bytes_total":        {DiskRead, "device", excludeDisk},
	"node_disk_written_bytes_total":     {DiskWritten, "device", excludeDisk},
	"node_disk_io_time_seconds_total":   {DiskIOTime, "device", excludeDisk},
	"node_network_receive_bytes_total":  {NetReceived, "device", excludeNet},
	"node_network_transmit_bytes_total": {NetTransmitted, "device", excludeNet},
}

func excludeFS(s promtext.Sample, _ string) bool {
	fstype, _ := s.Label("fstype")
	return excludedFS.MatchString(fstype)
}
func excludeDisk(_ promtext.Sample, item string) bool { return excludedDisk.MatchString(item) }
func excludeNet(_ promtext.Sample, item string) bool  { return excludedNet.MatchString(item) }
