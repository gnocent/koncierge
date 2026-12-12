package diag

import "testing"

const (
	hourMs = int64(3_600_000)
	dayMs  = 24 * hourMs
)

func TestClientsPrimed(t *testing.T) {
	for _, c := range []struct {
		name        string
		follow, now int64
		want        bool
	}{
		{"no follow row: a first start, a group empty at the start", 0, 100 * dayMs, false},
		{"23 h 59", 1000, 1000 + dayMs - 1, false},
		{"24 h", 1000, 1000 + dayMs, true},
	} {
		if got := ClientsPrimed(c.follow, c.now); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

func TestClientIsNew(t *testing.T) {
	if !ClientIsNew(false, true) || ClientIsNew(true, true) || ClientIsNew(false, false) {
		t.Error("new is: unknown and primed")
	}
}

func TestClientsGone(t *testing.T) {
	min := 12 * hourMs
	base := ClientTrack{FirstMs: 0 + 1, LastMs: 1 + 7*dayMs, JudgedMs: 1 + 7*dayMs, Days: 5, GapMaxMs: 0}
	now := func(absent int64) int64 { return base.JudgedMs + absent }
	// Seuils exacts.
	if ClientGone(base, now(min), min, false) {
		t.Error("absent exactly the minimum: not gone")
	}
	if !ClientGone(base, now(min+1), min, false) {
		t.Error("absent over the minimum: gone")
	}
	short := base
	short.LastMs = 7*dayMs - 1 + 1
	if ClientGone(short, now(dayMs), min, false) {
		t.Error("6 days 23 h 59: not gone")
	}
	four := base
	four.Days = 4
	if ClientGone(four, now(dayMs), min, false) {
		t.Error("4 days seen: not gone")
	}
	// Lot quotidien : plus longue absence 24 h, il faut plus de 48 h.
	daily := base
	daily.GapMaxMs = dayMs
	if ClientGone(daily, now(2*dayMs), min, false) || !ClientGone(daily, now(2*dayMs+1), min, false) {
		t.Error("daily batch: gone after more than 48 h")
	}
	// Lot mensuel : 30 jours d'absence passée, plus de 60 jours.
	monthly := base
	monthly.GapMaxMs = 30 * dayMs
	if ClientGone(monthly, now(59*dayMs), min, false) || !ClientGone(monthly, now(60*dayMs+1), min, false) {
		t.Error("monthly batch: gone after more than 60 days")
	}
	// Dit une fois ; fenêtre d'un démarrage : aucun disparu.
	said := base
	said.GoneMs = 5
	if ClientGone(said, now(10*dayMs), min, false) {
		t.Error("said once")
	}
	if ClientGone(base, now(10*dayMs), min, true) {
		t.Error("in the window after a start: nobody is gone")
	}
	// Dans la même fenêtre un nouveau est dit.
	if !ClientIsNew(false, true) {
		t.Error("a new one is said in the window")
	}
}
