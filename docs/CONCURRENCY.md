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
  delayed garbage collection.
- Queries return the latest-write-wins merge for the memory and SSTable
  generations they observe. They do not hold a database-wide or multi-channel
  snapshot while reading.

## Export, deletion, and lifecycle

- EDF/BDF export serializes with compaction for the same Study and flushes
  before reading SSTables. It does not exclude concurrent writes. Data written
  while export runs may be absent from the output; export is not a point-in-time
  snapshot.
- Study deletion excludes writes and compaction while it flushes and logically
  deletes the Study. Signal queries do not currently take that same operation
  lock, so a query overlapping deletion may finish against the previous data
  or return an error. New queries after deletion report the missing Study.
- Closing the database waits for operations that hold the database operation
  lock. Signal queries do not currently hold that lock for their full read.
- Individual metadata operations use SQLite transaction boundaries. There is
  no transaction spanning signal writes, events, quality annotations, or
  updates to multiple Studies.

## Caller guidance

Use one writer order per Study when deterministic overwrite order matters. Do
not use EDF/BDF export as a snapshot while writers are active. If an application
needs a frozen multi-channel view, pause its writers and wait for them to
complete before reading or exporting.

The current implementation does not pin SSTable files for the duration of a
query. Delayed GC protects ordinary short reads, but a query that runs longer
than the configured GC grace period can race physical deletion of a retired
file. Reader pinning and explicit snapshot handles are future hardening work.
