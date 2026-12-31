# L0 block planning proposal

[Storage internals](README.md) · [Write path](write-path.md) · [简体中文](../../zh-CN/internals/block-planning-proposal.md)

**Proposed change. The engine does not yet implement it.** Start with lossless integer flushes under Fast, Balanced and Smallest. Keep the whole time window by default. Use recent encoded sizes to decide when to divide it evenly. Skip the full waveform scan every 250 ms on this path. Leave local transients to the per-channel codec.

The main goal is to recover fixed-block write throughput and compression. Some single-channel range queries will take longer. Evaluate both sides before changing the default implementation.

## Why change the planner

The experiment held Storage `6e11a86` and Codec `85f8a42` constant and varied only L0 block planning. The largest EDF+ recording contained 64 channels at 160 Hz. Tracing its 27 input windows under Balanced revealed three issues.

1. **The byte estimate was high.** The [current planner](../../../internal/sstable/dynamic.go) estimates size from changes in each channel. All 27 extra cuts occurred between 33.75 and 35 seconds into the window when the estimate reached 512 KiB. No cut came from a signal vote. With the same codec and whole windows, the largest physical block was 516,038 bytes, below 524,288 bytes.
2. **Scanning costs time.** Across five recordings, removing only the byte trigger reduced Balanced from 71 blocks to 44. Throughput rose from 51.46 to 53.28 MB/s. Fixed windows produced 43 blocks at 61.66 MB/s. Raising the threshold alone retains this scan.
3. **Irregular boundaries limit plan reuse.** The scalar selector and [bundle history](../../../internal/sstable/bundle_plan.go) both key on sample count. On the EDF+ recording, 75.5% of scalar Balanced lookups were eligible for reuse under the current policy, 92.3% with fixed blocks and 95.1% with even splits. The encoder can still revise an eligible plan.

A signal boundary can help individual cases. Splitting one BDF+ window saved 7,580 bytes under Balanced but added 4,476 bytes under Fast and 1,919 under Smallest. Reserve cuts that need trial encoding for background compaction.

## Measured tradeoffs

One EDF+ and four BDF+ recordings contained 52,779,200 digital signal bytes. Each cell gives **live EDB size in MB / write throughput in MB/s**. Size includes headers, indexes and checksums. One MB is 1,000,000 bytes. Writes include the WAL, MemTable, encoding, flush and metadata publication.

| Policy | Fast | Balanced | Smallest |
|---|---:|---:|---:|
| Current dynamic | 34.690 / 68.30 | 20.126 / 51.46 | 19.890 / 19.61 |
| Fixed 60 seconds | 34.602 / 80.52 | 19.883 / 61.66 | 19.638 / 21.07 |
| Signal votes only | 34.607 / 68.02 | 19.875 / 53.28 | 19.640 / 20.45 |
| **Size feedback with a 2 MiB raw target** | **34.635 / 80.15** | **19.883 / 61.46** | **19.638 / 20.97** |
| Size feedback with a 1 MiB raw target | 34.642 / 77.92 | 20.037 / 56.90 | 19.889 / 20.81 |

The 2 MiB prototype increased write throughput by 17.4%, 19.4% and 6.9% respectively over the current policy. Larger blocks increased checksum and decoding work for short reads on the large recording. The following cells give **one-second query P95 for one channel in μs / all channels in a batch in ms** on the 64-channel EDF+ only.

| Policy | Fast | Balanced | Smallest |
|---|---:|---:|---:|
| Current dynamic | 83.2 / 0.280 | 61.5 / 1.538 | 62.0 / 1.528 |
| Fixed 60 seconds | 136.7 / 0.366 | 90.5 / 1.705 | 88.8 / 1.698 |
| 2 MiB prototype | 123.1 / 0.347 | 89.1 / 1.713 | 88.3 / 1.694 |
| 1 MiB prototype | 77.1 / 0.257 | 59.9 / 1.362 | 63.8 / 1.369 |

Retest the 1 MiB prototype first if interactive single-channel reads must retain current latency. These targets are internal experimental values. The sample is too small to apply them to high-rate MEG or floating-point data.

## Initial scope

Keep the existing setting and unit. The limit applies to physical blocks. Early flushes can publish partial windows immediately.

```yaml
storage:
  max_block_duration_sec: 60
```

| Path | Proposed behavior |
|---|---|
| Lossless L0 Fast, Balanced or Smallest with INT16, INT24 or a mix of the two | Use feedback and even boundaries. Encode each nonempty sub-block once |
| L0 LZ4, Zstd, other codecs, floats, INT64, events or lossy inputs | Keep the current path. Measure the server default LZ4 separately |
| L1 compaction | Keep current behavior initially. Evaluate actual size feedback separately while retaining cost comparisons for signal candidates |
| L2 archive | Keep [chooseLayout](../../../internal/sstable/layout_cost.go) and its whole versus split comparison including indexes and model directories |

Add no YAML, embedded or Studio settings. Codec continues to select segment boundaries. Preserve WAL, EDB format, query APIs, compaction publication and recovery semantics.

## Algorithm

### 1. Define the input and history

Reuse the time windows from [MemTable.Flush](../../../internal/engine/memtable.go) and the continuous runs grouped by [GroupByUniqueChannel](../../../internal/sstable/blockseg/chunks.go). Plan one nonempty group passed to the Writer within the time cap. Direct writes that exceed the cap continue through existing splitting logic. Check policy and types before allocating scan buffers.

Each Writer retains history for only its most recent comparable channel group. Compare ordered channel IDs, types, rates and codec mode. Reset on new files, changes to that group, clock or codec, and discontinuities. Plan partial tails and sparse groups from their actual counts, but exclude them from updates to full-window history. The prototype tested within-Writer feedback. The reset and isolation rules need dedicated tests.

