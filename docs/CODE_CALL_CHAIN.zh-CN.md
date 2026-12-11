# eegdb-storage 代码调用链

本文以当前源码为准，只展开 `eegdb-storage` 仓库中的嵌入式存储、LSM、EDF/EDB、维护任务和语言绑定。服务端路由、网络协议以及压缩算法内部实现不属于本文范围。

## 项目边界

`eegdb-storage` is an embeddable storage project. It owns local EEG data,
metadata, WAL recovery, immutable EDB segments, compaction, import/export,
quality analysis, maintenance, backup, and cold-storage integration.

The project does not own network listeners, HTTP or TCP protocols, server
configuration, access tokens, user authentication, or database authorization.
Those capabilities belong to the `eegdb` server, which consumes this module.

The supported dependency direction is:

```text
Python / .NET / EEGDB server
            |
            v
      eegdb-storage
            |
            v
       eegdb-codec
```

Language bindings are located under `bindings/`:

- `bindings/native` exports the stable C ABI.
- `bindings/c` provides an opaque-handle C SDK over that ABI.
- `bindings/python` provides the `eegdb_storage` package and loads a native
  library bundled in a wheel when present.
- `bindings/dotnet` provides the `Eegdb.Storage` managed wrapper.

Code in this module must not import `github.com/eegdb/eegdb`. Server-specific
records and persistence must remain in the server repository.

## 1. 仓库内分层

- `storage.go`：面向嵌入式应用的 `Store` 门面，以及服务端集成使用的低层 `Database` 入口。
- `internal/db`：数据库生命周期和 Study、信号、事件、质量、导入导出、维护服务的编排层。
- `internal/engine`：WAL、MemTable、不可变表、内存快照和刷盘调度。
- `internal/sstable`：SSTable 文件写入、索引、Bloom、读取和 chunk 解码。
- `internal/meta`：Study 元数据、SSTable 清单、任务状态和事务性更新。
- `internal/ingest`：EDF/BDF 读取、导入和导出流水线。
- `internal/compaction`：LSM 分层选择、合并与回收策略。
- `bindings`：Native 动态库及 C、Python、C# 包装层。

压缩由本仓库通过 codec 的公共 API 调用；本文只描述 storage 如何选择、保存和读取编码结果，不展开 codec 仓库内部算法。

## 2. 公共打开入口

推荐的嵌入式入口：

```text
storage.Open(path)
  -> db.DefaultOptions
  -> 设置 DataDir
  -> db.Open(options)
  -> Store{core: *db.Database}
```

`Store` 的每个方法都通过 `use` / `useErr` 持有读锁并检查 `closed`，然后转调 `db.Database` 或其领域服务。`Store.Close` 持有写锁，保证关闭与在途调用不交叉，并且可重复调用。

其他入口：

- `OpenDatabase(options)`：供需要完整配置的集成方直接取得低层数据库句柄。
- `OpenEDB(path)`：只读打开单个 `.edb` 文件，返回 `EDBReader`。
- `OpenSSTableReader(path)`：面向集成与诊断场景直接读取 SSTable。

## 3. Database 初始化和关闭

```text
db.Open(options)
  -> 校验并补齐 Options
  -> 创建/打开数据目录和元数据存储
  -> 初始化 WAL 与 MemTableManager
  -> 初始化 SSTable 文件存储、导入器、导出器和领域服务
  -> 从元数据加载 Study 与 SSTable 状态
  -> 回放未检查点 WAL
  -> 恢复可继续的后台任务状态
  -> 启动刷盘、压实、GC/冷存储等后台循环
  -> 返回 Database
```

初始化采用失败清理路径：任一后期步骤失败，已创建的资源会逆序释放。`Database.Close` 通过一次性关闭控制停止后台循环、处理待刷数据、关闭 WAL、元数据和文件资源；重复关闭不会再次释放。

## 4. Study 和元数据链

```text
Store.CreateStudy / UpdateStudy / DeleteStudy / GetStudy / ListStudies
  -> db.Database 对应方法
  -> 校验 Study、通道定义和属性
  -> meta 存储事务
  -> 更新内存索引及相关运行时对象
```

删除 Study 前会停止并清理其内存写入状态；持久文件的删除遵循元数据先提交、文件后回收的顺序，避免清单仍引用已经不存在的文件。

## 5. 实时信号写入

