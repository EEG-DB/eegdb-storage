<a id="eegdb-storage-文档"></a>

# eegdb-storage 文档 / eegdb-storage documentation

- [项目边界与代码调用链](CODE_CALL_CHAIN.zh-CN.md)<br>[Project boundaries and code call chains](CODE_CALL_CHAIN.zh-CN.md)
- [并发与读取可见性](CONCURRENCY.md)<br>[Concurrency and read visibility](CONCURRENCY.md)
- [共享 Huffman 导入](SHARED_HUFFMAN.md)<br>[Shared Huffman import](SHARED_HUFFMAN.md)
- [P0 和 P1 无损压缩复测](COMPRESSION_P0_P1.zh-CN.md)<br>[P0 and P1 lossless compression results (Chinese)](COMPRESSION_P0_P1.zh-CN.md)
- [EDB v2 无损压缩实测](COMPRESSION_V2.zh-CN.md)<br>[EDB v2 lossless compression results (Chinese)](COMPRESSION_V2.zh-CN.md)
- [存储基准](BENCHMARK.md)：EDF/BDF 整文件压缩对比、写入、持久化查询、导入和 Compaction。<br>[Storage benchmarks](BENCHMARK.md): whole-file EDF/BDF compression comparison, writes, persisted queries, imports and compaction.

存储目录、Go 读写示例及语言绑定入口见 [项目 README](../README.md)。

See the [project README](../README.md) for the storage layout, Go read/write example, and language bindings.

## EDB v2

只读写 v2，无旧格式迁移。块头 24 字节，尾部 CRC32 为 4 字节，通道块头 18 字节（含 2 字节校验），每块索引 24 字节，每通道索引 34 字节。读取时从首块偏移和连续块长度还原物理位置，并检查数据区是否被恰好覆盖。

The v2 reader requires a v2 file. Each block has a 24-byte header and a 4-byte CRC32 footer. Chunk headers are 18 bytes including the two-byte checksum. Block and channel index entries take 24 and 34 bytes respectively. Opening a file reconstructs offsets from contiguous lengths and checks that the blocks cover the data region exactly.

对只有一个活跃 L0 或 L1 文件的记录，可用 Go 接口 `changed, err := db.Maintenance().ArchiveStudy(ctx, studyID)` 显式尝试 L2 归档。只有输出文件合计更小时才替换。返回 true 表示已经提交。旧表由 GC 延迟回收。自动合并规则保持不变。

For a single active L0 or L1 file, call `db.Maintenance().ArchiveStudy(ctx, studyID)` or `store.ArchiveStudy(ctx, studyID)` to try L2 compression. It returns true only after committing a smaller set of files. GC reclaims the old table later. Automatic compaction keeps its existing triggers.

## 动态存储窗口 / Dynamic storage windows

实时刷盘用 `FlushAutoWindowDuration` 和 `WindowDurationMs`，EDF/BDF 导入用 `ImportAutoWindowDuration` 和 `ImportWindowDurationMs`。自动模式把时长当作上限。实时默认关闭、上限 1 秒。要观察多秒块，可开启并设为 30000 毫秒。导入默认开启、上限 10 秒。合并时只要有一个输入使用动态窗口，输出就在目标层的时长上限内重新分析。

Realtime flushes use `FlushAutoWindowDuration` and `WindowDurationMs`. EDF/BDF imports use `ImportAutoWindowDuration` and `ImportWindowDurationMs`. In automatic mode the duration caps each block. Realtime defaults to off with a one-second cap. Enable it with a 30000 ms cap to allow longer blocks. Import defaults to on with a ten-second cap. Compaction replans under the output cap if any input uses dynamic windows.

数值通道按统一时间轴每 250 毫秒统计一次。相邻时间片各至少 8 点才投票。平均绝对差值变化超过 5 倍，或边界跳变超过两侧较大平均绝对差值的 16 倍，记为变化。至少三分之一有效通道变化，或累计估值达到 256 KiB，建议切块。通常两侧至少留 1 秒，刷盘、记录批次、缺口、时长上限和尾块可缩短窗口。预估大小是软目标。单通道可在块内独立尝试无损分段，计入每段 9 字节头后更小才采用。

