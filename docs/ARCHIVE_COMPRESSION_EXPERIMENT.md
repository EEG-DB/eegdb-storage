<a id="无损归档压缩与真实数据基准"></a>

# 无损归档压缩与真实数据基准 / No-lost archive compression and real data baseline

本文记录开发分支中的归档实验。运行之前需要包含相应新接口的 codec 版本和本仓库的实验代码。

This document records the archive experiments in the development branch. Before running, you need to have a code for the codec version of the corresponding new interface and this repository.

`DefaultDatabaseOptions()` 保留 L2 对输入存储窗口的继承 （`CompactL2WindowDurationMs=0`）。物理存储窗口是数据组织上限，不代表每个 独立压缩分区都等长：Rice 根据画像选择分区大小，LPC 动态切分并比较合并成本， 共享 Huffman 根据码长、目录和重启开销规划帧边界。

`DefaultDatabaseOptions()` Retention L2 Succession to input storage windows (`CompactL2WindowDurationMs=0`) The physical storage window is the upper limit of the data organization and does not represent the same length for each self-contained compressed partition: Rice selects a partition size based on graphics, LPC dynamically splits and compares consolidation costs, shares Huffman plans frame boundaries based on code length, directory and restart.

共享模型默认关闭，可通过 `CompactL2SharedHuffman` 启用。 `CompactL2HuffmanFrameDurationSec=0` 会从继承的窗口推导最大解码跨度，当前最多 4 秒；这是帧长上限，实际帧边界仍由规划器选择。 `CompactL2ModelTrainingDurationSec` 默认使用每个输出文件开头 16 秒的连续前缀， 最多每通道 32768 个样本，跨物理块收集，遇到缺口停止。切换输出文件时重新训练。 只有实际引用的模型会进入文件字典，模型字节也参与候选大小比较。

The shared model is closed by default and can be enabled through `CompactL2SharedHuffman`. `CompactL2HuffmanFrameDurationSec=0` will extrapolate the maximum decoder range from the inherited window for a current maximum of 4 seconds; this is the frame limit, with the actual frame boundary still being selected by the planner. `CompactL2ModelTrainingDurationSec` defaults to use a continuous prefix of 16 seconds at the beginning of each output file, up to 32768 samples per channel, collection of cross-physical blocks and closing of gaps. Toggle the output file retrains. Only models that are actually quoted enter the file dictionary and model bytes participate in the candidate size comparison.

`CompactL2Columnar` 可显式启用游程、字典和 Byte Shuffle＋Zstd 试编码； `CompactL2ColumnarBitPlanes` 可再启用 Bitshuffle。它们默认关闭，普通自适应 候选集保持原策略。`CompactL2ColumnarFrameDurationSec` 控制 shuffle 的解码 跨度上限，默认 1 秒且不超过 2048 个样本。所有候选恢复原始 INT16/INT24 整数。

`CompactL2Columnar` Visiblely enabled trip, dictionaries and Byte Shuffle+Zstd test encoding; `CompactL2ColumnarBitPlanes` can again enable Bitshuffle. They are defaulted to shut down and adapt to the normal pool of candidates to maintain their original policy. `CompactL2ColumnarFrameDurationSec` controls shuffle's decoding range cap, default 1 second and no more than 2048 samples. All candidates restore the original INT16/INT24 integer number.

新旧压缩收益应在相同输入窗口和原有动态分区策略下比较。固定 1 秒与固定 16 秒的实验仅是参数控制组，不能代表项目真实策略的优化前后收益。

New and old compression benefits should be compared with the same input window and the original dynamic partition policy. Fixed 1 second versus fixed 16 seconds of experiments are only parameter control groups, which do not represent pre- and post-optimization gains for real project policies.

同时开发 codec/storage 时可在本仓库使用本地 Go workspace，包含 `.` 和 `../eegdb-codec`。这适用于 codec 新接口尚未发布的联调阶段；发布 storage 时应同步 更新 `go.mod` 中的 codec 版本。

Local Go workspace, including `.` and `../eegdb-codec` . This applies to the interface phase of the new interface that has not yet been released; it should be synchronized to update when it is released `go.mod` .

以下为物理存储窗口参数实验，不作为算法版本优化前后的基线，也不调用 EDF 导入流程。 算法版本对照使用 codec 模块的 `TestRealAlgorithmBenchmark`：完整通道直接传给 实际 Balanced/Smallest 编码入口，由算法选择内部候选与分区，不预切秒数。 该算法测试报告 codec payload 与编解码吞吐，不能替代数据库端到端吞吐。

