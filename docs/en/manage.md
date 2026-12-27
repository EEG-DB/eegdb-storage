# Open, back up and restore a database

[Guides](README.md) · [简体中文](../zh-CN/manage.md)

Check the directory first. `Storage(path)` and `storage.Open(path)` can create a database at a missing path. Expect `meta/meta.db` in an existing database. One process owns a directory. Share the handle within that process and finish ongoing work before closing.

## Rehearse a standalone restore

Create a source, backup and restored copy in temporary storage. Verify the report’s `ok` field, values and coverage. All three directories are removed on exit.

```python
from pathlib import Path
from tempfile import TemporaryDirectory
from eegdb_storage import Storage

with TemporaryDirectory() as root:
    live, backup, restored = [str(Path(root) / n) for n in ("live", "backup", "restored")]
    with Storage(live) as db:
        db.create_study(dict(study_id="night-1", channels=[
            dict(channel_id=0, label="C3", sample_rate=256, data_type=1)]))
        db.write_int16("night-1", 0, 0, [12, 0, -8])
        db.flush("night-1")
        before = db.signal_coverage("night-1")
        db.research("backup", dest=backup)
        db.research("restore", path=backup, dest=restored)
    with Storage(restored) as db:
        result = db.check_integrity(quick=False)
        assert result["ok"], result["issues"]
        assert db.signal_coverage("night-1") == before
        assert db.read_int16("night-1", 0, 0, 3) == [12, 0, -8]
```

A quick check skips SSTable block reads and checksum verification. Restore to a fresh destination, run a full check and sample annotations, assignments and frozen versions before switching. Protect private data and registry material in backups as carefully as the original.

## Formats and identity

- The current metadata schema is 8. Missing local options are fine within a compatible schema. For incompatible formats, preserve the original database and files. Use a matching release on a copy to export and verify the data before importing into a fresh database. Never edit `user_version` by hand.
- One `.edb` contains one segment. Use the backup API for migration. A shared database retains its registry binding. Include the external catalog for coordinated recovery. See [restore scopes and limitations](topics/operations/backup.md) before making a standalone copy.

[Settings](configuration.md) · [Layout and permissions](topics/architecture.md) · [Troubleshooting](troubleshooting.md)
