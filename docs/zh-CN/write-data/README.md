# 写入多通道信号和采集事件

[文档目录](../../../README.md#文档目录) · [English](../../en/write-data/README.md)

每次采集得到一批样本。将同一通道中连续的样本放在一起，记下该批第一个样本的索引。第二批从上一批的起点加实际样本数开始。若设备漏采 20 点，下一批起点还须加 20，保留真实缺口。

| 输入 | Python | Go |
| --- | --- | --- |
| 单通道整数序列 | `write_int16` 等类型方法 | `WriteContinuousBatch` |
| 单通道 NumPy 数组 | `write_array` | `NewSampleBatch` 后调用 `WriteContinuousBatch` |
| 多通道一组，WAL 同步一次 | `write_channels` | `WriteChannels` |
| 触发、刺激等采集事件 | `append_events` | `AppendEvents` |

## 写入一秒并核对覆盖

[安装 Python 绑定](../get-started/installation.md)和 NumPy。C3 采样率为 256 Hz，C4 为 512 Hz，两条通道覆盖相同时间，样本数相差一倍。元组依次为通道 ID、数据类型、起始索引和一维数组。

<!-- run -->
```python
from tempfile import TemporaryDirectory
import numpy as np
from eegdb_storage import Storage

with TemporaryDirectory() as path, Storage(path) as db:
    sid = "night-1"
    db.create_study(dict(study_id=sid, channels=[
        dict(channel_id=0, label="C3", sample_rate=256, data_type=1),
        dict(channel_id=1, label="C4", sample_rate=512, data_type=1),
    ]))
    db.set_ingest_state(sid, "importing")
    db.write_channels(sid, [
        (0, 1, 0, np.arange(256, dtype=np.int16)),
        (1, 1, 0, np.arange(512, dtype=np.int16)),
    ])
    db.append_events(sid, [dict(type="marker", onset_us=1700000000000000,
                                channel_id=65535, code="lights-off")])
    db.flush(sid)
    coverage = db.signal_coverage(sid)
    assert coverage["0"] == [{"start": 0, "end": 256}]
    assert coverage["1"] == [{"start": 0, "end": 512}]
    assert db.query_events(sid)[0]["code"] == "lights-off"
    db.set_ingest_state(sid, "ready")
    windows = [dict(study_id=sid, channels=[ch], start_us=0, end_us=1000000)
               for ch in (0, 1)]
    assert [w["sample_count"] for w in db.read_windows(windows)] == [256, 512]
```

`onset_us` 是采集时钟上的微秒时间戳，65535 表示全局事件。与窗口比较时先减去已知的记录起点。一次请求每个通道至多出现一次，类型须与建库时的通道定义一致。[类型对照](../reference/python.md)列出 INT24 的容器及取值。

## 从文件导入或中断后继续

1. EDF/BDF 文件可通过 [Studio](https://github.com/EEG-DB/eegdb-studio) 导入。自己编写导入器时，先保存通道定义、标定、原点和文件身份。分批写之前显式设为 `importing`，新建记录省略状态时默认为 `ready`。
2. 只有成功返回后才推进导入进度。信号、事件和元数据分别提交。I/O 出错时不要假定整批回滚。仍能访问时设为 `failed` 并保留不超过 512 字节的失败说明。
3. 核对源文件后重新设为 `importing`，逐通道比较预期区间和 `signal_coverage`，只补缺段。重叠索引后写覆盖先写，覆盖范围本身不能证明数值相同。另查事件，避免重复追加。
4. 刷盘、复核覆盖和事件，再标记 `ready`。存储块时长、应用批次大小和刷盘间隔可以分别[调整](../manage/configuration.md)。

[下一步，查询不连续信号](../query-data/README.md) · [写入可见性](../internals/concurrency.md)
