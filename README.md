# EEGDB Storage

[English](README.en.md) · [快速开始](#快速开始) · [文档目录](#文档目录) · [性能测量](#性能测量)

**EEGDB Storage 是面向脑电、脑磁及多通道生理信号的嵌入式数据库。** 在应用进程中打开一个目录，即可保存原始样本、按时间读取波形、复核标注并冻结科研数据集。无需单独启动数据库服务。

[Python](docs/zh-CN/reference/python.md) · [Go](docs/zh-CN/reference/go.md) · [C](bindings/c/README.md) · [.NET](bindings/dotnet/README.md) · [安装指南](docs/zh-CN/get-started/installation.md)

## 为什么使用 EEGDB Storage

假设你要从八小时的睡眠记录中读取第 101 个 30 秒窗口。C3 的采样率为 256 Hz，眼电为 512 Hz，两条通道分别应有 7,680 和 15,360 个样本。如果 C3 中途漏采一秒，直接拼接剩余样本会让后面的波形与眼电、睡眠分期错位。

用同一时间范围为两种采样率分别请求窗口。Storage 返回实际样本和有效区间 `spans`，应用据此对齐波形、生成掩码或排除该窗口。真实的零值仍是有效样本。

| 使用场景 | 存储选择 | 需要考虑的事情 |
| --- | --- | --- |
| 与采集设备和其他软件交换数据 | EDF/BDF | 保留源文件及其头信息，跨记录检索和标注历史由应用管理。 |
| 保存实验自定义的多维数组 | HDF5 | 自行设计数据集布局、分块、时间坐标和版本关系。 |
| 按时间戳聚合指标 | 通用时序数据库 | 根据具体产品设计采样通道、标定和科研标注的表示方式。 |
| 按记录读波形并复现实验 | EEGDB Storage | 通道定义、覆盖范围、标注修订和数据集快照共用一套接口。 |

## 核心能力

- **信号写入**　按通道保存 INT16、INT24、FLOAT32、FLOAT64 或 INT64 样本。不同通道可以使用不同采样率。批量写入后可逐通道核对覆盖范围。
- **窗口查询**　按样本索引或相对微秒读取，按请求顺序返回窗口。带标定信息的 INT16 和 INT24 通道可读出物理量。
- **采集与质控**　单独保存触发事件和通道质量标记。标记平线或伪迹后仍可核对原始波形。
- **科研协作**　登记人员、检查重复记录、保存标注修订、开展盲标与复核，按发布版本冻结训练输入。
- **维护与恢复**　通过写前日志恢复写入，用备份接口迁移数据库，恢复后检查信号覆盖和归档完整性。

## 系统架构

Go 应用直接调用 `pkg/storage`。Python、C 和 .NET 通过原生库使用同一存储引擎。一个进程持有数据库目录，进程内共享实例。应用负责身份认证和文件访问控制。

```mermaid
flowchart TD
    G[Go] --> S[Store]
    B[Python / C / .NET] --> N[Native library] --> S
    S --> M[SQLite metadata]
    S --> W[WAL and MemTables]
    W --> E[EDB segments]
    E <--> C[EEGDB Codec]
    S --> A[Frozen archives]
    S --> P[Local registry or shared Catalog]
```

## 数据模型

一晚监测通常对应一条 `Study`。同一受试者第二晚的记录使用新的 Study ID，通过人员登记关联。通道 ID 只在所属记录内有意义，编号 0 有效。

```mermaid
flowchart LR
    D[Database] --> A[Study 1]
    D --> B[Study 2]
    P[Person] --> A
    P --> B
    A --> C[Channels]
    C --> S[Samples]
    C --> Q[Quality marks]
    A --> E[Events]
    A --> L[Annotation sets] --> R[Revisions]
    D --> F[Dataset snapshot]
    F --> H[Archived signals]
    F --> V[Selected published labels]
```

| 对象 | 时间坐标 | 示例 |
| --- | --- | --- |
| 信号与质量标记 | 通道样本索引 | 256 Hz 下，第 2 秒为 `[256, 512)`。 |
| 研究标注与时间窗口 | 从记录起点算起的微秒 | 同一秒对应 `[1000000, 2000000)`。 |
| 采集事件 | 采集时钟 | 减去记录起点后再与窗口对齐。 |

## 存储引擎

`Storage(path)` 或 `storage.Open(path)` 打开整个数据库。一个库可以包含多条记录，一条记录的样本也可以分布在多个文件中。

```text
my-database/
├── meta/
│   └── meta.db
├── wal/
├── sstables/
│   └── *.edb
└── snapshots/
```

1. **写入**　引擎将批次写入 `wal/` 并更新内存表。相同索引有多次写入时，后写的样本生效。
2. **刷盘**　内存表生成不可变的 EDB 段。`meta/meta.db` 记录通道定义、有效段引用和标注。后台压实合并段文件。
3. **查询**　引擎合并内存与磁盘中匹配范围的样本。只需检查一个段时，可用 `EDBFile` 或 `storage.OpenEDB` 只读打开它。
4. **冻结**　`snapshots/` 保留实验使用的信号副本。迁移整个库时使用[备份与恢复](docs/zh-CN/manage/backup-restore.md)，仅复制 EDB 文件会遗漏元数据和标注。

## 信号压缩

引擎按块无损压缩信号。`fast`、`balanced` 和 `smallest` 会按块选择编码算法。时间范围查询通过索引定位相交的块，再解码所需数据。块时长影响压缩率和短窗口的解码工作量，建议用实际查询范围测试。

无损校验针对原始数字样本。若需要逐字节还原 EDF/BDF 文件，请保留原文件。

## 性能测量

以下结果来自 79 份 INT16 EDF 和 4 份 INT24 BDF，共 1,064,290,240 字节数字信号。测试环境为 Windows amd64、Go 1.26.12、CGO、`GOMAXPROCS=8`，关闭共享 Huffman。耗时为两轮平均。

| 上限（秒） | 档位 | EDB MB | 倍数 | 导入（秒） | 读与校验（秒） | 累计分配（GB） |
| --- | --- | --- | --- | --- | --- | --- |
| 10 | fast | 551.940 | 1.928× | 5.92 | 1.554 | 1.726 |
| 10 | balanced | 371.992 | 2.861× | 11.27 | 3.869 | 2.097 |
| 10 | smallest | 360.080 | 2.956× | 22.10 | 4.507 | 4.702 |
| 30 | balanced | 363.842 | 2.925× | 10.96 | 3.848 | 2.910 |
| 30 | smallest | 351.693 | 3.026× | 22.64 | 4.493 | 6.289 |

在这组记录上，10 秒 `fast` 导入最快，30 秒 `smallest` 生成的段最小。压缩倍率为数字信号字节数除以含索引和校验的完整 EDB 大小，其他目录文件另计。

**测试边界**　整文件直导跳过 WAL 和内存表。读取耗时含逐样本校验。评估应用写入请运行 `BenchmarkStorageWriteFlush`，评估窗口查询请运行读取基准。

[测量报告](docs/zh-CN/benchmarks/compression-results.md) · [复现步骤](docs/zh-CN/benchmarks/README.md) · [应用性能测量](docs/zh-CN/manage/performance.md)

<a id="快速使用"></a>

## 快速开始

### Python

按[安装指南](docs/zh-CN/get-started/installation.md)安装 Python 3.10+ 对应的 wheel。下面的程序仅使用合成数据，退出后自动删除临时库。

<!-- run -->
```python
from tempfile import TemporaryDirectory
from eegdb_storage import Storage

with TemporaryDirectory() as path:
    with Storage(path) as db:
        db.create_study(dict(study_id="night-1", channels=[
            dict(channel_id=0, label="C3", sample_rate=256, data_type=1)
        ]))
        db.write_int16("night-1", 0, 0, [0] * (10 * 256))
        db.write_int16("night-1", 0, 11 * 256, [12] * (19 * 256))
        db.flush("night-1")

    with Storage(path) as db:
        window, = db.read_windows([dict(
            study_id="night-1", channels=[0], start_us=0, end_us=30_000_000
        )])
        channel, = window["channels"]
        spans = [(s["start"], s["end"]) for s in channel["spans"]]
        assert spans == [(0, 2560), (2816, 7680)]
        assert channel["samples"][0] == 0
        assert channel["sample_count"] == 7424
        print(channel["sample_count"], spans)
```

输出 `7424 [(0, 2560), (2816, 7680)]`。前十秒的零值全部保留，第 10 至 11 秒缺失的 256 点没有被补零。查看[如何按有效区间恢复时间轴](docs/zh-CN/query-data/README.md)。

### Go

准备 Go 1.25 和支持 CGO 的 C 编译器。按 [Go 入门](docs/zh-CN/get-started/go.md)配置工作区，将程序保存为 `main.go`，运行 `CGO_ENABLED=1 go run .`。

<!-- run: [1 2 3] -->
```go
package main

import (
    "context"
    "log"
    "os"

    storage "github.com/EEG-DB/eegdb-storage/pkg/storage"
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
    if n, err := store.WriteContinuousBatch(ctx, study.StudyID, 0, 0, batch); err != nil || n != 3 {
        log.Fatalf("wrote %d samples, error %v", n, err)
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

    values, err := store.ReadInt16ByIndex(ctx, study.StudyID, 0, 0, 3)
    if err != nil {
        log.Fatal(err)
    }
    log.Println(values)
    if err := store.Close(); err != nil {
        log.Fatal(err)
    }
}
```

重新打开后读出 `[1 2 3]`。区间 `[0, 3)` 包含前三个样本。长期保存时请使用专用目录，并去掉临时目录清理操作。

## 数据库配置

配置保存在各自的数据库中。下面的示例先保存压缩策略和块时长上限，再临时覆盖压缩策略，最后重新打开库核对保存值。

<!-- run -->
```python
from tempfile import TemporaryDirectory
from eegdb_storage import Storage

with TemporaryDirectory() as path:
    with Storage(path) as db:
        db.set_config("compression", "balanced", persist=True)
        db.set_config("max_block_duration_ms", 60000, persist=True)
    with Storage(path, options={"compression": "fast"}) as db:
        assert db.get_config("compression") == "fast"
    with Storage(path) as db:
        assert db.get_config("compression") == "balanced"
        assert db.get_config("max_block_duration_ms") == 60000
```

引擎默认使用 `lz4` 和 1,000 毫秒。示例中的 60,000 毫秒限制单个块的时长，刷盘间隔由 `flush_interval` 单独控制。修改压缩参数不会重写已有文件。

[配置优先级与重置](docs/zh-CN/manage/configuration.md) · [全部参数与单位](docs/zh-CN/reference/config-options.md)

## 科研数据管理

以睡眠分期模型为例，复现实验需要记录哪些人进入了训练集、使用哪次信号修订，以及采用哪一版分期结果。

1. [登记人员](docs/zh-CN/research/people.md)并[查重](docs/zh-CN/research/duplicates.md)。把同一人的多晚记录放在同一分组，避免训练集与测试集共享受试者。
2. [记录质量问题](docs/zh-CN/research/quality.md)，为每位标注者保存[标注修订](docs/zh-CN/research/annotations.md)，再[发布复核结果](docs/zh-CN/research/reviews.md)。信号改变后需重新核验标注。
3. [冻结数据集](docs/zh-CN/research/datasets.md)。指定成员、分组和选用的已发布修订，保存返回的 `snapshot_id`。后续修改实时记录不会改变已冻结的信号。
4. 训练和评估时使用同一个快照 ID [按 30 秒读窗](docs/zh-CN/tutorials/sleep-epochs.md)。若分析依赖采集事件、质量记录或预处理规则，须另外保存这些输入。

[运行完整的 Python 冻结示例](docs/zh-CN/tutorials/research-workflow.md)

## 文档目录

| 章节 | 在这里可以做什么 |
| --- | --- |
| [快速入门](docs/zh-CN/get-started/README.md) | 安装 SDK，写入三个样本并在重开数据库后核对。 |
| [核心概念](docs/zh-CN/concepts/README.md) | 分清记录、通道、样本索引和采集时间。 |
| [写入数据](docs/zh-CN/write-data/README.md) | 写入多通道样本与事件，处理失败和续传。 |
| [查询数据](docs/zh-CN/query-data/README.md) | 按索引或时间读窗，保留缺口和真实零值。 |
| [科研数据管理](docs/zh-CN/research/README.md) | 核对人员、标注与复核结果，冻结训练输入。 |
| [数据库管理](docs/zh-CN/manage/README.md) | 配置写入策略，验证备份，定位运行问题。 |
| [参考手册](docs/zh-CN/reference/README.md) | 查找参数、接口、数据类型和错误码。 |
| [应用教程](docs/zh-CN/tutorials/README.md) | 按 30 秒分窗，从两条记录建立可复现的数据集。 |
| [引擎原理](docs/zh-CN/internals/README.md) | 跟踪一次写入如何进入日志、内存和信号段。 |
| [性能基准](docs/zh-CN/benchmarks/README.md) | 区分应用写入与文件直导，复现实验并解读结果。 |

**常用参考**　[配置参数](docs/zh-CN/reference/config-options.md) · [错误码](docs/zh-CN/reference/error-codes.md) · [备份与恢复](docs/zh-CN/manage/backup-restore.md) · [Python](docs/zh-CN/reference/python.md) · [Go](docs/zh-CN/reference/go.md)

## EEGDB 生态

| 组件 | 何时使用 |
| --- | --- |
| [Codec](https://github.com/EEG-DB/eegdb-codec) | 在自己的文件格式中使用信号编码和解码算法。 |
| [Storage](pkg/storage) | 在本地应用或分析脚本中直接打开数据库。 |
| [Server](https://github.com/EEG-DB/eeg-db) | 统一管理多个数据库、账户和远程访问权限。 |
| [Studio](https://github.com/EEG-DB/eegdb-studio) | 在桌面导入 EDF/BDF、浏览波形并标注记录。 |

## 开发与测试

按 [Go 工作区说明](docs/zh-CN/get-started/go.md)准备 Storage 和 Codec。在 Storage 根目录运行测试。执行文档示例前安装 Python wheel 和 NumPy。

```bash
go test ./...
python3 scripts/check_docs.py --examples
```

[源码导览](docs/zh-CN/internals/architecture.md) · [维护文档与旧路径对照](docs/zh-CN/contributing.md)

## 授权协议

[PolyForm Noncommercial 1.0.0](LICENSE) · [商业授权](COMMERCIAL_LICENSE.md)
