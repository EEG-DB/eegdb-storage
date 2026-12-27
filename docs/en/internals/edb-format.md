# Inside an EDB segment

[Documentation](../../../README.en.md#documentation) · [Internals](README.md) · [简体中文](../../zh-CN/internals/edb-format.md)

Use `storage.OpenEDB(path)` for one immutable segment. Use `Store` for overlapping segments, pending writes and annotations.

## Little-endian layout

Read offsets from the file, independently of Go struct sizes. See [layout definitions](../../../internal/sstable/layout.go).

1. A 64-byte `EEGS` header includes version `0x02`, flags, bounds, counts, durations, offsets and CRC32.
2. A frozen archive can add a 32-byte signal fingerprint.
3. The channel directory defines the sample grids.
4. A block has a 24-byte header, channel bitmap, chunks and a four-byte checksum.
5. Block and per-channel indexes narrow the read.
6. Optional model directory and Bloom filter.
7. A 32-byte footer records region offsets.

## Mixed rates

A one-second block beginning two seconds into a recording spans [512,768) at 256 Hz and [1024,1536) at 512 Hz. Block origins use relative microseconds and lengths use milliseconds. An 18-byte chunk header carries the channel ID, type, algorithm, sample count, byte length, sample offset and CRC16. If the first channel starts at 516, place the decoded data four samples into the window. File index bounds cannot represent a common clock.

MemTable capacity affects flush size. Fixed or adaptive windows group chunks. Codec segments subdivide payloads within blocks. See the [writer](../../../internal/sstable/writer.go) and [reader](../../../internal/sstable/reader.go).
