# Verify and restore

[简体中文](../../../operations/backup.md)

Keep the original directory intact and restrict backup access. Rehearse recovery into a fresh directory using the [Python example](../../manage.md).

## Procedure

1. Call `Store.Backup(ctx, dest)` and inspect `ReadBackupManifest(dest)`. Record the instance, registry and external cold storage locations.
2. Use a compatible schema 8 backup. Do not edit SQLite versions.
3. Open the result with the matching catalog if needed. Check errors and reports from `CheckIntegrity(ctx, true)` and then the full check with `false`.
4. Verify assignments, studies, published labels, manifests and representative samples with coverage.

## Scope

`RestoreBackup` preserves instance and catalog binding. Standalone backups contain identity keys. Offline shared backups lack independent grouping information. An online backup with complete scoped links can use `RestoreStandalone` to create a private registry with a new key. Set `clone=true` for a new instance ID. Re-register unresolved assignments and check pseudonyms before training.

Use `BackupDeployment` and `RestoreDeployment` for coordinated recovery of the shared registry and databases. Retain server credentials, TLS configuration and external cold data separately.

## Archive checks

Schema 8 records a manifest checksum and a 32-byte archive fingerprint. Quick checks verify manifest and archive identifiers. Full checks also recompute fingerprints and verify coverage ends. Checksums detect accidental corruption and do not authenticate the source. Conflicts prevent silent fallback to live data. If collection detects inconsistent references, preserve the source and verify a complete backup elsewhere.
