# Inside a database directory

[Documentation](../../../README.en.md#documentation) · [Internals](README.md) · [简体中文](../../zh-CN/internals/architecture.md)

One `Store` owns a directory. Share the handle in the application and wait for all operations to finish before checking `Close`. For multiple processes, let the server own the directory.

```mermaid
flowchart TD
  G[Go application] --> S[Store]
  N[C / Python / .NET] --> B[Native bridge] --> S
  S --> D[Database]
  D --> M[SQLite metadata]
  D --> E[WAL and MemTables]
  E --> F[EDB segments]
  F <--> C[Codec]
  D --> A[Frozen archives]
  D --> P[Standalone registry or shared Catalog]
```

## Directory layout

| Path | Role | Operational boundary |
| --- | --- | --- |
| `meta/meta.db` | Studies, channels, segment references, annotations and research records | Metadata schema 8. Create new databases in empty directories. |
| `wal/` | Per-study writes and checkpoints | Never age out logs manually. They can hold the only durable copy of buffered samples. |
| `sstables/` | Immutable signals | Metadata selects active segments. Retired files may await collection. |
| `snapshots/` | Frozen signal copies | Several versions may reference an archive. |
| External `catalog.db` | Optional shared registry | `OpenWithCatalog` checks identity. A single directory cannot recover shared membership. |

Metadata, EDB and Catalog versions are independent. Restrict directories to the owner (0700 on Linux and macOS). Use [backups](../manage/backup-restore.md) for migration.

## Source map

- [Store](../../../pkg/storage/storage.go), [native bindings](../../../bindings/native) and [server integration](../../../pkg/storage/integration.go)
- [Domain](../../../internal/domain), [database](../../../internal/db) and [metadata](../../../internal/meta)
- [Write validation](../../../internal/db/signal_write.go), [memory generations](../../../internal/engine/memtable_manager.go) and [recovery](../../../internal/db/recovery.go)
- [Segment API](../../../pkg/storage/edb.go) and [SSTable](../../../internal/sstable)
- [Registry](../../../pkg/storage/people.go), [labels](../../../pkg/storage/annotations.go), [review](../../../pkg/storage/reviews.go), [datasets](../../../pkg/storage/datasets.go) and [windows](../../../pkg/storage/windows.go)

Run `go test ./...` at the repository root. Verify range reads, reopening and recovery when changing the layout.
