package hostmetrics

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"koncierge/internal/promtext"
)

var t0 = time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)

type fsSpec struct {
	device, fstype, mount string
	size, free, avail     float64
}

type pageSpec struct {
	cpus      int
	busy      float64 // seconds per CPU in each busy mode...
	idle      float64 // ...in idle...
	iowait    float64 // ...and in iowait
	memTotal  float64
	memAvail  float64
	fs        []fsSpec
	disks     map[string][3]float64 // device -> read bytes, written bytes, io seconds
	nics      map[string][2]float64 // interface -> received, transmitted
	noMemory  bool
	noDiskCol bool
}

func defaultSpec() pageSpec {
	return pageSpec{
		cpus: 4, busy: 10, idle: 100, iowait: 5,
		memTotal: 16e9, memAvail: 10e9,
		fs: []fsSpec{
			{"/dev/sda1", "ext4", "/", 100e9, 40e9, 35e9},
			{"/dev/sdb1", "xfs", "/data", 1000e9, 600e9, 600e9},
			{"tmpfs", "tmpfs", "/run", 1.6e9, 1.6e9, 1.6e9},
			{"overlay", "overlay", "/var/lib/docker/overlay2/x/merged", 100e9, 40e9, 35e9},
			{"/dev/loop3", "squashfs", "/snap/core/1", 100e6, 0, 0},
			{"proc", "proc", "/proc", 0, 0, 0},
			{"/dev/sda1", "ext4", "/var/lib/docker", 100e9, 39.9e9, 34.9e9}, // a bind mount of /
			{"weird", "fancyfs", "/weird", 0, 0, 0},                         // a pseudo file system that the filter does not know: no size
		},
		disks: map[string][3]float64{
			"sda": {1e9, 2e9, 30}, "sdb": {5e9, 6e9, 70}, "loop0": {1, 1, 1}, "loop12": {1, 1, 1}, "ram0": {0, 0, 0}, "zram0": {0, 0, 0},
		},
		nics: map[string][2]float64{
			"eth0": {1e9, 2e9}, "ens192": {3e9, 4e9}, "lo": {9e9, 9e9}, "veth0a1b2c": {1, 1}, "docker0": {1, 1}, "br-1a2b3c4d5e6f": {1, 1}, "virbr0": {1, 1},
		},
	}
}

func (p pageSpec) page() string {
	var b strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	w("# HELP node_cpu_seconds_total Seconds the CPUs spent in each mode.")
	w("# TYPE node_cpu_seconds_total counter")
	for c := 0; c < p.cpus; c++ {
		for _, m := range []string{"idle", "iowait", "irq", "nice", "softirq", "steal", "system", "user"} {
			v := p.busy
			switch m {
			case "idle":
				v = p.idle
			case "iowait":
				v = p.iowait
			}
			w(`node_cpu_seconds_total{cpu="%d",mode="%s"} %g`, c, m, v)
		}
	}
	w("# TYPE node_cpu_guest_seconds_total counter")
	w(`node_cpu_guest_seconds_total{cpu="0",mode="user"} 999999`)
	if !p.noMemory {
		w("node_memory_MemTotal_bytes %g", p.memTotal)
		w("node_memory_MemAvailable_bytes %g", p.memAvail)
		w("node_memory_MemFree_bytes 1")
	}
	for _, name := range []string{"size", "free", "avail"} {
		w("# TYPE node_filesystem_%s_bytes gauge", name)
		for _, f := range p.fs {
			v := f.size
			switch name {
			case "free":
				v = f.free
			case "avail":
				v = f.avail
			}
			w(`node_filesystem_%s_bytes{device=%q,device_error="",fstype=%q,mountpoint=%q} %g`, name, f.device, f.fstype, f.mount, v)
		}
	}
	if !p.noDiskCol {
		for i, name := range []string{"read_bytes", "written_bytes", "io_time_seconds"} {
			w("# TYPE node_disk_%s_total counter", name)
			for dev, v := range p.disks {
				w(`node_disk_%s_total{device=%q} %g`, name, dev, v[i])
			}
		}
	}
	for i, name := range []string{"receive", "transmit"} {
		w("# TYPE node_network_%s_bytes_total counter", name)
		for dev, v := range p.nics {
			w(`node_network_%s_bytes_total{device=%q} %g`, name, dev, v[i])
		}
	}
	return b.String()
}

