# Write multiple channels and acquisition events

[Documentation](../../../README.en.md#documentation) · [简体中文](../../zh-CN/write-data/README.md)

Group consecutive samples from each channel and record the first index of the run. Start the next run at the previous start plus the actual sample count. If the device missed 20 samples, advance another 20 positions to preserve the gap.

| Input | Python | Go |
| --- | --- | --- |
| One sequence | `write_int16` and typed variants | `WriteContinuousBatch` |
| One typed buffer | `write_array` for NumPy | `NewSampleBatch` then `WriteContinuousBatch` |
| One group with one WAL sync | `write_channels` | `WriteChannels` |
| Triggers or stimuli | `append_events` | `AppendEvents` |

## Write one second and verify coverage

[Install the Python binding](../get-started/installation.md) and NumPy. C3 runs at 256 Hz and C4 at 512 Hz. C4 needs twice as many samples to cover the same second. Each tuple contains channel ID, data type, starting index and a one-dimensional array.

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

`onset_us` is an acquisition timestamp in microseconds. Channel 65535 marks a global event. Subtract the known recording origin before comparing it with a relative window. Include each channel at most once per group and match its declared type. See [sample types](../reference/python.md) for INT24 storage and range.

## Import a file or resume after interruption

1. Use [Studio](https://github.com/EEG-DB/eegdb-studio) for EDF/BDF files. For a custom importer, preserve channel definitions, calibration, origin and source identity. Explicitly set `importing` before the first batch. New studies default to `ready`.
2. Advance progress only after success. Signals, events and metadata commit separately. An I/O failure can leave a partial write. If possible, set `failed` with up to 512 bytes of detail.
3. Verify the source, set `importing` again and compare expected runs to `signal_coverage` per channel. Fill missing runs only. Later writes win at overlaps. Coverage alone cannot verify values. Check events separately before appending again.
4. Flush, check coverage and events, then mark the study `ready`. Choose a [block duration and flush interval](../manage/configuration.md) independently of the application batch size.

[Next, query sparse signals](../query-data/README.md) · [Write visibility](../internals/concurrency.md)
