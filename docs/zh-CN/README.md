# EEGDB Storage 使用指南

[English](../en/README.md)

把脑电或脑磁记录保存在本地目录，用通道和时间范围读回样本。应用进程直接打开目录。只想查看 EDF/BDF 文件时可用 [Studio](https://github.com/EEG-DB/eegdb-studio)，多个用户通过网络共享数据时用 [Server](https://github.com/EEG-DB/eeg-db)。

**第一次使用**　[选择并安装 SDK](install.md) → [保存第一条记录](first-recording.md) → [写入两条通道](write.md) → [读出缺口](query.md) → [按 30 秒分窗](epochs.md)

## 按任务查找

| 我想做什么 | 从这里开始 |
| --- | --- |
| 理解一晚记录的结构 | [数据模型](../data-model.md) · [采样率、索引和时间](query.md) |
| 接入采集设备或导入记录 | [批量写入、事件、失败续传](write.md) |
| 选择查询接口 | [按索引或时间读取](query.md) · [并发读写](../CONCURRENCY.md) |
| 组织同一受试者的多晚记录 | [人员登记和纠错](../PEOPLE.md) · [查重](../research/fingerprint.md) |
| 管理人工分期 | [标注和版本](../ANNOTATIONS.md) · [盲标与复核](../research/reviews.md) |
| 固定训练和测试输入 | [运行完整示例](../RESEARCH.md) · [冻结范围](../research/datasets.md) |
| 管理数据库 | [设置写入策略](configuration.md) · [备份、恢复和格式兼容](manage.md) |
| 诊断性能或错误 | [调整与测量](performance.md) · [故障排查和错误码](troubleshooting.md) |

## 参考手册

[Python](python.md) · [Go](go.md) · [C](../../bindings/c/README.md) · [.NET](../../bindings/dotnet/README.md) · [配置参数](configuration.md) · [科研 JSON 操作](../RESEARCH.md#binding-contract)

## 引擎内部与实验

- [源码和目录](../architecture.md) → [WAL、内存表与压实](../engine/lsm.md) → [EDB 文件](../engine/edb.md) → [查询路径](../engine/queries.md)
- [基准方法](../BENCHMARK.md) · [共享 Huffman 导入实验](../SHARED_HUFFMAN.md) · [压缩结果](../COMPRESSION_V2.zh-CN.md) · [分组数据](../COMPRESSION_P0_P1.zh-CN.md)

[项目首页](../../README.md) · [文档维护](../contributing.md)
