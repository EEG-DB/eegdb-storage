# 存储基准与复现 / Reproducing storage benchmarks

生产写入性能和落盘大小请看 `BenchmarkStorageWriteFlush`。整文件对比、`BenchmarkStorageImport` 和 `TestImportCorpus` 在独立临时目录使用 `test/bench/internal/ingest` 直接生成 SSTable，跳过 WAL 和 MemTable，仅用于验证编码和文件压缩。可用 `go run ./test/bench/cmd/compare-lossy recording.edf` 比较有损编码。

Use `BenchmarkStorageWriteFlush` for production storage writes and persisted sizes. Whole-file comparisons, `BenchmarkStorageImport` and `TestImportCorpus` use a benchmark-only importer in temporary directories. These experiments bypass WAL and MemTable and measure file compression separately.

[已有测量 / Results](COMPRESSION_V2.zh-CN.md) · [分组明细 / Cohorts](COMPRESSION_P0_P1.zh-CN.md) · [共享模型 / Huffman](SHARED_HUFFMAN.md)

## 整文件压缩对比 / Whole-file comparison

```bash
# 首次安装 / One-time setup
python3 -m pip install --target scripts/.benchmark-deps lz4 zstandard
python3 scripts/benchmark.py /data/recordings
python3 scripts/benchmark.py /data/recordings --count 5 --output /tmp/storage-compression
```

只扫描指定目录的直接子文件，识别大小写 EDF/BDF。默认每项运行 3 次，支持在路径后指定 `--count N` 和 `--output 新目录`，输出目录必须尚不存在。默认输出到仓库的 `benchmark-results/时间戳/`，包含 `report.md`、目录汇总 `summary.csv`、单文件明细 `details.csv`、含逐次结果的 `results.json` 和 `metadata.json`。临时压缩文件和数据库在每个文件测试后清理。

原始行只读文件。LZ4、Gzip 6、Zstd 3/19、XZ 6 计时从读取源文件到关闭压缩输出，读取计时覆盖完整解压到内存，随后校验 SHA-256。EEGDB Fast、Balanced、Smallest 使用固定 10 秒窗口和默认关闭的共享 Huffman，每种策略在数据块上动态选择适用的压缩算法。写入计时覆盖基准专用直导，包含解析和文件发布。读取计时覆盖重开后的所有通道查询，随后逐样本校验数字信号。此项校验不涉及文件头和注释的逐字节还原。数据库开关和校验均在计时外。运行时保留系统缓存，完整读取需要足够内存。

压缩倍率为源文件字节数除以压缩文件或有效 EDB 总字节数，EDB 大小包含索引和文件头。节省率为 1 减去倍率的倒数。读写速度以源文件字节数计算，1 MB = 10⁶ 字节。按文件取中位数，目录汇总先累加字节和耗时再计算比值。整文件对比报告不统计数据库目录大小。

Pass a directory as the first argument to compare immediate EDF/BDF files only. The default is three repetitions per method. Use `--count N` and `--output NEW_DIR` after the path. The output directory must be new. The report contains Markdown, per-file and aggregate CSV, raw measurements in JSON, and metadata. Temporary files are removed after each input. Whole-file codecs write compressed files and decompress to memory with SHA-256 verification. EEGDB Fast, Balanced and Smallest dynamically select codecs for data blocks with a fixed ten-second import window and shared Huffman disabled. EEGDB times import and full channel reads after reopen, verifying digital samples separately. This verification does not check byte-for-byte preservation of EDF/BDF headers or annotations. Ratios use source bytes divided by compressed or live EDB bytes, including EDB headers and indexes. Totals sum per-file medians before computing rates and ratios. The whole-file report excludes database directory size. The OS cache is retained, and full reads require enough memory.

## Go 存储基准 / Go storage benchmarks

基准位于 `test/bench`，通过数据库 API 测量实际写入、Flush、持久化查询和 Compaction。压缩算法自身的 payload 对比由 `eegdb-codec` 负责；这里报告真实 EDB 文件和数据库目录大小，不使用估算文件框架。

The suite in `test/bench` measures actual database writes, flushes, persisted queries and compaction through database APIs. `eegdb-codec` owns codec payload comparisons; this suite reports real EDB files and database directory sizes, without estimated file framing.

## 运行 / Running

需要 Go、CGO C 编译器及 Python 3.10+。从仓库根目录运行：

Requires Go, a CGO C compiler and Python 3.10+. Run from the repository root:

```bash
# 快速校验 / Smoke check
go test ./test/bench -run '^$' -bench '^BenchmarkStorage' -benchtime=1x -cpu=1

# 完整合成场景 / All synthetic workloads
python3 scripts/benchmark.py --output /tmp/storage-run --count 5 --benchtime 1x

# 查询吞吐：让 Go 校准迭代次数 / Calibrated query throughput
python3 scripts/benchmark.py --output /tmp/storage-reads \
  --filter '^BenchmarkStorageRead' --count 5 --benchtime 500ms

# 真实 EDF/BDF 的导入 / Real EDF/BDF import
python3 scripts/benchmark.py --edf-dir /data/recordings --output /tmp/storage-import \
  --filter '^BenchmarkStorageImport' --count 5 --benchtime 1x
```

