<a id="opt-in-shared-huffman-edf-import"></a>

# Opt- in 共享 Huffman EDF 导入 / Opt-in shared Huffman EDF import

此源更改需要包含 `wire.AlgoSharedHuffman (0x1D)` 和 `SharedHuffmanOptions`. 的编码模块。 被绑定的已公布的编码依赖比它早。 在存储发布前公布/更新该依赖; 对于对等的本地开发, 使用 Go 工作空间, 包括 `eegdb-codec` 和 `eegdb-storage`。 没有添加未公布的版本。 mod 。

This source change requires the codec module containing `wire.AlgoSharedHuffman (0x1D)` and `SharedHuffmanOptions`. The pinned published codec dependency predates it. Publish/update that dependency before a storage release; for paired local development use a Go workspace containing both `eegdb-codec` and `eegdb-storage`. No unpublished version is added to go.mod.

```go
options := storage.DefaultOptions()
options.DataDir = "./recording-db"
options.ImportBlockCodec = codec.BlockCodecSmallest
options.ImportSharedHuffman = true
// Existing import API and automatic import-window selection then apply.
```

此选项默认是虚假的。 它需要无损的适应性导入压缩, 并且从公共选项别名通过 EDF 导入器传递到 SSTable 写入器。 编程器只有在至少四个四秒最大跨度适合单个通道块时, 才会尝试共享模式的 PCM , 并保留完整的 SHF1 候选人中较小的和已经编码的 scalar 有效载荷 。 现有的多通道捆绑选择仍然有效, 可以取代 scalar 块 。 此导入特定选项无法允许 流转和收缩 。

The option is false by default. It requires lossless adaptive import compression and is passed from the public Options alias through the EDF importer to the SSTable writer. The writer tries shared-model PCM only when at least four four-second maximum spans fit in a single channel chunk, and retains the smaller of the complete SHF1 candidate and the already encoded scalar payload. Existing multi-channel bundle selection remains active and can supersede scalar chunks. Streaming flush and compaction are not enabled by this import-specific option.

EDF 最多导入 32,768 个样本,每个频道最多导入 256 秒。 SHR1 选取 SSTable 扩展元数据区存储的 CRC 保护的 `SMD1` 模型词典; 它们从不依赖于解码先前的块。 SHF1 仍然是不安装字典模型的呼叫者自成一体的倒计时器。 第一个引用的块必须保存足够的钱来支付其字典条目的费用, 而未使用的模型没有被写入。 旧的读者二进制不能解码 SHR1: 在启用导入写入器前部署更新的存储读取器 。

EDF import pretrains at most 32,768 samples and at most 256 seconds per channel. Selected SHR1 chunks reference a CRC-protected `SMD1` model dictionary stored in the SSTable extended metadata area; they never depend on decoding a previous block. SHF1 remains a self-contained fallback for callers that do not install a dictionary model. The first referenced chunk must save enough to pay for its dictionary entry, and unused models are not written. Older reader binaries cannot decode SHR1: deploy the updated storage reader before enabling import writers.

下等的 SSTable 写入器也支持 `EnableSharedHuffman(seconds)` 在它的第一个 WriteBlock 之前。 它不汇总连续的 WriteBlock 呼叫; 调用者保留对窗口和块边界的控制。 不支持的非常大块保留了普通路径 。 EDF 导入当前通过 `4`: 这将降低每帧目录和取暖成本, 同时将一个范围限制在最短4秒的预测重建中。 实际的 SHF1 边界会在这个最大范围内自动选择 。 框架大小必须符合代码限制 。

The lower-level SSTable writer also supports `EnableSharedHuffman(seconds)` before its first WriteBlock. It does not aggregate consecutive WriteBlock calls; callers retain control over window and chunk boundaries. Unsupported very large chunks retain the ordinary path. EDF import currently passes `4`: this reduces the per-frame directory and warmup cost while bounding a range read to at most four seconds of predictor reconstruction. Actual SHF1 boundaries are selected automatically within that maximum. Frame sizes must fit codec limits.

校验包括INT16实际文件书写/范围读取,INT24解码,普通的EDF固定导入,公共选项校验,以及选入的真数据测试:

Validation includes INT16 actual-file write/range-read, INT24 decode, ordinary EDF fixture import, public option validation, and an opt-in real-data test:

```bash
EEGDB_BENCH_EDF_DIR=/path/to/recordings GOWORK=/path/to/local/go.work \
  go test ./internal/ingest -run '^TestRealEDFSharedHuffmanImport$' -v -count=1
```

S001 端到端的 SSTable 大小为 24,846,542 — 15,218,641字节(-38.75%),有27个块,所有64个通道的每个样本都完全相同。其他4个真正的 INT24 录音保留了普通的编码和相同的 SSTable 尺寸: 闭眼 1,033,056 B; 舞蹈 1,948,294 B; 诗作 1,722,170 B; 不可停止的 1,780,303 B。 每个解码块和所选区域都进行了比较。 模型使用是在捆绑选择之后进行的,因此从最后字典中省略出被捆绑绑替换的块模型。关于SHF1 电线规格的代码`docs/SHARED_HUFFMAN.md`和编码存储库存档的 [selection experiments](https://github.com/eegdb/eegdb-codec/blob/main/docs/EXPERIMENTS.md)用于基准和比较注释。

S001 end-to-end SSTable size was 24,846,542 → 15,218,641 bytes (-38.75%), with 27 blocks and exact equality of every sample of all 64 channels. The other four real INT24 recordings retained the ordinary codec and identical SSTable sizes: close_eyes 1,033,056 B; dance 1,948,294 B; poetry 1,722,170 B; unstoppable 1,780,303 B. Every decoded chunk and selected ranges were compared. Model usage is committed after bundle selection, so models for chunks replaced by bundles are omitted from the final dictionary. See codec `docs/SHARED_HUFFMAN.md` for the SHF1 wire specification and the codec repository's archived [selection experiments](https://github.com/eegdb/eegdb-codec/blob/main/docs/EXPERIMENTS.md) for benchmarks and comparison caveats.
