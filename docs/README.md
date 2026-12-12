<a id="eegdb-storage-文档"></a>

# eegdb-storage 文档 / eegdb-storage documentation

- [项目边界与代码调用链](CODE_CALL_CHAIN.zh-CN.md)<br>[Project boundaries and code call chains](CODE_CALL_CHAIN.zh-CN.md)
- [并发与读取可见性](CONCURRENCY.md)<br>[Concurrency and read visibility](CONCURRENCY.md)
- [共享 Huffman 导入](SHARED_HUFFMAN.md)<br>[Shared Huffman import](SHARED_HUFFMAN.md)
- [存储基准](BENCHMARK.md)：写入、持久化查询、导入和 Compaction。<br>[Storage benchmarks](BENCHMARK.md): writes, persisted queries, imports and compaction.

存储目录、Go 读写示例及语言绑定入口见 [项目 README](../README.md)。

See the [project README](../README.md) for the storage layout, Go read/write example, and language bindings.

## 动态存储窗口 / Dynamic storage windows

实时刷盘用 `FlushAutoWindowDuration` 和 `WindowDurationMs`，EDF/BDF 导入用 `ImportAutoWindowDuration` 和 `ImportWindowDurationMs`。自动模式把时长当作上限。实时默认关闭、上限 1 秒。要观察多秒块，可开启并设为 30000 毫秒。导入默认开启、上限 10 秒。合并时只要有一个输入使用动态窗口，输出就在目标层的时长上限内重新分析。

Realtime flushes use `FlushAutoWindowDuration` and `WindowDurationMs`. EDF/BDF imports use `ImportAutoWindowDuration` and `ImportWindowDurationMs`. In automatic mode the duration caps each block. Realtime defaults to off with a one-second cap. Enable it with a 30000 ms cap to allow longer blocks. Import defaults to on with a ten-second cap. Compaction replans under the output cap if any input uses dynamic windows.

数值通道按统一时间轴每 250 毫秒统计一次。相邻时间片各至少 8 点才投票。平均绝对差值变化超过 5 倍，或边界跳变超过两侧较大平均绝对差值的 16 倍，记为变化。至少三分之一有效通道变化，或累计估值达到 256 KiB，建议切块。通常两侧至少留 1 秒，刷盘、记录批次、缺口、时长上限和尾块可缩短窗口。预估大小是软目标。单通道可在块内独立尝试无损分段，计入每段 9 字节头后更小才采用。

Numeric channels share a 250 ms analysis clock. Both adjacent tiles need at least eight samples to vote. A change means a greater than fivefold shift in mean absolute first difference or a boundary jump exceeding 16 times the larger mean. One third of eligible channels voting for change or an estimated 256 KiB triggers a proposed cut. The planner normally reserves a second on both sides. Flushes, record batches, gaps, caps and tails can shorten windows. The byte target is soft. A channel may use independent lossless segments when they save space including nine bytes per segment.

文件标志 `0x40` 表示动态窗口，块头记录实际时长。`0x80` 表示索引保存相对起始毫秒，不能精确表示或顺序不单调时回退到采样索引。存储层的 `0xFA` 载荷顺序保存各段算法号、样本数和载荷长度（两个小端 uint32）及数据。读取时只解码相交段。旧版读取器无法解码该载荷，启用前应先升级所有读取器。新版仍可读固定窗口文件。

File flag `0x40` marks dynamic windows. Each block header stores its actual duration. Flag `0x80` marks an index of relative start milliseconds. Inexact or unordered starts fall back to sample indexing. Storage payload `0xFA` repeats an algorithm byte, sample count and byte length (two little-endian uint32 values), then segment data. Only overlapping segments are decoded. Upgrade readers before enabling this format because older readers cannot decode this payload. Current readers also support fixed windows.
