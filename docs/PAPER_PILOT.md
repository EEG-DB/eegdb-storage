<a id="论文预实验edf-压缩与-edb-区间读取"></a>

# 论文预实验：EDF 压缩与 EDB 区间读取 / Thesis pre-exposure: EDF compression and EDB intervalidation

`scripts/paper_pilot.py` 对指定 EDF 逐文件运行现有的压缩对照与 EDB 归档读取基准，保留原始报告、日志、输入 SHA-256、代码提交号及工作区是否有未提交改动。输入数据不复制到仓库；结果写入指定的新目录。

`scripts/paper_pilot.py` Reads the baseline of the existing compression against the EDB archive for the specified EDF file-by-file operation, and retains any unsubmitted changes to the original report, log, input SHA-256, code submission number and workspace. The input data is not copied to the repository; the result is written in the given new directory.

```bash
cd eegdb-storage
python3 scripts/paper_pilot.py \
  --output benchmark-results/paper-pilot-001 \
  /path/to/recording-a.edf /path/to/recording-b.edf
```

替换公开数据集时可使用 CSV 清单；`path` 相对清单所在目录解析，`provenance` 用于记录来源或公开数据集标识。 可从 `scripts/paper_datasets.example.csv` 复制一份清单，填入下载后的 EDF 路径。

The CSV list can be used to replace the open data set; `path`'s relative inventory is analysed, `provenance` is used to record source or public data set identifiers. A list can be copied from `scripts/paper_datasets.example.csv` and entered into the downloaded EDF path.

```csv
id,path,provenance
recording-a,../data/recording-a.edf,public-dataset-and-version
recording-b,../data/recording-b.edf,public-dataset-and-version
```

```bash
python3 scripts/paper_pilot.py \
  --manifest /path/to/datasets.csv \
  --output benchmark-results/public-run-001 \
  --repeats 3 --gomaxprocs 4
```

<a id="hdf5-与-edb-共用查询清单"></a>

## HDF5 与 EDB 共用查询清单 / HDF5 common query list with EDB

HDF5 适配器需要独立 Python 虚拟环境。固定依赖版本：`numpy==2.5.5`、`h5py==3.16.0`。

The HDF5 adapter needs an independent Python virtual environment. Fixed-dependent version: `numpy==2.5.5`, `h5py==3.16.0`.

```bash
python3 -m venv /tmp/eegdb-paper-hdf5-venv
/tmp/eegdb-paper-hdf5-venv/bin/python -m pip install --only-binary=:all: \
  numpy==2.5.5 h5py==3.16.0
python3 scripts/paper_pilot.py \
  --manifest /path/to/datasets.csv \
  --output benchmark-results/public-hdf5-001 \
  --hdf5-python /tmp/eegdb-paper-hdf5-venv/bin/python
```

该模式生成同一份 `shared-queries.json`，分别读取 HDF5 10 秒块、HDF5 60 秒块和固定 60 秒 EDB。查询包括 1/10/60 秒与全量的单通道、全部通道区间；每条查询在两种格式中使用相同通道、采样索引和预期 SHA-256。计时仅含读取，哈希验证在计时外。`shared_query_results.csv` 汇总 P50/P95。HDF5 使用每通道一个数据集、Gzip 4 和 Shuffle；这是原始信号文件基线，**不是 NWB 文件**，也不保存 EDF 注释。

This mode generates the same `shared-queries.json` , read HDF5 10s, HDF5 60s and fixed 60s EDBs, respectively. The query consists of 1/10/60 seconds and a full amount of single channel, all-channel area; each query uses the same channel, sample index and expected SHA-256 in both formats. The count only contains readable, and Hash validates over time. `shared_query_results.csv` Summary P50/P95. HDF5 uses one data set per channel, Gzip 4 and Shuffle; this is the baseline of the original letter document,**not a NWB document** and does not save EDF comments.

<a id="timescaledb-独立容器对照"></a>

## TimescaleDB 独立容器对照 / TimescaleDB stand-alone container comparison

TimescaleDB 适配器还需在上述虚拟环境安装 `psycopg[binary]==3.3.9`。容器脚本固定 `timescale/timescaledb:2.31.2-pg17`，为单次实验启动本机随机端口和独立数据目录，结束时停止并删除容器；不会连接已有 PostgreSQL 服务。每份 EDF 应使用独立的输出目录。

