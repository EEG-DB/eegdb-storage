# EEGDB Storage 使用指南 / Embedded database guides

第一次接入时，先[写入并读回三个样本](quickstart.md)，再用[数据模型](data-model.md)判断一个数字代表采样位置、相对时间还是采集时间。

## 应用开发 / Build an application

| 我想做什么 / Task | 阅读顺序 / Guides |
| --- | --- |
| 在应用中打开数据库 / Embed | [Go](quickstart.md) · [Python](../bindings/python/README.md) · [C](../bindings/c/README.md) · [.NET](../bindings/dotnet/README.md) |
| 保存与查询 / Record and read | [通道、事件与质量 / Model](data-model.md) → [窗口、标定与缺口 / Queries](engine/queries.md) |
| 组织科研数据 / Prepare a cohort | [完整示例与绑定 / Workflow](RESEARCH.md) → [人员与 Catalog / People](PEOPLE.md) → [查重 / Fingerprints](research/fingerprint.md) |
| 管理标签 / Manage labels | [工作区与版本 / Annotations](ANNOTATIONS.md) → [发布与盲标 / Reviews](research/reviews.md) |
| 固定训练输入 / Freeze inputs | [冻结与复查 / Datasets](research/datasets.md) → [校验、备份与恢复 / Recovery](operations/backup.md) |

## 引擎开发 / Understand the engine

1. [架构与源码入口 / Architecture](architecture.md) 说明目录归属与模块分工。
2. [LSM 写入和恢复 / Write path](engine/lsm.md) 追踪同一批数据从 WAL 到 L0、压实和回收。
3. [EDB 文件 / Segment layout](engine/edb.md) 解释通道、块、索引和 Codec 的关系。
4. [并发与一致性 / Consistency](CONCURRENCY.md) 定义读写可见性、句柄和文件回收边界。

[已有基准资料 / Benchmarks](BENCHMARK.md) · [测试目录 / Test suite](../test/bench/README.md)

[返回项目 / Storage](../README.md) · [系统架构 / System](https://github.com/EEG-DB/.github/blob/main/docs/architecture.md)
