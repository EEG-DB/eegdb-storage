# 记录通道质量问题

[文档目录](../../../README.md#文档目录) · [科研数据管理](README.md) · [English](../../en/research/quality.md)

示例标记 C3 的索引区间 `[1, 3)`。质量标记使用通道索引，人工分期使用记录起点后的微秒。写入质量标记后，应用仍然可以读取原始样本。

<!-- run -->
```python
from tempfile import TemporaryDirectory
from eegdb_storage import Storage

with TemporaryDirectory() as path, Storage(path) as db:
    db.create_study(dict(study_id="night-1", channels=[
        dict(channel_id=0, label="C3", sample_rate=256, data_type=1)]))
    db.write_int16("night-1", 0, 0, [12, 0, 0, -8])
    mark = db.add_quality_annotation(dict(
        study_id="night-1", channel_id=0, start_index=1, end_index=3,
        type="flatline", severity="bad", confidence=1, source="manual"))
    rows = db.query_quality_annotations({"study_id": "night-1"})
    assert [item["id"] for item in rows] == [mark["id"]]
    assert db.read_int16("night-1", 0, 0, 4) == [12, 0, 0, -8]
```

该标记仅用于演示。排除哪些样本由分析流程决定。质量记录不会自动进入[冻结清单](datasets.md)。如果实验依赖它们，请另行保存版本与筛选规则。
