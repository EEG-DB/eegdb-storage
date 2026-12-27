# Freeze your first dataset

[Documentation](../../../README.en.md#documentation) · [Tutorials](README.md) · [简体中文](../../zh-CN/tutorials/research-workflow.md)

[Install the binding](../get-started/installation.md). Run this self-contained example with the Python binding. It creates two synthetic studies, publishes an empty review for one, freezes explicit splits and reads back one window. The temporary directory is removed on exit.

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

[People](../research/people.md) → [Duplicates](../research/duplicates.md) → [Review](../research/reviews.md) → [Freeze](../research/datasets.md) → [Windows](../query-data/README.md)

Verify issuer and identifier pairs before registration. Empty labels record a completed review with no findings. Native bindings default to the local actor. The server uses the authenticated session.

[Operations and fields](../reference/research-json.md)
