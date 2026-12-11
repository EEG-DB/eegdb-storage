# 论文预实验：EDF 压缩与 EDB 区间读取

`scripts/paper_pilot.py` 对指定 EDF 逐文件运行现有的压缩对照与 EDB 归档读取基准，保留原始报告、日志、输入 SHA-256、代码提交号及工作区是否有未提交改动。输入数据不复制到仓库；结果写入指定的新目录。

```bash
cd eegdb-storage
python3 scripts/paper_pilot.py \
  --output benchmark-results/paper-pilot-001 \
  /path/to/recording-a.edf /path/to/recording-b.edf
```

替换公开数据集时可使用 CSV 清单；`path` 相对清单所在目录解析，`provenance` 用于记录来源或公开数据集标识。
可从 `scripts/paper_datasets.example.csv` 复制一份清单，填入下载后的 EDF 路径。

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

## HDF5 与 EDB 共用查询清单

HDF5 适配器需要独立 Python 虚拟环境。固定依赖版本：`numpy==2.5.5`、`h5py==3.16.0`。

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

## TimescaleDB 独立容器对照

TimescaleDB 适配器还需在上述虚拟环境安装 `psycopg[binary]==3.3.9`。容器脚本固定 `timescale/timescaledb:2.31.2-pg17`，为单次实验启动本机随机端口和独立数据目录，结束时停止并删除容器；不会连接已有 PostgreSQL 服务。每份 EDF 应使用独立的输出目录。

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

## InfluxDB 3 Core 独立容器对照

镜像固定 `influxdb:3.12.3-core`。下面是小范围流程验证，限制每类查询为 4 条且只执行 1/10 秒窗口；去掉两个限制参数可按完整查询清单运行。容器仅绑定本机随机端口，运行后关闭；管理 token 只保存在子进程内存中。

```bash
docker pull influxdb:3.12.3-core
/tmp/eegdb-paper-hdf5-venv/bin/python scripts/paper_influx_container.py \
  /path/to/recording.edf \
  --queries benchmark-results/public-hdf5-001/recording/run-01/shared-queries.json \
  --output benchmark-results/public-influx-smoke-001 \
  --query-limit-per-group 4 --max-window-seconds 10
```

InfluxDB 使用 `channel` 标签、整数 `value` 字段与按采样率映射的纳秒时间戳；按时间区间和通道读取，逐样本校验。报告的数据目录大小包括 WAL 和元数据；当前短时预实验默认配置没有生成 Parquet 文件，故不能把它的目录大小称为稳定归档压缩率，也不能把热缓冲查询与 EDB/HDF5 的文件读取直接排序。正式实验必须使写入进入 Parquet 并另测冷/热查询，记录完整配置与磁盘状态。

需要先验证 Parquet 归档路径时，可给容器脚本增加 `--parquet-snapshot`。该模式将每次快照的 WAL 文件数设为 2、保留已快照 WAL 数设为 0、最大强制快照等待设为 10 秒，并在查询前等待至少一个 Parquet 文件；参数会记入 `container.json`。这是单独的快照配置实验，不应与默认配置的目录大小混在同一组统计。即使生成 Parquet，目录占用仍须分别报告 Parquet 与包含元数据的整个目录。
总入口使用相应的 `--influx-parquet-snapshot` 参数，并在 `run.json` 和结果的 `config` 列记录此选择。

可以由总入口一次运行所有已实现的适配器。下例中的两个 Influx 限制参数仅用于快速验证；正式运行时应删除它们，并重复至少三次。

```bash
python3 scripts/paper_pilot.py \
  --manifest /path/to/datasets.csv \
  --output benchmark-results/all-systems-001 \
  --hdf5-python /tmp/eegdb-paper-hdf5-venv/bin/python \
  --timescale --influx --estimate-audit \
  --influx-query-limit-per-group 4 --influx-max-window-seconds 10
```

结果中的 `shared_query_results.csv` 会追加 TimescaleDB 行模式、压缩模式和 InfluxDB 行。Influx 只运行清单中的一个开发子集时，其 `queries` 数量不同于其他系统，**不可直接比较 P50/P95**；正式全量运行才有相同查询集合。各系统当前分别通过 Go 直接读取、Python HDF5 API、本机 PostgreSQL TCP 和 Influx HTTP 访问。投稿级跨系统延迟结论还需统一客户端计时边界与缓存状态。

主要输出：

- `run.json`：机器环境、参数、输入文件大小与哈希、存储及编码库代码版本。
- `size_results.csv`：EDF 整文件/一分钟独立文件压缩，以及 EDB 物理文件大小。原脚本的 codec 候选投影保留在逐文件 `comparison.json`，不混入物理文件大小汇总。
- `archive_results.csv`：EDB 归档字节数、写入时间、单通道一秒查询 P50/P95 和无损回读结果。
- `shared_query_results.csv`（启用 HDF5 时）：完全相同查询清单下的 EDB/HDF5 区间查询结果。
- `estimate_results.csv`（启用 `--estimate-audit` 时）：实际选择的估算误差、探索与复用次数、payload 字节及无损回读。估算误差只统计计划算法与实际算法一致的探索块；不代表穷举最优 regret。
- 每个文件与每次运行的 `comparison.log`、`archive.log` 及原始报告。

当前各测试路径的计时边界与 EDB 窗口策略不同。`comparison` 固定 60 秒窗口，文件压缩时间不含 EDF 解析和 EDB 写盘；`archive` 使用按 EDF 选择的 10/30/60 秒物理窗口，写入计时不含 EDF 解析，查询为预热后的 EDB Reader 单通道一秒读取。不能把两者的字节数当成同一次运行的结果，也不能直接比较文件压缩与 EDB 导入耗时。该脚本供预实验与流程验证；投稿结果还需统一计时边界、冷热缓存与估算器消融。