`--input FILE` 可重复指定，目录扫描同时识别大小写 EDF/BDF 后缀。输入不截断；大文件应先限定所需 workload。未指定文件时生成确定性的 EEG INT16、INT24 和 MEG Float64 数据；写入/查询场景为 4 通道 × 512 Hz × 16 秒，导入场景使用生成的 EDF/BDF 文件。MEG 场景测量 Float64 采样的存储，不测量 FIF 解析。

Repeat `--input FILE` to select files. Directory scans recognize EDF/BDF suffixes case-insensitively. Inputs are not truncated; select the needed workload for large files. Without files, the suite generates deterministic EEG INT16/INT24 and MEG Float64 data. Write/read fixtures have 4 channels × 512 Hz × 16 seconds; imports use generated EDF/BDF files. The MEG workload measures Float64 sample storage, not FIF parsing.

输出目录必须是新目录。错误、回读不一致和没有匹配到测量结果都会使运行失败。临时数据库由测试框架创建；每轮写入、导入和 Compaction 都使用新数据库，验证后清理，输入文件不会被修改或删除。

The output directory must be new. Errors, unequal round trips and no matching measurements fail the run. The test framework owns temporary databases. Each write, import and compaction iteration uses a fresh database, removed after validation. Input files are never modified or deleted.

## 计时边界 / Timing boundaries

| 场景 / Workload | 计时内 / Timed | 计时外 / Excluded |
|---|---|---|
| `WriteFlush` | 连续采样写入 WAL/MemTable，随后显式 Flush、编码、文件发布和元数据更新。 / Contiguous writes through WAL/MemTable, followed by explicit flush, encoding, file publication and metadata updates. | 输入生成、打开数据库、创建 Study、关闭/重开和逐样本验证。 / Generation, database opening, Study creation, close/reopen and sample validation. |
| `Read/full-all` | 从已落盘数据读取全部通道。 / Read all persisted channels. | 数据准备、Flush、重开和预热校验。 / Preparation, flush, reopen and warmup validation. |
| `Read/range-1s-one`, `range-1s-all` | 单通道/全部通道的一秒范围查询，位置按固定序列变化。 / Deterministic one-second queries on one/all channels. | 同上。 / Same as above. |
| `Read/range-1s-batch` | 与 `range-1s-all` 读取相同区间，使用一次 `QueryChannelsByIndex` 调用。 / Read the same ranges as `range-1s-all` with one `QueryChannelsByIndex` call. | 计时结束后逐通道核对最后一次读取。 / All channels from the last iteration are checked after timing. |
| `Read/open-read-close-1s` | 打开数据库、查询一秒、关闭句柄。 / Open the database, read one second and close it. | 首次落盘及验证；不清空操作系统缓存。 / Initial persistence and validation; OS caches are not evicted. |
| `Import` | EDF/BDF 文件解析、导入编码、文件发布及导入元数据。 / EDF/BDF parsing, import encoding, file publication and import metadata. | 源文件生成、独立数字样本解析、打开数据库和回读比较。 / Source generation, independent digital-sample parsing, database opening and equality checks. |
| `Compaction` | 合并并发布 L0→L1 文件及元数据变更。 / Merge and publish L0→L1 files and metadata. | 创建 8 个连续输入段、结果检查、关闭/重开和回读。 / Create eight sequential input segments, inspect results, close/reopen and verify samples. |

后台定时 Flush、Compaction、GC 和性能日志在基准中关闭；写入默认使用 1 秒存储窗口，导入使用固定 10 秒窗口。分别比较 fast、balanced、smallest。导入另外比较共享 Huffman 开关；开启不保证最终选中该编码。普通查询在 Flush 后关闭并重开数据库，完整回读预热缓存，因此结果是 **warm-cache 持久化读取**，不是冷盘读取。浮点回读按位校验。

Background scheduled flush, compaction, GC and performance logging are disabled. Writes default to one-second storage windows; imports use fixed ten-second windows. Policies are fast, balanced and smallest. Imports also compare shared Huffman enabled/disabled; enabling it does not guarantee selection. Queries flush, close and reopen the database, then validate full reads to warm caches: these are **warm-cache persisted reads**, not cold-disk reads. Float round trips are checked bitwise.

通过 `--flush-window 1s|10s|30s|auto` 比较写入、查询和合并输入。自动模式设置 `FlushAutoWindowDuration=true`、`WindowDurationMs=30000`。30 秒是规划上限。波形变化和预计字节数产生候选边界，实际编码后总字节数更少才切块。写入测试的 `blocks` 和 `distinct-window-ms` 分别统计物理块数和不同块时长的数量，含尾块。窗口仅决定落盘分块，不推迟 Flush。EDF/BDF 导入使用独立参数。

