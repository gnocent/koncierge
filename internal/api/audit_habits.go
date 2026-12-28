package api

import (
	"context"
	"net/http"
	"sync"
	"time"

	"koncierge/internal/store"
)

// The usual hours of the accounts: an hour of the day is usual for an account that wrote something in it on habitMinSeen
// distinct days of the habitDays full days before the period, one hour wider on each side, working days and week-ends apart.
const (
	habitDays    = 90
	habitMinSeen = 3
	habitMinDays = 5  // days of activity of an account below which it is not judged
	habitMinBase = 14 // days of journal below which nobody is judged
	habitMemory  = 3  // periods kept in memory
)

// habit is what one account usually does: the hours of the day of the working days and of the week-ends, and its days of activity.
type habit struct {
	usual [2][24]bool
	days  int
}

// localHour gives the day, the kind of day and the hour of the day of a date for a viewer off ms east of UTC.
func localHour(ts, off int64) (day int64, weekend, hour int) {
	at := time.UnixMilli(ts + off).UTC()
	if wd := at.Weekday(); wd == time.Saturday || wd == time.Sunday {
		weekend = 1
	}
	return (ts + off) / dayMs, weekend, at.Hour()
}

// habitOf draws the habit of one account from the UTC hours (their start, ms) in which it wrote.
func habitOf(hours []int64, off int64) habit {
	return habitAt(hours, func(int64) int64 { return off })
}

// habitAt is habitOf for a viewer whose offset depends on the date.
func habitAt(hours []int64, off func(int64) int64) habit {
	var seen [2][24]map[int64]bool
	days := map[int64]bool{}
	for _, at := range hours {
		// With an offset that is not a whole number of hours, an hour of UTC lies on two hours of the viewer.
		// The day counts once, whichever of them it starts in.
		first, _, _ := localHour(at, off(at))
		days[first] = true
		for _, ts := range [2]int64{at, at + hourMs - 1} {
			day, weekend, hour := localHour(ts, off(ts))
			if seen[weekend][hour] == nil {
				seen[weekend][hour] = map[int64]bool{}
			}
			seen[weekend][hour][day] = true
		}
	}
	h := habit{days: len(days)}
	for weekend := range seen {
		for hour, on := range seen[weekend] {
			if len(on) >= habitMinSeen {
				for d := -1; d <= 1; d++ {
					h.usual[weekend][(hour+d+24)%24] = true
				}
			}
		}
	}
	return h
}

// habitMemo keeps what AuditHours gave: the past does not change, and one reading is made at a time. Once RunHabits prepares
// the hours in the background, no answer waits for them.
type habitMemo struct {
	sync.Mutex
	background bool
	ready      keptHours   // what RunHabits read
	kept       []keptHours // the periods that it does not cover
	reading    bool
}

// keptHours are the hours read over [from, to) (ms, UTC).
type keptHours struct {
	from, to int64
	hours    []store.AuditHour
}

const (
	habitReach = 30               // days back from today that RunHabits prepares periods for
	habitAlone = 10 * time.Minute // bounds a reading that nobody waits for
)

// before gives the hours of the habitDays days before day; false while they are being read in the background.
func (m *habitMemo) before(ctx context.Context, st *store.Store, day int64) ([]store.AuditHour, bool, error) {
	from := day - habitDays*dayMs
	m.Lock()
	defer m.Unlock()
	if m.ready.from <= from && day <= m.ready.to {
		var out []store.AuditHour
		for _, h := range m.ready.hours {
			if h.At >= from && h.At < day {
				out = append(out, h)
			}
		}
		return out, true, nil
	}
	for _, k := range m.kept {
		if k.to == day {
			return k.hours, true, nil
		}
	}
	if !m.background { // nobody prepares them: read now
		hours, err := st.AuditHours(ctx, from, day)
		if err != nil {
			return nil, false, err
		}
		m.keep(keptHours{from, day, hours})
		return hours, true, nil
	}
	if !m.reading {
		m.reading = true
		alone, cancel := context.WithTimeout(context.WithoutCancel(ctx), habitAlone)
		go func() {
			defer cancel()
			hours, err := st.AuditHours(alone, from, day)
			m.Lock()
			defer m.Unlock()
			if m.reading = false; err == nil {
				m.keep(keptHours{from, day, hours})
			}
		}()
	}
	return nil, false, nil
}