The TimescaleDB adapter is also required to install `psycopg[binary]==3.3.9` in the above-mentioned virtual environment. The packaging script fixes `timescale/timescaledb:2.31.2-pg17`, where random ports and independent data directories are activated for a single experiment, stop and remove containers at the end; no connection will be made to PostgreSQL services already available. Each EDF should use an individual output directory.

```bash
/tmp/eegdb-paper-hdf5-venv/bin/python -m pip install --only-binary=:all: \
  'psycopg[binary]==3.3.9'
docker pull timescale/timescaledb:2.31.2-pg17
/tmp/eegdb-paper-hdf5-venv/bin/python scripts/paper_timescale_container.py \
  /path/to/recording.edf \
  --queries benchmark-results/public-hdf5-001/recording/run-01/shared-queries.json \
  --output benchmark-results/public-timescale-001
```

适配器将原始数字采样逐行导入 `(channel_id, sample_index, value)` hypertable，同时测普通行存储与压缩分块存储。查询使用与 HDF5/EDB 相同的索引区间和逐通道 SHA-256。报告单表占用与数据库累计占用；单表值与 EDB/HDF5 文件字节可作结构性比较，数据库累计占用同时包含普通行模式与压缩模式，**不能作为压缩模式的独立数据库占用**。TimescaleDB 查询经本机 TCP/Python 客户端，HDF5 与 EDB 是本进程内读取，因此当前延迟只用于探索，投稿前须补同层次的端到端 API 对照。

The adaptor imports the original digital sample by line into `(channel_id, sample_index, value)` hyppertable, while measuring normal line storage and compression fraction storage. The query uses the same index space and channel-by-line SHA-256 as HF5/EDB. Reportsheets are used in cumulative access to databases; table values can be structurally compared with EDB/HDF5 bytes that contain both normal row and compressed modes, and **cannot occupy** as an independent database of compression mode. TimescaleDB queries are based on TCP/Python client, HDF5 and EDB are read in this process, so they are currently delayed only for exploration, before a draft has to be supplemented by a level-to-end API comparison.

<a id="influxdb-3-core-独立容器对照"></a>

## InfluxDB 3 Core 独立容器对照 / InfluxDB 3 Core Individual Container Comparison

镜像固定 `influxdb:3.12.3-core`。下面是小范围流程验证，限制每类查询为 4 条且只执行 1/10 秒窗口；去掉两个限制参数可按完整查询清单运行。容器仅绑定本机随机端口，运行后关闭；管理 token 只保存在子进程内存中。

Mirrors fix `influxdb:3.12.3-core`. Below is the small-scale process validation, which limits each type of query to 4 and executes only 1/10 second windows; removes two limiting parameters to run on a complete search list. The container only binds random ports to the engine and closes after running; manages token saves only in subprocess memory.

```bash
docker pull influxdb:3.12.3-core
/tmp/eegdb-paper-hdf5-venv/bin/python scripts/paper_influx_container.py \
  /path/to/recording.edf \
  --queries benchmark-results/public-hdf5-001/recording/run-01/shared-queries.json \
  --output benchmark-results/public-influx-smoke-001 \
  --query-limit-per-group 4 --max-window-seconds 10
```

InfluxDB 使用 `channel` 标签、整数 `value` 字段与按采样率映射的纳秒时间戳；按时间区间和通道读取，逐样本校验。报告的数据目录大小包括 WAL 和元数据；当前短时预实验默认配置没有生成 Parquet 文件，故不能把它的目录大小称为稳定归档压缩率，也不能把热缓冲查询与 EDB/HDF5 的文件读取直接排序。正式实验必须使写入进入 Parquet 并另测冷/热查询，记录完整配置与磁盘状态。

InfluxDB uses the `channel` label, the integer `value` field and the nanosecond time stamp that is mapd by sampling rate; read over time and channel, and validates by sample. The reported data catalogue size includes WAL and metadata; the current default configuration for short-lived pre-tests does not generate Parquet files, so it cannot call its directory size a stable archive compression, nor can you read the heat buffer query with the EDB/HDF5 file in direct order. Formal experiments must include entry to Parquet and other cold/thermal queries, recording complete configuration and disk status.

