<a id="storage-concurrency-semantics"></a>

# 存储并发语义 / Storage concurrency semantics

本文说明当前嵌入式存储 API 的并发行为，并明确哪些操作提供事务快照。

This document describes the behavior provided by the current embedded storage API. It is deliberately explicit about operations that do not provide a transactional snapshot.

<a id="write-ordering-and-visibility"></a>

## 写入顺序与可见性 / Write ordering and visibility

- 并发写入由每个 Study 的 MemTable 管理器协调。管理器接受写入并分配 WAL 写入序列的顺序，决定实际写入顺序。<br>Concurrent writes are coordinated per Study by its MemTable manager. Their effective order is the order in which the manager accepts them and assigns WAL write sequences.
- 多个已接受写入指向相同通道和样本索引时，逻辑代次较新的写入胜出。读取先按代次从旧到新合并 SSTable，再依序叠加 MemTable 中的各代数据。<br>When multiple accepted writes target the same channel and sample index, the write with the later logical generation wins. Reads merge SSTables from older to newer generations, then overlay MemTable generations in order.
- 写入返回后才开始的查询，可以看到该写入，除非同一索引已被后续写入覆盖。<br>A query started after a write has returned observes that write, unless a later write to the same index has already replaced it.
- 与写入并发执行的查询可能看到写入前或写入后的值。一个批次作为一个 MemTable 操作参与排序，分别写入不同通道的调用不构成跨通道事务。<br>A query that overlaps a write may observe the value before or after that write. A batch is ordered as one MemTable operation, but writes to different channels are not a cross-channel transaction.

<a id="flush-compaction-and-reads"></a>

## Flush、compaction 与读取 / Flush, compaction, and reads

- Flush 切换活动 MemTable 的代次，并等待本次捕获的各代完成写入和发布。切换后接受的写入属于后续代次，可由后续 flush 处理。<br>Flush rotates the active MemTable generation and waits for the generations captured by that flush to be written and published. Writes accepted after rotation belong to a later generation and need not be included in that flush.
- Flush 生成的 SSTable 在对应 MemTable 代次移除之前发布。查询先取得内存快照，再读取 SSTable 清单，从而避免 flush 造成可见性空档。<br>Publication of a flushed SSTable happens before its MemTable generation is removed. Queries snapshot memory before reading the SSTable manifest so a flush does not create a visibility gap.
- 同一 Study 的 compaction 彼此串行执行，并与导出互斥。compaction 期间仍可写入。合并结果在元数据中原子替换源文件引用，旧文件延迟交给 GC 清理。信号读取持有共享 SSTable 读锁，因此 GC 会等待正在进行的读取结束后再删除旧文件。<br>Compactions for one Study are serialized with each other and with export. Writes may continue during compaction. The compaction result atomically replaces its source references in metadata; retired files are left for delayed garbage collection. Signal reads hold a shared SSTable read gate, so GC waits for active file reads before physically removing retired files.
- 查询对其观察到的内存和 SSTable 代次按最后写入胜出规则合并。读取过程中不持有覆盖整个数据库或多个通道的一致快照。<br>Queries return the latest-write-wins merge for the memory and SSTable generations they observe. They do not hold a database-wide or multi-channel snapshot while reading.
- `QueryStudySignalSnapshot` 是显式多通道快照 API。它在整个请求区间的读取过程中持有数据库级独占操作锁，保留稀疏区段和通道类型。写入、compaction、删除、导入和 GC 等待该操作结束。<br>`QueryStudySignalSnapshot` is the explicit multi-channel snapshot API. It acquires the database-wide exclusive operation lock for the full requested interval, preserving sparse spans and channel data types. Writes, compaction, deletion, import, and GC wait until it completes.

<a id="export-deletion-and-lifecycle"></a>

## 导出、删除和生命周期 / Export, deletion, and lifecycle