func (m *habitMemo) keep(k keptHours) {
	if m.kept = append(m.kept, k); len(m.kept) > habitMemory {
		m.kept = m.kept[1:]
	}
}

// RunHabits prepares the usual hours at once, then on every hour (so that a new day is ready just after midnight), until ctx
// ends. From its call on, an answer that lacks them says so instead of waiting.
func (s *Server) RunHabits(ctx context.Context) {
	m := &s.habits
	m.Lock()
	m.background = true
	m.Unlock()
	for {
		now := s.clock.Now().UnixMilli()
		today := now / dayMs * dayMs
		from := today - (habitDays+habitReach)*dayMs
		hours, err := s.store.AuditHours(ctx, from, today)
		if err == nil {
			m.Lock()
			m.ready, m.kept = keptHours{from, today, hours}, nil
			m.Unlock()
		} else if ctx.Err() == nil {
			s.log.Error("usual hours of the audit", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Duration(hourMs-now%hourMs)*time.Millisecond + time.Second):
		}
	}
}

// Habits judges the entries of a period for one reader.
type Habits struct {
	rd       AuditReader
	off      int64
	loc      *time.Location // the named zone of the viewer; nil: off holds for every date
	known    int            // days of journal that the reader may read before the period
	accounts map[string][]int64
	judged   map[string]habit
	// computing: the hours are not read yet, nobody is judged for now.
	computing bool
}

// Computing says that the usual hours are still being prepared: nothing can be told of them yet.
func (h *Habits) Computing() bool { return h.computing }

// Habits gives the habits of the accounts before the period that starts at from, for a viewer off ms east of UTC, drawn from
// the hours that the reader may see and nothing else.
func (s *Server) Habits(ctx context.Context, rd AuditReader, from, off int64) (*Habits, error) {
	h := &Habits{rd: rd, off: off, accounts: map[string][]int64{}, judged: map[string]habit{}}
	// One platform access: nobody is judged.
	if rd.scope.Platform != "" {
		return h, nil
	}
	day := min(from, s.clock.Now().UnixMilli()) / dayMs * dayMs // a day to come would keep hours still being written
	// The age is that of the whole scope of the reader, like the hours: a cluster filtered does not make the journal young.
	all := rd.Query(store.AuditQuery{})
	all.Scope.Prefix = ""
	oldest, ok, err := s.store.AuditOldest(ctx, all)
	if err != nil || !ok {
		return h, err
	}
	if h.known = int(max(0, min(habitDays, (day-oldest)/dayMs))); h.known < habitMinBase {
		return h, nil
	}
	hours, ready, err := s.habits.before(ctx, s.store, day)
	if err != nil {
		return nil, err
	}
	h.computing = !ready
	for _, x := range hours {
		if rd.Sees(x.Cluster) {
			h.accounts[x.Actor] = append(h.accounts[x.Actor], x.At)
		}
	}
	return h, nil
}

// judges says whether the habits of an account may be told to this reader.
func (h *Habits) judges(actor string) bool {
	switch {
	case h.computing || h.known < habitMinBase || actor == "" || store.IsTechnicalActor(actor):
		return false
	// "My actions" name who refused a request: the habits of another person are not the reader's to know.
	case h.rd.mine && actor != h.rd.me.Name:
		return false
	}
	return true
}

func (h *Habits) habitFor(actor string) habit {
	it, ok := h.judged[actor]
	if !ok {
		it = habitAt(h.accounts[actor], h.offset)
		h.judged[actor] = it
	}
	return it
}

