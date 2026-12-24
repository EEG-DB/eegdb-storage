# 并发与一致性 / Concurrency and consistency

如果一个线程正在向 C3 写入，另一个线程要读取 C3 和 C4，先确定是否需要跨通道的一致视图。不同[读取接口](engine/queries.md)对并发写入的可见性不同。

一个数据库目录只由一个进程打开。Storage 在 Unix 使用文件锁，在 Windows 使用目录锁文件，第二个进程会在 `Open` 时失败。在进程内共享数据库实例。与关闭操作协调，避免在其他线程使用原生句柄时释放句柄。

## 可见性

- 同一 Study 的写入按 MemTable 管理器接受请求并分配 WAL 序列的顺序排列。重叠索引上后写入的值胜出。写入返回之后发起的查询能看到该次写入或覆盖它的值。并发读取可能观察到任一状态。
- 一个批次作为一次内存操作排序。多个通道的独立调用没有共同事务。SQLite 元数据、事件、标注和采样也分别提交。
- `Flush` 切换活动代次，等待捕获的代次完成发布。每代先发布 SSTable 再释放内存。读取先取内存快照再查文件清单，因此切换期间不会出现空档。
- `QueryStudySignalSnapshot` 持有数据库级独占操作锁，在同一索引范围内读取一条 Study 的所有通道，保留类型和缺口。写入、压实、删除与存储 GC 等待该调用结束。混合采样率时相同索引不代表相同时间。

## 文件与回收

同一 Study 的压实串行执行，允许并发写入。元数据原子替换文件引用，退役文件延迟回收。删除 Study 时先协调写入和刷盘，逻辑删除后查询可能返回找不到记录。文件退役和关闭等待活动读者。

[读取器缓存](../internal/db/reader_cache.go) 独占借出每个 Reader。空闲缓存最多 16 个，文件总长度上限 128 MiB。上限不包含活动读取、已解析索引及返回数据。复用前核对文件身份、大小和修改时间。不要在数据库打开时绕过实例直接改写 SQLite 或段文件。

## English

Open a directory in one process. Storage uses a file lock on Unix and a lock file on Windows, so a second process fails during `Open`. Coordinate handle shutdown with callers. The per-study MemTable manager orders accepted writes by WAL sequence. Later writes win at overlapping indices. Reads begun after acknowledgement observe that write or a replacement. Concurrent reads may see either state. A batch is one ordered operation. Separate channels, metadata, events and labels have independent commit boundaries.

Flush switches generations and waits for captured generations to publish. A segment becomes visible before its MemTable is released. Readers capture memory before resolving file references. For a stable view, `QueryStudySignalSnapshot` holds the database operation lock across all channels of one study. It preserves types and gaps while blocking writes, compaction, deletion and storage GC. Equal indices can correspond to different times across sampling rates.

Compactions serialize per study and allow ongoing writes. Atomic reference replacement precedes deferred collection. Deletion coordinates with writes and flushing. File retirement and shutdown wait for readers. Reader leases are exclusive. The idle cache holds up to 16 readers and 128 MiB of file lengths, excluding active leases, parsed indexes and results. File identity, length and modification time are checked before reuse. Use the open instance for all database modifications.

[Storage 文档 / Guides](README.md)
