package kafkaclient

import (
	"hash/crc32"

	"github.com/twmb/franz-go/pkg/kgo"
)

// KeyPartition is the partition that the client of Koncierge writes a record with this key to, on a
// topic of that many partitions: the murmur2 hash of the Java producer, which franz-go's default
// partitioner applies to a record with a key. It is the franz-go code itself that answers, so
// that the preview of a message to produce and its writing cannot disagree. A record without a key has
// no such partition (the client picks one as it goes): the caller does not ask.
func KeyPartition(key []byte, partitions int) int {
	return kgo.StickyKeyPartitioner(nil).ForTopic("").Partition(&kgo.Record{Key: key}, partitions)
}

// KeyPartitionCRC32 is the partition that librdkafka (the client of Python, of the Go and .NET clients of Confluent, of node-rdkafka...)
// writes a record with this key to by its default partitioner, consistent_random: the CRC32 of the key (IEEE, as zlib has it) modulo the
// number of partitions. It is written from memory of that partitioner, not read in its code nor checked against a broker: the screen says it is
// to be verified. A record without a key has none (librdkafka picks a partition at random): the caller does not ask.
func KeyPartitionCRC32(key []byte, partitions int) int {
	return int(crc32.ChecksumIEEE(key) % uint32(partitions))
}