需要先验证 Parquet 归档路径时，可给容器脚本增加 `--parquet-snapshot`。该模式将每次快照的 WAL 文件数设为 2、保留已快照 WAL 数设为 0、最大强制快照等待设为 10 秒，并在查询前等待至少一个 Parquet 文件；参数会记入 `container.json`。这是单独的快照配置实验，不应与默认配置的目录大小混在同一组统计。即使生成 Parquet，目录占用仍须分别报告 Parquet 与包含元数据的整个目录。 总入口使用相应的 `--influx-parquet-snapshot` 参数，并在 `run.json` 和结果的 `config` 列记录此选择。

Add container scripts when the Parquet archive path needs to be verified first `--parquet-snapshot` . This mode sets the number of WAL files to 2 for each snapshot, maintains the number of WALs to 0, has a maximum mandatory snapshot to wait for 10 seconds and waits for at least one Parquet file before searching; parameters will be entered `container.json` . This is a separate snapshot configuration experiment and should not be counted in the same group as the default configuration. Even if Parquet is generated, the directory occupancy must be reported separately to Parquet and to the entire directory containing metadata. `--influx-parquet-snapshot` Parameters, and `run.json` And the result. `config` Column records this selection.

可以由总入口一次运行所有已实现的适配器。下例中的两个 Influx 限制参数仅用于快速验证；正式运行时应删除它们，并重复至少三次。

The two Influx limits in the next example are used only for quick validation; they should be deleted and repeated at least three times.

```bash
python3 scripts/paper_pilot.py \
  --manifest /path/to/datasets.csv \
  --output benchmark-results/all-systems-001 \
  --hdf5-python /tmp/eegdb-paper-hdf5-venv/bin/python \
  --timescale --influx --estimate-audit \
  --influx-query-limit-per-group 4 --influx-max-window-seconds 10
```

结果中的 `shared_query_results.csv` 会追加 TimescaleDB 行模式、压缩模式和 InfluxDB 行。Influx 只运行清单中的一个开发子集时，其 `queries` 数量不同于其他系统，**不可直接比较 P50/P95**；正式全量运行才有相同查询集合。各系统当前分别通过 Go 直接读取、Python HDF5 API、本机 PostgreSQL TCP 和 Influx HTTP 访问。投稿级跨系统延迟结论还需统一客户端计时边界与缓存状态。

The result `shared_query_results.csv` adds the TimescaleDB line model, compression mode and InfluxDB lines. Influx only runs one of the development subsets of the list, its number of `queries` is different from that of other systems. **does not directly compare P50/P95**; the same collection of queries exists for official full-volume operations. The current system uses Go to read directly, Python HDF5 API, this machine PostgreSQL TCP and Influx HTTP access.

主要输出：

Main output:

- `run.json`：机器环境、参数、输入文件大小与哈希、存储及编码库代码版本。<br>`run.json`: Machine environment, parameters, input file size and Hashi, storage and coding library code version.
- `size_results.csv`：EDF 整文件/一分钟独立文件压缩，以及 EDB 物理文件大小。原脚本的 codec 候选投影保留在逐文件 `comparison.json`，不混入物理文件大小汇总。<br>`size_results.csv`: EDF whole file/ one minute independent file compression, and EDB physical file size. The original script's codec candidate projection is kept in document by document `comparison.json`, without mixing the physical file size summary.
- `archive_results.csv`：EDB 归档字节数、写入时间、单通道一秒查询 P50/P95 和无损回读结果。<br>`archive_results.csv`: EDB archive bytes, writing time, single-channel one second query P50/P95 and no loss of readback results.
- `shared_query_results.csv`（启用 HDF5 时）：完全相同查询清单下的 EDB/HDF5 区间查询结果。<br>`shared_query_results.csv` (enabled HDF5): The EDB/HDF5 interval search results under the same search list.
- `estimate_results.csv`（启用 `--estimate-audit` 时）：实际选择的估算误差、探索与复用次数、payload 字节及无损回读。估算误差只统计计划算法与实际算法一致的探索块；不代表穷举最优 regret。<br>`estimate_results.csv` (when `--estimate-audit` is enabled): The actual selection of estimation errors, the number of explorations and reuses, the payload bytes and no loss reading back. The estimated error is only an exploration block with statistical plan algorithms that are consistent with actual algorithms; it does not represent the best regret available.
- 每个文件与每次运行的 `comparison.log`、`archive.log` 及原始报告。<br>Every file with each running `comparison.log`, `archive.log` and original report.

