package streams

// The verdicts of a restoration seen from the positions.
const (
	VerdictOpen        = "open"          // not over: some partition has not resumed
	VerdictKept        = "kept"          // retained: counts for the estimate
	VerdictShort       = "short"         // under 2 minutes
	VerdictFullRestart = "full_restart"  // nobody held the partitions before: every instance came back
	VerdictTopology    = "topology"      // within 30 minutes of a change of topology
	VerdictRedeploy    = "redeploy"      // half of the instances changed within 10 minutes
	VerdictNoSureStore = "no_sure_store" // no store of sure attachment received
	VerdictGap         = "gap"           // the collection has a hole in the window
	VerdictSilent      = "silent"        // too few messages during the return to see its end: nothing to measure
)

const (
	// MinRestoreMs: under it, the duration says nothing.
	MinRestoreMs = 2 * minuteMs
	// RedeployWindowMs is the window in which half of the instances changing is a redeployment.
	RedeployWindowMs = 10 * minuteMs
	// SampleHoleMs: two samples of a partition further apart than this, between the start and the resumption, are
	// a hole of the collection.
	SampleHoleMs = 10 * minuteMs
)

// Sample is the position of the group on a partition, and its end, at a capture.
type Sample struct{ At, Commit, End int64 }

// Received is a partition of a sure store that the receiver was given: the bytes of its changelog (the leader's
// size) and the positions of the group on the partition it reads, from the capture of the start on, oldest first.
type Received struct {
	Topic     string
	Partition int32
	// Sub is the sub-topology that reads the topic: with the partition number, the task.
	Sub int
	// Bytes of the task are carried by one of its topics only, the others say 0.
	Bytes int64
	// LostAt is when the receiver lost this partition after the start, 0 if it kept it.
	LostAt  int64
	Samples []Sample
}

// RestoreCase is one receiver of partitions at one start.
type RestoreCase struct {
	Receiver string
	// Start is the first capture where the receiver is assigned (the wait for a session is not in it).
	Start    int64
	Received []Received
	// Changes are the dates of the changes of topology of the application.
	Changes []int64
	// Instances is how many instances there are; HeldBefore how many of them held partitions just before Start;
	// Left and Came how many instances went and how many came within 10 minutes of Start (a replaced pod is one of each).
	Instances, HeldBefore, Left, Came int
	// ReadTo is the date up to which the samples were read.
	ReadTo int64
	// Gap: a capture is missing or incomplete in the window.
	Gap bool
}

// Restore is one line: one receiver, one start.
type Restore struct {
	Receiver   string
	From, To   int64 // To is 0 while open
	Bytes      int64
	Partitions int
	Verdict    string
}

// Rate is the bytes restored per second; ok is false for a restoration that is not retained or has no duration.
func (r Restore) Rate() (bytesPerSec float64, ok bool) {
	if r.Verdict != VerdictKept || r.To <= r.From {
		return 0, false
	}
	return float64(r.Bytes) / (float64(r.To-r.From) / 1000), true
}

// kinds of a topic partition, then of a task, from its samples.
const (
	partPending = iota // not told yet
	partFree           // resumed within 2 minutes without a proven blocking: nothing to restore on it
	partWitness        // a message waited while the position stood still for 2 minutes: its resumption ends the restoration
	partMute           // told nothing: no message was there to read
)

// readPartition classifies a topic partition from its samples (s0 is the first). tr is the resumption (first sample
// where the position went past s0), 0 when unknown. readTo is the date up to which the samples were read.
func readPartition(p Received, start, readTo int64) (kind int, tr int64) {
	horizon := start + SampleHoleMs
	if len(p.Samples) == 0 {
		if readTo < horizon {
			return partPending, 0
		}
		return partMute, 0
	}
	s0 := p.Samples[0]
	tb := -1 // a lag already there at s0 says nothing: the markers of a transactional topic keep End above Commit
	for i := 1; i < len(p.Samples); i++ {
		s := p.Samples[i]
		if tr == 0 && s.Commit > s0.Commit {
			tr = s.At
		}
		if tb < 0 && s.End > s0.End && s.Commit <= s0.Commit {
			tb = i
		}
	}
	if tb >= 0 && p.Samples[tb].At <= horizon {
		j := tb
		for j+1 < len(p.Samples) && p.Samples[j+1].Commit <= s0.Commit {
			j++
		}
		if p.Samples[j].At-p.Samples[tb].At >= MinRestoreMs {
			return partWitness, tr
		}
	}
	if tr > 0 && tr <= start+MinRestoreMs {
		return partFree, tr
	}
	if readTo < horizon {
		return partPending, 0
	}
	return partMute, 0
}

// task is what one partition number of a sub-topology reads: the unit that is restored.
type task struct {
	kind  int
	tr    int64 // the resumption: of the last witness, of the last free topic
	bytes int64
	lost  int64 // when the receiver lost a partition of it, 0 if it kept them
}

