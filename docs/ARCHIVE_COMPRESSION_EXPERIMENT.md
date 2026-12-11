# 无损归档压缩与真实数据基准

本文记录开发分支中的归档实验。运行之前需要包含相应新接口的 codec 版本和本仓库的实验代码。

`DefaultDatabaseOptions()` 保留 L2 对输入存储窗口的继承
（`CompactL2WindowDurationMs=0`）。物理存储窗口是数据组织上限，不代表每个
独立压缩分区都等长：Rice 根据画像选择分区大小，LPC 动态切分并比较合并成本，
共享 Huffman 根据码长、目录和重启开销规划帧边界。

共享模型默认关闭，可通过 `CompactL2SharedHuffman` 启用。
`CompactL2HuffmanFrameDurationSec=0` 会从继承的窗口推导最大解码跨度，当前最多
4 秒；这是帧长上限，实际帧边界仍由规划器选择。
`CompactL2ModelTrainingDurationSec` 默认使用每个输出文件开头 16 秒的连续前缀，
最多每通道 32768 个样本，跨物理块收集，遇到缺口停止。切换输出文件时重新训练。
只有实际引用的模型会进入文件字典，模型字节也参与候选大小比较。

`CompactL2Columnar` 可显式启用游程、字典和 Byte Shuffle＋Zstd 试编码；
`CompactL2ColumnarBitPlanes` 可再启用 Bitshuffle。它们默认关闭，普通自适应
候选集保持原策略。`CompactL2ColumnarFrameDurationSec` 控制 shuffle 的解码
跨度上限，默认 1 秒且不超过 2048 个样本。所有候选恢复原始 INT16/INT24 整数。

新旧压缩收益应在相同输入窗口和原有动态分区策略下比较。固定 1 秒与固定
16 秒的实验仅是参数控制组，不能代表项目真实策略的优化前后收益。

同时开发 codec/storage 时可在本仓库使用本地 Go workspace，包含 `.` 和
`../eegdb-codec`。这适用于 codec 新接口尚未发布的联调阶段；发布 storage 时应同步
更新 `go.mod` 中的 codec 版本。

以下为物理存储窗口参数实验，不作为算法版本优化前后的基线，也不调用 EDF 导入流程。
算法版本对照使用 codec 模块的 `TestRealAlgorithmBenchmark`：完整通道直接传给
实际 Balanced/Smallest 编码入口，由算法选择内部候选与分区，不预切秒数。
该算法测试报告 codec payload 与编解码吞吐，不能替代数据库端到端吞吐。

如需单独研究存储窗口参数，可显式运行完整 `.edb` 对照：

```bash
EEGDB_BENCH_EDF_DIR=/path/to/recordings \
EEGDB_BENCH_ARCHIVE_MODES=auto-base,auto-shared,auto-all \
GOMAXPROCS=4 go test ./internal/sstable \
  -run '^TestRealArchiveBenchmark$' -count=1 -timeout=30m -v
```

`auto-base` 沿用源记录头部的原有 10/30/60 秒窗口选择规则，并保留 codec 内部
动态分区；`auto-shared` 在相同窗口下增加共享模型；`auto-all` 再增加离散/shuffle
试编码。`fixed16-base`、`fixed16-shared` 分别与 `auto-base`、`auto-shared`
使用相同配置，仅把物理窗口改为 16 秒（共享 Huffman 帧长上限均为 4 秒），
可用于隔离物理窗口大小的影响。窗口规则按文件头选择一次，不是逐块搜索最优窗口。
固定窗口的 `one`、`group16`、`shared16`、`all4`、`all16`、`all64` 等
仅用于参数控制实验。输出同时记录 `physical_window_ms`、`huffman_frame_cap_s`
和共享模型开关，避免把窗口上限误当作实际独立帧长。
`EEGDB_BENCH_MAX_SECONDS` 可限制前缀，未设置时读取完整记录。
测试保留混合采样率和原始数字样本，逐通道验证全量与范围回读。
`ARCHIVE_RESULT` JSON 行报告实际关闭后的文件字节数、包含训练和 `Close`/同步的
写入耗时，以及 32 次预热后 512 次单通道一秒查询的 P50/P95。
文件解析、全量校验和打开 Reader 不计入写入/查询计时。