Use `--flush-window 1s|10s|30s|auto` for writes, reads and compaction inputs. Auto sets `FlushAutoWindowDuration=true` and `WindowDurationMs=30000`. Signal changes and estimated bytes propose cuts below the 30-second cap. Only a smaller encoded layout is accepted. Write benchmarks report the physical block count (`blocks`) and the number of distinct durations (`distinct-window-ms`), including partial tails. This changes physical blocks without delaying flushes. Import windows are independent.

```bash
python3 scripts/benchmark.py --input /data/record.edf --flush-window auto \
  --filter '^BenchmarkStorage(WriteFlush|Read)$' --output /tmp/storage-auto
```

## 大小与性能指标 / Size and performance metrics

- `raw-B`：信号逻辑字节，INT16/INT24/Float64 分别为 2/3/8 字节；不含原文件头和注释。 / Logical signal bytes at 2/3/8 bytes per INT16/INT24/Float64 sample, excluding source headers and annotations.
- `wal-B`、`wal/raw`：WriteFlush 写完各通道后、显式 Flush 前，Study 日志目录的文件字节总量及其与信号字节的比值。统计目录大小的时间不计入吞吐。若触发了提前落盘，这个快照只包含当时仍保留的日志。 / Study WAL directory size and its ratio to signal bytes after all writes and before explicit flush. Directory measurement is outside timing. If a flush occurred earlier, the snapshot includes only retained logs.
- `live-edb-B`、`live-edb/raw`：清单中有效 EDB 文件的实际大小及其与原始信号的比值，含 EDB 文件头、通道目录、索引和模型。 / Actual live EDB bytes and their ratio to raw signal bytes, including file headers, channel directories, indexes and models.
- `directory-B`：数据库关闭后的目录文件总大小，包括 SQLite、WAL 残留和待 GC 的旧文件；Compaction 后可能大于有效 EDB 总量。 / Total directory file sizes after close, including SQLite, residual WAL and files awaiting GC; after compaction this may exceed live EDB size.
- `ns/op`、`MB/s`：本次操作耗时和逻辑信号字节吞吐；范围查询只按返回样本计量。 / Operation time and logical-signal throughput; range reads count only returned samples.
- `B/op`、`allocs/op`：Go 堆分配，不含原生分配、内存映射页或进程 RSS。 / Go allocations, excluding native allocations, memory-mapped pages and process RSS.
- `input-files`、`output-files`：Compaction 的有效输入和输出文件数量；运行会检查确实完成合并，避免把空操作算作性能。 / Live input/output file counts for compaction; the suite verifies a merge occurred rather than timing a no-op.

目录大小是文件长度之和，不是文件系统实际分配块数。写入返回和 Flush 的语义以生产实现为准，这套测试不验证断电持久性。没有人为清空缓存、改变 fsync 配置或生成逐请求 P95/P99。

Directory size sums file lengths, not filesystem allocated blocks. Write and flush semantics are those of the production implementation; the suite does not test power-loss durability. It does not evict caches, change fsync settings or produce per-request P95/P99.

## 报告 / Reports

统一入口保存 `metadata.json`、每个输入的原始 Go JSON 事件和日志、逐次结果 `results.json`/`results.csv`，以及按输入和场景汇总的 `summary.csv`。元数据包括输入 SHA-256、代码提交和工作区状态、依赖、系统/CPU、Go 环境及命令。汇总列出每个指标的最小值、中位数、最大值；不同录音不混合平均。

The runner saves `metadata.json`, raw Go JSON events and logs per input, individual `results.json`/`results.csv`, and `summary.csv` grouped by input and workload. Metadata includes input SHA-256, revisions and worktree state, dependencies, system/CPU, Go environment and commands. Summaries show minimum, median and maximum per metric without pooling recordings.

默认 `--count 3 --benchtime 1x --cpu 1` 适合检查与初步对比。`--count` 在同一 Go 测试进程内重复，不代表独立进程试验。正式性能结论需要更长测量、多个数据集和重复运行；记录磁盘介质、文件系统、缓存条件和后台负载。Go workspace 会替代 `go.mod` 依赖；报告记录 workspace 状态，也可以用 `GOWORK=off` 验证独立仓库。

Defaults of `--count 3 --benchtime 1x --cpu 1` suit checks and initial comparisons. Repetitions share a Go test process; they are not independent-process trials. Performance conclusions need longer measurements, multiple datasets and repeated runs. Record storage medium, filesystem, cache conditions and background load. Go workspaces replace pinned modules; the runner records workspace state, or use `GOWORK=off` to validate an independent checkout.

## 如何选择 / Selecting a measurement

要估算应用端连续写入成本，请固定采样类型、通道数和刷盘策略，比较 `BenchmarkStorageWriteFlush`。要评估 EDF/BDF 解析与编码的合计成本，使用 [导入基准](SHARED_HUFFMAN.md)。跨机器传输、用户认证、Studio 绘图和分析均在这些计时范围之外。

For application writes, hold sample type, channel count and flush policy constant in `BenchmarkStorageWriteFlush`. Use the [import benchmark](SHARED_HUFFMAN.md) for combined EDF/BDF parsing and encoding costs. The measurements exclude transport, authentication, Studio rendering and analysis.
