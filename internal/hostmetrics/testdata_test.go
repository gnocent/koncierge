package hostmetrics

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/promtext"
)

// The recordings are two real answers of prom/node-exporter:v1.8.2 on a WSL2
// machine (banc-consoles/collect/record.sh hosts), thirty seconds apart, with a
// disk write of 300 MB and two busy loops in between. The host name is scrubbed.

// recorded serves a recording and reads it, at the time that the page itself gives
// (node_time_seconds), as a node_exporter does.
func recorded(t *testing.T, file string) Sample {
	t.Helper()
	data, err := os.ReadFile("testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	var nodeTime float64
	if _, err := promtext.Scan(strings.NewReader(string(data)), 0, func(s promtext.Sample) {
		if s.Name == "node_time_seconds" {
			nodeTime = s.Value
		}
	}); err != nil || nodeTime == 0 {
		t.Fatalf("no node_time_seconds in %s: %v", file, err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(data) }))
	defer srv.Close()
	s, err := NewNodeExporter(Options{}).Read(context.Background(), endpointOf(t, srv))
	if err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	s.At = time.Unix(0, int64(nodeTime*1e9)).UTC()
	return s
}

func TestRecordedNodeExporterIsComplete(t *testing.T) {
	for _, file := range []string{"node-exporter-a.txt", "node-exporter-b.txt"} {
		s := recorded(t, file)
		if len(s.Missing) != 0 {
			t.Errorf("%s: missing %v", file, s.Missing)
		}
		g, c := s.Gauges, s.Counters
		if g[Key{Metric: CPUCores}] != 16 {
			t.Errorf("%s: %v CPUs", file, g[Key{Metric: CPUCores}])
		}
		total, avail := g[Key{Metric: MemoryTotal}], g[Key{Metric: MemoryAvailable}]
		if total < 1e9 || avail <= 0 || avail > total {
			t.Errorf("%s: memory %v / %v", file, avail, total)
		}
		if busy, all := c[Key{Metric: CPUBusySeconds}], c[Key{Metric: CPUTotalSeconds}]; busy <= 0 || busy >= all {
			t.Errorf("%s: cpu busy %v of %v", file, busy, all)
		}

		// The real file systems, and none of the others (tmpfs, rootfs, snapfuse, the
		// bind mounts of one device).
		mounts := items(g, FSSize)
		for _, want := range []string{"/", "/mnt/c"} {
			if !slices.Contains(mounts, want) {
				t.Errorf("%s: no file system %s in %v", file, want, mounts)
			}
		}
		for _, m := range mounts {
			for _, bad := range []string{"/run", "/init", "/snap", "/mnt/wsl", "/var/lib/docker", "/tmp/.X11-unix"} {
				if m == bad || strings.HasPrefix(m, bad+"/") {
					t.Errorf("%s: %s should have been left out (%v)", file, m, mounts)
				}
			}
		}
		if len(mounts) > 5 {
			t.Errorf("%s: too many file systems: %v", file, mounts)
		}
		if g[Key{FSSize, "/"}] < 1e11 || g[Key{FSAvail, "/"}] <= 0 || g[Key{FSAvail, "/"}] > g[Key{FSFree, "/"}] {
			t.Errorf("%s: root: size %v free %v avail %v", file, g[Key{FSSize, "/"}], g[Key{FSFree, "/"}], g[Key{FSAvail, "/"}])
		}
		for _, m := range mounts {
			if _, ok := g[Key{FSFree, m}]; !ok {
				t.Errorf("%s: %s has a size and no free space", file, m)
			}
		}

		if got := items(c, DiskRead); !slices.Equal(got, []string{"sda", "sdb", "sdc", "sdd"}) {
			t.Errorf("%s: disks %v", file, got)
		}
		if got := items(c, NetReceived); !slices.Equal(got, []string{"eth0"}) {
			t.Errorf("%s: interfaces %v (lo, docker0, br-* and veth* are left out)", file, got)
		}
		if s.Diag.Excluded == 0 || s.Diag.Skipped != 0 || s.Diag.NonNumeric != 0 {
			t.Errorf("%s: diag %+v", file, s.Diag)
		}
	}
}

func TestRecordedNodeExporterRates(t *testing.T) {
	a, b := recorded(t, "node-exporter-a.txt"), recorded(t, "node-exporter-b.txt")
	rs := Rates(a, b)
	if rs.Interval < 10*time.Second || rs.Interval > 5*time.Minute || len(rs.Reset) != 0 {
		t.Fatalf("interval %v, reset %v", rs.Interval, rs.Reset)
	}
	secs := rs.Interval.Seconds()
	// Two busy loops on 16 CPUs, plus the node_exporter answering 200 scrapes: busy,
	// but far from saturated.
	if busy := rs.Values[Key{Metric: CPUBusy}]; busy < 0.02 || busy > 0.9 {
		t.Errorf("cpu busy %v", busy)
	}
	// The 300 MB written with fsync went through the disk of "/".
	if written := rs.Values[Key{DiskWritten, "sdd"}] * secs; written < 250e6 {
		t.Errorf("sdd wrote %.0f bytes in %.0f s", written, secs)
	}
	if util := rs.Values[Key{DiskIOTime, "sdd"}]; util <= 0 || util > 2 {
		t.Errorf("sdd io time %v", util)
	}
	for _, k := range []Key{{NetReceived, "eth0"}, {NetTransmitted, "eth0"}, {DiskRead, "sda"}, {DiskWritten, "sda"}} {
		if v, ok := rs.Values[k]; !ok || v < 0 {
			t.Errorf("%v = %v %v", k, v, ok)
		}
	}
	for k, v := range rs.Values {
		if v < 0 {
			t.Errorf("negative rate %v = %v", k, v)
		}
	}
	// Played backwards, nothing.
	if back := Rates(b, a); len(back.Values) != 0 {
		t.Errorf("rates backwards: %v", back.Values)
	}
}