func endpointOf(t testing.TB, srv *httptest.Server) Endpoint {
	t.Helper()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	host, port, _ := net.SplitHostPort(u.Host)
	n, _ := strconv.Atoi(port)
	return Endpoint{Scheme: u.Scheme, Host: host, Port: n, Timeout: 5 * time.Second}
}

func serve(t testing.TB, page func() string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/metrics" {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, page())
	}))
	t.Cleanup(srv.Close)
	return srv
}

type stepClock struct{ at atomic.Int64 }

func newStepClock(at time.Time) *stepClock {
	c := &stepClock{}
	c.at.Store(at.UnixNano())
	return c
}
func (c *stepClock) Now() time.Time                       { return time.Unix(0, c.at.Load()).UTC() }
func (c *stepClock) After(time.Duration) <-chan time.Time { return nil }
func (c *stepClock) advance(d time.Duration)              { c.at.Add(int64(d)) }

func read(t *testing.T, spec pageSpec) Sample {
	t.Helper()
	srv := serve(t, spec.page)
	s, err := NewNodeExporter(Options{Clock: newStepClock(t0)}).Read(context.Background(), endpointOf(t, srv))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func items(m map[Key]float64, metric Metric) []string {
	var out []string
	for k := range m {
		if k.Metric == metric {
			out = append(out, k.Item)
		}
	}
	slices.Sort(out)
	return out
}

func TestReadNormalizesAMachine(t *testing.T) {
	s := read(t, defaultSpec())
	if len(s.Missing) != 0 || !s.At.Equal(t0) {
		t.Fatalf("missing %v at %v", s.Missing, s.At)
	}
	g, c := s.Gauges, s.Counters
	// CPU: 4 CPUs, each 10 s in each of the six busy modes (irq, nice, softirq, steal,
	// system, user), 100 s idle and 5 s iowait; the guest series are another metric.
	if g[Key{Metric: CPUCores}] != 4 || c[Key{Metric: CPUBusySeconds}] != 4*6*10 || c[Key{Metric: CPUTotalSeconds}] != 4*(6*10+100+5) {
		t.Fatalf("cpu: cores %v busy %v total %v", g[Key{Metric: CPUCores}], c[Key{Metric: CPUBusySeconds}], c[Key{Metric: CPUTotalSeconds}])
	}
	if g[Key{Metric: MemoryTotal}] != 16e9 || g[Key{Metric: MemoryAvailable}] != 10e9 {
		t.Fatalf("memory: %v %v", g[Key{Metric: MemoryTotal}], g[Key{Metric: MemoryAvailable}])
	}
	// File systems: the real ones, once each (the bind mount of / is dropped), and
	// none of the pseudo ones.
	if got := items(g, FSSize); !slices.Equal(got, []string{"/", "/data"}) {
		t.Fatalf("file systems %v", got)
	}
	if g[Key{FSSize, "/"}] != 100e9 || g[Key{FSFree, "/"}] != 40e9 || g[Key{FSAvail, "/"}] != 35e9 || g[Key{FSAvail, "/data"}] != 600e9 {
		t.Fatalf("sizes: %v", g)
	}
	if got := items(g, FSFree); !slices.Equal(got, []string{"/", "/data"}) {
		t.Fatalf("free: %v", got)
	}
	if got := items(c, DiskRead); !slices.Equal(got, []string{"sda", "sdb"}) {
		t.Fatalf("disks %v", got)
	}
	if c[Key{DiskRead, "sdb"}] != 5e9 || c[Key{DiskWritten, "sdb"}] != 6e9 || c[Key{DiskIOTime, "sdb"}] != 70 {
		t.Fatalf("sdb: %v", c)
	}
	if got := items(c, NetReceived); !slices.Equal(got, []string{"ens192", "eth0"}) {
		t.Fatalf("interfaces %v", got)
	}
	if c[Key{NetTransmitted, "ens192"}] != 4e9 {
		t.Fatalf("ens192: %v", c)
	}
	if s.Diag.Excluded == 0 || s.Diag.Series == 0 || s.Diag.Bytes == 0 {
		t.Fatalf("diag %+v", s.Diag)
	}
}

func TestTheMountPointOfAFileSystemIsTheShortestOne(t *testing.T) {
	spec := defaultSpec()
	spec.fs = []fsSpec{
		{"/dev/mapper/vg-data", "xfs", "/srv/kafka/data/deep", 500e9, 100e9, 100e9},
		{"/dev/mapper/vg-data", "xfs", "/srv/kafka", 500e9, 100.1e9, 100e9},
		{"/dev/mapper/vg-data", "xfs", "/srv/aaaa-bind", 500e9, 100e9, 100e9},
		{"/dev/mapper/vg-other", "xfs", "/srv/kafka/other", 500e9, 100e9, 100e9}, // another device: kept
		{"nas:/export/a", "nfs4", "/mnt/a", 2e12, 1e12, 1e12},
		{"nas:/export/b", "nfs4", "/mnt/b", 3e12, 1e12, 1e12}, // another export of the same server: kept
	}
	s := read(t, spec)
	// Of the three mounts of vg-data the shortest path stays, whatever the order of the page.
	if got := items(s.Gauges, FSSize); !slices.Equal(got, []string{"/mnt/a", "/mnt/b", "/srv/kafka", "/srv/kafka/other"}) {
		t.Fatalf("file systems %v", got)
	}
}

func TestMissingMetricsAreReportedAndNeverInvented(t *testing.T) {
	spec := defaultSpec()
	spec.noMemory, spec.noDiskCol = true, true
	s := read(t, spec)
	if !slices.Equal(s.Missing, []Metric{MemoryTotal, MemoryAvailable, DiskRead, DiskWritten, DiskIOTime}) {
		t.Fatalf("missing %v", s.Missing)
	}
	if _, ok := s.Gauges[Key{Metric: MemoryTotal}]; ok {
		t.Fatal("memory invented")
	}
	// A machine with nothing but its interfaces: the rest is missing, and it is not an error.
	spec = pageSpec{nics: map[string][2]float64{"eth0": {1, 2}}}
	spec.noMemory, spec.noDiskCol = true, true
	s = read(t, spec)
	if len(s.Missing) != len(catalog)-2 {
		t.Fatalf("missing %v", s.Missing)
	}
}

func TestUnusableValuesAreIgnored(t *testing.T) {
	page := `node_memory_MemTotal_bytes NaN
node_memory_MemAvailable_bytes -1
node_network_receive_bytes_total{device="eth0"} +Inf
node_network_transmit_bytes_total{device="eth0"} 7
`
	srv := serve(t, func() string { return page })
	s, err := NewNodeExporter(Options{}).Read(context.Background(), endpointOf(t, srv))
	if err != nil {
		t.Fatal(err)
	}
	if s.Diag.NonNumeric != 3 || len(s.Gauges) != 0 || len(s.Counters) != 1 || s.Counters[Key{NetTransmitted, "eth0"}] != 7 {
		t.Fatalf("%+v %+v %+v", s.Diag, s.Gauges, s.Counters)
	}
}

func TestPageThatIsNotANodeExporter(t *testing.T) {
	for name, page := range map[string]string{
		"html":  "<html>hello</html>\n",
		"empty": "",
		"kafka": "koncierge_broker_bytes_in_total 1\n",
	} {
		srv := serve(t, func() string { return page })
		s, err := NewNodeExporter(Options{}).Read(context.Background(), endpointOf(t, srv))
		if !errors.Is(err, ErrNoMetric) || len(s.Missing) != len(catalog) {
			t.Errorf("%s: err %v, %d missing", name, err, len(s.Missing))
		}
	}
}

func TestReadErrors(t *testing.T) {
	// Status codes.
	for _, code := range []int{401, 403, 404, 500} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "x", code) }))
		_, err := NewNodeExporter(Options{}).Read(context.Background(), endpointOf(t, srv))
		srv.Close()
		var se *promtext.StatusError
		if !errors.As(err, &se) || se.Code != code || errors.Is(err, promtext.ErrUnauthorized) != (code == 401 || code == 403) {
			t.Fatalf("%d: %v", code, err)
		}
	}
	// A timeout.
	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer slow.Close()
	defer close(release)
	e := endpointOf(t, slow)
	e.Timeout = 80 * time.Millisecond
	if _, err := NewNodeExporter(Options{}).Read(context.Background(), e); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout: %v", err)
	}
	// An answer cut short, at the transport level and in the middle of a line.
	cut := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100000")
		io.WriteString(w, "node_memory_MemTotal_bytes 5\n")
	}))
	defer cut.Close()
	if _, err := NewNodeExporter(Options{}).Read(context.Background(), endpointOf(t, cut)); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("cut: %v", err)
	}
	half := serve(t, func() string { return "node_memory_MemTotal_bytes 5\nnode_memory_MemAvailable_bytes 4000" })
	s, err := NewNodeExporter(Options{}).Read(context.Background(), endpointOf(t, half))
	if !errors.Is(err, ErrTruncated) || s.Gauges[Key{Metric: MemoryTotal}] != 5 || !s.Diag.Truncated {
		t.Fatalf("half a line: %v %+v", err, s)
	}
	if _, ok := s.Gauges[Key{Metric: MemoryAvailable}]; ok {
		t.Fatal("the cut line was used")
	}
	// Too large.
	big := serve(t, func() string { return strings.Repeat("node_x{a=\"b\"} 1\n", 1000) })
	if _, err := NewNodeExporter(Options{MaxBytes: 2048}).Read(context.Background(), endpointOf(t, big)); !errors.Is(err, promtext.ErrTooLarge) {
		t.Fatalf("large: %v", err)
	}
}

