package kafkaclient

import (
	"encoding/binary"
	"testing"
)

func cstr(s string) []byte { return append(binary.BigEndian.AppendUint16(nil, uint16(len(s))), s...) }

func metadataV(v int16, url string, off int64) []byte {
	b := binary.BigEndian.AppendUint16(nil, uint16(v))
	b = append(b, cstr(url)...)
	return binary.BigEndian.AppendUint64(b, uint64(off))
}

// assignmentV builds the assignment of a version: the head, three empty lists, and for the versions from 1 the delay.
func assignmentV(v int16, code int16, leader, url string, off int64, delay int32) []byte {
	b := binary.BigEndian.AppendUint16(nil, uint16(v))
	b = binary.BigEndian.AppendUint16(b, uint16(code))
	b = append(b, cstr(leader)...)
	b = append(b, cstr(url)...)
	b = binary.BigEndian.AppendUint64(b, uint64(off))
	b = binary.BigEndian.AppendUint32(b, 1) // one connector, two tasks
	b = append(b, cstr("c1")...)
	b = binary.BigEndian.AppendUint32(b, 2)
	b = binary.BigEndian.AppendUint32(b, 0)
	b = binary.BigEndian.AppendUint32(b, 1)
	if v >= 1 {
		b = binary.BigEndian.AppendUint32(b, 0) // nothing revoked
		b = binary.BigEndian.AppendUint32(b, uint32(delay))
	}
	return b
}

func TestConnectGroupWorkers(t *testing.T) {
	w := decodeConnectWorker(metadataV(2, "http://w1:8083", 42), assignmentV(2, 0, "connect-w1:8083-uuid", "http://w1:8083", 42, 20000))
	if w.URL != "http://w1:8083" || w.ConfigOffset != 42 || !w.Assigned || w.Leader != "connect-w1:8083-uuid" || w.LeaderURL != "http://w1:8083" || w.AssignError != 0 || !w.DelayRead || w.DelayMs != 20000 {
		t.Errorf("v2: %+v", w)
	}
	if w = decodeConnectWorker(metadataV(0, "http://w2:8083", 7), assignmentV(0, 1, "m", "u", 7, 0)); w.URL != "http://w2:8083" || !w.Assigned || w.AssignError != 1 || w.DelayRead {
		t.Errorf("v0: %+v", w)
	}
	// An unknown version, a cut buffer and no bytes leave the fields empty, and never break.
	for name, c := range map[string]struct{ md, as []byte }{
		"version 9":    {metadataV(9, "u", 1), assignmentV(9, 0, "m", "u", 1, 5)},
		"cut metadata": {metadataV(2, "http://w1:8083", 42)[:6], nil},
		"cut head":     {nil, assignmentV(2, 0, "leader", "url", 1, 5)[:9]},
		"empty":        {nil, nil},
	} {
		got := decodeConnectWorker(c.md, c.as)
		if got == nil || got.URL != "" && name != "cut head" || got.Assigned {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func FuzzConnectGroupWorker(f *testing.F) {
	f.Add(metadataV(2, "u", 1), assignmentV(2, 0, "m", "u", 1, 5))
	f.Fuzz(func(t *testing.T, md, as []byte) { decodeConnectWorker(md, as) })
}