// In takes the zone of the viewer by its name in the IANA base, so that each date has its own offset; "" keeps the offset
// given.
func (h *Habits) In(zone string) error {
	if zone == "" {
		return nil
	}
	loc, err := time.LoadLocation(zone)
	if err != nil || zone == "Local" {
		return BadRequest("zone is not a name of the IANA base of zones")
	}
	h.loc = loc
	return nil
}

// offset is what the viewer is east of UTC at a date, in ms.
func (h *Habits) offset(ts int64) int64 {
	if h.loc == nil {
		return h.off
	}
	_, seconds := time.UnixMilli(ts).In(h.loc).Zone()
	return int64(seconds) * 1000
}

// Known gives the days of journal that the reader may read before the period, 90 at most.
func (h *Habits) Known() int { return h.known }

// Never says that an account had written nothing before the period; false when it is not judged.
func (h *Habits) Never(actor string) bool { return h.judges(actor) && h.habitFor(actor).days == 0 }

// Usual gives what an account usually does over [from, to): its usual hours as spans (nil: no habit known), whether it had
// never been served, and its days of activity (nil: not judged).
func (h *Habits) Usual(actor string, from, to int64) (usual [][2]int64, never bool, days *int) {
	if !h.judges(actor) {
		return nil, false, nil
	}
	it := h.habitFor(actor)
	if it.days < habitMinDays {
		return nil, it.days == 0, &it.days
	}
	for at := (from+h.offset(from))/hourMs*hourMs - h.offset(from); at < to; at += hourMs {
		if _, weekend, hour := localHour(at, h.offset(at)); !it.usual[weekend][hour] {
			continue
		}
		a, b := max(at, from), min(at+hourMs, to)
		if k := len(usual) - 1; k >= 0 && usual[k][1] == a {
			usual[k][1] = b
		} else {
			usual = append(usual, [2]int64{a, b})
		}
	}
	return usual, false, &it.days
}

// Off says whether an entry lies outside the usual hours of its account; nil when the account is not judged.
func (h *Habits) Off(e store.AuditEntry) *bool {
	if !h.judges(e.Actor) {
		return nil
	}
	// A refusal and a login that did not go through are not judged: their actor may be a name that was typed.
	if nature, _ := store.ClassifyAudit(e.Action, e.Details); nature == store.NatureDenied || e.Action == "login.ldap_unavailable" {
		return nil
	}
	it := h.habitFor(e.Actor)
	// Days of activity with no hour often enough say no habit: only an account never served has none to be in.
	if it.days > 0 && (it.days < habitMinDays || it.usual == [2][24]bool{}) {
		return nil
	}
	_, weekend, hour := localHour(e.Ts, h.offset(e.Ts))
	off := !it.usual[weekend][hour] // an account never served has no usual hour
	return &off
}

// markUnusual sets off on the entries of a list that asks for it with habits=1 and gives the start of its period; tz= is the
// offset of the viewer in minutes, east of UTC, and zone= its name. false when the request has been refused.
func (s *Server) markUnusual(w http.ResponseWriter, r *http.Request, rd AuditReader, from int64, items []AuditItem) bool {
	if !BoolParam(r, "habits", false) || from <= 0 {
		return true
	}
	tz, err := IntParam(r, "tz", 0, -14*60, 14*60)
	if err != nil {
		s.Fail(w, r, err)
		return false
	}
	habits, err := s.Habits(r.Context(), rd, from, int64(tz)*60_000)
	if err == nil {
		err = habits.In(r.URL.Query().Get("zone"))
	}
	if err != nil {
		s.Fail(w, r, err)
		return false
	}
	for i := range items {
		if habits.Computing() && items[i].ID > 0 {
			items[i].Habits = "computing"
		}
		items[i].Off = habits.Off(items[i].AuditEntry)
	}
	return true
}
