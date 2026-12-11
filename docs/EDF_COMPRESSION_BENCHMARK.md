# EDF Compression Benchmark

Date: 2026-07-01

本文记录一次固定数据集上的 EDF 压缩实测，用于比较 codec 模式，不代表所有 EEG 数据的通用结论。日期、输入文件和命令均保留，便于后续复现和横向比较。

## Input

### 中文说明

输入是约 513 MB 的 Biosig/Biosemi EDF/BDF 数据，输出写入临时目录。源文件路径是运行基准时的本机路径，并不是仓库内 fixture。

- Historical input: one privately held PSG EDF recording.
- Source format: Biosig/Biosemi EDF/BDF data
- Source size: `513,318,766 bytes` (`513.32 MB`)
- Import block duration: `10000 ms`
- Output directory: `/tmp/eegdb-compression-psg`

## Command

### 中文说明

下面命令用 10 秒 block 分别运行各压缩模式，并保留生成的 EDB 文件以便检查体积和算法分布。

```bash
GOCACHE=/tmp/eegdb-gocache go run ./cmd/compare-compression \
  -block-ms 10000 \
  -keep \
  -tmp /tmp/eegdb-compression-psg \
  /path/to/recording.edf
```

每次命令成功执行后都会生成一份 Excel 工作簿。命令可接受一个或多个 EDF/BDF；
同一次执行的全部输入写入同一份报告。默认路径为
`benchmark-results/<timestamp>-<source>.xlsx`（多文件时使用 `<N>-files`）；可以用
`-report` 指定路径：

```bash
go run ./cmd/compare-compression \
  -auto-block \
  -report benchmark-results/realdata-auto.xlsx \
  /path/to/recording-1.edf /path/to/recording-2.edf
```

`Summary` 工作表保存参数、运行环境、每个输入和模式的 EDB/payload/raw 字节数、
压缩率、导入与解码耗时、实际 block 时长和错误；`Inputs` 工作表记录输入清单；
`Algorithms` 工作表按输入、模式和 wire code 记录 chunk 数量及占比。数值和百分比
保留为 Excel 数值类型，可直接筛选、汇总和绘图。

## Historical results

These measurements describe the historical `best` implementation and a single PSG recording. Current builds expose `smallest`. Re-run the command above with a recorded revision, input provenance, and machine configuration to obtain comparable results.

### 中文说明

结果同时比较最终 EDB 与源文件之比、压缩 payload 与原始采样之比及导入耗时。`best` 体积最小但明显更慢；`zstd` 在该数据集上是更均衡的选择。

| Mode | EDB size | EDB/source | Payload/raw | Import time | Notes |
|---|---:|---:|---:|---:|---|
| `best` | `155.97 MB` | `30.39%` | `30.10%` | `~6m15s` | Best compression ratio, much slower import |
| `zstd` | `173.54 MB` | `33.81%` | `33.55%` | `60.15s` | Best practical default for this file |
| `flac` | `178.91 MB` | `34.85%` | `34.61%` | `67.15s` | Close to zstd, slower and larger |
| `lz4` | `183.66 MB` | `35.78%` | `35.54%` | `38.55s` | Fastest import among completed fixed codecs |
| `wavpack` | `239.85 MB` | `46.72%` | `46.58%` | `61.82s` | Weak compression on this PSG file |

## Best Mode Details

### 中文说明

Best 模式会为不同 chunk 尝试多个候选并选择最短 payload，因此同一 EDB 文件内会出现多种算法。下表展示该次运行的实际选择分布。

`best` produced `/tmp/eegdb-compression-psg/best/compression-bench.edb`.

- File size: `155,968,625 bytes`
- Blocks: `3670`
- Channels: `23`
- Samples per channel: `9,173,500`
- Payload bytes: `153,255,298`
- Declared uncompressed bytes: `509,129,250`
- Non-payload overhead: `2,713,327 bytes` (`1.7%` of file)

Algorithm distribution:

| Algorithm | Chunks |
|---|---:|
| `rice` (`0x17`) | `54,479` |
| `zstd` (`0x11`) | `17,740` |
| `frame-bitpack` (`0x05`) | `6,099` |
| `flac` (`0x12`) | `5,034` |
| `lz4` (`0x10`) | `557` |
| `delta` (`0x01`) | `501` |

## Takeaways

### 中文说明

- 存储空间优先时可选择 `best`，但需要接受更长的导入时间。
- 导入速度和压缩率需要平衡时，该数据集上推荐 `zstd`。
- 算法效果依赖信号特征，WavPack 在本次 PSG 数据表现较弱，不应据此推断所有数据集。

- Use `best` when storage size matters more than import time. It compressed this EDF to about `30.39%` of the original file size.
- Use `zstd` as the practical default when import speed matters. It was only `17.57 MB` larger than `best`, while finishing much faster.
- Avoid `wavpack` for this kind of PSG input unless later datasets show a different pattern.
