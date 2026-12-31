# LSM write path

[Documentation](../../../README.en.md#documentation) · [Internals](README.md) · [简体中文](../../zh-CN/internals/write-path.md)

At 256 Hz, 256 samples beginning at index 1024 cover seconds 4 to 5. The Store can return them before a file exists.

```mermaid
flowchart LR
  A[WriteContinuousBatch] --> W[WAL]
  W --> M[Active MemTable]
  M --> I[Immutable MemTable]
  I --> F[EDB writer]
  F --> L[L0]
  L --> C[L1 / L2]
  L --> P[Published references]
  C --> P
  P --> Q[Query]
  M --> Q
  I --> Q
```

## Accept writes

[Validation](../../../internal/db/signal_write.go) checks context, channel and batch. Writes invalidate transfer tokens. Signal revision advances before the MemTable accepts a nonempty run, so it cannot count successful samples. The manager orders writes per study, appends and syncs the WAL, then inserts samples and tracks the generation’s maximum sequence. A later write at [1100,1102) replaces two values within the original range. Events and labels commit separately.

## Publish a segment

Capacity pressure, scheduled flushes, explicit flushes and shutdown can rotate generations. Writes continue until buffers fill. The writer indexes chunks, then [the callback](../../../internal/db/recovery.go) publishes L0 references and advances the checkpoint. Release follows publication. Check the error from `Flush`. The call waits for captured generations and leaves ingest status unchanged.

### How L0 chooses block lengths

During lossless `fast`, `balanced` and `smallest` flushes, the [planner](../../../internal/sstable/flush_plan.go) counts actual INT16 and INT24 samples in each group, including mixed widths. It starts with one block per 2 MiB of raw data, rounded up. If recent output ratios predict more than 768 KiB for the window, it also calculates a count targeting 512 KiB per block and takes the larger count. It splits evenly in time, limiting extra cuts to keep parts at least one second long where possible. Byte targets are internal estimates. The configured `max_block_duration_sec` always applies.

Only a successful full window updates the ratio. The first observation divides physical block bytes by raw signal bytes. Later updates retain 75% of the previous ratio. A new file, a changed channel group or clock, or a discontinuity breaks reuse. Aligned tails may consume history. Neither tails nor sparse groups train it. Codec handles local transients. Other codecs keep their existing paths. See the [design and measurements](block-planning-proposal.md).

## Compact and reclaim

Compaction serializes per study, merging L0 into L1 or L1 into L2. It replaces references atomically and retires old files after readers finish. Cold segments can be retrieved on demand. `ArchiveStudy` returns true only after publishing a smaller lossless L2 replacement for a single eligible L0 or L1 file. Pending writes remain buffered. [Frozen copies](../research/datasets.md) have separate retention rules.

## Restart

Replay valid writes after the checkpoint using known study and channel definitions. Metadata decides which completed files are visible. If a checkpoint update was interrupted, published sequence numbers bound replay. Preserve the directory and follow [recovery checks](../manage/backup-restore.md) on failure.
