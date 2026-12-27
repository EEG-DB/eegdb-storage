# EEGDB Storage

[English](README.en.md)

把一段 EEG 或 MEG 记录保存到应用自己的目录，关闭进程后按通道和时间读回。`eegdb-storage` 提供嵌入式数据库，也能在本地完成人员登记、标注复核和数据集冻结。应用负责用户身份与文件访问控制。多人通过网络共享时，使用 [EEGDB Server](https://github.com/EEG-DB/eeg-db)。

[中文使用指南](docs/zh-CN/README.md) · [安装](docs/zh-CN/get-started/installation.md) · [配置参考](docs/zh-CN/reference/config-options.md) · [Python](docs/zh-CN/reference/python.md) · [Go](docs/zh-CN/reference/go.md) · [C](bindings/c/README.md) · [.NET](bindings/dotnet/README.md)

## 选择读取方式

| 目标 | 入口 | 结果 |
| --- | --- | --- |
| 读写一份数据库 | `storage.Open(path)` | `Store` 合并内存和多个文件，管理元数据、标注与快照 |
| 读取一个只读信号段 | `storage.OpenEDB(path)` | [单个 EDB 文件](docs/zh-CN/internals/edb-format.md)的通道和样本 |
| 对齐有缺口的信号 | `Store.ReadWindows` | [按请求顺序返回窗口](docs/zh-CN/query-data/README.md)，用 `spans` 定位样本 |
| 重现实验 | `Store.Freeze` → `Store.ReadWindows` | [固定版本](docs/zh-CN/research/datasets.md)的成员、信号和所选标签 |

<a id="快速使用"></a>

## 第一次运行

按 [Go 示例](docs/zh-CN/get-started/go.md) 创建一条 256 Hz 的 C3 通道，写入三个样本，刷盘后重新打开临时库。预期读回 `[1 2 3]`。使用 Python 时，从[安装](docs/zh-CN/get-started/installation.md)开始，依次[保存第一条记录](docs/zh-CN/get-started/python.md)、[写入多通道](docs/zh-CN/write-data/README.md)、[查询缺口](docs/zh-CN/query-data/README.md)、[按 30 秒分窗](docs/zh-CN/tutorials/sleep-epochs.md)。

## 接下来

- [理解 Study、通道和时间](docs/zh-CN/concepts/data-model.md) · [追踪写入与恢复](docs/zh-CN/internals/write-path.md)
- [从身份登记到读窗](docs/zh-CN/tutorials/research-workflow.md) · [备份与校验](docs/zh-CN/manage/backup-restore.md)
- [衡量真实写入与文件压缩](docs/zh-CN/benchmarks/README.md) · [模块与源码](docs/zh-CN/internals/architecture.md)

[PolyForm Noncommercial 1.0.0](LICENSE) · [商业授权](COMMERCIAL_LICENSE.md)