The following is an experiment with physical storage window parameters, which does not serve as a baseline before and after the optimization of the algorithm version, nor does it call on the EDF import process. The algorithm version compares the `TestRealAlgorithmBenchmark` from the codec module: the complete channel directly to the actual Balanced/Smallest code entry, where internal candidates and partitions are selected by the algorithm without precuting seconds. This algorithm test report Codec Payload and decryption do not replace database-to-end vomiting.

如需单独研究存储窗口参数，可显式运行完整 `.edb` 对照：

If you need to study the storage window parameters separately, you can clearly run a complete `.edb` contrast:

```bash
EEGDB_BENCH_EDF_DIR=/path/to/recordings \
EEGDB_BENCH_ARCHIVE_MODES=auto-base,auto-shared,auto-all \
GOMAXPROCS=4 go test ./internal/sstable \
  -run '^TestRealArchiveBenchmark$' -count=1 -timeout=30m -v
```

`auto-base` 沿用源记录头部的原有 10/30/60 秒窗口选择规则，并保留 codec 内部 动态分区；`auto-shared` 在相同窗口下增加共享模型；`auto-all` 再增加离散/shuffle 试编码。`fixed16-base`、`fixed16-shared` 分别与 `auto-base`、`auto-shared` 使用相同配置，仅把物理窗口改为 16 秒（共享 Huffman 帧长上限均为 4 秒）， 可用于隔离物理窗口大小的影响。窗口规则按文件头选择一次，不是逐块搜索最优窗口。 固定窗口的 `one`、`group16`、`shared16`、`all4`、`all16`、`all64` 等 仅用于参数控制实验。输出同时记录 `physical_window_ms`、`huffman_frame_cap_s` 和共享模型开关，避免把窗口上限误当作实际独立帧长。 `EEGDB_BENCH_MAX_SECONDS` 可限制前缀，未设置时读取完整记录。 测试保留混合采样率和原始数字样本，逐通道验证全量与范围回读。 `ARCHIVE_RESULT` JSON 行报告实际关闭后的文件字节数、包含训练和 `Close`/同步的 写入耗时，以及 32 次预热后 512 次单通道一秒查询的 P50/P95。 文件解析、全量校验和打开 Reader 不计入写入/查询计时。

`auto-base` Following the original 10/30/60-second window selection rule for the head of the source record and retaining a dynamic partition within the codec; `auto-shared` Add shared models under the same window; `auto-all` Add a discrete/shuffle test code. `fixed16-base` 、 `fixed16-shared` Separate with `auto-base` 、 `auto-shared` Use the same configuration to change the physical window to 16 seconds only (shared Huffman frame maximum of 4 seconds), which can be used to isolate the effect of the physical window size. Window rules are first selected by file, not by block. Fixed window `one` 、 `group16` 、 `shared16` 、 `all4` 、 `all16` 、 `all64` . The output is recorded at the same time `physical_window_ms` 、 `huffman_frame_cap_s` and share model switches to avoid misperception of window ceilings as actual stand-alone frames. `EEGDB_BENCH_MAX_SECONDS` You can limit prefixes and read the full record when not set. Tests keep mixed sample rates and original digital samples and verify full volume and range readbacks by channel. `ARCHIVE_RESULT` JSON line reports the number of bytes, including training and post-defunct documents `Close` /Sync writing time-consuming, and P50/P95 for 32 preheats 512 single-channel queries a second. File resolution, full-quantity verification and opening of Reader does not count on the writing/search time.

<a id="短探测窗候选切段实验2026-11-25"></a>

## 短探测窗候选切段实验（2026-11-25） / Short-detected window candidate cutter experiment (2026-11-25)

本实验用 5 个本地完整 EDF，在相同物理窗口和 codec 策略下比较原始数字样本的整窗编码与候选切段；也按 EDF 头部量程把数字样本转换为物理浮点值，分别测试 FLOAT32/FLOAT64。两个测试都是显式运行的 **codec 层实验**，不改变产品编码路径，也不等同于当前 storage 写入性能。

This experiment uses 5 locally complete EDFs to compare the window encoding and candidate slots of the original digital sample under the same physical window and codec policy; FLOAT32/ FLOAT64 is also tested separately on the EDF head mass scale. Both tests are visible **codec layer experiments**, do not change product coding path, and are not equivalent to current status writing performance.