所有类型最终汇合到批写入口：

```text
Store.WriteContinuousBatch
  -> db.Database.WriteContinuousBatch
     -> 读取 Study 和 ChannelDef
     -> 校验 channelID、dataType、样本范围和批数据类型
     -> MemTableManager.WriteContinuousBatch
        -> 先追加 WAL 记录
        -> 再写 TypedBatchSkipList / MemTable
        -> 更新内存字节数和写入顺序
        -> 超过阈值时旋转为 immutable MemTable
        -> 调度后台 flush
```

写入顺序是 WAL 在前、MemTable 在后。进程异常时，已进入 WAL 但尚未形成 SSTable 的记录由 `db.Open` 回放。

`WriteSample` 和旧式 INT16 批写接口最终也进入同一写入层；FLOAT32、FLOAT64、INT24 宿主 `int32` 和 INT64 由 typed buffer 保留各自类型。

## 6. Flush 与 SSTable 生成

```text
Store.Flush / Database.FlushMemTable
  -> MemTableManager.Flush
     -> 旋转当前 mutable 表
     -> 取得 immutable 快照
     -> 按通道和时间窗生成 ColumnChunk
     -> sstable.Writer.WriteChannelDirectory
     -> sstable.Writer.WriteBlock（逐窗口）
        -> encodeChunk
        -> 写 ChunkHeader + payload
     -> Writer.Close
        -> 写块索引、通道索引、Bloom、共享模型和 footer
        -> 回填文件头与校验信息
     -> 通过完成回调提交 SSTable 元数据
     -> 移除 immutable 表
     -> 推进 WAL checkpoint
```

`encodeChunk` 根据通道类型、配置和画像调用 codec 公共编码 API，并把返回的算法号、样本数、起始偏移及 payload 写入 chunk。多通道 bundle、共享 Huffman、精确浮点整数化和有损选项也在 Writer 这一层编排。

只有文件完整关闭并成功加入元数据清单后，immutable 数据才会从内存移除并允许 WAL 检查点推进。

## 7. 查询与 LSM 合并

```text
Store.Query* / Database.QueryChannel*ByIndex
  -> signalReadEngine
     -> 获取 mutable + immutable 的稳定内存快照
     -> 从元数据取得与范围相交的 SSTable 引用
     -> Reader 利用通道索引和 Bloom 排除无关块
     -> ReadChannelChunksByIndex
        -> 读取 ChunkHeader 和 payload
        -> 按算法号调用 codec 公共解码 API
        -> 仅恢复目标范围覆盖的段
     -> mergeSignalSpans
        -> 按写入代次从旧到新覆盖
        -> 新值覆盖同索引旧值
        -> 保留没有数据的稀疏间隙
     -> 返回 typed spans 或连续值
```

查询开始时固定内存快照和 SSTable 引用，因此 flush 或 compaction 与查询并发时，读者仍看到一致的数据集合。相同样本索引发生多次写入时采用 last-write-wins；范围 API 不会用零值填平原本不存在的数据。

时间范围查询先依据通道采样率换算为样本索引，再复用索引查询。`QueryStudySignalSnapshot` 在一个稳定视图中读取多个通道，并保留每个通道的数据类型与稀疏 span。

## 8. EDF/BDF 导入

```text
Store.ImportEDF
  -> Database.Imports().ImportEDF
  -> 解析 EDF/BDF header、通道、记录数和物理/数字量程
  -> 创建或恢复 import job
  -> 创建 Study 元数据
  -> 按记录和时间窗读取各通道
  -> 直接组织 ColumnChunk 并写 SSTable
  -> 原子提交 SSTable 与导入进度
  -> 完成时更新 Study/source metadata 和 job 状态
```

批量文件导入直接生成 SSTable，不经过实时写入的 WAL 和 MemTable。`ImportEDFPartial` 持久化阶段进度，`ImportEDFResume` 从已提交边界继续；取消或失败状态由任务元数据记录，已经发布的文件仍受元数据清单管理。

## 9. EDF/BDF 导出与 EDB 读取

```text
Store.ExportEDF
  -> Database.ExportEDF
  -> 读取 Study、通道和来源格式信息
  -> 分窗口查询稳定信号快照
  -> 将数字值映射为目标 EDF/BDF 记录
  -> 写临时输出并完成校验
  -> 发布目标文件并返回 ExportResult
```

