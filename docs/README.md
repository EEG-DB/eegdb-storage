# EEGDB Storage 文档

[English](en/README.md)

[中文使用指南](zh-CN/README.md) · [安装](zh-CN/install.md) · [快速开始](zh-CN/first-recording.md) · [配置参数](zh-CN/configuration.md) · [常见问题](zh-CN/troubleshooting.md)

从合成睡眠记录开始，依次[写入多通道](zh-CN/write.md)、[定位缺口](zh-CN/query.md)、[按 30 秒分窗](zh-CN/epochs.md)。

## 应用开发

| 我想做什么 | 阅读顺序 |
| --- | --- |
| 在应用中打开数据库 | [Go](quickstart.md) · [Python](../bindings/python/README.md) · [C](../bindings/c/README.md) · [.NET](../bindings/dotnet/README.md) |
| 保存与查询 | [通道、事件与质量](data-model.md) → [窗口、标定与缺口](engine/queries.md) |
| 组织科研数据 | [完整示例与绑定](RESEARCH.md) → [人员与 Catalog](PEOPLE.md) → [查重](research/fingerprint.md) |
| 管理标签 | [工作区与版本](ANNOTATIONS.md) → [发布与盲标](research/reviews.md) |
| 固定训练输入 | [冻结与复查](research/datasets.md) → [校验、备份与恢复](operations/backup.md) |

## 引擎开发

1. [架构与源码入口](architecture.md) 说明目录归属与模块分工。
2. [LSM 写入和恢复](engine/lsm.md) 追踪同一批数据从 WAL 到 L0、压实和回收。
3. [EDB 文件](engine/edb.md) 解释通道、块、索引和 Codec 的关系。
4. [并发与一致性](CONCURRENCY.md) 定义读写可见性、句柄和文件回收边界。

[共享 Huffman 实验](SHARED_HUFFMAN.md) · [已有基准资料](BENCHMARK.md) · [测试目录](../test/bench/README.md)

[返回项目](../README.md) · [系统架构](https://github.com/EEG-DB/.github/blob/main/docs/architecture.md)
