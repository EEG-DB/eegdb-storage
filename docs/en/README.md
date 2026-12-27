# EEGDB Storage guides

[简体中文](../zh-CN/README.md)

Store EEG or MEG recordings in a local directory and read samples by channel and time. Your process owns the directory. To inspect EDF/BDF files in a desktop app, use [Studio](https://github.com/EEG-DB/eegdb-studio). To share recordings over a network, use [Server](https://github.com/EEG-DB/eeg-db).

**First visit**　[Install an SDK](install.md) → [Save a recording](first-recording.md) → [Write two channels](write.md) → [Locate gaps](query.md) → [Read 30-second epochs](epochs.md)

## Find a task

| Goal | Start here |
| --- | --- |
| Model an overnight recording | [Data model](topics/data-model.md) · [Sample rates, indices and time](query.md) |
| Connect a device or import a recording | [Batch writes, events and retries](write.md) |
| Choose a reader | [Index or time ranges](query.md) · [Concurrent reads and writes](topics/CONCURRENCY.md) |
| Link multiple nights to one person | [Registry and corrections](topics/PEOPLE.md) · [Duplicates](topics/research/fingerprint.md) |
| Manage human scoring | [Annotations and versions](topics/ANNOTATIONS.md) · [Blinded review](topics/research/reviews.md) |
| Reproduce training and test inputs | [Run the workflow](topics/RESEARCH.md) · [Snapshot contents](topics/research/datasets.md) |
| Manage a database | [Write settings](configuration.md) · [Backups, restores and formats](manage.md) |
| Diagnose performance or errors | [Tuning and measurements](performance.md) · [Troubleshooting and status codes](troubleshooting.md) |

## Reference

[Python](python.md) · [Go](go.md) · [C](../../bindings/c/README.en.md) · [.NET](../../bindings/dotnet/README.en.md) · [Configuration](configuration.md) · [Research JSON](topics/RESEARCH.md#binding-contract)

## Internals and experiments

- [Source map](topics/architecture.md) → [WAL, MemTables and compaction](topics/engine/lsm.md) → [EDB layout](topics/engine/edb.md) → [Read path](topics/engine/queries.md)
- [Benchmarks](topics/BENCHMARK.md) · [Shared Huffman import experiment](topics/SHARED_HUFFMAN.md) · [Compression results](topics/COMPRESSION_V2.md) and [cohorts](topics/COMPRESSION_P0_P1.md)

[Project](../../README.en.md) · [Maintaining these guides](topics/contributing.md)