// ReadRestore recognises the restoration of a receiver from the samples of the partitions it received. It judges by
// task (sub-topology, partition number): its bytes are those of its sure stores, its topics all those read at that
// number. A topic partition is a witness when a message waited while the position stood still for 2 minutes (from
// within 10 minutes of the start), free when it resumed within 2 minutes without that, pending while the samples have
// not been read to 10 minutes, mute otherwise. A task is a witness if one of its topics is, else free, else pending,
// else mute. The restoration ends when the last witness resumes, and counts the bytes of the witness tasks; a mute
// task that has bytes makes it silent (not retained): in doubt, nothing is retained.
func ReadRestore(c RestoreCase) Restore {
	r := Restore{Receiver: c.Receiver, From: c.Start, Partitions: len(c.Received)}
	switch {
	case c.Gap:
		r.Verdict = VerdictGap
		return r
	case len(c.Received) == 0:
		r.Verdict = VerdictNoSureStore
		return r
	}
	type key struct {
		sub  int
		part int32
	}
	tasks := map[key]*task{}
	var all int64
	for _, p := range c.Received {
		all += p.Bytes
		kind, tr := readPartition(p, c.Start, c.ReadTo)
		t := tasks[key{p.Sub, p.Partition}]
		if t == nil {
			t = &task{kind: partMute}
			tasks[key{p.Sub, p.Partition}] = t
		}
		t.bytes += p.Bytes
		if p.LostAt > 0 && (t.lost == 0 || p.LostAt < t.lost) {
			t.lost = p.LostAt
		}
		switch {
		case kind == partWitness:
			if t.kind != partWitness {
				t.kind, t.tr = partWitness, tr
			} else if t.tr != 0 {
				t.tr = max(t.tr, tr)
				if tr == 0 {
					t.tr = 0
				}
			}
		case kind == partFree && t.kind != partWitness:
			t.kind, t.tr = partFree, max(t.tr, tr)
		case kind == partPending && t.kind != partWitness && t.kind != partFree:
			t.kind = partPending
		}
	}
	var lastWitness, lastFree, witnessBytes int64
	witnesses, frees, mutes, muteBytes := 0, 0, 0, int64(0)
	open, lost := false, false
	for _, t := range tasks {
		switch t.kind {
		case partPending:
			open = true
		case partWitness:
			witnesses++
			witnessBytes += t.bytes
			if t.lost > 0 && (t.tr == 0 || t.lost < t.tr) {
				lost = true
			}
			if t.tr == 0 {
				open = true
			}
			lastWitness = max(lastWitness, t.tr)
		case partFree:
			frees++
			lastFree = max(lastFree, t.tr)
		case partMute:
			mutes++
			muteBytes += t.bytes
		}
	}
	if lost {
		r.Verdict = VerdictRedeploy
		return r
	}
	if open {
		r.Verdict, r.Bytes = VerdictOpen, all
		return r
	}
	end := lastWitness
	if witnesses == 0 {
		// without witness, a mute task can only be told by reading to the end; free ones alone, to their resumption
		end = lastFree
		if mutes > 0 {
			end = c.ReadTo
		}
	}
	for _, p := range c.Received {
		if sampleHole(p.Samples, c.Start, end) {
			r.Verdict = VerdictGap
			return r
		}
	}
	switch {
	case nearChange(c.Start, c.Changes):
		r.Verdict = VerdictTopology
		r.To, r.Bytes = lastWitness, witnessBytes
		return r
	case c.Instances > 0 && c.HeldBefore == 0:
		r.Verdict = VerdictFullRestart
		r.To, r.Bytes = lastWitness, witnessBytes
		return r
	case max(c.Left, c.Came) >= 2 && max(c.Left, c.Came)*2 >= c.Instances:
		r.Verdict = VerdictRedeploy
		r.To, r.Bytes = lastWitness, witnessBytes
		return r
	case witnesses == 0 && muteBytes == 0 && frees > 0:
		r.To, r.Verdict = lastFree, VerdictShort
		return r
	case witnesses == 0 || muteBytes > 0:
		r.Verdict = VerdictSilent
		return r
	}
	r.To, r.Bytes = lastWitness, witnessBytes
	switch {
	case r.To-r.From < MinRestoreMs:
		r.Verdict = VerdictShort
	case r.Bytes == 0:
		r.Verdict = VerdictNoSureStore
	default:
		r.Verdict = VerdictKept
	}
	return r
}

func nearChange(at int64, changes []int64) bool {
	for _, c := range changes {
		if d := at - c; d <= ChangeNearMs && d >= -ChangeNearMs {
			return true
		}
	}
	return false
}

// sampleHole says that a partition has no sample, or that two of its samples between the start and the end of the
// restoration are too far apart: the collection missed something, and the duration cannot be told.
func sampleHole(samples []Sample, from, to int64) bool {
	if len(samples) == 0 {
		return true
	}
	prev := from
	for _, s := range samples {
		if s.At > to {
			break
		}
		if s.At-prev > SampleHoleMs {
			return true
		}
		prev = s.At
	}
	return false
}
