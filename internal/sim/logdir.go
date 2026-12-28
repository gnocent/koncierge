package sim

import (
	"fmt"
	"hash/fnv"
	"slices"
	"time"

	"koncierge/internal/source"
)

// secondLogDir is the second log directory of the brokers of a spec that asks for it (Spec.SecondLogDir). The disk of
// a broker is shared between its two directories, and each replica sits in one of them, always the same, by its topic
// and partition: SetLogDirOffline then takes a share of the replicas of a broker out of service, the broker staying up.
const secondLogDir = "/var/lib/kafka/data2"

// logDirs is log.dirs of the broker.
func (b *broker) logDirs() string {
	if b.dir2 == "" {
		return b.dir
	}
	return b.dir + "," + b.dir2
}

// dirAt is the path of the directory 0 or 1 of the broker.
func (b *broker) dirAt(i int) string {
	if i == 1 {
		return b.dir2
	}
	return b.dir
}

// dirOf is the directory (0 or 1) of the replicas of a partition, on whichever broker they are.
func dirOf(topic string, partition int32) int {
	h := fnv.New32a()
	h.Write([]byte(topic))
	return int((h.Sum32() + uint32(partition)) % 2)
}

// dirOff says whether the replicas of directory dir on broker b are out of service. Called with mu held.
func (c *Cluster) dirOff(b int32, dir int) bool {
	return dir == 1 && c.byID[b].dir2Off
}

// replicaOff says whether the replica of p on broker r sits in a directory that has failed.
func (c *Cluster) replicaOff(tp *topic, p *partition, r int32) bool {
	return c.byID[r].dir2Off && dirOf(tp.name, p.id) == 1
}

// SetLogDirOffline has the broker lose its second log directory, as Kafka does when a disk fails (the broker stays up
// and says KAFKA_STORAGE_ERROR on that directory): its replicas there leave the ISR and are no longer read, a
// partition that lost its leader takes the next replica of its ISR or goes offline.
func (c *Cluster) SetLogDirOffline(id int32) error { return c.setLogDir(id, true) }

// SetLogDirOnline brings the second log directory of the broker back: its replicas copy what they missed and rejoin
// the ISR, as a broker coming back does.
func (c *Cluster) SetLogDirOnline(id int32) error { return c.setLogDir(id, false) }

func (c *Cluster) setLogDir(id int32, off bool) error {
	c.sync()
	c.mu.Lock()
	defer c.mu.Unlock()
	defer c.rethrottle()
	b := c.byID[id]
	switch {
	case b == nil:
		return fmt.Errorf("sim: unknown broker %d", id)
	case b.dir2 == "":
		return fmt.Errorf("sim: broker %d has a single log directory (Spec.SecondLogDir)", id)
	case b.dir2Off == off:
		return nil
	}
	now := c.now()
	b.dir2Off = off
	if off {
		b.dir2Since = now
	}
	for _, tp := range c.topics {
		for i := range tp.parts {
			p := &tp.parts[i]
			if !slices.Contains(p.replicas, id) || dirOf(tp.name, p.id) != 1 {
				continue
			}
			if off {
				dirLost(p, id, now)
			} else {
				c.dirBack(tp, p, id, now)
			}
		}
	}
	return nil
}

// dirLost is down for one replica: it leaves the ISR, its copy in progress pauses, and the partition elects again.
func dirLost(p *partition, id int32, now time.Time) {
	var last []int32
	if len(p.isr) > 0 && !slices.ContainsFunc(p.isr, func(b int32) bool { return b != id }) {
		last = slices.Clone(p.isr)
	}
	p.isr = slices.DeleteFunc(p.isr, func(b int32) bool { return b == id })
	for k := range p.catch {
		if p.catch[k].broker == id {
			p.catch[k].pause(now)
		}
	}
	if p.leader == id {
		p.electAfterShrink(last, now)
		p.epoch++
	}
}

// dirBack is up for one replica: a partition without a leader is led at once by the replica if it was in its last
// ISR, and the replica copies what it missed.
func (c *Cluster) dirBack(tp *topic, p *partition, id int32, now time.Time) {
	b := c.byID[id]
	elected := false
	if p.leader < 0 && (len(p.lastISR) == 0 || slices.Contains(p.lastISR, id)) {
		p.catch = slices.DeleteFunc(p.catch, func(cu catchup) bool { return cu.broker == id })
		p.joinISR(id)
		p.leader, p.lastISR, elected = id, nil, true
		p.epoch++
	}
	if p.leader < 0 || !b.up || slices.Contains(p.isr, id) {
		return
	}
	var missed int64
	if !elected && !b.dir2Since.IsZero() {
		missed = int64(p.rate*now.Sub(b.dir2Since).Seconds()) * tp.msgBytes
	}
	c.startCatchup(tp, p, id, now, missed, false)
}

// logDirsOf gives the log directories of the broker as a reading says them; used is the bytes of the replicas read in
// each of them.
func logDirsOf(b *broker, full bool, used [2]int64) []source.LogDir {
	dirs := []string{b.dir}
	total := b.total
	if b.dir2 != "" {
		dirs, total = append(dirs, b.dir2), b.total/2
	}
	out := make([]source.LogDir, len(dirs))
	for i, dir := range dirs {
		dt := total
		if i == 1 && b.smallDir2 && !b.sharedDisk { // two disks, not of one size: only a shared disk is said to be one
			dt = total * 9 / 10
		}
		d := source.LogDir{Broker: b.id, Dir: dir, Total: dt, Usable: max(0, dt-used[i])}
		if b.sharedDisk && len(dirs) == 2 { // one disk: its total, and what both directories hold taken from it
			d.Total, d.Usable = b.total, max(0, b.total-used[0]-used[1])
			total = b.total
		}
		if full { // as the file system of the node_exporter
			d.Usable = d.Total - int64(fullShare*float64(d.Total))
			if b.sharedDisk && len(dirs) == 2 {
				d.Usable = total - int64(fullShare*float64(total))
			}
		}
		switch {
		case !b.up:
			d.Total, d.Usable, d.Err = -1, -1, "broker is not available"
		case i == 1 && b.dir2Off:
			d.Total, d.Usable, d.Offline = -1, -1, true
		}
		out[i] = d
	}
	return out
}
