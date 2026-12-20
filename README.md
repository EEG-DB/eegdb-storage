# eegdb-storage

本仓库提供可嵌入的 EEG/MEG 本地存储库。Go 模块根目录的 `Store` 是公共 API；`bindings/` 提供 C ABI、Python 和 .NET 封装。库本身不启动网络服务。本项目采用 [PolyForm Noncommercial 1.0.0](LICENSE) 或[商业授权](COMMERCIAL_LICENSE.md)。

This repository provides an embeddable local EEG/MEG storage library. `Store` at the Go module root is the public API. `bindings/` supplies the C ABI, Python, and .NET wrappers. Applications supply their own networking and authentication. This project is available under [PolyForm Noncommercial 1.0.0](LICENSE) or a separate [Commercial License](COMMERCIAL_LICENSE.md).

<a id="快速使用"></a>

## 快速使用 / Quick start

需要 Go 1.25 和支持 CGO 的 C 编译器。以下命令在一个新的 Go 项目目录中执行。Windows 上请在对应的 Go/CGO 工具链环境中运行。

Go 1.25 and a C compiler with CGO support are required. Run the following commands in a new Go project directory. On Windows, use an environment configured for Go and CGO.

```bash
go mod init example.com/eegdb-storage-demo
go get github.com/EEG-DB/eegdb-storage
```

把以下代码保存为 `main.go`，再运行 `CGO_ENABLED=1 go run .`。示例使用一个临时数据库目录，关闭并重新打开后应输出 `[1 2 3]`。

Save the following code as `main.go`, then run `CGO_ENABLED=1 go run .`. The example uses a temporary database directory. After closing and reopening it, the output should be `[1 2 3]`.

```go
package main

import (
    "context"
    "log"
    "os"

    storage "github.com/EEG-DB/eegdb-storage"
)

func main() {
    ctx := context.Background()
    dir, err := os.MkdirTemp("", "eegdb-storage-demo-")
    if err != nil {
        log.Fatal(err)
    }
    defer os.RemoveAll(dir)

    store, err := storage.Open(dir)
    if err != nil {
        log.Fatal(err)
    }

    study := &storage.Study{
        StudyID: "recording-1", Name: "Recording 1",
        Channels: []storage.ChannelDef{{
            ChannelID: 0, Label: "C3", SampleRate: 256,
            DataType: storage.DataTypeADC_RAW_INT16,
        }},
    }
    if err := store.CreateStudy(ctx, study); err != nil {
        log.Fatal(err)
    }
    batch, err := storage.NewSampleBatch(storage.DataTypeADC_RAW_INT16, []int16{1, 2, 3})
    if err != nil {
        log.Fatal(err)
    }
    if _, err := store.WriteContinuousBatch(ctx, study.StudyID, 0, 0, batch); err != nil {
        log.Fatal(err)
    }
    if err := store.Flush(ctx, study.StudyID); err != nil {
        log.Fatal(err)
    }
    if err := store.Close(); err != nil {
        log.Fatal(err)
    }

    store, err = storage.Open(dir)
    if err != nil {
        log.Fatal(err)
    }
    defer store.Close()

    values, err := store.ReadInt16ByIndex(ctx, study.StudyID, 0, 0, 3)
    if err != nil {
        log.Fatal(err)
    }
    log.Println(values)
}
```

索引区间使用 `[start, end)`。同一目录应由一个进程持有，使用后关闭 `Store`。公共 API 还包含 EDF/BDF 导出、事件、质量分析、完整性检查和备份。

Index ranges use `[start, end)`. A database directory should be held by one process at a time. Close `Store` when finished. The public API also covers EDF/BDF export, events, quality analysis, integrity checks, and backup.

### 批量读取 / Batch reads

`Store.ReadChannelsByIndex` 一次读取多个通道。假设通道 0 和 1 分别为 256 Hz 和 512 Hz，以下示例读取它们的第 2 秒。每个区间按相应通道的样本序号指定。结果以通道 ID 为键，跳过数据缺口，没有匹配样本的通道不返回。