Numeric channels share a 250 ms analysis clock. Both adjacent tiles need at least eight samples to vote. A change means a greater than fivefold shift in mean absolute first difference or a boundary jump exceeding 16 times the larger mean. One third of eligible channels voting for change or an estimated 256 KiB triggers a proposed cut. The planner normally reserves a second on both sides. Flushes, record batches, gaps, caps and tails can shorten windows. The byte target is soft. A channel may use independent lossless segments when they save space including nine bytes per segment.

如果上述规则没有提出整块切分，`balanced` 和 `smallest` 的无损自适应路径还会检查对齐的 INT16 或 INT24 通道组。每秒抽取最多 32 对相邻样本，估计相对组内首通道的差分预测收益。边界两侧各需连续两秒的证据，弱侧平均每个样本收益至多 0.25 位，强侧至少高 1 位。若预计节省的空间足以覆盖额外块头和索引，写入器会试算最有希望的一处边界。这里的 1 秒是观察步长，实际块长取决于编码结果和时长上限。

When the scalar checks propose no block split, the lossless adaptive paths in `balanced` and `smallest` also examine aligned INT16 or INT24 groups. Up to 32 adjacent sample pairs per second estimate the gain from predicting differences against the first channel. Each side needs two consecutive seconds of evidence. The weaker side must save at most 0.25 bits per sample on average across dependent channels, and the stronger side at least one bit more. The writer tries the strongest boundary if the potential savings cover extra headers and indexing. One second is the observation stride. Encoded sizes and the duration cap determine block length.

在每个时长上限内，写入器用相同的编码历史分别试压整块和本轮建议的分块组合。每种方案都可以在通道内独立分段。比较实际编码的块字节（含位图、块头、通道头、多通道载荷和校验尾部）、每块 24 字节索引以及共享模型目录总大小。只有分块严格更小时才采用，直接写入胜出方案的字节并保留其编码状态。没有候选边界时只编码一次。

Within each capped interval the writer tries one whole block and the proposed set of splits from the same codec history. Both layouts can segment individual channels. The comparison includes serialized blocks (bitmap, headers, channel data, bundles and checksum footer), a 24-byte index entry per block and the shared model directory. A split must be strictly smaller. The writer persists the winning bytes and retains that encoder state. Without a proposed cut it encodes just once.

该决策只优化当前区间，不枚举边界的所有组合。后续区间可能因编码历史不同而改变大小。试压增加写入 CPU 和临时内存开销。短查询对延迟敏感时可调低时长上限，并用实际范围查询复测。

The decision is local to the current interval. It does not enumerate every subset of boundaries. Encoder history can affect later intervals. Trial encoding costs CPU and temporary memory. For latency-sensitive reads, lower the duration cap and benchmark representative range queries.

文件标志 `0x40` 表示动态窗口，块头记录实际时长。`0x80` 表示索引保存相对起始毫秒，不能精确表示或顺序不单调时回退到采样索引。存储层的 `0xFA` 载荷顺序保存各段算法号、样本数和载荷长度（两个小端 uint32）及数据。读取时只解码相交段。EDB v2 支持固定窗口和动态窗口，只读取 v2 文件。

File flag `0x40` marks dynamic windows. Each block header stores its actual duration. Flag `0x80` marks an index of relative start milliseconds. Inexact or unordered starts fall back to sample indexing. Storage payload `0xFA` repeats an algorithm byte, sample count and byte length (two little-endian uint32 values), then segment data. Only overlapping segments are decoded. EDB v2 supports both fixed and dynamic windows. The reader accepts only v2 files.

在 balanced 无损模式下，独立整数通道使用 `codec.EstimateBalancedPCM` 预筛分块方案和通道分段的最后一段。按预估载荷的约 85% 计入预算，另加元数据。即使打折后也无法节省空间，就跳过这次试压缩。该筛选可能错过少量收益。涉及多通道联合编码、列式帧或共享模型的物理块仍走实际比较。通过筛选的分块只有实际编码更小时才写入。

In lossless balanced mode, independent integer channels use `codec.EstimateBalancedPCM` to screen split layouts and the final local segment. The screen counts roughly 85% of estimated payload bytes plus metadata. It skips a trial if even this discounted estimate cannot save space. This heuristic can miss savings. Physical layouts eligible for channel bundles, columnar frames or shared models still use measured comparisons. Passing the screen never authorizes a split without measured savings.
