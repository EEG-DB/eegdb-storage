# Concurrency and consistency

[Documentation](../../../README.en.md#documentation) · [Internals](README.md) · [简体中文](../../zh-CN/internals/concurrency.md)

Open a directory in one process. Storage uses a file lock on Unix and a lock file on Windows, so a second process fails during `Open`. Coordinate handle shutdown with callers. The per-study MemTable manager orders accepted writes by WAL sequence. Later writes win at overlapping indices. Reads begun after acknowledgement observe that write or a replacement. Concurrent reads may see either state. A batch is one ordered operation. Separate channels, metadata, events and labels have independent commit boundaries.

Flush switches generations and waits for captured generations to publish. A segment becomes visible before its MemTable is released. Readers capture memory before resolving file references. For a stable view, `QueryStudySignalSnapshot` holds the database operation lock across all channels of one study. It preserves types and gaps while blocking writes, compaction, deletion and storage GC. Equal indices can correspond to different times across sampling rates.

Compactions serialize per study and allow ongoing writes. Atomic reference replacement precedes deferred collection. Deletion coordinates with writes and flushing. File retirement and shutdown wait for readers. Reader leases are exclusive. The idle cache holds up to 16 readers and 128 MiB of file lengths, excluding active leases, parsed indexes and results. File identity, length and modification time are checked before reuse. Use the open instance for all database modifications.

[Read path](read-path.md) · [Write path](write-path.md)
