# EEGDB Storage

[简体中文](README.md)

Store EEG and MEG recordings locally, read typed signals by channel and time, review annotations and freeze reproducible datasets. One process owns the database directory. The application controls identity and file access. Use [EEGDB Server](https://github.com/EEG-DB/eeg-db) for shared network access.

[Documentation](docs/en/README.md) · [Install](docs/en/get-started/installation.md) · [Configuration](docs/en/reference/config-options.md) · [Python](docs/en/reference/python.md) · [Go](docs/en/reference/go.md) · [C](bindings/c/README.en.md) · [.NET](bindings/dotnet/README.en.md)

## Choose a reader

| Goal | API | Result |
| --- | --- | --- |
| Work with a database | `storage.Open(path)` | Live samples in memory and files, metadata, annotations and snapshots |
| Inspect one segment | `storage.OpenEDB(path)` | Read-only channel definitions and samples |
| Align sparse signals | `Store.ReadWindows` | Ordered windows with spans locating actual samples |
| Reproduce an experiment | `Store.Freeze` and `Store.ReadWindows` | Fixed membership, signal and selected labels |

## First recording

Follow the [Go walkthrough](docs/en/get-started/go.md) to write three samples and verify `[1 2 3]` after reopening. Or [start with Python](docs/en/get-started/python.md), [write multiple channels](docs/en/write-data/README.md), [locate gaps](docs/en/query-data/README.md) and [read 30-second epochs](docs/en/tutorials/sleep-epochs.md).

## Next steps

- [Data model](docs/en/concepts/data-model.md) and [write path](docs/en/internals/write-path.md)
- [Research workflow](docs/en/tutorials/research-workflow.md) and [recovery](docs/en/manage/backup-restore.md)
- [Benchmarks](docs/en/benchmarks/README.md) and [architecture](docs/en/internals/architecture.md)

[PolyForm Noncommercial 1.0.0](LICENSE) · [Commercial licensing](COMMERCIAL_LICENSE.md)
