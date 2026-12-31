# 存储引擎原理

[文档目录](../../../README.md#文档目录) · [English](../../en/internals/README.md)

先看[架构与目录](architecture.md)，再跟踪同一批样本在数据库中的位置。

1. [写入路径](write-path.md)解释 WAL 同步、内存表切换、发布和恢复。
2. [EDB 格式](edb-format.md)说明块、通道索引与编码边界。
3. [查询路径](read-path.md)解释规划预算与内存、文件合并。
4. [并发与一致性](concurrency.md)说明读写可见性、句柄和文件回收时机。
5. [L0 动态分块优化方案](block-planning-proposal.md)记录整数刷盘的实验结果、拟议算法和验收标准。

应用端选择编码请看[参数参考](../reference/config-options.md)。共享模型的导入实验见[基准章节](../benchmarks/shared-huffman.md)。
