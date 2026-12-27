# Configuration reference

[Documentation](../../../README.en.md#documentation) · [Reference](README.md) · [简体中文](../../zh-CN/reference/config-options.md)

The table lists all embedded options. To set, verify or remove an override, see [Configure a database](../manage/configuration.md).

## Options and units

| Key | Engine default | Type and range | When to set |
| --- | --- | --- | --- |
| [compression](#compression) | `lz4` | Codec name | Open or live, can persist |
| [max_block_duration_ms](#max_block_duration_ms) | `1000` | Integer, 1–4294967295 ms | Open or live, can persist |
| `compact_block_codec` | `zstd` | L0 → L1 codec | Open |
| `compact_l2_block_codec` | `smallest` | L1 → L2 codec | Open |
| `memtable_size` | `67108864` | Bytes per table, 1 to 2⁶³−1 | Open |
| `memtable_count` | `2` | 2 to 2147483647 tables per Study | Open |
| `flush_interval` | `5m` | Nonnegative duration, 0s disables scheduled flushes | Open |
| `compaction_interval` | `0s` | Nonnegative duration, 0s disables scheduled compaction | Open |

### compression

Choose a lossless policy for flushing memory tables. All three codec keys accept `lz4`, `zstd`, `fast`, `balanced`, `smallest`, `flac` and `wavpack`. Compaction uses separate policies per output level. Compare size, CPU time and read speed on identical input.

### max_block_duration_ms

Cap the time covered by a flushed block. At 256 Hz, aligned continuous blocks of 1, 10 and 60 seconds correspond to 256, 2,560 and 15,360 samples. Early flushes or gaps can reduce this. Longer blocks may reduce index overhead but increase decoding for short reads. This setting does not change application batch sizes, WAL sync frequency or query window length.

Both live options take effect when a flush next samples its policy, including buffered data. Existing files remain intact. Studio starts its creation form at `balanced` and `60000`. Users can change both. Compatible databases without stored settings inherit engine defaults.

### memtable_size / memtable_count

Enter bytes, for example `134217728` for 128 MiB. The count includes the active table and immutable tables waiting for flush. Concurrent studies use separate buffers. Also budget for codecs, indexes and query results. The table lists validation limits. Choose practical values based on available resources.

### flush_interval / compaction_interval

Use Go duration strings such as `500ms`, `30s` and `5m`. With scheduled flushes off, capacity thresholds, explicit flushes and normal shutdown can still produce files. The compaction interval schedules background consolidation. Reopen to change either interval.

[Measure performance](../manage/performance.md) · [Troubleshooting](../manage/troubleshooting.md) · [Validation code](../../../internal/db/embedded.go)
