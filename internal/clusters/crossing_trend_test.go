package clusters

import (
	"fmt"
	"testing"
)

type crossingTrendAnswer struct {
	Live      bool `json:"live"`
	Positions []struct {
		Partition int32    `json:"partition"`
		Lag       *int64   `json:"lag"`
		Trend     string   `json:"trend"`
		NetRate   *float64 `json:"net_rate"`
	} `json:"positions"`
	TrendWindow *trendWindow `json:"trend_window"`
}

// The trend of a partition is asked with the period of the grid: without from and to the answer is the one it always was, and with them each
// partition that lags and whose speeds are measured has a trend and a net speed; a period that is not one, or that ends in the past view, says so.
func TestCrossingTrendComesWithThePeriod(t *testing.T) {
	r := newRig(t)
	r.run(4 * 70)
	base := "/api/v1/clusters/demo/groups/clickstream-agg/topics/clickstream"
	var plain crossingTrendAnswer
	if status := r.get(base, &plain); status != 200 {
		t.Fatalf("status %d", status)
	}
	if plain.TrendWindow != nil {
		t.Errorf("a window nobody asked for: %+v", plain.TrendWindow)
	}
	for _, p := range plain.Positions {
		if p.Trend != "" || p.NetRate != nil {
			t.Fatalf("a trend nobody asked for: %+v", p)
		}
	}
	to := r.clk.Now().UnixMilli()
	var out crossingTrendAnswer
	if status := r.get(fmt.Sprintf("%s?from=%d&to=%d", base, to-3600_000, to), &out); status != 200 {
		t.Fatalf("status %d", status)
	}
	if w := out.TrendWindow; w == nil || w.Read != 12 || w.Of != 12 || w.Absent != "" || w.From != to-3600_000 || w.To != to {
		t.Fatalf("window: %+v", out.TrendWindow)
	}
	seen := 0
	for _, p := range out.Positions {
		if p.Trend == "" {
			continue
		}
		seen++
		if p.NetRate == nil || p.Lag == nil || *p.Lag <= 0 {
			t.Errorf("a trend is a lag with a net speed: %+v", p)
		}
		if (p.Trend == "falling") != (*p.NetRate < 0) && p.Trend != "stable" {
			t.Errorf("the sign of the net speed follows the slope: %+v", p)
		}
	}
	if seen == 0 {
		t.Errorf("the partitions that lag have a trend: %+v", out.Positions)
	}
	if status := r.get(fmt.Sprintf("%s?from=%d&to=%d", base, to, to-3600_000), nil); status != 400 {
		t.Errorf("a period that runs backwards: %d", status)
	}
	// A view at a date has none, and says so.
	var past crossingTrendAnswer
	if status := r.get(fmt.Sprintf("%s?at=%d&from=%d&to=%d", base, to-600_000, to-3600_000, to-600_000), &past); status != 200 {
		t.Fatalf("status %d", status)
	}
	if past.TrendWindow == nil || past.TrendWindow.Absent != "past" {
		t.Errorf("past: %+v", past.TrendWindow)
	}
	for _, p := range past.Positions {
		if p.Trend != "" {
			t.Errorf("a trend in the past: %+v", p)
		}
	}
}

// Past the partitions read (heatMaxRead) the others have no trend, and the window says how many were read.
func TestCrossingTrendReadsAtMostTheCap(t *testing.T) {
	old := heatMaxRead
	heatMaxRead = 4
	t.Cleanup(func() { heatMaxRead = old })
	r := newRig(t)
	r.run(4 * 70)
	to := r.clk.Now().UnixMilli()
	var out crossingTrendAnswer
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/groups/clickstream-agg/topics/clickstream?from=%d&to=%d", to-3600_000, to), &out); status != 200 {
		t.Fatalf("status %d", status)
	}
	n := 0
	for _, p := range out.Positions {
		if p.Trend != "" {
			n++
		}
	}
	if w := out.TrendWindow; w == nil || w.Read != 4 || w.Of != 12 || n > 4 {
		t.Errorf("4 of 12: %+v, %d with a trend", out.TrendWindow, n)
	}
}

// A trend rests on one interval: the speeds read and produced are taken between the same first and last instants, those where both series
// have a measure. A series that began later than the other is not read over its own longer span, and two instants alone give nothing.
func TestCommonRatesShareOneInterval(t *testing.T) {
	// The end is measured from 0 at 100 msg/s up to 600 s, the commits only from 300 s at 10 msg/s: over the common instants (300..600 s)
	// the produced speed is 100, not what the whole end series would say.
	end := block(0, 0, 6000, 12000, 18000, 24000, 30000, 36000, 42000, 48000, 54000, 60000)
	commit := block(300, 0, 600, 1200, 1800, 2400, 3000)
	rd, pr, ok := commonRates(end, commit, 0, 700)
	if !ok || rd != 10 || pr != 100 {
		t.Errorf("one interval: read %v produced %v ok %v", rd, pr, ok)
	}
	// Two instants in common: no trend.
	if _, _, ok := commonRates(block(0, 0, 6000, 12000), block(60, 0, 600), 0, 700); ok {
		t.Error("two readings are not a period")
	}
	// A counter that went back gives none.
	if _, _, ok := commonRates(block(0, 0, 6000, 12000), block(0, 900, 700, 300), 0, 700); ok {
		t.Error("a counter that went back")
	}
}

// A period longer than the longest of the screen is cut to it, at its end: the trend does not read what the grid never asks.
func TestCrossingTrendPeriodIsCapped(t *testing.T) {
	r := newRig(t)
	r.run(4 * 70)
	to := r.clk.Now().UnixMilli()
	var out crossingTrendAnswer
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/groups/clickstream-agg/topics/clickstream?from=%d&to=%d", to-90*86400_000, to), &out); status != 200 {
		t.Fatalf("status %d", status)
	}
	if w := out.TrendWindow; w == nil || w.To != to || w.From != to-15*86400_000 {
		t.Fatalf("window: %+v", out.TrendWindow)
	}
}
