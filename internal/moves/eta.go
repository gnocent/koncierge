package moves

import (
	"math"
	"slices"
	"time"

	"koncierge/internal/store"
)

// States of an estimate of the end of a job.
const (
	ETAMeasuring    = "measuring"     // fewer than 3 readings, or no stretch of running yet: nothing is said
	ETARunning      = "running"       // an end is estimated from the speed of the last 15 minutes of running
	ETAPaused       = "paused"        // the job is paused: the end is suspended, not recomputed
	ETAStalled      = "stalled"       // nothing was copied in the last 15 minutes of running: the end is unknown
	ETABytesUnknown = "bytes_unknown" // no size was read: the end follows the partitions that are done, which is less precise
	ETAInterrupted  = "interrupted"   // no reading of the sizes for several intervals: no speed, no end, the date of the last reading is said
	ETAPartial      = "partial"       // a receiver is set aside by the collection, its sizes are kept: the speed is not measured, no end
)

const (
	etaWindow  = 15 * time.Minute // the stretch of running that the speed is taken on
	etaSlice   = 5 * time.Minute  // the slices of the last hour that the range is taken on
	etaHistory = time.Hour
	etaFewest  = 3 // readings
	// etaSilent is how many intervals of reading of the sizes may pass without one before the measure is said interrupted.
	etaSilent   = 3
	etaFarthest = 10 * 365 * 24 * time.Hour
)

// ETAInput is what the estimate of the end of a job is made of.
type ETAInput struct {
	Samples []store.MoveSample // by date
	// LeftBytes and LeftParts are what the job has still to copy and to move, now.
	LeftBytes int64
	LeftParts int
	// Paused says that the job is paused now: its last reading may be older than the pause.
	Paused bool
	// BytesKnown says that sizes of replicas were read: without them, only the partitions that are done show in the copied bytes.
	BytesKnown bool
	// SizesEvery is how often the sizes are read (0: not known, a silence is not told); Muted are the receivers of the job that
	// the collection has set aside now, whose sizes are kept from before.
	SizesEvery time.Duration
	Muted      []int32
	// PerBroker is how many moves a broker takes at once (0: PerBroker), which sets the pace of the lots.
	PerBroker int
	Now       time.Time
}

// ETA is the estimate of the end of a job: always an estimate, and said so.
type ETA struct {
	State string `json:"state"`
	// Rate is the speed over the window, bytes per second in all; RatePerReceiver the same for each broker that receives
	// (the throttle is the limit of one broker). Receivers is how many received at the last reading.
	Rate            float64 `json:"rate"`
	RatePerReceiver float64 `json:"rate_per_receiver"`
	Receivers       int     `json:"receivers"`
	// WindowS is the running time that the speed was taken on, in seconds.
	WindowS int64 `json:"window_s"`
	// EndMs is the estimated end (ms), EndLowMs and EndHighMs the range of the speeds of the slices of the last hour; 0 when not said.
	// SizesAt is the date of the last reading the estimate stands on (ms); Muted the receivers set aside, when the state is partial.
	SizesAt int64 `json:"sizes_at,omitempty"`
	// HourLow and HourHigh are the lowest and the highest speed for each receiving broker among the slices of 5 minutes of the last
	// hour (bytes per second), 0 when fewer than two slices say something.
	HourLow   float64 `json:"hour_low,omitempty"`
	HourHigh  float64 `json:"hour_high,omitempty"`
	Muted     []int32 `json:"muted,omitempty"`
	EndMs     int64   `json:"end_ms,omitempty"`
	EndLowMs  int64   `json:"end_low_ms,omitempty"`
	EndHighMs int64   `json:"end_high_ms,omitempty"`
	// AtLeast says that a broker with something left has no known end: EndMs is the soonest the job can end, without a range.
	AtLeast bool `json:"at_least,omitempty"`
}

// upTo makes the end of a job that of its last receiver: one broker that is slower than the others ends after the job as a whole
// would at its overall speed.
func (e *ETA) upTo(receivers []Receiver) {
	for _, r := range receivers {
		switch {
		case r.Moving+r.Pending == 0:
		case r.EndMs == 0:
			e.AtLeast = true
		case r.EndMs > e.EndMs:
			e.EndMs, e.EndHighMs = r.EndMs, max(e.EndHighMs, r.EndMs)
		}
	}
	if e.AtLeast {
		e.EndLowMs, e.EndHighMs = 0, 0
	}
}

// span is a stretch between two readings that both found the job running.
type span struct {
	to        int64 // ms
	seconds   float64
	copied    float64
	receivers float64 // brokers that received at its start
	// cut says that a receiver was set aside at one end of the stretch: its sizes were kept, then caught up in one reading, and the
	// stretch says nothing of the speed (nor does it hold the window together: what is before it is from before the silence).
	cut bool
}

func runningSpans(samples []store.MoveSample) []span {
	var out []span
	for i := 1; i < len(samples); i++ {
		a, b := samples[i-1], samples[i]
		if !a.Running || !b.Running || b.At <= a.At || b.Idle {
			continue
		}
		out = append(out, span{to: b.At, seconds: float64(b.At-a.At) / 1000, copied: float64(max(0, b.Copied-a.Copied)), receivers: float64(a.Receivers), cut: a.Muted > 0 || b.Muted > 0})
	}
	return out
}