func TestReadSendsTheCredentials(t *testing.T) {
	var user, pass string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, _ = r.BasicAuth()
		io.WriteString(w, defaultSpec().page())
	}))
	defer srv.Close()
	e := endpointOf(t, srv)
	e.Username, e.Password = "prom", "pw"
	if _, err := NewNodeExporter(Options{}).Read(context.Background(), e); err != nil || user != "prom" || pass != "pw" {
		t.Fatalf("%v %q %q", err, user, pass)
	}
}

func at(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }

func TestRates(t *testing.T) {
	before := defaultSpec()
	after := defaultSpec()
	after.busy, after.idle, after.iowait = 10+7.5, 100+22, 5+0.5 // per CPU, over 30 s
	after.disks = map[string][3]float64{"sda": {1e9 + 3e8, 2e9 + 6e8, 30 + 15}, "sdb": {5e9, 6e9, 70}}
	after.nics = map[string][2]float64{"eth0": {1e9 + 3e9, 2e9 + 1.5e9}, "ens192": {3e9, 4e9}}
	a, b := read(t, before), read(t, after)
	a.At, b.At = at(0), at(30)
	rs := Rates(a, b)
	if rs.Interval != 30*time.Second || len(rs.Reset) != 0 {
		t.Fatalf("%+v", rs)
	}
	// busy: 4 CPUs x 6 modes x 7.5 s = 180 s; total: busy + 4 x 22.5 s = 270 s.
	want := map[Key]float64{
		{Metric: CPUBusy}:          180.0 / 270.0,
		{DiskRead, "sda"}:          1e7,
		{DiskWritten, "sda"}:       2e7,
		{DiskIOTime, "sda"}:        0.5,
		{DiskRead, "sdb"}:          0,
		{NetReceived, "eth0"}:      1e8,
		{NetTransmitted, "eth0"}:   5e7,
		{NetReceived, "ens192"}:    0,
		{NetTransmitted, "ens192"}: 0,
		{DiskWritten, "sdb"}:       0,
		{DiskIOTime, "sdb"}:        0,
	}
	for k, w := range want {
		if got, ok := rs.Values[k]; !ok || math.Abs(got-w) > 1e-9*math.Max(1, w) {
			t.Errorf("%v = %v (%v), want %v", k, got, ok, w)
		}
	}
	if len(rs.Values) != len(want) {
		t.Errorf("%d values, want %d: %v", len(rs.Values), len(want), rs.Values)
	}
	for k := range rs.Values {
		if k.Metric == CPUBusySeconds || k.Metric == CPUTotalSeconds {
			t.Errorf("the cumulative CPU seconds have a rate: %v", k)
		}
	}
}