`Store.ReadChannelsByIndex` reads multiple channels in one call. For channels 0 and 1 sampled at 256 Hz and 512 Hz, this example reads the interval from 1 to 2 seconds. Ranges use each channel’s own sample indices. Results are keyed by channel ID, skip gaps and omit channels without matching samples.

```go
samples, err := store.ReadChannelsByIndex(ctx, study.StudyID, map[uint16]storage.IndexRange{
    0: {Start: 256, End: 512},
    1: {Start: 512, End: 1024},
})
if err != nil {
    log.Fatal(err)
}
for id, values := range samples {
    log.Println(id, values.Count())
}
```

<a id="架构设计"></a>

### 文件上传与升级 / File uploads and upgrades

客户端解析 EDF/BDF，保留数字采样、校准参数、记录起点和事件。嵌入式应用调用 `CreateStudy`、`WriteContinuousBatch`、`AppendEvents` 和 `Flush`。网络客户端和本地 SDK 的样本都经过 WAL 和 MemTable。直接生成 SSTable 的导入器仅供 [Benchmark](docs/BENCHMARK.md) 使用。

本次变更移除了 Go、C、Python 和 .NET 的文件直导及任务接口。升级前请用旧版本完成或取消挂起的直导任务，升级时同步替换绑定和原生库。客户端上传检查点与旧版直导任务相互独立。

Clients parse EDF/BDF and preserve digital samples, calibration, recording time and events. Embedded callers use `CreateStudy`, `WriteContinuousBatch`, `AppendEvents` and `Flush`. Both remote and embedded writes use WAL and MemTable. Direct SSTable import is confined to [benchmarks](docs/BENCHMARK.md).

This release removes direct file import and job APIs from Go, C, Python and .NET. Complete or cancel pending direct imports with the old version before upgrading. Update the native library and bindings together. Client upload checkpoints are independent of legacy import jobs.

## 科研标注 / Research annotations

[使用示例和绑定接口](docs/ANNOTATIONS.md)涵盖通用点标注、区间标注、可编辑工作内容、显式版本保存和历史恢复。元数据格式为 v3，不支持直接打开 v2 数据库。请配套更新原生库和语言绑定。

[Study annotations](docs/ANNOTATIONS.md) support editable point and interval labels, explicit snapshots and restoration as a new revision. Metadata schema v3 cannot open v2 databases. Update the native library and bindings together.

## 架构设计 / Architecture

```text
Go Store API / bindings/native（C ABI）
  → internal/db（生命周期、写入、查询、flush、compaction）
    ├── internal/meta（SQLite 元数据和事务）
    ├── internal/engine（WAL、MemTable、恢复）
    ├── internal/sstable（.edb 文件、块和索引）
    ├── internal/ingest（EDF/BDF 导出）
    ├── internal/query、quality（查询和质量分析）
    └── internal/coldstorage、maintenance（冷存储和检查）
```

`internal/domain` 定义领域数据类型；`internal/storage` 保存内部记录模型。外部 Go 程序只导入模块根目录。压缩使用版本化 `eegdb-codec` 模块。语言绑定见 [C SDK](bindings/c/README.md)、[Python](bindings/python/README.md) 和 [.NET](bindings/dotnet/README.md)。

`internal/domain` defines the data type of the field; `internal/storage` saves a model for internal records. The external Go program only imports the module root directory. Compression uses versionation `eegdb-codec` modules. Language binding is available in [C SDK](bindings/c/README.md), [Python](bindings/python/README.md) and [.NET](bindings/dotnet/README.md).

<a id="磁盘存储结构"></a>

## 磁盘存储结构 / Disk Storage Structure

`storage.Open(path)` 打开的是可写数据库目录，单个 `.edb` 只是其中一个不可变 SSTable：

`storage.Open(path)` opens a writeable database directory, single `.edb`, but one of them is unalterable SSTable:

```text
<database>/
  meta/meta.db                SQLite 目录及索引
  wal/<study-id>/*.wal        按 Study 分组的日志
  wal/<study-id>/checkpoint  WAL 恢复进度
  sstables/                  不可变 .edb 段文件
```