当前各测试路径的计时边界与 EDB 窗口策略不同。`comparison` 固定 60 秒窗口，文件压缩时间不含 EDF 解析和 EDB 写盘；`archive` 使用按 EDF 选择的 10/30/60 秒物理窗口，写入计时不含 EDF 解析，查询为预热后的 EDB Reader 单通道一秒读取。不能把两者的字节数当成同一次运行的结果，也不能直接比较文件压缩与 EDB 导入耗时。该脚本供预实验与流程验证；投稿结果还需统一计时边界、冷热缓存与估算器消融。

The timed boundaries of the current test paths differ from the EDB window policy. `comparison` fixes a 60-second window, and file compression times do not include EDF resolution and EDB writing disks; `archive` uses a 10/30/60-second physical window selected by EDF to write an EDF resolution without Query for one second of the preheating EDB Reader single channel. They cannot be treated as the result of the same operation, nor can they directly compare file compression with EDB import time. This script is used for pretesting and process validation; the projection results also need to be unified over timescaled, cooled down and estimated.

<a id="实验设计与统计口径"></a>

## 实验设计与统计口径 / Pilot design and statistical calibration

<a id="固定机器"></a>

### 固定机器 / Fixed machine

预实验机器：AMD Ryzen 7 6800U（8 核 16 线程）、约 12.8 GiB 内存、ext4/NVMe、Docker 29.7.2。实际每次运行以 `run.json` 采集的环境为准，包括 CPU governor、可用磁盘空间、代码提交号和工作区差异指纹。当前 governor 为 `powersave`；正式计时应固定供电、电源模式，并在机器空闲时重复运行。

Pre-test machines: AMD Ryzen 7 6800 U (8 nucleo 16) approximately 12.8 GiB memory, ext 4/NVME, Docker 29.7.2. The actual operation is based on the environment collected by `run.json`, including CPU governor, usable disk space, code submission and work area different fingerprints. governor is currently `powersave`; power supply mode should be fixed in the official meter and repeated when the machine is idle.

<a id="输入与统计单位"></a>

### 输入与统计单位 / Enter and Statistical Unit

- 每份 EDF 是一个独立记录。保存原始文件，不做预先滤波、重采样或数值量化。<br>Each EDF is a separate record. Saves the original file without prefiltration, re-sampling or quantifying the value.
- 清单记录 `id,path,provenance`；正式清单另附公开下载地址、数据集版本、许可、通道数、采样率、数字位宽、时长、文件 SHA-256。<br>Inventory record `id,path,provenance`; the official list is accompanied by a publicly available download address, version of the data set, permissions, number of channels, sampling rate, digital bit width, length of time, file SHA-256.
- 压缩和查询首先比较无损原始数字样本，逐样本验证回读。带注释的文件另说明事件/注释是否进入各方案的字节统计。<br>Compression and query are first compared to the original digital sample, which is validated on a sample-by-sample basis. The explanatory document also indicates whether events/notes go into bytes of programmes.
- 每条记录单独运行各方案，结果按记录汇总。多次查询同一记录用于估计延迟分布，不当作多个独立数据集。<br>Each record runs its programmes separately and the results are summarized by record. Multiple searches of the same records are used to estimate the delayed distribution, rather than as multiple stand-alone data sets.

<a id="基线与隔离变量"></a>

### 基线与隔离变量 / Baseline and segregation variables

