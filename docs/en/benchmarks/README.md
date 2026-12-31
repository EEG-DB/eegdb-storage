# Reproducing storage benchmarks

[Documentation](../../../README.en.md#documentation) · [简体中文](../../zh-CN/benchmarks/README.md)

Use `BenchmarkStorageWriteFlush` for production storage writes and persisted sizes. Whole-file comparisons, `BenchmarkStorageImport` and `TestImportCorpus` use a benchmark-only importer in temporary directories. These experiments bypass WAL and MemTable and measure file compression separately.

[Results](compression-results.md) · [Cohorts](compression-cohorts.md) · [Huffman](shared-huffman.md)

## Whole-file comparison

```bash
python3 -m pip install --target scripts/.benchmark-deps lz4 zstandard
python3 scripts/benchmark.py /data/recordings
python3 scripts/benchmark.py /data/recordings --count 5 --output /tmp/storage-compression
```

Pass a directory as the first argument to compare immediate EDF/BDF files only. The default is three repetitions per method. Use `--count N` and `--output NEW_DIR` after the path. The output directory must be new. The report contains Markdown, per-file and aggregate CSV, raw measurements in JSON, and metadata. Temporary files are removed after each input. Whole-file codecs write compressed files and decompress to memory with SHA-256 verification. EEGDB Fast, Balanced and Smallest dynamically select codecs for data blocks with a fixed ten-second import window and shared Huffman disabled. EEGDB times import and full channel reads after reopen, verifying digital samples separately. This verification does not check byte-for-byte preservation of EDF/BDF headers or annotations. Ratios use source bytes divided by compressed or live EDB bytes, including EDB headers and indexes. Totals sum per-file medians before computing rates and ratios. The whole-file report excludes database directory size. The OS cache is retained, and full reads require enough memory.

## Go storage benchmarks

The suite in `test/bench` measures actual database writes, flushes, persisted queries and compaction through database APIs. `eegdb-codec` owns codec payload comparisons; this suite reports real EDB files and database directory sizes, without estimated file framing.

### Running

Requires Go, a CGO C compiler and Python 3.10+. Run the commands from the repository root. In order, they check the suite, measure synthetic workloads, measure query throughput and import real files.

```bash
go test ./test/bench -run '^$' -bench '^BenchmarkStorage' -benchtime=1x -cpu=1

python3 scripts/benchmark.py --output /tmp/storage-run --count 5 --benchtime 1x

python3 scripts/benchmark.py --output /tmp/storage-reads \
  --filter '^BenchmarkStorageRead' --count 5 --benchtime 500ms

python3 scripts/benchmark.py --edf-dir /data/recordings --output /tmp/storage-import \
  --filter '^BenchmarkStorageImport' --count 5 --benchtime 1x
```

Repeat `--input FILE` to select files. Directory scans recognize EDF/BDF suffixes case-insensitively. Inputs are not truncated; select the needed workload for large files. Without files, the suite generates deterministic EEG INT16/INT24 and MEG Float64 data. Write/read fixtures have 4 channels × 512 Hz × 16 seconds; imports use generated EDF/BDF files. The MEG workload measures Float64 sample storage, not FIF parsing.

The output directory must be new. Errors, unequal round trips and no matching measurements fail the run. The test framework owns temporary databases. Each write, import and compaction iteration uses a fresh database, removed after validation. Input files are never modified or deleted.

## Timing boundaries

| Workload | Timed | Excluded |
|---|---|---|
| `WriteFlush` | Contiguous writes through WAL/MemTable, followed by explicit flush, encoding, file publication and metadata updates. | Generation, database opening, Study creation, close/reopen and sample validation. |
| `Read/full-all` | Read all persisted channels. | Preparation, flush, reopen and warmup validation. |
| `Read/range-1s-one`, `range-1s-all` | Deterministic one-second queries on one/all channels. | Same as above. |
| `Read/range-1s-batch` | Read the same ranges as `range-1s-all` with one `QueryChannelsByIndex` call. | All channels from the last iteration are checked after timing. |
| `Read/open-read-close-1s` | Open the database, read one second and close it. | Initial persistence and validation; OS caches are not evicted. |
| `Import` | EDF/BDF parsing, import encoding, file publication and import metadata. | Source generation, independent digital-sample parsing, database opening and equality checks. |
| `Compaction` | Merge and publish L0→L1 files and metadata. | Create eight sequential input segments, inspect results, close/reopen and verify samples. |

Background scheduled flush, compaction, GC and performance logging are disabled. Writes default to a 60-second block cap. Imports use fixed ten-second windows. Policies are fast, balanced and smallest. Imports also compare shared Huffman enabled/disabled; enabling it does not guarantee selection. Queries flush, close and reopen the database, then validate full reads to warm caches: these are **warm-cache persisted reads**, not cold-disk reads. Float round trips are checked bitwise.

Use `--flush-window 1s|10s|30s|60s|auto` to set the cap for writes, reads and compaction inputs. The default `auto` uses the 60-second engine cap. See the [write path](../internals/write-path.md) for lossless integer block planning. Write benchmarks report the physical block count (`blocks`) and the number of distinct durations (`distinct-window-ms`), including partial tails. This changes physical blocks without delaying flushes. Import windows are independent.

```bash
python3 scripts/benchmark.py --input /data/record.edf --flush-window auto \
  --filter '^BenchmarkStorage(WriteFlush|Read)$' --output /tmp/storage-auto
```

## Size and performance metrics

- `raw-B` — Logical signal bytes at 2/3/8 bytes per INT16/INT24/Float64 sample, excluding source headers and annotations.
- `wal-B`, `wal/raw` — Study WAL directory size and its ratio to signal bytes after all writes and before explicit flush. Directory measurement is outside timing. If a flush occurred earlier, the snapshot includes only retained logs.
- `live-edb-B`, `live-edb/raw` — Actual live EDB bytes and their ratio to raw signal bytes, including file headers, channel directories, indexes and models.
- `directory-B` — Total directory file sizes after close, including SQLite, residual WAL and files awaiting GC; after compaction this may exceed live EDB size.
- `ns/op`, `MB/s` — Operation time and logical-signal throughput; range reads count only returned samples.
- `B/op`, `allocs/op` — Go allocations, excluding native allocations, memory-mapped pages and process RSS.
- `input-files`, `output-files` — Live input/output file counts for compaction; the suite verifies a merge occurred rather than timing a no-op.

Directory size sums file lengths, not filesystem allocated blocks. Write and flush semantics are those of the production implementation; the suite does not test power-loss durability. It does not evict caches or change fsync settings. See [L0 block planning](../internals/block-planning-proposal.md) for optional one-second read P95 measurements and planner comparisons.

## Reports

The runner saves `metadata.json`, raw Go JSON events and logs per input, individual `results.json`/`results.csv`, and `summary.csv` grouped by input and workload. Metadata includes input SHA-256, revisions and worktree state, dependencies, system/CPU, Go environment and commands. Summaries show minimum, median and maximum per metric without pooling recordings.

Defaults of `--count 3 --benchtime 1x --cpu 1` suit checks and initial comparisons. Repetitions share a Go test process; they are not independent-process trials. Performance conclusions need longer measurements, multiple datasets and repeated runs. Record storage medium, filesystem, cache conditions and background load. Go workspaces replace pinned modules; the runner records workspace state, or use `GOWORK=off` to validate an independent checkout.

## Selecting a measurement

For application writes, hold sample type, channel count and flush policy constant in `BenchmarkStorageWriteFlush`. Use the [import benchmark](shared-huffman.md) for combined EDF/BDF parsing and encoding costs. The measurements exclude transport, authentication, Studio rendering and analysis.