SQLite 表保存 Study、采集元数据、属性、通道、事件、SSTable 引用、源文件、质量标注、科研标注集、工作标签、版本快照和待清理文件。WAL 保护尚未 flush 的采样，MemTable 保存活跃写入。`.edb` 包含 64 字节文件头、通道目录、压缩数据块及索引；具体布局由 `internal/sstable` 定义。compaction 合并段文件，旧文件由延迟 GC 清理。配置冷存储后可卸载并按需取回符合条件的段文件。

The SQLite table saves Study, Properties, Channels, Events, SSTable referencing, source file, quality annotations, research labels and revisions, and files pending cleanup. WAL protects samples that have not been flush, MemTable saves active writing. `.edb` contains 64 bytes headers, channel directories, compressed data blocks and indexes; specific layout is defined by `internal/sstable`. Compation merges sections with old files cleared by delayed GC. Configure cold storage to unmount and retrieve eligible paragraphs on demand.

<a id="代码流程"></a>

## 代码流程 / Code flow

1. **打开与恢复：** `storage.Open` 调用 `internal/db.Open`，打开 `meta/`、`wal/`、`sstables/`，加载元数据并恢复 WAL。<br>**Opens and recovers:** `storage.Open` Call `internal/db.Open`, open `meta/`, `wal/`, `sstables/`, loads metadata and restores WAL.
2. **写入：** `CreateStudy` 保存 Study 和通道；`WriteContinuousBatch` 写入 WAL 与 MemTable；`Flush` 构建 `.edb`，发布文件引用和写入水位，再推进 WAL checkpoint。<br>**writes:** `CreateStudy` Saves Study and Channels; `WriteContinuousBatch` Writes WAL and Memtable; `Flush` Builds `.edb` by publishing documents referencing and writing water levels to advance the Wall checkpoint.
3. **读取：** 查询使用 SQLite 中的文件引用定位 SSTable，结合活跃 MemTable，按索引读取并解码相关数据块。<br>**Reads:** query uses SSTable, a file reference in SQLite, to read and decode relevant data blocks by index, in conjunction with active Memtable.
4. **维护：** compaction 合并层级文件；删除和保留策略先变更元数据，再由 GC 清理文件。导出和质量分析分别由对应内部包处理。<br>**maintenance:** integration level files; removal and retention policies change metadata before GC clears the file. Export and quality analysis are processed by corresponding in-house packages, respectively.

并发和读取可见性见 [docs/CONCURRENCY.md](docs/CONCURRENCY.md)。构建语言绑定可运行 `./scripts/build_c_sdk.sh` 或 `./scripts/build_python_wheel.sh`。

See [docs/CONCURRENCY.md](docs/CONCURRENCY.md) for co-page and reading. Construct language binding to run `./scripts/build_c_sdk.sh` or `./scripts/build_python_wheel.sh`.

对指定目录中的 EDF/BDF 文件运行整文件压缩对比，可使用 `python3 scripts/benchmark.py /data/recordings`。它比较 LZ4、Gzip、Zstd、XZ 对原文件的压缩结果，以及 EEGDB Fast、Balanced、Smallest 导入后的有效 EDB 文件大小、写入和完整读取耗时。仅扫描目录的直接子文件，默认每项重复三次，自动生成 Markdown、CSV 和 JSON 报告。首次运行需安装 Python 的 `lz4` 和 `zstandard` 包。其他写入、查询、导入和 Compaction 基准仍使用 `python3 scripts/benchmark.py --output /tmp/storage-bench`。安装命令、计时边界和指标见 [基准指南](docs/BENCHMARK.md)。

Run `python3 scripts/benchmark.py /data/recordings` to compare whole-file LZ4, Gzip, Zstd and XZ compression against EEGDB Fast, Balanced and Smallest imports. It scans immediate EDF/BDF files, repeats each method three times by default, and reports live EDB size, write time and full-read time in Markdown, CSV and JSON. Install the Python `lz4` and `zstandard` packages first. The existing write, query, import and compaction benchmarks use `python3 scripts/benchmark.py --output /tmp/storage-bench`. See the [benchmark guide](docs/BENCHMARK.md) for setup and measurement details.

更多文档见 [文档索引](docs/README.md)。

More documents can be found in [文档索引](docs/README.md).