func TestACounterThatGoesDownIsAReboot(t *testing.T) {
	a := Sample{At: at(0), Counters: map[Key]float64{
		{Metric: CPUBusySeconds}: 500, {Metric: CPUTotalSeconds}: 2000, {DiskRead, "sda"}: 9e9, {NetReceived, "eth0"}: 5e9, {NetReceived, "eth1"}: 0,
	}}
	b := Sample{At: at(60), Counters: map[Key]float64{
		{Metric: CPUBusySeconds}: 3, {Metric: CPUTotalSeconds}: 40, {DiskRead, "sda"}: 1e6, {NetReceived, "eth0"}: 2e5, {NetReceived, "eth1"}: 0,
	}}
	rs := Rates(a, b)
	want := []Key{{Metric: CPUBusy}, {DiskRead, "sda"}, {NetReceived, "eth0"}}
	if !slices.Equal(rs.Reset, want) {
		t.Fatalf("reset %v, want %v", rs.Reset, want)
	}
	if v, ok := rs.Values[Key{NetReceived, "eth1"}]; !ok || v != 0 {
		t.Fatalf("eth1: %v %v", v, ok)
	}
	for k, v := range rs.Values {
		if v < 0 {
			t.Errorf("%v = %v", k, v)
		}
	}
	if _, ok := rs.Values[Key{Metric: CPUBusy}]; ok {
		t.Fatal("a CPU ratio from a reboot")
	}
}

