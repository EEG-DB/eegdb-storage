# 存储调用路径 / Storage call paths

应用从模块根包调用 [Store](../storage.go)。C、Python 和 .NET 绑定通过 [原生接口](../bindings/native) 进入 Go。`Store` 负责句柄生命周期，`internal/db` 组织数据库操作。`internal/domain` 定义通道、采样批次、标注和校验规则。

1. 打开目录时加载 SQLite 元数据，恢复各 Study 的 WAL 检查点和未刷盘数据。`CreateStudy` 注册通道定义，采样按通道独立寻址。
2. `WriteContinuousBatch` 验证目标通道及类型。[写入路径](../internal/db/signal_write.go) 交给 `MemTableManager` 排序并记录 WAL。INT24 由 int32 承载，其他类型按原位宽保存。
3. [刷盘](../internal/db/flush.go) 把内存代次写入 [SSTable](../internal/sstable)。块选择和索引布局由存储层管理，字节编码交给 Codec。`onMemTableFlushed` 读取头部并通过 `PublishSSTable` 发布 L0 引用和最大写入序列。
4. 读取先捕获内存状态，再查文件清单和相交块，按代次合并。普通批读按通道返回紧凑值。需要保留缺口的跨通道一致视图用[信号快照](../internal/db/snapshot.go)。
5. 压实合并段并替换引用，GC 在读者释放后回收退役文件。本地冷存储按配置转移和取回段。正常关闭会等待进行中的操作并刷盘，调用者须检查错误。

`OpenEDB` 直接读取单段的通道目录和区间，见 [edb.go](../edb.go)。[标注](../annotations.go) 使用元数据事务，和信号写入分别提交。

## English

Go applications enter through the module root. C, Python and .NET share the native bridge. Store manages handle lifetime, the database coordinates operations and domain types validate channels, batches and labels.

Opening a database loads SQLite metadata, restores checkpoints and replays outstanding WAL data. Each channel has an independent sample grid. A validated continuous batch goes through MemTable ordering and WAL. INT24 uses an int32 container. Flush writes indexed blocks through the SSTable writer and Codec. The flush callback publishes L0 references and write sequences.

Readers capture memory before resolving files, select overlapping blocks and merge generations. Use signal snapshots for stable typed spans. Compaction replaces file references and GC waits for readers. Optional cold storage uses a local directory. Check close errors after flushing. Single-file EDB access bypasses the database view. Annotation transactions commit separately from samples.
