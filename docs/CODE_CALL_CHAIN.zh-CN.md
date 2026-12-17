<a id="eegdb-storage-代码调用链"></a>

# eegdb-storage 代码调用链 / eegdb-storage Code Call Chain

本文以当前源码为准，只展开 `eegdb-storage` 仓库中的嵌入式存储、LSM、EDF/EDB、维护任务和语言绑定。服务端路由、网络协议以及压缩算法内部实现不属于本文范围。

This is based on the current source code. Only embedded storage, LSM, EDF/EDB, maintenance tasks and language binding in `eegdb-storage` repository can be carried out.

<a id="项目边界"></a>

## 项目边界 / Project boundary

`eegdb-storage`是一个可嵌入的存储项目,它拥有本地的EEG数据,元数据,WAL恢复,不可变的EDB片段,收缩,进出口,质量分析,维护,备份和冷藏集成.

`eegdb-storage` is an embeddable storage project. It owns local EEG data, metadata, WAL recovery, immutable EDB segments, compaction, import/export, quality analysis, maintenance, backup, and cold-storage integration.

工程不拥有网络收听器, HTTP 或 TCP 协议, 服务器配置, 访问令牌, 用户认证, 或数据库授权。 这些能力属于 `eegdb` 服务器, 该服务器会消耗此模块 。

The project does not own network listeners, HTTP or TCP protocols, server configuration, access tokens, user authentication, or database authorization. Those capabilities belong to the `eegdb` server, which consumes this module.

支助的依赖方向是:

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

语言绑定位于`bindings/`:

Language bindings are located under `bindings/`:

- `bindings/native`出口了稳定的CABI.<br>`bindings/native` exports the stable C ABI.
- `bindings/c`为ABI提供了不透明手提C SDK.<br>`bindings/c` provides an opaque-handle C SDK over that ABI.
- `bindings/python`提供`eegdb_storage`包并装入一个在现时被捆绑在wheel中的本地库.<br>`bindings/python` provides the `eegdb_storage` package and loads a native library bundled in a wheel when present.
- `bindings/dotnet`提供`Eegdb.Storage`管理包装.<br>`bindings/dotnet` provides the `Eegdb.Storage` managed wrapper.

此模块中的代码不能导入 `github.com/EEG-DB/eeg-db`. 服务器专用记录和持久性必须保留在服务器仓库中 。

Code in this module must not import `github.com/EEG-DB/eeg-db`. Server-specific records and persistence must remain in the server repository.

<a id="1-仓库内分层"></a>

## 1. 仓库内分层 / 1. Substrates within warehouses

- `storage.go`：面向嵌入式应用的 `Store` 门面，以及服务端集成使用的低层 `Database` 入口。<br>`storage.go`: The `Store` front page for embedded applications and the lower level `Database` entrance used for service-end integration.
- `internal/db`：数据库生命周期和 Study、信号、事件、质量、导入导出、维护服务的编排层。<br>`internal/db`: The life cycle of the database and the hierarchy of Study, signals, events, quality, import export, maintenance services.
- `internal/engine`：WAL、MemTable、不可变表、内存快照和刷盘调度。<br>`internal/engine`: WAL, MemTable, non-variable tables, memory snapshots and brushing schedule.
- `internal/sstable`：SSTable 文件写入、索引、Bloom、读取和 chunk 解码。<br>`internal/sstable`: SSTable file writing, indexing, Bloom, reading and chunk decode.
- `internal/meta`：Study 元数据、SSTable 清单、任务状态和事务性更新。<br>`internal/meta`:Study metadata, STtable list, task status and transactional update.
- `internal/ingest`：EDF/BDF 读取、导入和导出流水线。<br>`internal/ingest`: EDF/BDF read, import and export currents.
- `internal/compaction`：LSM 分层选择、合并与回收策略。<br>`internal/compaction`: LSM Layer Selection, Merge and Recovery Policy.
- `bindings`：Native 动态库及 C、Python、C# 包装层。<br>`bindings`: Native Dynamic Library and C, Python, C# Packing Layer.

压缩由本仓库通过 codec 的公共 API 调用；本文只描述 storage 如何选择、保存和读取编码结果，不展开 codec 仓库内部算法。

Compression is called by this repository via the public API of codec; this only describes how store selects, saves and reads the coding results without developing codec repository internal algorithms.

<a id="2-公共打开入口"></a>

## 2. 公共打开入口 / Public access

推荐的嵌入式入口：

Recommended embedded entry:

```text
storage.Open(path)
  -> db.DefaultOptions
  -> 设置 DataDir
  -> db.Open(options)
  -> Store{core: *db.Database}
```

`Store` 的每个方法都通过 `use` / `useErr` 持有读锁并检查 `closed`，然后转调 `db.Database` 或其领域服务。`Store.Close` 持有写锁，保证关闭与在途调用不交叉，并且可重复调用。

Each of `Store`'s methods is through `use` / `useErr` to hold reading locks and check `closed` and then switch to `db.Database` or its field services. `Store.Close` has a writing lock, which ensures that it does not intersect with calls in transit and can be called again.