- 同一 Study 的 EDF/BDF 导出与 compaction 串行执行。导出获取数据库级独占操作锁，并在读取 SSTable 前 flush。在导出期间，包括其他 Study 写入在内的所有受操作锁协调的变更均暂停，以得到稳定的信号与元数据视图。<br>EDF/BDF export serializes with compaction for the same Study, acquires the database-wide exclusive operation lock, and flushes before reading SSTables. No operation-lock-coordinated mutations, including writes to any Study, can run during export. This gives export a stable storage view, at the cost of pausing unrelated writes.
- 删除 Study 时会阻止写入和 compaction，先 flush，再执行逻辑删除。同时取得 SSTable 独占读锁，等待已开始的信号文件读取结束。删除期间到达数据库的查询可能返回 Study 不存在错误。<br>Study deletion excludes writes and compaction while it flushes and logically deletes the Study. It also takes the exclusive SSTable read gate, so signal file reads already in progress finish before deletion proceeds. A query that reaches the database during deletion may return a missing-Study error.
- 数据库关闭前，先等待使用操作锁的任务和正在进行的信号读取结束，再关闭文件及元数据存储。<br>Closing the database waits for operations using the operation lock and for in-flight signal reads before closing files and metadata storage.
- 每个元数据操作使用 SQLite 事务边界。信号写入、事件、质量标注和多 Study 更新之间不提供统一事务。<br>Individual metadata operations use SQLite transaction boundaries. There is no transaction spanning signal writes, events, quality annotations, or updates to multiple Studies.

<a id="caller-guidance"></a>

## 调用方建议 / Caller guidance

需要确定的覆盖顺序时，应为每个 Study 统一写入顺序。EDF/BDF 导出会暂停操作锁协调的变更，包括无关 Study 的写入，以提供稳定的信号及元数据视图。需要一致的多通道区间时，使用 `QueryStudySignalSnapshot`，它也会暂停所有 Study 的相关变更。更关注延迟时，可分别查询各通道，每次调用只保证自身一致性。

Use one writer order per Study when deterministic overwrite order matters. EDF/BDF export provides a stable signal and metadata view by pausing operation-lock-coordinated mutations, including writes to unrelated Studies. Use `QueryStudySignalSnapshot` when a coherent multi-channel interval is required. It pauses operation-lock-coordinated mutations for every Study; for lower latency, separate query calls remain individually consistent only.

SSTable 读锁防止 GC 删除正在被信号查询、完整性扫描和导出使用的文件。该锁为数据库级，因此长读取会延迟整个数据库的 GC。多个通道或多次独立查询的结果不构成共享快照。

The SSTable read gate protects active signal queries, integrity scans, and exports from physical GC. It is database-wide, so a long read delays GC for every Study. Query results across multiple channels or separate calls are not one shared snapshot.

同时需要两种协调锁的操作，应先获取数据库操作锁，再获取 SSTable 读锁。导出和 compaction 则在数据库操作锁之前获取对应 Study 的 compaction 锁。

When an operation needs both coordination locks, acquire the database operation lock before the SSTable read gate. Export and compaction acquire the Study's compaction lock before the database operation lock.

## 区间读取缓存 / Range read caches

每个数据库实例最多缓存 128 个 Study 的文件清单和混合采样率标记。文件引用超过 128 条的 Study 直接查询 SQLite。刷盘发布、导入、压实、更新通道定义或删除 Study 时，同一把元数据锁保护清单更新和缓存失效。每次查询仍先获取 MemTable 快照。请通过当前数据库实例修改元数据，直接编辑 SQLite 会绕过缓存失效。

Each database instance caches file references and the mixed-rate flag for up to 128 studies. Studies with more than 128 file references bypass this cache. Flush publication, import, compaction, channel changes and study deletion invalidate the affected entry under the metadata write lock. Every query still snapshots the MemTable first. Update metadata through the active database instance because direct SQLite edits bypass invalidation.

区间查询独占借用 Reader。空闲缓存按最近使用顺序保留最多 16 个 Reader，对应文件大小合计不超过 128 MiB。此上限不包括正在读取的文件、解析后的索引或查询结果。复用前核对文件身份、大小和修改时间。压实只在发布和退役阶段取得独占读取锁，等待使用旧清单的查询结束。文件退役、删除和 GC 前会移除对应 Reader，数据库关闭时释放全部空闲 Reader。

Range reads borrow readers exclusively. The idle cache keeps up to 16 recently used readers covering at most 128 MiB of files. This limit excludes active reads, parsed indexes and query results. Reuse checks file identity, size and modification time. Compaction takes the exclusive read gate only for publication and retirement, waiting for queries on the previous manifest to finish. Retirement, deletion and GC evict affected readers. Database shutdown releases all idle readers.