```bash
EEGDB_BENCH_EDF_DIR=/path/to/recordings \
GOMAXPROCS=4 go test ./internal/sstable \
  -run '^TestProbe(Segmentation|Float)Benchmark$' -count=1 -timeout=20m -v
```

原始完整输出保存在 `benchmark-results/probe-segmentation-20261125/`（该目录按仓库规则不纳入 Git）。

The original complete output is stored at `benchmark-results/probe-segmentation-20261125/` (this directory is not included in Git according to the warehouse rules).

<a id="方法"></a>

### 方法 / Methodology

- 两组均使用 EDF 头部推导的 10/30/60 秒物理窗口，并用 `BlockCodecFast` 对每通道独立编码。基线每窗口一个编码段。<br>Both groups use the 10/30/60-second physical window extrapolated from the head of the EDF, and are coded separately for each channel using `BlockCodecFast`. Each window in the baseline is encoded in one section.
- 实验组每 256 样本统计一次相邻差分的 ZigZag 位宽均值。相邻探测窗的均值差达到 0.5 位才产生候选边界；只试变化最大的三个边界。<br>The group calculates the ZigZag width average of the adjacent differential for each 256 sample. The mean margin of the neighbouring detector window is 0.5 bit to produce a candidate boundary; only three of the most varied borders are tried.
- 每段至少 512 样本，且至少约 1 秒。每通道、每物理窗口最多切一次。只有实际编码后左右 payload 加 64 字节仍小于整段 payload，才接受切分。<br>At least 512 samples per segment, and at least 1 second. A maximum cut for each channel and physical window. A cut is accepted only after the actual coding is around payload plus 64 bytes less than the whole paragraph payload.
- 对两组逐样本做完整无损回读，并校验 128 次单通道约 1 秒范围读取。<br>Read the two groups of samples in their entirety without loss, and verify that 128 sub-single channels are read within approximately 1 second.
- `projected_B` 是 payload 加每段 24 字节 chunk header。**它不是 EDB 文件大小**：不含 block、索引、通道 bundle 和其他容器成本。<br>`projected_B` is payload plus 24 bytes chunk header. **is not EDB file size**: does not include block, index, channel and other container costs.
- `encode_seconds` 包括实验组的候选试编码与最终编码，不含 EDF 解析和回读。<br>`encode_seconds` includes candidate coding and final coding for the experimental group, without EDF resolution and back-reading.

<a id="完整-edf-结果"></a>

### 完整 EDF 结果 / Complete EDF Results

| EDF | 基线 projected_B<br>Baseline projected_B | 切段 projected_B<br>Cutped Projected_B | 节省<br>Savings | 接受切点<br>Accept point | 编码时间倍数<br>Encoding time multiples |
|---|---:|---:|---:|---:|---:|
| S001_merged | 27,671,915 | 27,669,972 | 0.007% | 37 | 2.64× |
| 关闭_eyes_ch8_1000hz_ND8_1<br>close_eyes_ch8_1000hz_ND8_1 | 1,297,295 | 1,292,419 | 0.376% | 23 | 5.46× |
| 舞曲_ch8_1000hz_ND8_1<br>dance_ch8_1000hz_ND8_1 | 2,456,182 | 2,450,531 | 0.230% | 30 | 4.96× |
| 诗歌_ch8_1000hz_ND8_2<br>poetry_ch8_1000hz_ND8_2 | 2,152,439 | 2,147,777 | 0.217% | 33 | 5.92× |
| 无法阻止 _ch8_1000hz_ND8_1<br>unstoppable_ch8_1000hz_ND8_1 | 2,162,433 | 2,158,913 | 0.163% | 25 | 4.86× |
| **合计**<br>**Total** | **35,740,264** | **35,719,612** | **0.058%** | **148** | — |

所有文件的全量和范围回读均通过。范围查询的 P50/P95 是 codec 层微基准，受缓存和调度波动影响；本次不能据此宣称查询加速。

All documents are read back in full and in range. The scope query P50/P95 is a codec micro-base, influenced by caches and movement fluctuations; this time the query cannot be declared accelerated.

<a id="结论与约束"></a>

### 结论与约束 / Conclusions and constraints

当前简单的“差分位宽突变 + 最多三个候选 + 实际试编码”方案，收益远小于额外编码成本。尤其是最大的 S001 文件几乎没有收益。该结果不支持把这一方案直接作为默认写入策略。实验每通道每物理窗口最多切一次，不能据此排除更好的多段规划方法。