### 2. Choose the number of blocks

Let `raw` be the sum of digital bytes in the group. Count two bytes per INT16 sample and three per INT24 sample. Use actual counts to preserve gaps. Let `ratio` be the recent physical block bytes divided by raw bytes. Smaller values indicate better compression.

```text
parts = ceil(raw / (2 MiB))
if history_valid:
    expected = raw * ratio
    if expected > 768 KiB:
        parts = max(parts, ceil(expected / (512 KiB)))
parts = clamp(parts, 1, max(1, floor(span_ms / 1000)))
```

- The first window uses raw bytes alone. The raw target is 2 MiB. The trigger for additional splits is 768 KiB and the target after splitting is 512 KiB. These are soft targets. The time limit always applies.
- Aim for at least one second per additional part. Preserve actual coverage with subsecond user caps, short tails or gaps. Skip empty groups.
- A 60-second window of 64 channels at 160 Hz and two bytes per sample contains 1,228,800 bytes. Write the first window as one block. If it produces 500,000 bytes, keep the next equivalent window whole. If it produces 960,000 bytes, split the next window into two 30-second blocks.

### 3. Split evenly in time and write

For `i = 0…parts`, compute absolute boundaries as `start_us + floor(i × span_ms / parts) × 1000`. Use wide integer arithmetic and cover the original window exactly. For each channel, map boundaries to half-open sample ranges through [FirstSampleAtOrAfterTime](../../../internal/sstable/blockseg/time.go) and intersect with the original run. Reuse adjacent endpoints, skip empty blocks and set each sub-chunk’s `StartIndex` to the first sample in the intersection on the original channel timeline. Never bridge gaps, add zeros or duplicate samples.

Send a single block directly to `writePhysicalBlock`. Write multiple blocks in time order. Retain the millisecond index and existing index fallback for overlaps. Return on the first write error and let the existing flush failure path handle it.

### 4. Update the next window from actual output

After the whole group succeeds, measure the increase in [Writer](../../../internal/sstable/writer.go) `currentOffset`. Include all physical block headers, payloads and footers. Divide by the same group's `raw`. Exclude file-level directories and indexes written on close. Aggregate all sub-blocks before dividing by the full input.

```text
observed = (offset_after - offset_before) / raw
if history_valid:
    ratio = 0.75 * ratio + 0.25 * observed
else:
    ratio = observed
```

Update once on the serial Writer path. Skip failed writes, empty groups and trial encodes. If decisions oscillate near the threshold, measure the frequency before testing separate entry and exit thresholds.

## Implementation order

| Step | Location | Deliverable |
|---|---|---|
| 1 | [Benchmark entry point](../../../test/bench/storage_test.go) | Add test-only fixed, current and feedback controls. Record cut reasons, durations, actual bytes, time and allocations. Collect detailed traces separately from timing |
| 2 | New `internal/sstable/flush_plan.go` and [writer.go](../../../internal/sstable/writer.go) | Separate pure block-count and boundary calculations from Writer history. Test first observations, updates, invalidation and threshold edges |
| 3 | [dynamic.go](../../../internal/sstable/dynamic.go) | Route eligible L0 windows before scanning. Reuse existing slicing and physical writes. Preserve other policies |
| 4 | [Dynamic window tests](../../../internal/sstable/dynamic_test.go) and [compaction tests](../../../internal/engine/compaction/compact_test.go) | Check reads, indexes, gaps, overwrites, failures and compacted output. Add short-read P95 benchmarks. Then update the [write path](write-path.md) and [configuration reference](../reference/config-options.md) |

## Acceptance and rollback

**Correctness is mandatory.** Run the same writes, close and reopen, full reads, boundary reads and compaction against fixed blocks and feedback. Compare samples, indexes and coverage per channel. Cover mixed and fractional rates, a 0.5-second cap, uneven division, sparse runs, tails, overwrites, configuration changes and write errors. Retest existing behavior for unaffected codecs.

**Proposed performance criteria for review.** Evaluate each mode separately on this integer corpus. Target at least 95% of the fixed 60-second throughput in the same round and at most 101% of its EDB size. Target at most 110% of its P95 latency for both single-channel and batched one-second reads. Report latency changes against the current dynamic planner separately so that the fixed baseline cannot hide interactive regressions. If short reads must also match current latency, the 2 MiB prototype falls short and the size/latency tradeoff needs further review.

**Measurement protocol.** The experiment used Apple M1, Go 1.25.0 and `GOMAXPROCS=8`. Run each file, policy and mode three times. Take medians per file before summing bytes and time. After reopening, verify all samples and warm the cache. Measure 512 single-channel and 96 all-channel one-second queries. Take the median of the per-run P95s. The two prototypes ran in a second interleaved batch. For acceptance, interleave all policies for at least five rounds. Add high-rate data, long recordings, repeated small flushes and noise bursts. Report each run and the fraction of windows without history. A single-window file cannot benefit from previous output.

Run the following from the EEG-DB workspace root with the local build environment and synthetic inputs. The last command checks the current write path. Full policy comparisons and short-read percentiles require steps 1 and 4. Mean benchmark times cannot establish P95.

```bash
runner="${CODEX_HOME:-$HOME/.codex}/skills/eegdb-local-build/scripts/local"
"$runner" go test ./eegdb-storage/... ./eegdb-codec/...
"$runner" go test ./eegdb-storage/test/bench -run '^$' -bench '^BenchmarkStorageWriteFlush$' -benchtime=1x -count=5 -cpu=8 -args -flush-window=60s
```

If correctness fails or read and write targets conflict, keep the benchmark and tests and revert the L0 routing change. No data migration or compatibility flag is needed. Evaluate L1 and L2 changes separately.
