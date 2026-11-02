# Storage concurrency semantics

This document describes the behavior provided by the current embedded storage
API. It is deliberately explicit about operations that do not provide a
transactional snapshot.

## Write ordering and visibility

- Concurrent writes are coordinated per Study by its MemTable manager. Their
  effective order is the order in which the manager accepts them and assigns
  WAL write sequences.
- When multiple accepted writes target the same channel and sample index, the
  write with the later logical generation wins. Reads merge SSTables from older
  to newer generations, then overlay MemTable generations in order.
- A query started after a write has returned observes that write, unless a
  later write to the same index has already replaced it.
- A query that overlaps a write may observe the value before or after that
  write. A batch is ordered as one MemTable operation, but writes to different
  channels are not a cross-channel transaction.

## Flush, compaction, and reads

- Flush rotates the active MemTable generation and waits for the generations
  captured by that flush to be written and published. Writes accepted after
  rotation belong to a later generation and need not be included in that
  flush.
- Publication of a flushed SSTable happens before its MemTable generation is
  removed. Queries snapshot memory before reading the SSTable manifest so a
  flush does not create a visibility gap.
- Compactions for one Study are serialized with each other and with export.
  Writes may continue during compaction. The compaction result atomically
  replaces its source references in metadata; retired files are left for
  delayed garbage collection. Signal reads hold a shared SSTable read gate, so
  GC waits for active file reads before physically removing retired files.
- Queries return the latest-write-wins merge for the memory and SSTable
  generations they observe. They do not hold a database-wide or multi-channel
  snapshot while reading.
- `QueryStudySignalSnapshot` is the explicit multi-channel snapshot API. It
  acquires the database-wide exclusive operation lock for the full requested
  interval, preserving sparse spans and channel data types. Writes,
  compaction, deletion, import, and GC wait until it completes.

## Export, deletion, and lifecycle

- EDF/BDF export serializes with compaction for the same Study, acquires the
  database-wide exclusive operation lock, and flushes before reading SSTables.
  No operation-lock-coordinated mutations, including writes to any Study, can
  run during export. This gives export a stable storage view, at the cost of
  pausing unrelated writes.
- Study deletion excludes writes and compaction while it flushes and logically
  deletes the Study. It also takes the exclusive SSTable read gate, so signal
  file reads already in progress finish before deletion proceeds. A query that
  reaches the database during deletion may return a missing-Study error.
- Closing the database waits for operations using the operation lock and for
  in-flight signal reads before closing files and metadata storage.
- Individual metadata operations use SQLite transaction boundaries. There is
  no transaction spanning signal writes, events, quality annotations, or
  updates to multiple Studies.

## Caller guidance

Use one writer order per Study when deterministic overwrite order matters.
EDF/BDF export provides a stable signal and metadata view by pausing
operation-lock-coordinated mutations, including writes to unrelated Studies.
Use `QueryStudySignalSnapshot` when a coherent multi-channel interval is
required. It pauses operation-lock-coordinated mutations for every Study; for
lower latency, separate query calls remain individually consistent only.

The SSTable read gate protects active signal queries, integrity scans, and
exports from physical GC. It is database-wide, so a long read delays GC for
every Study. Query results across multiple channels or separate calls are not
one shared snapshot.

When an operation needs both coordination locks, acquire the database
operation lock before the SSTable read gate. Export and compaction acquire the
Study's compaction lock before the database operation lock.