// Estimate says when a job will end, at the speed it had in its last 15 minutes of running (the paused stretches are left out,
// Kafka finishing what it was sent then), with the range of the speeds of its 5 minutes of the last hour.
func Estimate(in ETAInput) ETA {
	var out ETA
	if n := len(in.Samples); n > 0 {
		out.Receivers = in.Samples[n-1].Receivers
	}
	spans := runningSpans(in.Samples)
	// The window: the last 15 minutes of running, whole stretches.
	var window []span
	var seconds, copied, receiverSeconds, receiverCopied float64
	for i := len(spans) - 1; i >= 0 && seconds < etaWindow.Seconds(); i-- {
		sp := spans[i]
		if sp.cut {
			break
		}
		window = append(window, sp)
		seconds += sp.seconds
		copied += sp.copied
		if sp.receivers > 0 {
			receiverSeconds += sp.seconds * sp.receivers
			receiverCopied += sp.copied
		}
	}
	out.WindowS = int64(seconds)
	if seconds > 0 {
		out.Rate = copied / seconds
	}
	if receiverSeconds > 0 {
		out.RatePerReceiver = receiverCopied / receiverSeconds
	}
	paused := in.Paused || (len(in.Samples) > 0 && !in.Samples[len(in.Samples)-1].Running)
	if n := len(in.Samples); n > 0 {
		out.SizesAt = in.Samples[n-1].At
	}
	switch {
	case !paused && out.SizesAt > 0 && in.SizesEvery > 0 && in.Now.Sub(time.UnixMilli(out.SizesAt)) > etaSilent*in.SizesEvery:
		// Nothing was read for a while: what is left of the window is old, and an end counted from now would slide with the clock.
		out.State, out.Rate, out.RatePerReceiver = ETAInterrupted, 0, 0
		return out
	case !paused && len(in.Muted) > 0:
		out.State, out.Muted, out.Rate, out.RatePerReceiver = ETAPartial, slices.Clone(in.Muted), 0, 0
		return out
	case len(in.Samples) < etaFewest || len(window) == 0:
		out.State = ETAMeasuring
		if paused {
			out.State = ETAPaused
		}
		return out
	case paused:
		out.State = ETAPaused
		return out
	case !in.BytesKnown:
		out.State = ETABytesUnknown
	case out.Rate <= 0 && seconds >= etaWindow.Seconds():
		out.State = ETAStalled
		return out
	case out.Rate <= 0:
		out.State = ETAMeasuring
		return out
	default:
		out.State = ETARunning
	}
	each := in.PerBroker
	if each <= 0 {
		each = PerBroker
	}
	// The pace of the lots: one lot goes at each step, and a broker takes `each` moves in it. No end is sooner than the lots that
	// the partitions left need, whatever the bytes say.
	lots := func(per int) time.Duration {
		return time.Duration((in.LeftParts+per-1)/per) * Every
	}
	if in.LeftBytes <= 0 {
		// Nothing left to copy: the partitions that are left are empty or cleared, and go at the pace of the lots.
		if in.LeftParts <= 0 {
			out.EndMs, out.EndLowMs, out.EndHighMs = in.Now.UnixMilli(), in.Now.UnixMilli(), in.Now.UnixMilli()
			return out
		}
		out.EndMs = in.Now.Add(lots(each)).UnixMilli()
		out.EndHighMs = out.EndMs
		out.EndLowMs = in.Now.Add(lots(each * max(1, out.Receivers))).UnixMilli()
		return out
	}
	if out.Rate <= 0 {
		return out // bytes unknown, and no partition done in the window: nothing to say
	}
	low, high := out.Rate, out.Rate
	var hourLow, hourHigh float64
	rates, perReceiver := sliceRates(spans, in.Now)
	for _, r := range rates {
		low, high = min(low, r), max(high, r)
	}
	if len(perReceiver) >= 2 {
		hourLow, hourHigh = slices.Min(perReceiver), slices.Max(perReceiver)
		if hourLow < hourHigh {
			out.HourLow, out.HourHigh = hourLow, hourHigh
		}
	}
	at := func(rate float64) int64 {
		d := time.Duration(math.Min(float64(in.LeftBytes)/rate, etaFarthest.Seconds()) * float64(time.Second))
		return in.Now.Add(d).UnixMilli()
	}
	out.EndMs, out.EndLowMs, out.EndHighMs = at(out.Rate), at(high), at(low)
	if in.LeftParts > 0 {
		out.EndMs = max(out.EndMs, in.Now.Add(lots(each)).UnixMilli())
		out.EndHighMs = max(out.EndHighMs, out.EndMs)
		out.EndLowMs = max(out.EndLowMs, in.Now.Add(lots(each*max(1, out.Receivers))).UnixMilli())
	}
	return out
}

// sliceRates gives the speed of each 5 minutes of the last hour in which something was copied while the job ran, in all and for each
// receiving broker. The stretches that say nothing of the speed (a receiver set aside) are left out.
func sliceRates(spans []span, now time.Time) (all, perReceiver []float64) {
	type acc struct{ seconds, copied, receiverSeconds float64 }
	by := map[int64]*acc{}
	for _, sp := range spans {
		age := now.UnixMilli() - sp.to
		if sp.cut || age < 0 || time.Duration(age)*time.Millisecond > etaHistory {
			continue
		}
		k := age / etaSlice.Milliseconds()
		if by[k] == nil {
			by[k] = &acc{}
		}
		by[k].seconds += sp.seconds
		by[k].copied += sp.copied
		by[k].receiverSeconds += sp.seconds * sp.receivers
	}
	for _, a := range by {
		if a.copied > 0 && a.seconds > 0 {
			all = append(all, a.copied/a.seconds)
			if a.receiverSeconds > 0 {
				perReceiver = append(perReceiver, a.copied/a.receiverSeconds)
			}
		}
	}
	return all, perReceiver
}
