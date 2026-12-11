<a id="存储压缩基准"></a>

# 存储压缩基准 / Storage compression base

本页包含逐模式导入对照和整文件压缩对照。记录输入来源、哈希、代码提交、机器配置和计时范围，按同一录音比较结果。

This page contains mode-by-mode import and file-to-file compression. Recording the input source, Hash, code submission, machine configuration and timing range by the same audio comparison.

<a id="导入模式对照"></a>

## 导入模式对照 / Import Mode Contrast

下面命令用 10 秒 block 分别运行各压缩模式，并保留生成的 EDB 文件以便检查体积和算法分布。

The command below is to run the compression mode in 10 seconds and to keep the generated EDB file to check volume and algorithm distribution.

```bash
GOCACHE=/tmp/eegdb-gocache go run ./cmd/compare-compression \
  -block-ms 10000 \
  -keep \
  -tmp /tmp/eegdb-compression-psg \
  /path/to/recording.edf
```

每次命令成功执行后都会生成一份 Excel 工作簿。命令可接受一个或多个 EDF/BDF； 同一次执行的全部输入写入同一份报告。默认路径为 `benchmark-results/<timestamp>-<source>.xlsx`（多文件时使用 `<N>-files`）；可以用 `-report` 指定路径：

The command accepts one or more EDF/BDFs; all inputs from the same execution are written in the same report. The default path is `benchmark-results/<timestamp>-<source>.xlsx` (`<N>-files` for multiple files); the path specified by `-report` can be used:

```bash
go run ./cmd/compare-compression \
  -auto-block \
  -report benchmark-results/realdata-auto.xlsx \
  /path/to/recording-1.edf /path/to/recording-2.edf
```

`Summary` 工作表保存参数、运行环境、每个输入和模式的 EDB/payload/raw 字节数、 压缩率、导入与解码耗时、实际 block 时长和错误；`Inputs` 工作表记录输入清单； `Algorithms` 工作表按输入、模式和 wire code 记录 chunk 数量及占比。数值和百分比 保留为 Excel 数值类型，可直接筛选、汇总和绘图。

`Summary` Sheet saves parameters, operating environment, EDB/payload/raw bytes for each input and mode, compression rate, import and decode time, actual block length and error; `Inputs` sheet records the input list; `Algorithms` sheet numbers and percentages by type of input, mode and wire code records chunk. Values and percentages are reserved as Excel value types and can be directly filtered, aggregated and mapped.

<a id="整文件与一分钟窗口对照"></a>

## 整文件与一分钟窗口对照 / Compare whole file to one minute window

该基准比较了60秒的EEGDB `balanced`和`smallest` (`best`) 进口的全文件及独立的一分钟Zstd,Gzip,以及LZ4压缩。该基准还测量了每个合格的无损失信号编码候选人在全记录和独立60秒信号窗口上的情况。候选人大小保留了源头和说明并添加了估计框架;它们不是EDB文件。

The benchmark compares 60-second EEGDB `balanced` and `smallest` (`best`) imports with whole-file and independent one-minute Zstd, Gzip, and LZ4 compression. It also measures each eligible lossless signal codec candidate over the full recording and independent 60-second signal windows. Candidate sizes retain the source header and annotations and add estimated framing; they are not EDB files.

每个记录运行一次, 使用每个文件的单独输出目录 :

Run once per recording, using a separate output directory for each file:

```bash
python3 scripts/benchmark_edf_comparison.py /path/to/recording.edf \
  --output benchmark-results/run/recording
```

在运行目录中的每一个输入后, 测量处理资源并写入汇总摘要 :

After running every input in a directory, measure process resources and write the aggregate summary:

```bash
python3 scripts/benchmark_resources.py /path/to/recordings benchmark-results/run
python3 scripts/summarize_benchmark.py benchmark-results/run
```

