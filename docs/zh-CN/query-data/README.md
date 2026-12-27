# 按样本或时间查询信号

[文档目录](../../../README.md#文档目录) · [English](../../en/query-data/README.md)

先用 `list_studies()` 找到记录，再用 `get_study(study_id)` 查看通道 ID、类型和采样率。通道 0 有效。以下区间都包含起点、排除终点。

| 需求 | Python / Go | 结果 |
| --- | --- | --- |
| 已知类型，读取连续片段 | `read_int16` / `ReadInt16ByIndex` | 紧凑样本，跳过缺失点 |
| 只看哪些位置有数据 | `signal_coverage` / `SignalCoverage` | 通道到有效区间的映射 |
| 按时间对齐或读取冻结数据 | `read_windows` / `ReadWindows` | 按请求顺序保留各窗边界、通道和有效段 |
| 所有通道在同一索引范围的一致视图 | `query_study_signal_snapshot` / `QueryStudySignalSnapshot` | 持有独占操作锁，限制范围以缩短阻塞 |

## 区分零值和缺口

请求 `[1,5)`，实际只有索引 1、2、4。样本数组里没有缺口占位符。按 `spans` 依次消费样本，减去请求起点得到窗口内位置。

<!-- run -->
```python
from tempfile import TemporaryDirectory
from eegdb_storage import Storage

with TemporaryDirectory() as path, Storage(path) as db:
    db.create_study(dict(study_id="night-1", channels=[
        dict(channel_id=0, label="C3", sample_rate=256, data_type=1)]))
    db.write_int16("night-1", 0, 1, [12, 0])
    db.write_int16("night-1", 0, 4, [-8])
    request = dict(study_id="night-1", channels=[0], idx_start=1, idx_end=5)
    window, = db.read_windows([request])
    channel, = window["channels"]
    assert channel["samples"] == [12, 0, -8]
    base = window["idx_start"]
    aligned = [None] * (window["idx_end"] - base)
    cursor = 0
    for span in channel["spans"]:
        lo, hi = span["start"] - base, span["end"] - base
        aligned[lo:hi] = channel["samples"][cursor:cursor + hi - lo]
        cursor += hi - lo
    assert cursor == channel["sample_count"]
    assert aligned == [12, 0, None, -8]
    print(aligned)
```

有效掩码为 `[1, 1, 0, 1]`。索引 2 的零值保留，索引 3 显示为 `None`。可另外生成布尔掩码。滤波或差分前先确定是否允许跨缺口计算。

## 时间窗口

- `idx_start/idx_end` 按通道计数。`start_us/end_us` 相对记录起点，单位微秒。每个窗口只给一对边界，时间上下界分别向上取整到采样位置。
- 第 2 秒为 `[1000000,2000000)` 微秒，在 256 Hz 下对应 `[256,512)`，在 512 Hz 下对应 `[512,1024)`。同一窗内通道必须同频。不同采样率请用[两个时间窗](../write-data/README.md)。
- 需要物理量时核对通道标定，再为 INT16 或 INT24 窗设置 `physical=True`。实时窗口之间可能发生写入。复现实验时传入已冻结的 `snapshot_id`。

[下一步，按 30 秒分窗](../tutorials/sleep-epochs.md) · [读取预算和查询路径](../internals/read-path.md)
