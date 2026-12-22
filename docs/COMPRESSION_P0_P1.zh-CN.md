# 分组测量与编码选择 / Cohorts and encoding choices

下表按数据集拆分[83 份记录的测量](COMPRESSION_V2.zh-CN.md)。不同通道的采样率、电平分布和跨通道相关性会影响编码选择。按同一批输入比较档位和时间上限。

算法表按每轮直接落盘的通道块计数。含相应帧或分区即计入该列，同一列每块只计一次。嵌套载荷内部不展开。命中数不能推算各算法节省的字节。

单线程 SIMD 测量使用 Intel Core i9-12900H，`GODEBUG=cpu.avx2=off` 或 `on`，每组 5 次，每次 150 ms。数值为合成信号操作耗时中位数。

| 上限 / s | 档位 / Profile | 数据集 / Cohort (n) | EDB MB | 导入 / Import s |
| --- | --- | --- | --- | --- |
| 10 | balanced | chbmit（5） | 80.389 | 2.00 |
| 10 | balanced | eegmmidb（70） | 61.633 | 3.10 |
| 10 | balanced | sleep-edfx（3） | 209.092 | 5.64 |
| 10 | balanced | 实测 EEG / Recorded EEG (5) | 20.878 | 0.53 |
| 10 | smallest | chbmit（5） | 76.304 | 4.27 |
| 10 | smallest | eegmmidb（70） | 55.865 | 7.00 |
| 10 | smallest | sleep-edfx（3） | 207.141 | 9.24 |
| 10 | smallest | 实测 EEG / Recorded EEG (5) | 20.770 | 1.59 |
| 30 | balanced | chbmit（5） | 78.895 | 1.67 |
| 30 | balanced | eegmmidb（70） | 59.767 | 3.79 |
| 30 | balanced | sleep-edfx（3） | 205.141 | 4.85 |
| 30 | balanced | 实测 EEG / Recorded EEG (5) | 20.040 | 0.66 |
| 30 | smallest | chbmit（5） | 74.901 | 3.86 |
| 30 | smallest | eegmmidb（70） | 54.495 | 7.48 |
| 30 | smallest | sleep-edfx（3） | 202.417 | 8.64 |
| 30 | smallest | 实测 EEG / Recorded EEG (5) | 19.881 | 2.66 |

## 编码命中 / Block counts

| s | Profile | 字典 / Dictionary | Rice zero runs | rANS | Dual Graph Rice | 低位移除 / Shift |
| --- | --- | --- | --- | --- | --- | --- |
| 10 | fast | 0 | 0 | 0 | 0 | 3109 |
| 10 | balanced | 11145 | 214 | 0 | 0 | 165 |
| 10 | smallest | 11100 | 113 | 3323 | 28217 | 1694 |
| 30 | balanced | 3773 | 207 | 0 | 0 | 40 |
| 30 | smallest | 3689 | 98 | 1432 | 12634 | 146 |

## SIMD

| 操作 / Operation | AVX2 off µs | AVX2 on µs | 减少 / Reduction |
| --- | --- | --- | --- |
| Delta pack 10,000 | 24.884 | 19.456 | 21.8% |
| Rice estimate 256 | 1.422 | 0.848 | 40.4% |
| Rice encode 256 | 2.476 | 1.860 | 24.9% |
| Rice estimate 4,096 | 29.015 | 19.525 | 32.7% |
| Rice encode 4,096 | 45.293 | 35.276 | 22.1% |

## English

Cohort rows break down the linked 83-recording benchmark. Compare profiles with the same input and window limits. The selection table counts each directly stored channel block at most once per feature when it contains a matching frame or partition. Nested codecs are excluded. Counts do not measure attributable savings.

The single-thread test uses an Intel Core i9-12900H with AVX2 disabled or enabled. Each value is the median of five 150 ms runs on synthetic signals. The timings exclude parsing and disk I/O.
