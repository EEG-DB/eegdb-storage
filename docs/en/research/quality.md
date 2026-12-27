# Record channel quality issues

[Documentation](../../../README.en.md#documentation) · [Research](README.md) · [简体中文](../../zh-CN/research/quality.md)

Flag C3 at channel indices `[1, 3)`. Quality marks use sample indices while human scores use relative microseconds. The original samples remain readable.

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

This flag is illustrative. Your analysis decides which samples to exclude. Quality records are outside the [frozen manifest](datasets.md). Save their version and filtering rules separately when needed.