其他入口：

Other entry points:

- `OpenDatabase(options)`：供需要完整配置的集成方直接取得低层数据库句柄。<br>`OpenDatabase(options)`: Direct access to lower-level database handles for integrated equations requiring complete configuration.
- `OpenEDB(path)`：只读打开单个 `.edb` 文件，返回 `EDBReader`。<br>`OpenEDB(path)`: Read only to open a single `.edb` file and return to `EDBReader`.
- `OpenSSTableReader(path)`：面向集成与诊断场景直接读取 SSTable。<br>`OpenSSTableReader(path)`: Direct access to SSTable for integration and diagnosis.

<a id="3-database-初始化和关闭"></a>

## 3. Database 初始化和关闭 / 3. Database Initialization and Closing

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

Initialization uses a failed clean-up path: Any later step fails, and the created resources are released in reverse. `Database.Close` stops backstage loops by one-time closure control, processes pending data, closes WAL, metadata and file resources; repeated closures do not release again.

<a id="4-study-和元数据链"></a>

## 4. Study 和元数据链 / Study and the metadata chain

```text
Store.CreateStudy / UpdateStudy / DeleteStudy / GetStudy / ListStudies
  -> db.Database 对应方法
  -> 校验 Study、通道定义和属性
  -> meta 存储事务
  -> 更新内存索引及相关运行时对象
```

删除 Study 前会停止并清理其内存写入状态；持久文件的删除遵循元数据先提交、文件后回收的顺序，避免清单仍引用已经不存在的文件。

Delete Study will stop and clean up its memory writing status before deleting it; the deletion of a persistent file follows the order in which metadata are submitted, files are recovered, so that the list does not refer to documents that no longer exist.

<a id="5-实时信号写入"></a>

## 5. 实时信号写入 / 5. Real-time signal writing

所有类型最终汇合到批写入口：

All types eventually converge to the batch:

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

The order of writing is WAL in front, MemTable in after. When the process goes abnormally, it enters WAL but has not yet formed a SSTable record which is replayed by `db.Open`.

`WriteSample` 和旧式 INT16 批写接口最终也进入同一写入层；FLOAT32、FLOAT64、INT24 宿主 `int32` 和 INT64 由 typed buffer 保留各自类型。

`WriteSample` and the old INT16 batch interface eventually enter the same writing layer; FLOAT32, FLOAT64, INT24 host `int32` and INT64 retain their respective types by typed Buffer.

<a id="6-flush-与-sstable-生成"></a>

## 6. Flush 与 SSTable 生成 / 6. Flush and SSTable Generation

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

`encodeChunk` calls codec API according to channel type, configuration and graphics, and writes back algorithm numbers, sample numbers, initial deviations and payload into chunk. Multi-channel bundle, shared Huffman, precise floating point integer and damage options are also organized on the Writer level.

只有文件完整关闭并成功加入元数据清单后，immutable 数据才会从内存移除并允许 WAL 检查点推进。

Only when the file is completely closed and a metadata list has been successfully added will immutable data be removed from memory and allow WAL to advance.

<a id="7-查询与-lsm-合并"></a>

## 7. 查询与 LSM 合并 / 7. Query merged with LSM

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

When the query starts with a fixed memory snapshot and SSTable reference, the reader still sees the same data set when the flash or submission is sent to the query. Last-write-wins are used for multiple writing of the same sample index; range API does not use zero values to fill out previously non-existent data.

时间范围查询先依据通道采样率换算为样本索引，再复用索引查询。`QueryStudySignalSnapshot` 在一个稳定视图中读取多个通道，并保留每个通道的数据类型与稀疏 span。

The time-frame query is first converted to a sample index based on the channel sampling rate, followed by an index search. `QueryStudySignalSnapshot` reads multiple channels in a stable view and maintains data type and thin span for each channel.

<a id="8-edfbdf-导入"></a>

## 8. EDF/BDF 导入 / EDF/ BDF Import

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

Batch file import directly generated SSTable without real-time writing of WAL and MemTable. `ImportEDFPartial` progress in the permanence phase, `ImportEDFResume` continues from the submitted border; cancellation or failure status is recorded by task metadata and files that have been released are still managed by metadata inventory.

<a id="9-edfbdf-导出与-edb-读取"></a>

## 9. EDF/BDF 导出与 EDB 读取 / EDF/ BDF Export and EDB Read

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

`OpenEDB -> EDBReader` is another read-only path: to decipher EDB container metadata and embedded tables, to reuse the reading capacity in the warehouse to provide Study, channel and sample access without initiating a background line for the database.

<a id="10-compactiongc-与冷存储"></a>

## 10. Compaction、GC 与冷存储 / 10. Company, GC and Cold Storage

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

The new table is released and retired from service by the same metadata update. Readers do not see an intermediate status of only deleting old tables, but no new tables have yet appeared. When you configure cold storage, the migration process first copyes and validates the target, then updates location metadata and finally recovers thermal stored copies.

