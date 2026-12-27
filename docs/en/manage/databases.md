# Create and open databases

[Documentation](../../../README.en.md#documentation) · [Manage databases](README.md) · [简体中文](../../zh-CN/manage/databases.md)

Check the directory first. `Storage(path)` and `storage.Open(path)` can create a database at a missing path. Expect `meta/meta.db` in an existing database. One process owns a directory. Share the handle within that process and finish ongoing work before closing.

| Goal | Python | Go |
| --- | --- | --- |
| Open a standalone database | `Storage(path)` | `storage.Open(path)` |
| Override opening options | `Storage(path, options=options)` | `storage.OpenWithOptions(path, options)` |
| Share a registry | `Storage(path, catalog=directory)` | `storage.OpenWithCatalog(path, catalog)` |
| Inspect one immutable segment | `EDBFile(file)` | `storage.OpenEDB(file)` |

Try the [first recording](../get-started/python.md) in a clean directory. Verify the absolute path and instance ID on reopen. An unexpectedly empty list can mean a typo created a new database. When sharing a registry, check [catalog identity](../research/people.md) before opening. Keep the original catalog.

[Configure a database](configuration.md) · [Back up and restore](backup-restore.md)
