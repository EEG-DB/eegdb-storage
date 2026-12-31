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

## Compare L1 compaction and short reads

Keep L0 on LZ4 and merge eight files using Zstd or Balanced. The benchmark reopens and verifies each database, then measures warm one-second single-channel and all-channel P95. Compaction timing excludes ingestion, reopening and reads.

```bash
for mode in zstd balanced; do
  go test ./test/bench -run '^$' -bench '^BenchmarkStorageCompaction$/.*/lz4$' -benchtime=1x -count=3 -cpu=4 -args -compact-codec "$mode" -flush-short-reads
done
```

Set `EEGDB_BENCH_INPUT` to the same EDF/BDF file for both runs. Compare `live-edb-B`, `ns/op`, `single-p95-ns` and `batch-p95-ns`. When correlation groupings differ, Smallest reuses independent streams and compares sizes including descriptors and ungrouped channels. Balanced prices the number of ancestors needed for single-channel reads when selecting Graph Rice parents.

Smallest keeps separate selector history for strict grouping and evaluates identical ordered groups once per block. After independent coding wins two comparisons of distinct layouts, stable streams may skip up to seven dual trials before the eighth comparison runs again. Changes in channels, rates, sample counts or continuity reset the history. A per-channel size change over 25% or a change over 0.25 in mean absolute correlation of adjacent channel differences also resets it. Skipping trials can miss a smaller encoding while preserving lossless samples.