func TestRatesNeedTwoSamplesInOrder(t *testing.T) {
	a := Sample{At: at(10), Counters: map[Key]float64{{NetReceived, "eth0"}: 1}}
	b := Sample{At: at(20), Counters: map[Key]float64{{NetReceived, "eth0"}: 2}}
	for name, rs := range map[string]RateSet{"reversed": Rates(b, a), "same": Rates(a, a), "none": Rates(Sample{}, b)} {
		if len(rs.Values) != 0 || rs.Interval != 0 {
			t.Errorf("%s: %+v", name, rs)
		}
	}
	// A device that appeared between the samples has no rate yet; one that vanished neither.
	rs := Rates(a, Sample{At: at(20), Counters: map[Key]float64{{NetReceived, "eth9"}: 5}})
	if len(rs.Values) != 0 {
		t.Fatalf("%+v", rs.Values)
	}
	// CPU without any elapsed CPU time.
	z := Sample{At: at(0), Counters: map[Key]float64{{Metric: CPUBusySeconds}: 1, {Metric: CPUTotalSeconds}: 10}}
	z2 := Sample{At: at(5), Counters: map[Key]float64{{Metric: CPUBusySeconds}: 1, {Metric: CPUTotalSeconds}: 10}}
	if rs := Rates(z, z2); len(rs.Values) != 0 || len(rs.Reset) != 0 {
		t.Fatalf("%+v", rs)
	}
}

func TestReadAllIsolatesTheFailingMachines(t *testing.T) {
	good := serve(t, defaultSpec().page)
	denied := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "no", 401) }))
	defer denied.Close()
	release := make(chan struct{})
	hang := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer hang.Close()
	defer close(release)
	closed := httptest.NewServer(http.NotFoundHandler())
	closedEP := endpointOf(t, closed)
	closed.Close()
	hangEP := endpointOf(t, hang)
	hangEP.Timeout = 150 * time.Millisecond

	endpoints := map[string]Endpoint{"kafka-1": endpointOf(t, good), "kafka-2": endpointOf(t, denied), "kafka-3": hangEP, "kafka-4": closedEP, "kafka-5": endpointOf(t, good)}
	start := time.Now()
	res := ReadAll(context.Background(), NewNodeExporter(Options{}), endpoints, 0)
	if time.Since(start) > 3*time.Second || len(res) != 5 {
		t.Fatalf("took %v, %d results", time.Since(start), len(res))
	}
	for _, h := range []string{"kafka-1", "kafka-5"} {
		if res[h].Err != nil || res[h].Sample.Gauges[Key{Metric: MemoryTotal}] != 16e9 {
			t.Errorf("%s: %+v", h, res[h])
		}
	}
	if !errors.Is(res["kafka-2"].Err, promtext.ErrUnauthorized) || !errors.Is(res["kafka-3"].Err, context.DeadlineExceeded) || res["kafka-4"].Err == nil {
		t.Errorf("errors: %v | %v | %v", res["kafka-2"].Err, res["kafka-3"].Err, res["kafka-4"].Err)
	}
}

