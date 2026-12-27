# EEGDB Storage 使用指南

[English](../en/README.md)

EEGDB Storage 在应用进程中读写 EEG 和 MEG 记录。桌面导入与阅览请用 [Studio](https://github.com/EEG-DB/eegdb-studio)，团队远程访问请用 [Server](https://github.com/EEG-DB/eeg-db)。

**第一次使用**　[安装](get-started/installation.md) → [Python](get-started/python.md) 或 [Go](get-started/go.md) → [写入信号](write-data/README.md) → [查询窗口](query-data/README.md)

| 章节 | 在这里可以做什么 |
| --- | --- |
| [快速入门](get-started/README.md) | 安装 SDK，写入三个样本并在重开数据库后核对。 |
| [核心概念](concepts/README.md) | 分清记录、通道、样本索引和采集时间。 |
| [写入数据](write-data/README.md) | 写入多通道样本与事件，处理失败和续传。 |
| [查询数据](query-data/README.md) | 按索引或时间读窗，保留缺口和真实零值。 |
| [科研数据管理](research/README.md) | 核对人员、标注与复核结果，冻结训练输入。 |
| [数据库管理](manage/README.md) | 配置写入策略，验证备份，定位运行问题。 |
| [参考手册](reference/README.md) | 查找参数、接口、数据类型和错误码。 |
| [应用教程](tutorials/README.md) | 按 30 秒分窗，从两条记录建立可复现的数据集。 |
| [引擎原理](internals/README.md) | 跟踪一次写入如何进入日志、内存和信号段。 |
| [性能基准](benchmarks/README.md) | 区分应用写入与文件直导，复现实验并解读结果。 |

**常用参考**　[配置参数](reference/config-options.md) · [错误码](reference/error-codes.md) · [备份与恢复](manage/backup-restore.md) · [Python](reference/python.md) · [Go](reference/go.md)

[项目首页](../../README.md) · [旧路径对照和维护说明](contributing.md)