1. **编码层**：固定 Delta、Rice、FLAC、Zstd 与 `fast`、`balanced`、`smallest`；同一通道样本、同一物理窗口。记录 codec payload、估算误差、实际选择、耗时。估算器消融需另加追踪，不从存储文件大小反推。<br>**Encoding Layer**: Fixed Delta, Rice, FLAC, Zstd and `fast` 、 `balanced` 、 `smallest` ;samples of the same channel, the same physical window. Record codec payload, estimation error, actual selection, and time-consuming. The emulator melts with additional tracking, without pushing back from the size of the stored file.
2. **文件层**：EDF 原文件、整文件 Zstd、独立一分钟 Zstd 文件、HDF5 分块压缩、EEGDB EDB。整文件 Zstd 只属于归档对照；查询对照需使用可独立定位的分块文件。HDF5 适配器只存原始信号，不宣称生成 NWB。分别报告完整物理文件字节和有效原始样本字节作分母。<br>**File Layer**: EDF original file, whole file Zstd, Independent Minute Zstd file, HDF5 segment compression, EEGDB EDB. The entire file Zstd is only an archive comparison; searching requires the use of a separate, identifiable segment file. The HDF5 adaptor saves only the original signal and does not claim to generate NWB. Report the full physical file bytes and valid original sample bytes as denominators.
3. **数据库层**：EEGDB 与确定版本的 InfluxDB、TimescaleDB。逻辑记录至少含 `recording_id`、`channel_id`、`sample_index`、`value`；若系统要求时间戳，由记录起点与采样率推导。各方案保存同一批样本与必要的通道元数据，报告数据库目录总占用及额外索引成本。数据库按同样的采样索引区间返回数值，验证顺序和逐样本相等。<br>**Database level**: EEGDB . Logical records contain at least `recording_id` 、 `channel_id` 、 `sample_index` 、 `value` ; if the system requires a time stamp, the starting point of the record and the sampling rate is extrapolated. The programmes keep the same sample and the necessary channel metadata, report the total occupancy of the database directory and the additional index costs. The database returns the values in the same sample index range, the order of validation and the same sample by sample.

<a id="统一查询工作负载"></a>

### 统一查询工作负载 / Align Query Load

- 窗口长度：1 秒、10 秒、60 秒、完整记录；单通道与全部通道。<br>Window length: 1 second, 10 seconds, 60 seconds, complete record; single channel and all channels.
- 位置：按固定随机种子从每条记录抽取，保存查询清单供所有系统复用；包含开头、中间和末尾的边界查询。<br>Location: A fixed, random torrent is extracted from each record and a search list is saved for reuse in all systems; it contains an initial, intermediate and end border query.
- 冷缓存与热缓存分别统计。热缓存先预热，再至少重复 500 次短查询；报告 P50、P95 和读取/返回字节数。冷缓存必须独立说明重启或缓存清理方法。<br>Cold caches are counted separately from heat caches. Thermal caches preheat and repeat at least 500 short queries; report P50, P95 and read/revert bytes. Cold caches must independently indicate the method of restarting or cache clean-up.
- 写入计时统一从已解析的原始数字样本开始，至数据持久化完成；EDF 解析时间单列。另报告完整导入总时间，避免把不同计时边界混作吞吐结论。<br>Writes the time-harmonisation from the original digital sample that has been solved to the end of the data-renewal; EDF resolution time is separated. Separate reports are fully imported into the total time and do not mix different time-based boundaries into a stale conclusion.

<a id="正式结果所需复核"></a>

### 正式结果所需复核 / Review of formal results required

- 每项至少 3 次独立运行，记录运行顺序；随机化系统测试顺序以减小温度和后台任务影响。<br>At least three independent runs per individual, recording the sequence of operations; randomized system testing sequences to reduce temperature and backstage task effects.
- 对每份记录保存输入哈希、所有命令、容器镜像版本、配置、原始日志、结果 CSV 与解析脚本。<br>Enter Hashi, all commands, container mirror versions, configuration, original logs, CSV and parse scripts for each record.
- 在多来源、不同采样率和位宽的数据上分别分析；先给每份记录结果，再给跨记录中位数及区间。<br>Analyses on multiple sources, different sampling rates and bitwidth data; results are given for each record, then medians and ranges across records.
- 当前 `paper_pilot.py` 已覆盖文件压缩、EDB 一秒归档查询、HDF5/EDB 共用查询清单、TimescaleDB 行与压缩模式、InfluxDB 3 Core，以及估算器实际决策误差审计。数据库适配器已经验证同一批样本的回读；InfluxDB 默认短时测试只生成 WAL，须以持久化 Parquet 的独立运行补充归档占用。<br>The current `paper_pilot.py` has covered file compression, EDB one-second archiving query, HDF5/EDB common query list, TimescaleDB lines and compression mode, InfluxDB 3 Core, and the estimater's actual decision error audit. The database adaptor has validated a return reading of the same sample; the InfluxDB default short time test only generates WAL, which must be occupied by an independent run-in supplement to sustain Parquet.
- 估算误差仅对“执行了探索、计划算法与实际算法相同”的块计算；复用块没有新的候选估算值。当前审计不计算相对穷举最优算法的 regret，也不构成估算器消融。需要加入关闭估算、每块穷举、固定算法、固定窗口等同一数据流对照。<br>Estimation errors are calculated only for a block of “explored, planned algorithms are the same as actual algorithms”; there is no new candidate estimate for the duplicate block. The current audit does not calculate the relative best method regret and does not constitute an emulator digestion.
- 现有各适配器的写入计时边界、查询访问层、缓存状态尚未统一，不能据当前延迟或导入时间给出跨系统优劣结论。正式实验须实现同层次客户端接口，并分别报告热缓存与冷缓存结果。<br>The existing adapters do not yet have a uniform time boundary, query access level, and cache status to draw cross-system conclusions based on current delays or import times. Formal experiments require interfaces with the same level of client and separate reports on heat and cold cache results.

