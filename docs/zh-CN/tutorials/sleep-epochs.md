# 把睡眠记录切成 30 秒的 Epoch

[文档目录](../../../README.md#文档目录) · [应用教程](README.md) · [English](../../en/tutorials/sleep-epochs.md)

假设 C3 和 C4 都为 256 Hz，每个 Epoch 每通道应有 7680 点。生成两段 30 秒信号，让 C4 在第二段末尾缺一个点。本例仅保留两条通道都完整的窗口，并记录排除位置。这个筛选规则由应用决定。

<!-- run -->
```python
from tempfile import TemporaryDirectory
from eegdb_storage import Storage

rate, seconds = 256, 30
width = rate * seconds
with TemporaryDirectory() as path, Storage(path) as db:
    db.create_study(dict(study_id="night-1", channels=[
        dict(channel_id=i, label=label, sample_rate=rate, data_type=1)
        for i, label in enumerate(["C3", "C4"])]))
    for ch in (0, 1):
        db.write_int16("night-1", ch, 0, [ch + 1] * (2 * width - ch))
    requests = [dict(study_id="night-1", channels=[0, 1],
                     start_us=t * 1000000, end_us=(t + seconds) * 1000000)
                for t in range(0, 60, seconds)]
    kept, skipped = [], []
    for w in db.read_windows(requests, limit=2 * 2 * width):
        counts = {c["channel_id"]: c["sample_count"] for c in w["channels"]}
        if counts != {0: width, 1: width}:
            skipped.append((w["idx_start"], counts))
            continue
        kept.append({c["channel_id"]: c["samples"] for c in w["channels"]})
    assert len(kept) == 1
    assert skipped == [(7680, {0: 7680, 1: 7679})]
    print(skipped)
```

**读整晚数据**　8 小时有 960 个不重叠窗口。每次请求 1 至 256 窗，按内存预算分批处理并及时释放结果。单批 32 窗、2 通道、256 Hz 需要预算 491520 点。重复区间和缺口都按请求宽度计入预算。

**加入睡眠分期**　用相对微秒保存[分期标注](../research/annotations.md)。发布前核对信号修订，按人员分组以避免同一人跨训练集和测试集。运行[冻结示例](research-workflow.md)后，使用同一快照 ID 读回窗口，另存排除规则及预处理参数。

[读取接口](../reference/python.md) · [数据集包含哪些信息](../research/datasets.md)
