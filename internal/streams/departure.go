package streams

// Share is how many partitions of the topics read and of repartition an instance holds or received.
type Share struct{ Read, Rep int }

// Departure says what the assignment of before a departure tells of the one after: for each instance still there
// (by Key), the partitions it holds now that it did not hold before; for each one gone, what it carried.
type Departure struct {
	Received map[string]Share
	Carried  []Left
}

// Left is an instance gone: who it was, on which machine (empty when not known) and what it carried.
type Left struct {
	ID, Host string
	Share    Share
}

// Key is the identity of an instance across two readings.
func Key(i Instance) string { return i.ID + "\x00" + i.Host }

func shareOf(a map[string][]int32, skip map[string][]int32) Share {
	var s Share
	for topic, ps := range a {
		had := map[int32]bool{}
		for _, p := range skip[topic] {
			had[p] = true
		}
		for _, p := range ps {
			if had[p] {
				continue
			}
			if IsRepartition(topic) {
				s.Rep++
			} else {
				s.Read++
			}
		}
	}
	return s
}

// DepartureOf compares the instances of before the departure with those of after. Received counts the partitions an
// instance holds in after and did not hold before; an instance that was not there before received all it holds.
// Carried names those of before that after does not have.
func DepartureOf(before, now []Instance) Departure {
	d := Departure{Received: map[string]Share{}}
	was := map[string]Instance{}
	for _, b := range before {
		was[Key(b)] = b
	}
	for _, n := range now {
		var prev map[string][]int32
		if b, ok := was[Key(n)]; ok {
			prev = b.Assigned()
			delete(was, Key(n))
		}
		d.Received[Key(n)] = shareOf(n.Assigned(), prev)
	}
	for _, b := range before {
		if _, gone := was[Key(b)]; gone {
			d.Carried = append(d.Carried, Left{ID: b.ID, Host: b.Host, Share: shareOf(b.Assigned(), nil)})
		}
	}
	return d
}
