package kafkaclient

import "testing"

// The CRC32 of "123456789" is the check value of the algorithm (0xCBF43926 = 3421780262), taken modulo the number of partitions.
func TestKeyPartitionCRC32(t *testing.T) {
	if got := KeyPartitionCRC32([]byte("123456789"), 1000); got != 262 {
		t.Errorf("crc32 of the check string modulo 1000: %d, want 262", got)
	}
	if got := KeyPartitionCRC32([]byte("anything"), 1); got != 0 {
		t.Errorf("one partition: %d", got)
	}
	for _, k := range []string{"a", "b", "client-004812"} {
		if p := KeyPartitionCRC32([]byte(k), 12); p < 0 || p >= 12 {
			t.Errorf("%s: %d out of range", k, p)
		}
	}
}
