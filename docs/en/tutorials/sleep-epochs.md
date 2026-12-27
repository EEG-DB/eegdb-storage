# Split a sleep recording into 30-second epochs

[Documentation](../../../README.en.md#documentation) · [Tutorials](README.md) · [简体中文](../../zh-CN/tutorials/sleep-epochs.md)

At 256 Hz each 30-second epoch should have 7,680 samples per channel. Create two epochs for C3 and C4 and leave the final C4 sample missing. This example keeps only complete epochs and records exclusions. Choose a policy appropriate to your analysis.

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

**Read a full night**　Eight hours give 960 non-overlapping epochs. Request 1 to 256 windows at a time, process each batch and release it. At 256 Hz, 32 windows of 30 seconds across two channels require a budget of 491,520 positions. Gaps and repeated ranges count toward that budget.

**Add scoring**　Store [annotations](../research/annotations.md) in relative microseconds. Verify the signal revision before publication. Group by person to prevent leakage between training and test sets. Run the [freeze example](research-workflow.md), read from the same snapshot ID and save exclusion rules and preprocessing parameters separately.

[Reader API](../reference/python.md) · [What a snapshot contains](../research/datasets.md)
