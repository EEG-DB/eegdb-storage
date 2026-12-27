# 从两条记录到第一次冻结

[文档目录](../../../README.md#文档目录) · [应用教程](README.md) · [English](../../en/tutorials/research-workflow.md)

安装 [Python 绑定](../get-started/installation.md)，运行下例。程序在临时目录创建两名虚构受试者的不同信号，为第一条记录发布一次人工检查结果，然后固定一条训练记录和一条测试记录。退出时删除示例目录。

<!-- run -->
```python
from tempfile import TemporaryDirectory
from eegdb_storage import Storage

with TemporaryDirectory() as path, Storage(path) as s:
    for study, values in [("a", [12, 0, -8]), ("b", [2, 4, 6])]:
        s.create_study(dict(study_id=study, channels=[
            dict(channel_id=0, label="C3", sample_rate=256, data_type=1)]))
        s.set_ingest_state(study, "importing")
        s.write_int16(study, 0, 0, values)
        s.flush(study)
        s.set_ingest_state(study, "ready")
        s.research("link", study_id=study, issuer="demo", identifier=study)

    print(s.research("duplicates", study_ids=["a", "b"], mode="both"))
    v = s.research("create", study_id="a", name="review", labels=[])
    s.research("publish", study_id="a", set_id=v["set_id"], revision=1)
    frozen = s.research("freeze", name="sleep", version="v1", members=[
        dict(study_id="a", split="train", set_id=v["set_id"], revision=1),
        dict(study_id="b", split="test"),
    ])
    sid = frozen["snapshot_id"]
    print(s.research("check", snapshot_id=sid))
    windows = [dict(study_id="a", channels=[0], idx_start=0, idx_end=3)]
    print(s.research("cost", windows=windows, snapshot_id=sid))
    assert s.read_windows(windows, sid)[0]["channels"][0]["samples"] == [12, 0, -8]
```

示例为方便复现使用虚构编号。实际研究先核验签发来源和人员编号。空数组表示已复核且没有标签。Go 应用通过 `Store.People()`、`Store.Reviews(study, actor)` 和 `Store.Freeze` 完成相同流程。原生绑定默认操作人为 `local`，服务端从会话提供身份。

[人员](../research/people.md) → [查重](../research/duplicates.md) → [发布](../research/reviews.md) → [冻结](../research/datasets.md) → [读窗](../query-data/README.md)

[操作名与字段](../reference/research-json.md)