The current simple "Specific wide mutations + up to three candidates + actual test coding" programme yields much less than extra coding costs. In particular, the largest S001 file has little benefit. The result does not support this option being written directly as a default strategy. Experiments can cut at most every physical window in each channel and cannot preclude better multi-part planning methods.

曾尝试在一个现有 EDB block 内写入同通道的多个 chunk。部分文件体积减小，但读回缺失样本；因此没有把该输出当作有效的端到端结果。若以后需要让局部切段独立成为 EDB chunk，应先明确支持同通道多 chunk 的块索引与读取语义，再做端到端验证。另一方向是在 codec 内部记录子段目录，保持外层每通道每 block 一个 chunk。

There have been attempts to write multiple chunks of the same channel in an existing EDB block. Some files are reduced, but missing samples are read back; therefore this output is not considered a valid end-to-end result. If local cutouts need to be independent as EDB chunk at a later stage, you should clearly support a block index and reading semantics for multiple chunk channels, then end-to-end validation. The other side is in the codec internal recording subdirectorate, maintaining one chunk per channel on the outer layer.

可继续验证的两个假设：一是利用现有 LPC/Rice 估算代替多次完整试编码来降低规划成本；二是在 FLOAT32/64 的 Gorilla 路径使用 XOR 前导零和有效位宽特征，那里当前没有整数路径的 `AdaptiveSelector`。两者都需与当前真实 EDB、全量回读和范围查询对照。

Two assumptions that can continue to be validated: one is the use of existing LPC/Rice estimates to reduce planning costs by replacing multiple complete test codings; and the other is the XOR lead zero and valid bit width feature for the Gorilla path in FLOAT32/64, where there are currently no integer paths `AdaptiveSelector`. Both need to be compared with current real EDB, full readback and scope queries.

<a id="edf-派生浮点实验"></a>

### EDF 派生浮点实验 / EDF Floating Point Experiment

使用 EDF 头部的 physical/digital min/max 把原始数字样本映射成浮点值，然后用相邻浮点位模式 XOR 的前导零数作为探测特征。切段规则、窗口大小和 24 字节段头估算与整数实验相同。`fast` 是现有自动浮点路径，允许精确整数化；`lz4` 用于隔离 Gorilla 路径，不启用精确整数化。两个路径均逐段验证了浮点原始位模式完全一致。

Using the PHysical/digital min/max on the head of EDF, map the original digital sample to a floating point value and then use the pilot zero of adjacent float-point mode XOR as a detection feature. The cut-off rules, window size and 24 byte header estimate are the same as integer experiments. `fast` is an existing automatic float-point path that allows for precise integerization; `lz4` is used to isolate Gorilla paths and does not allow for accurate integerization. Both paths verify full consistency with the original float-point pattern.

| 派生类型与路径<br>Derivative Type & Path | 基线 projected_B<br>Baseline projected_B | 切段 projected_B<br>Cutped Projected_B | 节省<br>Savings | 观察<br>Observation |
|---|---:|---:|---:|---|
| FLOAT32 `fast` | 35,795,368 | 35,779,788 | 0.0435% | 全部选择精确整数化<br>Select All Precision Integer |
| FLOAT64 `fast` | 35,795,368 | 35,779,808 | 0.0435% | 全部选择精确整数化<br>Select All Precision Integer |
| FLOAT32 Gorilla (`lz4`) | 81,492,010 | 81,492,010 | 0% | 没有接受切点<br>I didn't accept the cut. |
| FLOAT64 Gorilla (`lz4`) | 146,001,891 | 145,841,095 | 0.1101% | 收益主要来自 S001<br>The main source of revenue is S001. |

浮点探测组的运行时间约为基线的 3.2–4.6 倍；这个时间包含物理值转换、候选试编码和逐段解码校验，不能当作纯编码吞吐。尤其需要注意：这些文件原本保存整数，派生浮点值保留了精确整数化优势；结果不能代表真正以原生浮点采集、且无法整数化的 EEG 数据。Gorilla-only 组的总体体积显著大于现有自动路径，因此这批数据不支持以 Gorilla 切段替换精确整数化。

The floating point detection group has a running time of approximately 3.2-4.6 times the baseline; this time includes physical conversion, candidate coding and decodering, which cannot be considered as pure encoded. It is particularly important to note that these documents originally saved integer numbers and the derived floating-point values retained the advantage of accurate integerization; the results do not represent EEG data that are actually collected at the original float point and cannot be rounded. Gorilla-only groups have significantly larger aggregate volumes than existing automatic paths, so this batch does not support replacing precise integers with Gorilla cutters.
