# EEGDB Storage guides

[简体中文](../zh-CN/README.md)

EEGDB Storage reads and writes EEG and MEG recordings inside your application. Use [Studio](https://github.com/EEG-DB/eegdb-studio) for desktop review and [Server](https://github.com/EEG-DB/eeg-db) for shared network access.

**First visit**　[Install](get-started/installation.md) → [Python](get-started/python.md) or [Go](get-started/go.md) → [Write signals](write-data/README.md) → [Read windows](query-data/README.md)

| Section | What you can do |
| --- | --- |
| [Get started](get-started/README.md) | Install an SDK, write three samples and verify them after reopening. |
| [Concepts](concepts/README.md) | Relate recordings and channels to sample indices and acquisition time. |
| [Write data](write-data/README.md) | Write signals and events, then resume interrupted imports. |
| [Query data](query-data/README.md) | Read by index or time and distinguish missing data from zero. |
| [Research](research/README.md) | Verify identities, review annotations and freeze training inputs. |
| [Manage databases](manage/README.md) | Configure writes, verify backups and diagnose problems. |
| [Reference](reference/README.md) | Look up options, methods, data types and status codes. |
| [Tutorials](tutorials/README.md) | Read 30-second epochs and build a reproducible dataset. |
| [Internals](internals/README.md) | Follow a write through the log, memory and segment files. |
| [Benchmarks](benchmarks/README.md) | Reproduce measurements and distinguish application writes from direct imports. |

**Quick links**　[Options](reference/config-options.md) · [Status codes](reference/error-codes.md) · [Recovery](manage/backup-restore.md) · [Python](reference/python.md) · [Go](reference/go.md)

[Project](../../README.en.md) · [Migration and maintenance](contributing.md)
