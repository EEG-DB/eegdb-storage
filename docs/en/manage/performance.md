# Measure writes, reads and memory

[Documentation](../../../README.en.md#documentation) · [Manage databases](README.md) · [简体中文](../../zh-CN/manage/performance.md)

Start with a representative synthetic recording. Record channel count, sample rates, types, gap pattern, disk, available memory and `get_config()`. Use a fresh directory with identical input and flush boundaries for each run. Change one variable at a time.

| Symptom | Experiment | Check alongside |
| --- | --- | --- |
| Slow acquisition | Compare separate calls to `WriteChannels` at the same batch size | WAL sync count, latency distribution and worst wait |
| Large files | Compare 1000 and 60000 ms blocks at fixed codec, then vary the codec | EDB bytes after close, total directory size and CPU time |
| Slow waveform navigation | Alternate 1-second and 30-second reads. Separate first reads from repeats | Channels per request, decoding and array conversion time |
| High memory use | Reduce windows per request, active studies and table size in separate runs | Peak resident memory, write stalls and flush rate |

Reopen and compare samples and coverage, preserving zeros and gaps. Specify whether the denominator for a size ratio is raw samples or the entire source file. A single flush does not exercise L1/L2 compaction policies.

## Run a repository benchmark

Run at the repository root. Check that the benchmark runs before increasing repetitions.

```bash
go test ./test/bench -run '^$' -bench '^BenchmarkStorageWriteFlush$' -benchtime=1x -count=1
```

`BenchmarkStorageImport` exercises the file importer as well. The importer switch in [Shared Huffman](../benchmarks/shared-huffman.md) applies to that experiment. See [configuration](../reference/config-options.md) for normal SDK flush options.

[Methodology and results](../benchmarks/README.md) · [Write path](../internals/write-path.md)