func TestReadAllBoundsTheConcurrencyAndStopsWithItsContext(t *testing.T) {
	var inflight, peak atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := inflight.Add(1)
		defer inflight.Add(-1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
		io.WriteString(w, defaultSpec().page())
	}))
	defer srv.Close()
	endpoints := map[string]Endpoint{}
	for i := 0; i < 40; i++ {
		endpoints["h"+strconv.Itoa(i)] = endpointOf(t, srv)
	}
	for _, limit := range []int{3, 0} {
		peak.Store(0)
		res := ReadAll(context.Background(), NewNodeExporter(Options{}), endpoints, limit)
		for h, r := range res {
			if r.Err != nil {
				t.Fatalf("%s: %v", h, r.Err)
			}
		}
		want := int32(limit)
		if limit == 0 {
			want = DefaultConcurrency
		}
		if p := peak.Load(); p > want || p < 2 {
			t.Fatalf("limit %d: peak %d", limit, p)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for h, r := range ReadAll(ctx, NewNodeExporter(Options{}), endpoints, 2) {
		if r.Err == nil {
			t.Fatalf("%s read after the cancellation", h)
		}
	}
}

func TestRatesOfTwoReads(t *testing.T) {
	spec := defaultSpec()
	srv := serve(t, func() string { return spec.page() })
	clk := newStepClock(t0)
	r := NewNodeExporter(Options{Clock: clk})
	e := endpointOf(t, srv)
	a, err := r.Read(context.Background(), e)
	if err != nil {
		t.Fatal(err)
	}
	clk.advance(60 * time.Second)
	spec.nics = map[string][2]float64{"eth0": {1e9 + 6e9, 2e9}, "ens192": {3e9, 4e9}}
	b, err := r.Read(context.Background(), e)
	if err != nil {
		t.Fatal(err)
	}
	if got := Rates(a, b).Values[Key{NetReceived, "eth0"}]; got != 1e8 {
		t.Fatalf("eth0 receives at %v", got)
	}
}

func TestCatalog(t *testing.T) {
	seen := map[Metric]bool{}
	for _, d := range Catalog() {
		if seen[d.Metric] || d.Unit == "" || d.Doc == "" || len(d.Series) == 0 {
			t.Errorf("%+v", d)
		}
		seen[d.Metric] = true
	}
}

// The bytes of a bond, of a VLAN over it, of a LVM volume or a RAID are those of the devices under them: the
// sums of a machine count each once.
func TestTheBytesOfAMachineAreCountedOnce(t *testing.T) {
	spec := defaultSpec()
	spec.nics = map[string][2]float64{
		"bond0": {2e9, 2e9}, "eth0": {1e9, 1e9}, "eth1": {1e9, 1e9}, "bond0.100": {1e9, 1e9}, "br0": {1e9, 1e9}, "docker0": {1, 1},
	}
	spec.disks = map[string][3]float64{
		"sda": {1e9, 2e9, 30}, "sda1": {1e9, 2e9, 30}, "dm-0": {1e9, 2e9, 30}, "md0": {1e9, 2e9, 30}, "nvme0n1": {1, 1, 1}, "nvme0n1p1": {1, 1, 1},
	}
	s := read(t, spec)
	if got := items(s.Counters, NetReceived); !slices.Equal(got, []string{"bond0"}) {
		t.Errorf("interfaces %v: the bond carries the cards under it", got)
	}
	if got := items(s.Counters, DiskRead); !slices.Equal(got, []string{"nvme0n1", "sda"}) {
		t.Errorf("disks %v: the physical ones", got)
	}
	// Without a bond, the cards stay; a VLAN and a bridge never count.
	spec.nics = map[string][2]float64{"eth0": {1e9, 1e9}, "eth1": {1e9, 1e9}, "eth0.100": {1, 1}, "br0": {1, 1}}
	s = read(t, spec)
	if got := items(s.Counters, NetReceived); !slices.Equal(got, []string{"eth0", "eth1"}) {
		t.Errorf("interfaces %v", got)
	}
}