`summary.md`报告中位数和范围横跨录制. 个人文件保留了`comparison.json`和`candidates.json`; `resources/resource-results.csv`包含每个过程的测量. 资源传出会分别运行已编译的二进制,并测量墙上时间,用户加系统CPU时间,以及峰值 RSS. 候选程序内存包括解析全部输入到内存. 单跑的结果是描述性的; 重复的计时结论的测量.

`summary.md` reports medians and ranges across recordings. Individual files retain `comparison.json` and `candidates.json`; `resources/resource-results.csv` contains each process measurement. The resource pass runs compiled binaries individually and measures wall time, user plus system CPU time, and peak RSS. Candidate process memory includes parsing the whole input into memory. Results from a single run are descriptive; repeat measurements for timing conclusions.
<a id="历史-psg-结果2026-07-01"></a>

## 历史 PSG 结果（2026-07-01） / Historical PSG Results (2026-07-01)

这些测量方法描述了 `best` 的历史性执行和单一的 PSG 记录。 当前构建 `smallest`. 用记录的修改、输入出处和机器配置重新运行上面的命令,以获得可比较的结果。

These measurements describe the historical `best` implementation and a single PSG recording. Current builds expose `smallest`. Re-run the command above with a recorded revision, input provenance, and machine configuration to obtain comparable results.

结果同时比较最终 EDB 与源文件之比、压缩 payload 与原始采样之比及导入耗时。`best` 体积最小但明显更慢；`zstd` 在该数据集上是更均衡的选择。

The results compare the final EDB to the source file, the compressed payload to the original sample and the time taken to import it. `best` is minimal but significantly slower; `zstd` is a more balanced choice on this data set.

| Mode | EDB size | EDB/source | Payload/raw | Import time | 说明<br>Notes |
|---|---:|---:|---:|---:|---|
| `best` | `155.97 MB` | `30.39%` | `30.10%` | `~6m15s` | 最佳压缩比, 导入速度要慢得多<br>Best compression ratio, much slower import |
| `zstd` | `173.54 MB` | `33.81%` | `33.55%` | `60.15s` | 此文件的最佳实际默认值<br>Best practical default for this file |
| `flac` | `178.91 MB` | `34.85%` | `34.61%` | `67.15s` | 接近zstd, 速度更慢, 规模更大<br>Close to zstd, slower and larger |
| `lz4` | `183.66 MB` | `35.78%` | `35.54%` | `38.55s` | 完成的固定编码器中最快的导入<br>Fastest import among completed fixed codecs |
| `wavpack` | `239.85 MB` | `46.72%` | `46.58%` | `61.82s` | 此 PSG 文件压缩弱<br>Weak compression on this PSG file |

<a id="历史-best-模式分布"></a>

### 历史 best 模式分布 / History best mode distribution

Best 模式会为不同 chunk 尝试多个候选并选择最短 payload，因此同一 EDB 文件内会出现多种算法。下表展示该次运行的实际选择分布。

Best mode tries multiple candidates and selects the shortest payload for different chunk, so many algorithms appear in the same EDB file. The table below shows the actual selection distribution of this run.

`best` produced `/tmp/eegdb-compression-psg/best/compression-bench.edb`.

- File size: `155,968,625 bytes`
- Blocks: `3670`
- Channels: `23`
- 每个频道样本:`9,173,500`<br>Samples per channel: `9,173,500`
- Payload bytes: `153,255,298`
- 已宣布的未压缩字节: `509,129,250`<br>Declared uncompressed bytes: `509,129,250`
- 非载荷间接费用: `2,713,327 bytes`(文档`1.7%`)<br>Non-payload overhead: `2,713,327 bytes` (`1.7%` of file)

Algorithm distribution:

| Algorithm | Chunks |
|---|---:|
| `rice` (`0x17`) | `54,479` |
| `zstd` (`0x11`) | `17,740` |
| `frame-bitpack` (`0x05`) | `6,099` |
| `flac` (`0x12`) | `5,034` |
| `lz4` (`0x10`) | `557` |
| `delta` (`0x01`) | `501` |
