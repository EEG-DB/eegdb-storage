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

索引区间使用 `[start, end)`。同一目录应由一个进程持有，使用后关闭 `Store`。通过 `Store` 访问事件和质量标注，以 `CheckIntegrity` 检查完整性。备份清单和恢复入口分别是 `ReadBackupManifest`、`RestoreBackup`。

Index ranges use `[start, end)`. A database directory should be held by one process at a time. Close `Store` when finished. Use Store for events, quality marks and `CheckIntegrity`. The module also provides `ReadBackupManifest` and `RestoreBackup`.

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

## 数据与边界 / Data and responsibilities

### 当前本地库行为

Storage 在打开数据库时锁定数据目录。同一目录只能由一个进程写入，数据库目录和元数据文件默认仅当前用户可访问。Study 持久化导入状态。Studio 上传时先标记为 importing，成功 flush 后标记为 ready，只有 ready Study 可以冻结。断点恢复会先重新进入 importing。

独立 Storage 库与服务器共享 Catalog 的身份范围不同，不能直接挂接到现有服务端 Catalog。将录音导入服务器时，在 Studio 连接服务端后重新导入原始 EDF、BDF、FIF 或 BIDS 数据。导入会创建服务端 Study 和信号数据。随后在服务端重新登记受试者归属。标注可先从 Studio 导出 JSON，再导入服务端并核对时间范围。身份映射不会自动从独立本地库合并到共享登记。

Go 的 [人员登记接口](docs/PEOPLE.md) 支持独立库和共享 Catalog。元数据版本 8 需要新建数据库，无法直接打开旧库或恢复旧格式备份。参见[冻结、窗口与恢复](docs/RESEARCH.md)。

The Go [identity registry](docs/PEOPLE.md) supports standalone and shared databases. Schema 8 requires a new database. See [research operations](docs/RESEARCH.md) for snapshot, binding and recovery examples.

- `Store` 独占数据库目录，维护 SQLite 元数据、WAL、MemTable 和不可变 EDB 段。`OpenEDB` 仅打开一个只读段。跨文件、未刷盘样本及标注请通过数据库读取。
- `SignalCoverage` 描述通道实际覆盖。需要在一次操作中保留所有通道的类型和缺口时使用 `QueryStudySignalSnapshot`。批量返回的紧凑数组不能单独区分缺失位置与真实零值。
- 研究标注有独立工作区和版本。质量标记与采集事件分别持久化。Storage 管理人员、审核与冻结，服务端管理权限和预算，Studio 执行文件转换、质检和信号分析。`test/bench/internal/ingest` 内的 EDF/BDF 导入用于基准。
- 从源码联调时，在父目录用 `go work use ./eegdb-storage ./eegdb-codec` 将两个仓库加入 Go 工作区。仓库内使用 `go test ./...` 验证。

`Store` owns a database directory with SQLite metadata, WAL, MemTables and immutable EDB segments. Open one read-only segment with `OpenEDB`. Use the database for cross-file queries, unflushed data and annotations. `SignalCoverage` describes occupied ranges. `QueryStudySignalSnapshot` preserves typed spans across channels in one operation. Packed values alone cannot locate gaps.

Working labels, saved revisions, quality marks and acquisition events have separate lifecycles. Saved annotation revisions retain the signal revision from which they were created. Storage owns registration, review and frozen datasets. The server controls permissions and budgets. Studio handles file conversion, quality detection and signal analysis. The EDF/BDF importer under `test/bench/internal/ingest` serves benchmark workloads. For source builds, add Storage and Codec to the parent workspace with `go work use ./eegdb-storage ./eegdb-codec`. Verify the checkout with `go test ./...`.

[文档 / Documentation](docs/README.md) · [C](bindings/c/README.md) · [Python](bindings/python/README.md) · [.NET](bindings/dotnet/README.md)
