# Query by sample or time

[Documentation](../../../README.en.md#documentation) · [简体中文](../../zh-CN/query-data/README.md)

Find a recording with `list_studies()` and inspect its channel IDs, types and rates with `get_study(study_id)`. Channel 0 is valid. Ranges include the start and exclude the end.

| Goal | Python / Go | Result |
| --- | --- | --- |
| Known type and contiguous run | `read_int16` / `ReadInt16ByIndex` | Compact samples, skipping holes |
| Locate available positions | `signal_coverage` / `SignalCoverage` | Covered ranges per channel |
| Align by time or read frozen data | `read_windows` / `ReadWindows` | Ordered bounds, channels and spans |
| Consistent view of all channels at identical indices | `query_study_signal_snapshot` / `QueryStudySignalSnapshot` | Holds an exclusive operation lock. Keep the range short. |

## Distinguish a zero from a missing sample

Request `[1,5)` with data at indices 1, 2 and 4. The compact array has no placeholder. Consume values in span order and subtract the requested start to get positions in the output.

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

The validity mask is `[1, 1, 0, 1]`. Index 2 remains zero and index 3 becomes `None`. You can keep a separate validity mask. Decide whether to cross gaps before filtering or differentiating.

## Time windows

- `idx_start/idx_end` count channel samples. `start_us/end_us` are microseconds from the recording origin. Supply exactly one pair. Each time bound rounds up to a sample position.
- The interval from 1 to 2 seconds spans `[1000000,2000000)` microseconds. That is `[256,512)` at 256 Hz and `[512,1024)` at 512 Hz. Channels in one window must have equal rates. Use [separate time windows](../write-data/README.md) for mixed rates.
- For physical values, verify channel calibration and set `physical=True` on INT16 or INT24 windows. Live data can change between windows. Pass a frozen `snapshot_id` for reproducibility.

[Next, 30-second epochs](../tutorials/sleep-epochs.md) · [Read budgets and internals](../internals/read-path.md)
