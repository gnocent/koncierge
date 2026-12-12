package kafkaclient

import (
	"bytes"
	"encoding/binary"
	"sync"

	"github.com/twmb/franz-go/pkg/kgo"
)

// GainMax is the most bytes of uncompressed batches that are compressed to estimate a gain, for one answer.
const GainMax = 8 << 20

// BatchGain is what the uncompressed batches of an answer would weigh if they were compressed: numbers only. Sample is the
// size of the whole uncompressed batches measured (header included), Lz4 and Zstd what the same batches would weigh once their
// records are compressed with that codec (header kept). Compressed batches are not estimated: they add nothing here.
type BatchGain struct {
	Batches, Sample, Lz4, Zstd int64
}

// Add sums the gain of another answer.
func (g *BatchGain) Add(o BatchGain) {
	g.Batches += o.Batches
	g.Sample += o.Sample
	g.Lz4 += o.Lz4
	g.Zstd += o.Zstd
}

var gainCompressors = sync.OnceValue(func() (c [2]kgo.Compressor) {
	c[0], _ = kgo.DefaultCompressor(kgo.Lz4Compression())
	c[1], _ = kgo.DefaultCompressor(kgo.ZstdCompression())
	return c
})

// GainOf compresses the records of the uncompressed batches of b that are there in whole (the first GainMax bytes at most),
// with lz4 then zstd, and keeps only the sizes: the bytes are dropped as soon as they are measured. A compressed batch, a
// control batch and a cut batch are left out.
func GainOf(b []byte) BatchGain {
	var g BatchGain
	comp := gainCompressors()
	var dst bytes.Buffer
	for len(b) >= batchHeader {
		length := int64(int32(binary.BigEndian.Uint32(b[8:12])))
		if length < batchHeader-12 || b[16] != 2 {
			break
		}
		size := length + 12
		if size > int64(len(b)) {
			break
		}
		attrs := binary.BigEndian.Uint16(b[21:23])
		if attrs&0x20 == 0 && attrs&7 == 0 && size > batchHeader {
			if g.Sample+size > GainMax {
				break
			}
			g.Batches++
			g.Sample += size
			body := b[batchHeader:size]
			for i, c := range comp {
				if c == nil {
					continue
				}
				dst.Reset()
				out, _ := c.Compress(&dst, body)
				if i == 0 {
					g.Lz4 += batchHeader + int64(len(out))
				} else {
					g.Zstd += batchHeader + int64(len(out))
				}
			}
		}
		b = b[size:]
	}
	return g
}
