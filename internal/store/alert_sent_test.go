package store

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
)

func TestSentHoursCountReadAndPrune(t *testing.T) {
	ctx := context.Background()
	st, clk := open(t)
	at := clk.Now().UnixMilli()
	hour := HourStart(at)
	for _, x := range []struct {
		channel, cluster string
		at               int64
	}{{"webhook", "a", at}, {"webhook", "a", at + 1}, {"webhook", "b", at}, {"mail:ops", "a", at - 2*3600_000}} {
		if err := st.RecordSent(ctx, x.channel, x.cluster, x.at); err != nil {
			t.Fatal(err)
		}
	}
	all := func(clusters []string) []SentHour {
		t.Helper()
		got, err := st.SentHours(ctx, clusters, 0, hour+3600_000)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	want := []SentHour{{"mail:ops", "a", hour - 2*3600_000, 1}, {"webhook", "a", hour, 2}}
	if got := all([]string{"a"}); !slices.Equal(got, want) {
		t.Errorf("a: %+v", got)
	}
	if got := all(nil); len(got) != 0 {
		t.Errorf("no cluster named reads all: %+v", got)
	}
	if got := all([]string{"\x00"}); len(got) != 0 {
		t.Errorf("the name of no cluster reads: %+v", got)
	}
	if n, err := st.PruneSentHours(ctx, hour); err != nil || n != 1 {
		t.Errorf("pruned %d %v", n, err)
	}
	if got := all([]string{"a", "b"}); len(got) != 2 {
		t.Errorf("after the purge: %+v", got)
	}
}

// A base of before the counter keeps its trail and gains what it says of the sent alerts.
func TestSentHoursMigrationOfAnOlderBase(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	clk := clock.NewManual(t0)
	st, err := Open(ctx, dir, clk)
	if err != nil {
		t.Fatal(err)
	}
	sent := map[string]any{"channel": "webhook"}
	for _, x := range []struct {
		action, target string
		details        any
	}{{"alert.sent", "a/one", sent}, {"alert.sent", "a/two", sent}, {"alert.failed", "a/one", sent}, {"alert.sent", "b/one", nil}} {
		if err := st.Audit(ctx, "system", x.action, x.target, x.details); err != nil {
			t.Fatal(err)
		}
	}
	step := -1
	for i, s := range metaSchema {
		if strings.Contains(s, "TABLE IF NOT EXISTS alert_sent_hour") {
			step = i
		}
	}
	// What the steps after it add by ALTER TABLE is taken back too, or they would not apply twice.
	for _, q := range []string{`DROP TABLE alert_sent_hour`, `DROP TABLE alert_sent_since`, `ALTER TABLE operation_unit DROP COLUMN marked_at`, `ALTER TABLE message_draft DROP COLUMN zone`, `PRAGMA user_version = ` + itoa(step)} {
		if _, err := st.Meta.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	st.Close()
	clk.Advance(48 * time.Hour)
	st, err = Open(ctx, dir, clk)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	got, err := st.SentHours(ctx, []string{"a", "b"}, 0, clk.Now().UnixMilli())
	if err != nil || !slices.Equal(got, []SentHour{{"webhook", "a", HourStart(t0.UnixMilli()), 2}}) {
		t.Errorf("filled: %+v %v", got, err)
	}
	if all, err := st.Audits(ctx, 10, 0); err != nil || len(all) != 4 {
		t.Errorf("trail: %d %v", len(all), err)
	}
	since := clk.Now().UnixMilli()
	clk.Advance(time.Hour)
	st.Close()
	if st, err = Open(ctx, dir, clk); err != nil {
		t.Fatal(err)
	}
	if at, err := st.SentSince(ctx); err != nil || at != since {
		t.Errorf("counted since %d, want %d: %v", at, since, err)
	}
}

// Forty clusters over a month deliver more alerts than a statement takes parameters.
func TestEpisodesByIDTakesMoreIdsThanAStatementHasParameters(t *testing.T) {
	st, _ := open(t)
	ids := make([]int64, 40_000)
	for i := range ids {
		ids[i] = int64(i + 1)
	}
	if _, err := st.EpisodesByID(context.Background(), []string{"a"}, ids); err != nil {
		t.Fatal(err)
	}
}

// The date of the last send is kept to the millisecond by the counter of the hours, the greatest one whatever the order of the
// sends: a channel that sends again in the same hour is back from that minute.
func TestLastSendsKeepTheMinuteOfTheHourCounter(t *testing.T) {
	ctx := context.Background()
	st, clk := open(t)
	at := HourStart(clk.Now().UnixMilli()) + 42*60_000
	for _, x := range []int64{at + 3*60_000, at} {
		if err := st.RecordSent(ctx, "webhook", "a", x); err != nil {
			t.Fatal(err)
		}
	}
	got, err := st.LastSends(ctx, []string{"a"}, 0, at+3600_000)
	if err != nil || got["webhook"] != at+3*60_000 {
		t.Errorf("last: %v %v", got, err)
	}
	// A line of before the column (last_ms 0) says nothing of the minute.
	if _, err := st.Meta.ExecContext(ctx, `UPDATE alert_sent_hour SET last_ms = 0`); err != nil {
		t.Fatal(err)
	}
	if got, err = st.LastSends(ctx, []string{"a"}, 0, at+3600_000); err != nil || len(got) != 0 {
		t.Errorf("before the column: %v %v", got, err)
	}
}
