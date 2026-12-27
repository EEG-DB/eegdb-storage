# Shared Huffman import benchmark

[Documentation](../../../README.en.md#documentation) · [Benchmarks](README.md) · [简体中文](../../zh-CN/benchmarks/shared-huffman.md)

[SDK flush settings](../reference/config-options.md)

Shared Huffman is an optional lossless mode in the EDF/BDF benchmark importer, disabled by default. It reuses models across channel chunks and compares their size with scalar and multi-channel encodings, retaining candidates that reduce storage.

See the [benchmark guide](README.md) for application and importer workloads.

```bash
go test ./test/bench -run '^$' -bench '^BenchmarkStorageImport$' -benchtime=1x
```

This option requires lossless adaptive import compression. The importer trains each channel model on at most 32,768 samples and 256 seconds of data. SHR1 chunks reference the SMD1 model dictionary in SSTable extended metadata; decoding does not depend on preceding chunks. SHF1 provides a self-contained representation when no dictionary is installed. Model cost is included in the size comparison, and unused models are omitted.

If one chunk cannot pay for its dictionary, the writer can stage up to eight blocks with a 4 MiB encoded buffer budget. Savings must cover the model, its 12-byte entry and the initial 12-byte table cost. Bundled blocks retain their chosen offsets. Callers can reuse samples immediately and must check errors from `Close`.

The SSTable writer accepts `EnableSharedHuffman(seconds)` before its first `WriteBlock`. The caller controls window boundaries; consecutive writes are not merged by this method. The import option does not control streaming flush or compaction.

See the [codec format specification](https://github.com/EEG-DB/eegdb-codec/blob/main/docs/SHARED_HUFFMAN.md). Run storage validation with:

```bash
go test ./internal/sstable ./test/bench/internal/ingest ./internal/db -run SharedHuffman
```