`OpenEDB -> EDBReader` 是另一条只读路径：解析 EDB 容器元数据和内嵌表，再复用仓库内读取能力提供 Study、通道与样本访问，不启动数据库后台线程。

## 10. Compaction、GC 与冷存储

```text
Maintenance.CompactStudy
  -> compaction 选择同 Study、满足层级/大小条件的输入表
  -> 为输入文件取得读取引用
  -> 按通道和索引范围归并，执行 last-write-wins
  -> 写新的高层 SSTable
  -> 原子提交新表并把旧表标记为 tombstone
  -> 释放读取引用
  -> GC 在无活跃引用后删除或迁移旧文件
```

新表发布与旧表退役通过同一次元数据更新完成，读者不会看到只删除旧表却尚未出现新表的中间状态。配置冷存储后，迁移过程先复制并验证目标，再更新位置元数据，最后回收热存储副本。

## 11. 事件、Trial 与质量链

事件链：

```text
AppendEvents
  -> ValidateEvents
  -> Events 服务写入元数据

QueryEvents
  -> 过滤 Study、类型和时间范围

QueryTrials
  -> 读取事件
  -> 按 stimulus/response 配对和窗口规则生成 Trial
```

质量链：

```text
ScanQuality
  -> 分窗口读取信号
  -> quality detector 生成自动 annotation
  -> 替换当前自动检测结果
  -> 同步 artifact events
  -> 更新 quality summaries

QualityScore / QueryQualityOverview
  -> 读取 annotation + summary
  -> 按 Study/通道/范围聚合并评分
```

人工 annotation 通过 Add/Update/Delete 单独维护；自动扫描不会覆盖人工记录。

## 12. 完整性、备份与恢复

- `CheckIntegrity`：从元数据清单检查引用关系；非 quick 模式还读取 SSTable 块并验证校验和。
- `Maintenance.Backup`：固定数据库快照，复制清单引用的元数据和数据文件，生成带校验信息的 manifest。
- `ReadBackupManifest`：只读取并校验备份说明。
- `RestoreBackup`：验证 manifest 和文件校验和后恢复到新的目标目录，不覆盖一个已打开的数据库实例。

这些操作都从稳定清单出发，避免把尚未发布的临时文件纳入结果。

## 13. C、Python 与 C# 绑定

三种绑定共享同一 Native ABI，核心入口定义在 `bindings/native/main.go`：

```text
C / Python / C# 公共方法
  -> eegdb_storage_* Native 导出函数
     -> handle registry 查找 *storage.Store
     -> 解析 JSON、UTF-8 字符串或 typed buffer
     -> 调用 storage.Store 公共 API
     -> 返回状态码、分配的结果缓冲区或 job handle
  -> 调用 eegdb_storage_free 释放 Native 分配的内存
```

- C：`bindings/c/eegdb_storage.c` 封装动态库符号、参数和结果释放。
- Python：通过 `ctypes` 加载 Native 库，把 Python 类型转换为 C 标量、数组和 JSON，并在返回后释放 Native 缓冲区。
- C#：`bindings/dotnet/Eegdb.Storage` 通过 P/Invoke 声明同一组导出函数，由 `IDisposable` 生命周期和封送逻辑管理数据库句柄及非托管内存。

耗时操作采用异步 job 链：

```text
*_start
  -> 创建后台 job 并返回 job handle
*_poll / *_status
  -> 查询进度或取得最终结果
*_cancel
  -> 触发该 job 的 context cancel
```

当前异步覆盖 EDF 导出、信号快照、质量扫描和完整性检查；EDF 导入另有可恢复 import job API。所有绑定最终进入同一 `Store` 实现，不各自复制 LSM 或文件格式逻辑。

## 14. 阅读顺序

建议按以下顺序跟踪源码：

1. `storage.go`：确认应用可见 API。
2. `internal/db/db.go` 和对应领域文件：确认生命周期及业务编排。
3. `internal/engine`：确认 WAL、MemTable、快照和 flush 顺序。
4. `internal/sstable/writer.go`、`reader.go`、`layout.go`：确认磁盘布局与读取路径。
5. `internal/db/query_merge.go`、`compaction.go`：确认 LSM 覆盖和文件替换语义。
6. `bindings/native/main.go`：确认绑定层参数、内存所有权与异步任务。
