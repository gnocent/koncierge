package clusters

import (
	"bytes"
	"slices"
	"sort"
)

// The count of the keys of a sample: pure, it reads nothing. The raw keys are kept in a table while they are counted (maxKeyTable bytes
// at most, freed after), the first keysShown are decoded and masked later by the caller. A value is never kept.
const (
	maxKeyTable = 64 << 20 // bytes of keys in the table, with a cost for each distinct key
	keyCost     = 48       // what a distinct key costs besides its bytes
	keysShown   = 10
)

// keyPart is what was read of a partition, and what it held in the window of the sample.
type keyPart struct {
	window   int64 // offsets of the partition in the window: its weight in the sample
	read     int   // messages read, with a key or without
	nullKeys int
	cut      bool // the reading stopped before the end of the window (a budget): counted for what was read, its share said less sure
	unread   bool // the partition was not read at all: left out of the total, said
	counts   map[string]int
}

type keyCount struct {
	parts map[int32]*keyPart
	table int // bytes held by the table
	// fold, when not nil, replaces each key that is not null before it is counted (a key that is hidden is only said to be there).
	fold func([]byte) []byte
}

func newKeyCount() *keyCount { return &keyCount{parts: map[int32]*keyPart{}} }

func (k *keyCount) part(p int32) *keyPart {
	if k.parts[p] == nil {
		k.parts[p] = &keyPart{counts: map[string]int{}}
	}
	return k.parts[p]
}

// Window says how many offsets the partition holds in the window of the sample.
func (k *keyCount) Window(p int32, offsets int64) { k.part(p).window = offsets }

// Unread marks a partition that no reading reached; Cut one that a budget stopped.
func (k *keyCount) Unread(p int32) { k.part(p).unread = true }
func (k *keyCount) Cut(p int32)    { k.part(p).cut = true }

// Add counts a message (a nil key is a message without key). It says false, and counts nothing, when the table is full: the caller cuts
// the partition.
func (k *keyCount) Add(p int32, key []byte) bool {
	kp := k.part(p)
	if key != nil && k.fold != nil {
		key = k.fold(key)
	}
	if key == nil {
		kp.read++
		kp.nullKeys++
		return true
	}
	if _, ok := kp.counts[string(key)]; !ok {
		if k.table+len(key)+keyCost > maxKeyTable {
			return false
		}
		k.table += len(key) + keyCost
	}
	kp.counts[string(key)]++
	kp.read++
	return true
}

// keyAt is the share of a key in one partition.
type keyAt struct {
	Partition int32
	Count     int
	Share     float64 // of what was read in that partition
}

type keyShare struct {
	Key        []byte // raw, whole: the caller cuts, decodes and masks it
	Size       int
	Messages   int
	Share      float64 // of the sample: the sum over the partitions of the part in what was read times the part of the offsets of the window
	Partitions []keyAt
	OnlyOn     *int32 // seen on one partition only, among several that count
}

// keysResult is the sample told: the first keys, the rest in one block, and what could not be counted.
type keysResult struct {
	Keys      []keyShare
	RestShare float64
	RestKeys  int // distinct keys behind RestShare
	Distinct  int
	Messages  int // read, in the partitions that count
	NullKeys  int
	Counted   []int32 // partitions in the total
	Cut       []int32 // partitions in the total whose reading stopped early
	Unread    []int32 // partitions outside it
}

// Result weighs the partitions that count (not unread, with something read and a window) by their offsets in the window. A cut partition
// counts for what was read, and is said (Cut).
func (k *keyCount) Result(top int) keysResult {
	var res keysResult
	var total int64
	for p, kp := range k.parts {
		if kp.cut && !kp.unread {
			res.Cut = append(res.Cut, p)
		}
		switch {
		case kp.unread:
			res.Unread = append(res.Unread, p)
		case kp.read > 0 && kp.window > 0:
			res.Counted = append(res.Counted, p)
			total += kp.window
			res.Messages += kp.read
			res.NullKeys += kp.nullKeys
		}
	}
	for _, s := range []*[]int32{&res.Unread, &res.Cut, &res.Counted} {
		slices.Sort(*s)
	}
	all := map[string]*keyShare{}
	for _, p := range res.Counted {
		kp := k.parts[p]
		w := float64(kp.window) / float64(total)
		for key, n := range kp.counts {
			s := all[key]
			if s == nil {
				s = &keyShare{Key: []byte(key), Size: len(key)}
				all[key] = s
			}
			part := float64(n) / float64(kp.read)
			s.Share += part * w
			s.Messages += n
			s.Partitions = append(s.Partitions, keyAt{Partition: p, Count: n, Share: part})
		}
	}
	list := make([]*keyShare, 0, len(all))
	for _, s := range all {
		if len(s.Partitions) == 1 && len(res.Counted) > 1 {
			p := s.Partitions[0].Partition
			s.OnlyOn = &p
		}
		list = append(list, s)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Share != list[j].Share {
			return list[i].Share > list[j].Share
		}
		return bytes.Compare(list[i].Key, list[j].Key) < 0
	})
	res.Distinct = len(list)
	for i, s := range list {
		if i < top {
			res.Keys = append(res.Keys, *s)
		} else {
			res.RestShare += s.Share
			res.RestKeys++
		}
	}
	return res
}
