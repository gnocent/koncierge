package clusters

import (
	"fmt"
	"testing"
)

type lagGridColsAnswer struct {
	lagGridAnswer
	ReadRate *float64 `json:"read_rate"`
	Rows     []struct {
		Partition int32      `json:"partition"`
		Cells     []*int64   `json:"cells"`
		Produced  []*float64 `json:"produced"`
		Read      []*float64 `json:"read"`
	} `json:"rows"`
}

// The grid of a period: the columns asked for, from the date asked, and the speeds when they are.
func TestLagGridCutsAPeriodIntoColumns(t *testing.T) {
	r := newRig(t)
	r.run(4 * 70) // 70 minutes
	to := r.clk.Now().UnixMilli()
	for _, tc := range []struct {
		win        int64 // ms
		cols, step int
	}{{3600_000, 12, 300}, {24 * 3600_000, 96, 900}} {
		var out lagGridColsAnswer
		path := fmt.Sprintf("/api/v1/clusters/demo/groups/clickstream-agg/lag-grid?topic=clickstream&from=%d&to=%d&cols=%d&rates=1", to-tc.win, to, tc.cols)
		if status := r.get(path, &out); status != 200 {
			t.Fatalf("%s: status %d", path, status)
		}
		if out.Hours != tc.cols || out.Step != tc.step || out.From != (to-tc.win)/1000 {
			t.Fatalf("columns: hours %d step %d from %d", out.Hours, out.Step, out.From)
		}
		if len(out.Rows) != 12 || out.ReadRate == nil || *out.ReadRate <= 0 {
			t.Fatalf("12 rows and a read rate: %d %v", len(out.Rows), out.ReadRate)
		}
		for _, row := range out.Rows {
			if len(row.Cells) != tc.cols || len(row.Produced) != tc.cols || len(row.Read) != tc.cols {
				t.Fatalf("partition %d: %d cells, %d produced, %d read", row.Partition, len(row.Cells), len(row.Produced), len(row.Read))
			}
			// The last column holds the latest minutes: measured, written and read.
			last := tc.cols - 1
			if row.Cells[last] == nil || row.Produced[last] == nil || row.Read[last] == nil || *row.Produced[last] <= 0 || *row.Read[last] <= 0 {
				t.Errorf("partition %d, last column: %v %v %v", row.Partition, row.Cells[last], row.Produced[last], row.Read[last])
			}
		}
	}
}

// Without rates there are no speeds, and without a period the answer is the one of 72 hours.
func TestLagGridWithoutRatesOrPeriod(t *testing.T) {
	r := newRig(t)
	r.run(4 * 20)
	to := r.clk.Now().UnixMilli()
	var out lagGridColsAnswer
	r.get(fmt.Sprintf("/api/v1/clusters/demo/groups/clickstream-agg/lag-grid?topic=clickstream&from=%d&to=%d&cols=12", to-3600_000, to), &out)
	if out.Hours != 12 || out.ReadRate != nil || out.Rows[0].Produced != nil || out.Rows[0].Read != nil {
		t.Errorf("no speeds without rates=1: %d %v", out.Hours, out.ReadRate)
	}
	out = lagGridColsAnswer{}
	r.get("/api/v1/clusters/demo/groups/clickstream-agg/lag-grid?topic=clickstream&rates=1", &out)
	if out.Hours != 72 || out.Step != 3600 || len(out.Rows[0].Cells) != 72 || len(out.Rows[0].Read) != 72 {
		t.Errorf("72 hours: %d %d", out.Hours, out.Step)
	}
}

// from, to and cols come together, within bounds.
func TestLagGridPeriodIsChecked(t *testing.T) {
	r := newRig(t)
	r.run(4 * 5)
	base := "/api/v1/clusters/demo/groups/clickstream-agg/lag-grid?topic=clickstream"
	to := r.clk.Now().UnixMilli()
	for path, want := range map[string]int{
		base + "&cols=12": 400,
		base + fmt.Sprintf("&from=%d&to=%d", to-3600_000, to):           400,
		base + fmt.Sprintf("&from=%d&to=%d&cols=0", to-3600_000, to):    400,
		base + fmt.Sprintf("&from=%d&to=%d&cols=1001", to-3600_000, to): 400,
		base + fmt.Sprintf("&from=%d&to=%d&cols=12", to, to-3600_000):   400,
		base + fmt.Sprintf("&from=%d&to=%d&cols=12", to-3600_000, to):   200,
	} {
		if status := r.get(path, nil); status != want {
			t.Errorf("%s: %d, want %d", path, status, want)
		}
	}
}

// rates=read gives the rate of the topic and no speed on the rows.
func TestLagGridRatesReadGivesOnlyTheRateOfTheTopic(t *testing.T) {
	r := newRig(t)
	r.run(4 * 20)
	to := r.clk.Now().UnixMilli()
	var out lagGridColsAnswer
	r.get(fmt.Sprintf("/api/v1/clusters/demo/groups/clickstream-agg/lag-grid?topic=clickstream&from=%d&to=%d&cols=12&rates=read", to-3600_000, to), &out)
	if out.ReadRate == nil || *out.ReadRate <= 0 || len(out.Rows) == 0 || out.Rows[0].Produced != nil || out.Rows[0].Read != nil {
		t.Errorf("the rate of the topic, no speed by row: %v %+v", out.ReadRate, out.Rows[0])
	}
}
