# 从一批样本到磁盘

[文档目录](../../../README.md#文档目录) · [引擎原理](README.md) · [English](../../en/internals/write-path.md)

在 256 Hz 的 C3 通道，从索引 1024 写入 256 个 INT16 样本。它们覆盖第 4 秒到第 5 秒之间的 `[1024,1280)`。调用者可以在新文件出现前读到这批数据。理解这一点需要区分写入确认、段发布与压实。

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

## 1. 接受写入

[数据库入口](../../../internal/db/signal_write.go)检查上下文、批次与目标通道，清除缓存的传输令牌。非空连续批次在进入 MemTable 管理器前推进信号修订号。修订号用于判断标注是否仍对应当前信号，不能用来推算成功写入的点数。

[MemTable 管理器](../../../internal/engine/memtable_manager.go)按 Study 排序写入。在默认 WAL 路径中先把类型、通道、起点和数据记入[批次日志](../../../internal/engine/wal_batch.go)，同步日志，再把样本写进活动内存表，记录这一代最大的 WAL 序列。返回值给出接收点数。另一条通道、事件或标注有独立的提交边界。

假设随后又写了 `[1100,1102)` 的两点。读取原区间仍有 256 个位置，这两点取后一次写入值。查询不能把所有代次中的数组简单拼接。

## 2. 刷盘和发布

达到容量限制、周期刷盘、显式 `Flush` 或正常关闭时，活动表可以切换为不可变的一代。刷盘工作线程按顺序处理各代。活动表可以继续接收写入，缓冲代次耗尽时写入需要等待。

1. 组织各通道的连续片段，按时间窗口写入[带索引的 EDB 文件](edb-format.md)。Storage 选择块边界，Codec 编码载荷。
2. [刷盘回调](../../../internal/db/recovery.go)读出文件头，构造包含层级、范围、块数和最大写入序列的引用。
3. [PublishSSTable](../../../internal/meta/storage.go) 在元数据中发布 L0 引用。随后推进 WAL 检查点。发布完成后才能移走对应内存代次。
4. `Flush(ctx, studyID)` 等待此次捕获的代次完成发布。调用者需要处理返回错误。它不会自动改变导入状态，也不保证所有文件已合并到 L2。

### L0 如何选择块长

在 `fast`、`balanced` 和 `smallest` 无损刷盘时，[分块规划器](../../../internal/sstable/flush_plan.go)对同一时间窗内的 INT16、INT24 或二者混合的连续片段按实际点数计费。每 2 MiB 原始信号规划一个块，向上取整。若用近期实际压缩比例估算的整窗体积超过 768 KiB，还会按每块 512 KiB 计算块数，取两者较大值。按时间等分，并限制额外切分以尽量保留至少 1 秒。字节目标是内部参考值，`max_block_duration_sec` 始终限定块长。

同一文件内，完整窗口成功写完后才更新比例。首次使用实际输出字节除以原始信号字节，之后保留 75% 的历史权重。文件切换、时钟或通道组合变化、时间不连续都会中断复用。对齐的尾窗可以使用历史，尾窗与稀疏组均不参与更新。局部异常由 Codec 处理。其他编码沿用既有路径。详见[设计与测量](block-planning-proposal.md)。

## 3. 压实和回收

频繁刷盘会产生多个相交的 L0 段。后台[压实](../../../internal/db/compaction.go)按 Study 串行选择符合条件的文件，执行 L0 → L1 或 L1 → L2 合并。新段准备完成后，元数据原子替换引用。活动读者释放前保留旧段，由[存储 GC](../../../internal/db/db_gc.go)延迟回收。配置本地冷存储后，部分段可转移到冷目录，读取时按需取回。

`ArchiveStudy` 可尝试把唯一活跃的 L0 或 L1 文件无损重编码为更小的 L2 文件。只有成功发布更小的替代文件才返回 `true`。待刷盘写入仍留在内存。科研数据集冻结另有[独立的保留规则](../research/datasets.md)。

## 4. 进程中断后

| 中断位置 | 重新打开时的依据 |
| --- | --- |
| WAL 已提交，内存尚未刷盘 | 按已知 Study 和通道定义回放检查点后的有效记录 |
| 段文件已写出，引用尚未发布 | 以元数据引用确定可见段，不能仅按文件名判定写入完成 |
| 已发布 L0，本地检查点还未更新 | 用元数据中的最大写入序列恢复检查点下界，再回放剩余记录 |

保留完整目录。检查失败时先保存错误和原始文件，使用[备份验证流程](../manage/backup-restore.md)。可查看 [WAL 恢复测试](../../../internal/db/wal_recovery_integration_test.go) 和 [代次切换测试](../../../internal/engine/memtable_manager_lifecycle_test.go)。

[查询与合并](read-path.md) · [并发保证](concurrency.md)