<a id="执行清单"></a>

### 执行清单 / Implementation list

1. 下载并保留至少三个公开来源的 EDF，覆盖 16/24 位、不同通道数与采样率，并附来源页、许可、版本或访问日期；保留原文件与 SHA-256。不要仅以当前三份同系列 24 位 EDF 形成论文结论。<br>Download and retain at least three open-source EDFs, covering 16/24 bits, different channel numbers and sampling rates, with source pages, permissions, versions or dates of access; and keep the original document and SHA-256. Do not just draw conclusions from the current three same series of 24 EDFs.
2. 将每份文件写入 `scripts/paper_datasets.example.csv` 所示清单，先单文件跑通，再以 `--repeats 3` 跑完整清单；每次使用新输出目录。固定本机供电模式、`GOMAXPROCS`、容器资源上限，并记录后台负载。<br>Write each document to the list shown in `scripts/paper_datasets.example.csv`, run first on a single file and then run the complete list using `--repeats 3`; use a new output directory every time. Fixed home-based mode of power supply, `GOMAXPROCS`, maximum container resources, and record backstage loads.
3. 分开报告文件压缩的“完整 EDF 字节”和数据库/编码的“原始数字样本字节”分母；为注释、元数据及索引列单独列出是否纳入。对每个基线检查全量回读与查询哈希。<br>Separated from the full EDF bytes of reporting files and the " original digital sample bytes" denominator of databases/codings; separate entries for comments, metadata and index columns. Check each baseline to read back in full and search for Hash.
4. 编码层补做同窗口、同候选集下的固定算法、每块穷举最优、关闭缓存复用与当前估算选择；统计估算误差、选择错误率、相对最优字节损失及编码 CPU 时间。<br>Encoding layers to complete the same window, fixed algorithms under the same candidate set, optimal size per block, close the cache back-up and current estimation selection; statistical estimates error, selection error rate, relative best bytes loss and coding CPU time.
5. 存储层分别比较 EDF、整文件 Zstd、可随机访问的分块 Zstd、HDF5 10/60 秒、EEGDB EDB；数据库层比较 TimescaleDB 行/压缩与 InfluxDB 3 的默认 WAL 和明确配置的 Parquet 快照。默认 WAL 与 Parquet 视为两组配置。<br>The reservoir compares EDF, whole file Zstd, randomly accessible fractions Zstd, HDF5 10/60 seconds, EEGDB EDB; the database layer compares TimescaleDB lines/compressions with the default Wall and Parquet snapshots of InfluxDB 3. The default WAL and Parquet are considered two sets of configurations.
6. 将各系统的写入计时统一为“已解析样本到持久化完成”，同时另报 EDF 解析和端到端导入；将查询统一到同一客户端接口与相同结果物化程度。分别跑热缓存、冷缓存，单通道/全部通道的 1/10/60 秒和全记录查询。<br>Aligns the writing of systems to "Desolved Samples to Endurance Completed" and also reports EDF resolution and end-to-end import; consolidates queries into the same client interface with the same result. Runs thermal cache, cold caches, 1/10/60 seconds for single/full channel and full record query.
7. 按记录展示三次独立运行的分布，再按公开数据来源和信号属性分层汇总。论文中给出脚本版本、镜像摘要、命令、数据清单、失败案例和所有原始结果；只在完成第 4、6 步后主张估算器或跨系统性能优势。<br>The paper presents script versions, mirror summaries, commands, data lists, failure cases and all original results by record. Only an estimate or cross-system performance advantage is advocated after step 4 and 6.
