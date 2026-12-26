# EEGDB Storage

把一段 EEG 或 MEG 记录保存到应用自己的目录，关闭进程后按通道和时间读回。`eegdb-storage` 提供嵌入式数据库，也能在本地完成人员登记、标注复核和数据集冻结。应用负责用户身份与文件访问控制。多人通过网络共享时，使用 [EEGDB Server](https://github.com/EEG-DB/eeg-db)。

EEGDB Storage is an embedded database for EEG and MEG. Open a directory in your process, write typed samples, recover gaps on read and freeze reviewed data for experiments. One process owns the directory at a time.

[文档目录 / Guides](docs/README.md) · [单库配置](docs/configuration.md) · [Go](docs/quickstart.md) · [Python](bindings/python/README.md) · [C](bindings/c/README.md) · [.NET](bindings/dotnet/README.md)

## 选择读取方式 / Choose a reader

| 目标 / Goal | 入口 / API | 结果 / Result |
| --- | --- | --- |
| 读写一份数据库 / Work with a database | `storage.Open(path)` | `Store` 合并内存和多个文件，管理元数据、标注与快照 |
| 读取一个只读信号段 / Inspect a segment | `storage.OpenEDB(path)` | [单个 EDB 文件](docs/engine/edb.md)的通道和样本 |
| 对齐有缺口的信号 / Align sparse signals | `Store.ReadWindows` | [按请求顺序返回窗口](docs/engine/queries.md)，用 `spans` 定位样本 |
| 重现实验 / Reproduce an experiment | `Store.Freeze` → `Store.ReadWindows` | [固定版本](docs/research/datasets.md)的成员、信号和所选标签 |

<a id="快速使用"></a>

## 第一次运行 / First run

按 [Go 示例](docs/quickstart.md) 创建一条 256 Hz 的 C3 通道，写入三个样本，刷盘后重新打开临时库。预期读回 `[1 2 3]`。使用 Python 时，从[安装本机绑定](bindings/python/README.md#build-and-install)开始。

Use the Go walkthrough to write and reopen a temporary recording. The same database can later be opened by a matching native binding after the original handle closes. Keep the entire directory private, including backups and private annotations.

## 接下来 / Next steps

- [理解 Study、通道和时间 / Data model](docs/data-model.md) · [追踪写入与恢复 / Write path](docs/engine/lsm.md)
- [从身份登记到读窗 / Research workflow](docs/RESEARCH.md) · [备份与校验 / Recovery](docs/operations/backup.md)
- [衡量真实写入与文件压缩 / Benchmarks](docs/BENCHMARK.md) · [模块与源码 / Architecture](docs/architecture.md)

[PolyForm Noncommercial 1.0.0](LICENSE) · [商业授权 / Commercial license](COMMERCIAL_LICENSE.md)
