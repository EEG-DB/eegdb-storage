# 共享 Huffman 直导基准

[文档目录](../../../README.md#文档目录) · [性能基准](README.md) · [English](../../en/benchmarks/shared-huffman.md)

[应用写入参数](../reference/config-options.md)

`test/bench/internal/ingest` 的 EDF/BDF 基准支持共享 Huffman 无损压缩，默认关闭。它在通道块之间复用模型，并与普通标量编码和多通道编码比较大小，仅保留有收益的候选。

应用写入与基准场景见[基准指南](README.md)。

```bash
go test ./test/bench -run '^$' -bench '^BenchmarkStorageImport$' -benchtime=1x
```

该选项需要无损自适应导入压缩。导入器每通道最多使用 32,768 个样本且不超过 256 秒的数据训练模型。SHR1 块引用 SSTable 扩展元数据中的 SMD1 模型字典；解码不依赖先前的数据块。没有模型字典时使用自包含的 SHF1。模型成本计入收益判断，未使用的模型不会写入文件。

对单块省下的字节不足以支付新字典的候选，写入器最多暂存 8 个物理块，编码缓冲容量上限 4 MiB。按通道累计收益，扣除每项 12 字节和模型长度，首次建表还需扣除 12 字节。含多通道联合载荷的块保留已确定的偏移。窗口和样本切片可在写入返回后复用，调用方必须检查 `Close` 返回的错误。

底层 SSTable writer 可在首次 `WriteBlock` 前调用 `EnableSharedHuffman(seconds)`。调用方控制窗口边界；此方法不会合并连续的 `WriteBlock` 调用。导入选项不控制流式 flush 和 compaction。

格式说明见 [codec 的共享 Huffman 文档](https://github.com/EEG-DB/eegdb-codec/blob/main/docs/SHARED_HUFFMAN.md)。使用以下命令验证存储。

```bash
go test ./internal/sstable ./test/bench/internal/ingest ./internal/db -run SharedHuffman
```
