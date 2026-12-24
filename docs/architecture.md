# 一个数据库目录如何工作 / Inside a database directory

一个 `Store` 持有一个目录。进程内共享实例，关闭前等待调用结束，并检查 `Close` 的返回值。两个进程不能同时打开同一目录。需要多人访问时让服务端持有目录，其他进程通过协议读写。

```mermaid
flowchart TD
  G[Go application] --> S[Store]
  N[C / Python / .NET] --> B[Native bridge] --> S
  S --> D[Database]
  D --> M[SQLite metadata]
  D --> E[WAL and MemTables]
  E --> F[EDB segments]
  F <--> C[Codec]
  D --> A[Frozen archives]
  D --> P[Standalone registry or shared Catalog]
```

## 按问题找数据 / Locate data

| 位置 / Location | 职责 / Purpose | 使用时要注意 |
| --- | --- | --- |
| `meta/meta.db` | Study、通道定义、段引用、标注与科研记录 | 元数据 schema 8，打开不兼容的旧库会失败。新库使用空目录 |
| `wal/` | 按 Study 保留待恢复的写入和检查点 | 未刷盘数据可能只在日志与内存中，不能按文件年龄清理 |
| `sstables/` | 不可变的信号段 | 元数据决定哪些段有效，目录中可能存在待回收的旧段 |
| `snapshots/` | 冻结数据集的信号副本 | 多个版本可以引用同一份归档 |
| 外部 `catalog.db` | 可选的跨库登记 | `OpenWithCatalog` 核对持久化身份，单独复制一个库无法恢复完整共享关系 |

元数据 schema、EDB 文件版本和 Catalog 版本各自编号。迁移或复制使用[备份接口](operations/backup.md)。在 macOS 和 Linux 上保护库目录及 `meta`、`wal` 和 `sstables` 子目录，权限设为 `0700`。更改权限不会转换文件格式。

## 从入口追到实现 / Source map

| 任务 | 代码路径 |
| --- | --- |
| 打开、关闭和调用 | [Store](../pkg/storage/storage.go) · [原生绑定](../bindings/native) · [服务集成](../pkg/storage/integration.go) |
| 定义和校验 | [domain](../internal/domain) → [数据库操作](../internal/db) → [元数据事务](../internal/meta) |
| 写入与回放 | [批次校验](../internal/db/signal_write.go) → [内存代次](../internal/engine/memtable_manager.go) → [刷盘和恢复](../internal/db/recovery.go) |
| 段读取 | [EDBReader](../pkg/storage/edb.go) → [SSTable](../internal/sstable) → [Codec](https://github.com/EEG-DB/eegdb-codec) |
| 科研操作 | [登记](../pkg/storage/people.go) · [标注](../pkg/storage/annotations.go) · [复核](../pkg/storage/reviews.go) · [冻结](../pkg/storage/datasets.go) · [窗口](../pkg/storage/windows.go) |

从父目录将 Storage 与 Codec 加入同一个 Go 工作区。在 Storage 根目录运行 `go test ./...`。改动段布局时同时核对写入、重开、范围读和恢复测试。对外调用使用 `pkg/storage`。

A store owns the full directory. SQLite references select live segments. WAL checkpoints govern replay and snapshots may share archives. Use the public Go API or a native binding and keep external catalogs with deployment backups. The directory, segment and registry have separate format versions.

[文档目录 / Guides](README.md) · [LSM](engine/lsm.md) · [并发 / Concurrency](CONCURRENCY.md)
