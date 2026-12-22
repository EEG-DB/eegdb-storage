# 共享 Huffman 直导基准 / Shared Huffman import benchmark

`test/bench/internal/ingest` 的 EDF/BDF 基准支持共享 Huffman 无损压缩，默认关闭。它在通道块之间复用模型，并与普通标量编码和多通道编码比较大小，仅保留有收益的候选。

Shared Huffman is an optional lossless mode in the EDF/BDF benchmark importer, disabled by default. It reuses models across channel chunks and compares their size with scalar and multi-channel encodings, retaining candidates that reduce storage.

应用写入与基准场景见[基准指南](BENCHMARK.md)。

See the [benchmark guide](BENCHMARK.md) for application and importer workloads.

```bash
go test ./test/bench -run '^$' -bench '^BenchmarkStorageImport$' -benchtime=1x
```

该选项需要无损自适应导入压缩。导入器每通道最多使用 32,768 个样本且不超过 256 秒的数据训练模型。SHR1 块引用 SSTable 扩展元数据中的 SMD1 模型字典；解码不依赖先前的数据块。没有模型字典时使用自包含的 SHF1。模型成本计入收益判断，未使用的模型不会写入文件。

This option requires lossless adaptive import compression. The importer trains each channel model on at most 32,768 samples and 256 seconds of data. SHR1 chunks reference the SMD1 model dictionary in SSTable extended metadata; decoding does not depend on preceding chunks. SHF1 provides a self-contained representation when no dictionary is installed. Model cost is included in the size comparison, and unused models are omitted.

对单块省下的字节不足以支付新字典的候选，写入器最多暂存 8 个物理块，编码缓冲容量上限 4 MiB。按通道累计收益，扣除每项 12 字节和模型长度，首次建表还需扣除 12 字节。含多通道联合载荷的块保留已确定的偏移。窗口和样本切片可在写入返回后复用，调用方必须检查 `Close` 返回的错误。

If one chunk cannot pay for its dictionary, the writer can stage up to eight blocks with a 4 MiB encoded buffer budget. Savings must cover the model, its 12-byte entry and the initial 12-byte table cost. Bundled blocks retain their chosen offsets. Callers can reuse samples immediately and must check errors from `Close`.

底层 SSTable writer 可在首次 `WriteBlock` 前调用 `EnableSharedHuffman(seconds)`。调用方控制窗口边界；此方法不会合并连续的 `WriteBlock` 调用。导入选项不控制流式 flush 和 compaction。

The SSTable writer accepts `EnableSharedHuffman(seconds)` before its first `WriteBlock`. The caller controls window boundaries; consecutive writes are not merged by this method. The import option does not control streaming flush or compaction.

格式说明见 [codec 的共享 Huffman 文档](https://github.com/EEG-DB/eegdb-codec/blob/main/docs/SHARED_HUFFMAN.md)。使用以下命令验证存储。

See the [codec format specification](https://github.com/EEG-DB/eegdb-codec/blob/main/docs/SHARED_HUFFMAN.md). Run storage validation with:

```bash
go test ./internal/sstable ./test/bench/internal/ingest ./internal/db -run SharedHuffman
```
