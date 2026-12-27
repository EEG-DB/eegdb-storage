# Backups, restores and integrity checks

[Documentation](../../../README.en.md#documentation) · [Manage databases](README.md) · [简体中文](../../zh-CN/manage/backup-restore.md)

Keep the original directory intact and restrict backup access. Rehearse recovery into a fresh directory using the Python example below.

## Rehearse a standalone restore

Create a source, backup and restored copy in temporary storage. Verify the report’s `ok` field, values and coverage. All three directories are removed on exit.

<!-- run -->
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

## Procedure

1. Call `Store.Backup(ctx, dest)` and inspect `ReadBackupManifest(dest)`. Record the instance, registry and external cold storage locations.
2. Use a compatible schema 8 backup. Do not edit SQLite versions.
3. Open the result with the matching catalog if needed. Check errors and reports from `CheckIntegrity(ctx, true)` and then the full check with `false`.
4. Verify assignments, studies, published labels, manifests and representative samples with coverage.

<a id="restore-scope"></a>

## Scope

`RestoreBackup` preserves instance and catalog binding. Standalone backups contain identity keys. Offline shared backups lack independent grouping information. An online backup with complete scoped links can use `RestoreStandalone` to create a private registry with a new key. Set `clone=true` for a new instance ID. Re-register unresolved assignments and check pseudonyms before training.

Use `BackupDeployment` and `RestoreDeployment` for coordinated recovery of the shared registry and databases. Retain server credentials, TLS configuration and external cold data separately.

## Archive checks

Schema 8 records a manifest checksum and a 32-byte archive fingerprint. Quick checks verify manifest and archive identifiers. Full checks also recompute fingerprints and verify coverage ends. Checksums detect accidental corruption and do not authenticate the source. Conflicts prevent silent fallback to live data. If collection detects inconsistent references, preserve the source and verify a complete backup elsewhere.

<a id="compatibility"></a>

## Format compatibility

For incompatible formats preserve the original files. Use a matching release on a copy to export and verify data before importing into a fresh database.