<a id="11-事件trial-与质量链"></a>

## 11. 事件、Trial 与质量链 / Events, Trial and the Quality Chain

事件链：

Event chain:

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

Quality chain:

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

Manual annotation is maintained separately through Add/Update/Delete; automated scanning does not overwhelm manual records.

<a id="12-完整性备份与恢复"></a>

## 12. 完整性、备份与恢复 / 12. Completeness, backup and restoration

- `CheckIntegrity`：从元数据清单检查引用关系；非 quick 模式还读取 SSTable 块并验证校验和。<br>`CheckIntegrity`: Check the reference relationship from the metadata list; non-quick mode also reads SSTable blocks and validates checksum.
- `Maintenance.Backup`：固定数据库快照，复制清单引用的元数据和数据文件，生成带校验信息的 manifest。<br>`Maintenance.Backup`: Fixed database snapshots, copying metadata and data files cited in the list, generating manifest with verified information.
- `ReadBackupManifest`：只读取并校验备份说明。<br>`ReadBackupManifest`: Read and verify backup instructions only.
- `RestoreBackup`：验证 manifest 和文件校验和后恢复到新的目标目录，不覆盖一个已打开的数据库实例。<br>`RestoreBackup`: Resumes to a new target directory after validation of manifest and file verification, without covering an open database example.

这些操作都从稳定清单出发，避免把尚未发布的临时文件纳入结果。

These operations are based on stabilization lists and avoid the incorporation of provisional documents that have not yet been issued.

<a id="13-cpython-与-c-绑定"></a>

## 13. C、Python 与 C# 绑定 / 13. C, Python and C# binding

三种绑定共享同一 Native ABI，核心入口定义在 `bindings/native/main.go`：

Three bounds share the same Native ABI, core entry defined at `bindings/native/main.go`:

```text
C / Python / C# 公共方法
  -> eegdb_storage_* Native 导出函数
     -> handle registry 查找 *storage.Store
     -> 解析 JSON、UTF-8 字符串或 typed buffer
     -> 调用 storage.Store 公共 API
     -> 返回状态码、分配的结果缓冲区或 job handle
  -> 调用 eegdb_storage_free 释放 Native 分配的内存
```

- C：`bindings/c/eegdb_storage.c` 封装动态库符号、参数和结果释放。<br>C: `bindings/c/eegdb_storage.c` Sealed dynamic library symbols, parameters and results released.
- Python：通过 `ctypes` 加载 Native 库，把 Python 类型转换为 C 标量、数组和 JSON，并在返回后释放 Native 缓冲区。<br>Python: The Python type is converted to C scale, array and JSON by loading the Native Library through `ctypes` and releases the Native buffer zone upon return.
- C#：`bindings/dotnet/Eegdb.Storage` 通过 P/Invoke 声明同一组导出函数，由 `IDisposable` 生命周期和封送逻辑管理数据库句柄及非托管内存。<br>C#: `bindings/dotnet/Eegdb.Storage` uses P/Invoke to declare the same set of export functions, with a `IDisposable` life cycle and the blocking of logical management database handles and non-host memory.

耗时操作采用异步 job 链：

Time-consuming operation with an arcade job chain:

```text
*_start
  -> 创建后台 job 并返回 job handle
*_poll / *_status
  -> 查询进度或取得最终结果
*_cancel
  -> 触发该 job 的 context cancel
```

当前异步覆盖 EDF 导出、信号快照、质量扫描和完整性检查；EDF 导入另有可恢复 import job API。所有绑定最终进入同一 `Store` 实现，不各自复制 LSM 或文件格式逻辑。

Current step over EDF exports, signal snapshots, mass scans and completeness checks; EDF import also restores import job API. All bindings eventually enter the same `Store` and do not copy LSM or file format logic separately.

<a id="14-阅读顺序"></a>

## 14. 阅读顺序 / 14. Reading order

建议按以下顺序跟踪源码：

It is suggested that the source code be tracked in the following order:

1. `storage.go`：确认应用可见 API。<br>`storage.go`: Confirming application for API.
2. `internal/db/db.go` 和对应领域文件：确认生命周期及业务编排。<br>`internal/db/db.go` and Corresponding Area Paper: Recognition of Life Cycles and Operational Structures.
3. `internal/engine`：确认 WAL、MemTable、快照和 flush 顺序。<br>`internal/engine`: Confirms the order of WAL, MemTable, snapshot and flush.
4. `internal/sstable/writer.go`、`reader.go`、`layout.go`：确认磁盘布局与读取路径。<br>`internal/sstable/writer.go`, `reader.go`, `layout.go`: Confirm disk layout and read path.
5. `internal/db/query_merge.go`、`compaction.go`：确认 LSM 覆盖和文件替换语义。<br>`internal/db/query_merge.go`, `compaction.go`: Confirms the syntax of LSM overwrite and file replacement.
6. `bindings/native/main.go`：确认绑定层参数、内存所有权与异步任务。<br>`bindings/native/main.go`: Recognition of bound layer parameters, memory ownership and walk-in tasks.
