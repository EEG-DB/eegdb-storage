# Save and reopen a recording

[Documentation](../../../README.en.md#documentation) · [Get started](README.md) · [简体中文](../../zh-CN/get-started/python.md)

[Install the Python binding](installation.md) or run the [equivalent Go program](go.md). This example uses synthetic data. Each subsequent guide creates its own temporary database and runs independently.

One night is one Study, named `night-1`. Channel 0 is C3 sampled at 256 Hz. Type 1 means INT16 digital values. Write at index 0 and stop the read just before index 3 to recover three values.

<!-- run -->
```python
from tempfile import TemporaryDirectory
from eegdb_storage import Storage

with TemporaryDirectory() as path:
    with Storage(path) as db:
        db.create_study({
            "study_id": "night-1",
            "channels": [{"channel_id": 0, "label": "C3",
                          "sample_rate": 256, "data_type": 1}],
        })
        db.write_int16("night-1", 0, 0, [12, 0, -8])
        db.flush("night-1")

    with Storage(path) as db:
        assert db.list_studies() == ["night-1"]
        samples = db.read_int16("night-1", 0, 0, 3)
        assert samples == [12, 0, -8]
        print(samples)
```

Expect `[12, 0, -8]`. The first inner block releases the directory lock. The second verifies the persisted samples. The outer block removes the temporary database. For permanent storage, choose a dedicated directory and verify its path first. Opening a missing path creates a database.

**Directories, files and people**　A database holds many studies with separate channel definitions. Give a second night a new Study ID and link it through the [registry](../research/people.md). Use `EDBFile` to inspect one segment and `Storage` to read the database.

[Next, write channels and events](../write-data/README.md) · [Time and calibration](../concepts/data-model.md)
