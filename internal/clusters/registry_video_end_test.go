package clusters

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
)

// The Connect of the video counts J-1 3:00 from the same end of replay as the cases of its sim. Launched at 0:02 in Paris, the alignment of
// the replay (replayBack) puts that end 2 minutes and 30 s before the real now: on the day before it, and the real now would shift the
// failure of the connector by a day against its group.
func TestTheEndOfAVideoReplayIsTheSimsOwnForItsConnect(t *testing.T) {
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Skip("no zone data")
	}
	now := time.Date(2026, 11, 11, 0, 2, 0, 0, paris)
	cfg, err := config.Parse([]byte("clusters:\n  - {id: v, sim: video-analytics, sim_replay: 360h, sim_speed: 3000, connect: [{name: main, sim: true}]}\n"))
	if err != nil {
		t.Fatal(err)
	}
	reg := New(cfg.Clusters)
	reg.clk = clock.NewManual(now)
	reg.HoldReplays()
	if err := reg.Open(context.Background(), t.TempDir(), nil, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	c, _ := reg.Get("v")
	end, ok := simOf(c.src)
	if !ok {
		t.Fatalf("source %T", c.src)
	}
	want, _ := end.VideoEnd()
	if got := replayEnd(c.src, now); !got.Equal(want) {
		t.Errorf("the end given to the Connect is %s, the sim's is %s", got, want)
	}
	if want.After(now) || now.Sub(want) > 5*time.Minute || want.In(paris).Day() != 10 {
		t.Fatalf("the end of the replay %s is not within 5 minutes before %s on the day before", want.In(paris), now)
	}
	if len(c.connects) != 1 || c.connects[0].jnl == nil || !c.connects[0].jnl.Replaying() {
		t.Error("the journal of the Connect does not know that its replay is not over")
	}
}
