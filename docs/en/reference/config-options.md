# Configuration reference

[Documentation](../../../README.en.md#documentation) · [Reference](README.md) · [简体中文](../../zh-CN/reference/config-options.md)

The table lists all embedded options. To set, verify or remove an override, see [Configure a database](../manage/configuration.md).

## Options and units

| Key | Engine default | Type and range | When to set |
| --- | --- | --- | --- |
| [compression](#compression) | `lz4` | Codec name | Open or live, can persist |
| [max_block_duration_sec](#max_block_duration_sec) | `60` | 0.001–4294967.295 seconds, millisecond precision | Open or live, can persist |
| `compact_block_codec` | `zstd` | L0 → L1 codec | Open |
| `compact_l2_block_codec` | `smallest` | L1 → L2 codec | Open |
| `memtable_size` | `67108864` | Bytes per table, 1 to 2⁶³−1 | Open |
| `memtable_count` | `2` | 2 to 2147483647 tables per Study | Open |
| `flush_interval` | `5m` | Nonnegative duration, 0s disables scheduled flushes | Open |
| `compaction_interval` | `0s` | Nonnegative duration, 0s disables scheduled compaction | Open |

### compression

Choose a lossless policy for flushing memory tables. All three codec keys accept `lz4`, `zstd`, `fast`, `balanced`, `smallest`, `flac` and `wavpack`. Compaction uses separate policies per output level. Compare size, CPU time and read speed on identical input.

### max_block_duration_sec

Caps the duration of a physical SSTable block. Lossless L0 flushes of INT16 and INT24 channels with `fast`, `balanced` or `smallest` [plan even splits](../internals/write-path.md) using raw bytes and recent encoded sizes. Other codecs keep their existing policies. L1 compaction limits short-read costs and compares actual encoded sizes for signal-only cuts. L2 archives compare whole and split layouts including index overhead. Larger blocks can reduce index overhead but increase decoding work on short reads. This setting leaves application batches, WAL sync and flush intervals unchanged.

Delta+BitPack chooses boundaries within each continuous channel chunk based on delta widths, framing and padding. Stable signals can use the entire chunk as one segment. Other codecs use their own frame structures.

Live block cap changes apply when the next flush or compaction samples its policy. Changing a setting leaves existing files intact. Studio creates databases with `balanced` and a 60-second block cap by default.

### memtable_size / memtable_count

Enter bytes, for example `134217728` for 128 MiB. The count includes the active table and immutable tables waiting for flush. Concurrent studies use separate buffers. Also budget for codecs, indexes and query results. The table lists validation limits. Choose practical values based on available resources.

### flush_interval / compaction_interval

Use Go duration strings such as `500ms`, `30s` and `5m`. With scheduled flushes off, capacity thresholds, explicit flushes and normal shutdown can still produce files. A zero compaction interval disables automatic merges. With a positive interval, startup and flush publication trigger L0 checks. The database worker merges a study with four or more live L0 files, or at least two whose combined size reaches the target file size. Each pass takes up to eight inputs and requeues remaining eligible work. Periodic scans also handle smaller groups and L1 to L2 promotion. Reopen to change either interval.

[Measure performance](../manage/performance.md) · [Troubleshooting](../manage/troubleshooting.md) · [Validation code](../../../internal/db/embedded.go)
