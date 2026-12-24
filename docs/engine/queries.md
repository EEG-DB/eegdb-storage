# 读出信号并保留缺口 / Querying sparse signals

假设请求 `[1,5)`，返回 `samples = [12, 0, -8]`，`spans = [1,3), [4,5)`。三个值占据四个位置。

| 原始索引 | 1 | 2 | 3 | 4 |
| --- | ---: | ---: | ---: | ---: |
| 值 | 12 | 0 | 缺失 | −8 |
| 有效掩码 | 1 | 1 | 0 | 1 |

依次取每个 span 长度对应的样本，写入从 `span.start - idx_start` 开始的位置。索引 2 的零参与运算，索引 3 的缺口中断连续段。滤波、差分与插值应显式处理这个边界。

## 按用途选择接口 / Select a read

| Go 调用 | 适合 | 边界 |
| --- | --- | --- |
| `ReadInt16ByIndex` 等类型方法 | 单通道紧凑值 | 已知类型，单凭数组无法定位缺口 |
| `ReadChannelsByIndex` | 各通道独立索引范围 | 没有匹配样本的通道可缺席，覆盖另查 `SignalCoverage` |
| `QueryStudySignalSnapshot` | 一条记录所有通道的一致视图 | 相同索引边界，保留类型和缺口，持有[独占操作锁](../CONCURRENCY.md) |
| `ReadWindows` | 跨记录批量读取或重现实验 | 空快照 ID 查询实时记录，指定 ID 读取[冻结副本](../research/datasets.md) |

## 计划一个批次 / Plan a batch

每批 1–256 窗。每窗给出 Study 和不重复的同频通道，任选 `idx_start/idx_end` 或相对微秒 `start_us/end_us`。时间上下界都向上取整到对应采样位置。要求有限、非空、左闭右开的范围。混合采样率时按频率分窗，给出相同的时间范围。

`WindowCost` 可预估预算。两个通道各请求 512 点，重复两窗会计入 2048 点，缺口不会降低请求成本。返回值保留请求顺序，`sample_count` 统计实际样本。`physical=true` 对 INT16 和 INT24 使用通道标定转换为物理量。读取实时窗口时并发写入可能发生在两窗之间。

## 引擎如何找到样本 / Read path

读者先捕获内存代次，再取当前文件清单，筛选相交段和通道块，按写入顺序合并相同索引上的值。先发布段再释放对应内存代次，保证跨刷盘读取时不会漏掉整代。读取冻结窗口走独立归档，归档损坏时返回冲突。

Use half-open index bounds or relative microseconds. Group equal-rate channels in each window and scatter compact values by span. The budget counts requested positions, including holes and repeated windows. Freeze inputs before comparing experiments across runs.

[窗口规划 / Planner](../../internal/db/windows.go) · [区间合并 / Spans](../../internal/db/span_query.go) · [文档目录 / Guides](../README.md)
