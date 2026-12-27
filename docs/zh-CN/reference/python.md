# Python API 参考

[文档目录](../../../README.md#文档目录) · [参考手册](README.md) · [English](../../en/reference/python.md)

[安装](../get-started/installation.md) · [完整方法签名](../../generated/python-api.md) · [绑定源码](../../../bindings/python/eegdb_storage/__init__.py) · [状态码](error-codes.md)

## Storage

`Storage(path, library_path=None, *, catalog=None, options=None)` 打开或创建本地库。`library_path` 指定原生库，`catalog` 是外部人员登记目录，`options` 为[配置字典](config-options.md)。配合 `with` 使用，或结束时显式 `close()`。仅查看一个只读段使用 `EDBFile`。

| 任务 | 方法 | 约定 |
| --- | --- | --- |
| 列举与查看 | `list_studies()`, `get_study(study_id)` | ID 列表与单条记录字典 |
| 建库后添加记录 | `create_study(study)` | 指定 `study_id` 和 `channels`，见[首条记录](../get-started/python.md) |
| 导入 | `set_ingest_state`, `ingest_state`, `flush` | [状态与重试](../write-data/README.md)，`flush` 参数为 Study ID |
| 采集事件 | `append_events`, `query_events` | 传事件列表或过滤字典，例如 `{"code_prefix": "stim"}` |
| 质量 | `add_quality_annotation`, `query_quality_overview` | 质量区间按通道索引，保留原始样本 |
| 标注 | `create_annotation_set`, `save_annotation_revision` | [工作标签和修订](../research/annotations.md)，时间用相对微秒 |
| 科研与备份 | `research(op, **fields)` | [操作名、字段](research-json.md)与[恢复示例](../manage/backup-restore.md) |

## write_channels / write_array / read_array

`write_channels(study_id, channels)` 同步写入 1–65536 个不同通道，每项为 `(channel_id, data_type, start_index, ndarray)`。成功返回 `None`。`write_array(name, study_id, channel_id, start_index, values)` 仅写一个通道。数组必须非空、一维、匹配本机 dtype，浮点值须有限。

| data_type | name | NumPy | Go |
| --- | --- | --- | --- |
| 1 | `int16` | `np.int16` | `[]int16` |
| 2 | `int24` | `np.int32` | `[]int32` |
| 3 | `float32` | `np.float32` | `[]float32` |
| 4 | `float64` | `np.float64` | `[]float64` |
| 5 | `int64` | `np.int64` | `[]int64` |

INT24 范围为 −8388608 至 8388607。`read_array(name, study_id, channel_id, start_index, end_index)` 返回独立的 NumPy 数组。`read_int16` 等方法返回列表。两者都跳过缺失点。`signal_coverage(study_id)` 返回的字典用字符串通道号作为键。

## read_windows

`read_windows(windows, snapshot_id="", *, limit=0, timeout_ms=0, packed=False)`

- `windows` 是 1–256 个字典的列表。每项含 `study_id`、同采样率且无重复的 `channels`、一对索引或时间边界，以及可选的 `physical`。见[输入和输出示例](../query-data/README.md)。
- `snapshot_id` 留空读取实时数据。`limit` 限制请求样本工作量，`timeout_ms` 是协作超时，最大 86400000。0 表示未设置相应限制。
- 每个结果保留 `idx_start`、`idx_end`、`sample_rate` 和 `channels`。各通道的 `sample_count` 为实际数目。用 `spans` 还原位置。`packed=True` 时按通道返回 `samples_le` 小端字节，取代 `samples` 列表。INT24 每点 4 字节，`physical` 每点为 float64。

Python 本地校验可能抛出 `TypeError` 或 `ValueError`。捕获 `StorageError` 时保留 `code` 和消息，区分参数、资源和数据冲突。
