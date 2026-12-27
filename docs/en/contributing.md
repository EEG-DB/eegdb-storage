# Maintaining the guides

[Documentation](../../README.en.md#documentation) · [简体中文](../zh-CN/contributing.md)

Use identical relative paths in both languages, lowercase filenames with hyphens and a `README.md` for each chapter. Link each chapter from the corresponding project README and each article from its chapter index. Separate tutorials, procedures, reference, internals and experiments. Link to the authoritative page instead of copying explanations.

Explain the task, inputs and prerequisites before giving a self-contained example, expected result, a common failure and a next step. Specify clock origin, units, bounds, types and setting lifetime. Keep implementation details and experiments in linked technical notes.

## Checks

Run from the repository root with Python 3.10+ and Go 1.25. Regenerate the shared signature indexes only when public methods change. The checker verifies the directory layout, language switches and chapter navigation. The link check covers local inline Markdown links and simple heading anchors.

```bash
python3 scripts/check_docs.py --update
python3 scripts/check_docs.py
```

[Install the wheel](get-started/installation.md) and NumPy first. Review changes before running examples. The checker compares code blocks and run markers across translations. It runs one copy of each marked Python or Go program and skips shell commands and unmarked snippets.

```bash
python3 scripts/check_docs.py --examples
```

Place `<!-- run -->` above self-contained examples. For Go programs use a marker such as `<!-- run: 6 6 -->` to check expected output. Keep code identical across languages.

## Path migration

Old paths start at `docs/`. Follow the links to their new locations under `en/`. Update old bookmarks manually. Generated method lists live under `generated/`.

| Previous path | New location |
| --- | --- |
| `en/configuration.md` | [manage/configuration.md](manage/configuration.md) · [reference/config-options.md](reference/config-options.md) |
| `en/epochs.md` | [tutorials/sleep-epochs.md](tutorials/sleep-epochs.md) |
| `en/first-recording.md` | [get-started/python.md](get-started/python.md) |
| `en/go.md` | [reference/go.md](reference/go.md) |
| `en/install.md` | [get-started/installation.md](get-started/installation.md) |
| `en/manage.md` | [manage/databases.md](manage/databases.md) · [manage/backup-restore.md](manage/backup-restore.md) |
| `en/performance.md` | [manage/performance.md](manage/performance.md) |
| `en/python.md` | [reference/python.md](reference/python.md) |
| `en/query.md` | [query-data/README.md](query-data/README.md) |
| `en/topics/ANNOTATIONS.md` | [research/annotations.md](research/annotations.md) |
| `en/topics/BENCHMARK.md` | [benchmarks/README.md](benchmarks/README.md) |
| `en/topics/COMPRESSION_P0_P1.md` | [benchmarks/compression-cohorts.md](benchmarks/compression-cohorts.md) |
| `en/topics/COMPRESSION_V2.md` | [benchmarks/compression-results.md](benchmarks/compression-results.md) |
| `en/topics/CONCURRENCY.md` | [internals/concurrency.md](internals/concurrency.md) |
| `en/topics/PEOPLE.md` | [research/people.md](research/people.md) |
| `en/topics/RESEARCH.md` | [tutorials/research-workflow.md](tutorials/research-workflow.md) · [reference/research-json.md](reference/research-json.md) |
| `en/topics/SHARED_HUFFMAN.md` | [benchmarks/shared-huffman.md](benchmarks/shared-huffman.md) |
| `en/topics/architecture.md` | [internals/architecture.md](internals/architecture.md) |
| `en/topics/data-model.md` | [concepts/data-model.md](concepts/data-model.md) |
| `en/topics/engine/edb.md` | [internals/edb-format.md](internals/edb-format.md) |
| `en/topics/engine/lsm.md` | [internals/write-path.md](internals/write-path.md) |
| `en/topics/engine/queries.md` | [internals/read-path.md](internals/read-path.md) |
| `en/topics/operations/backup.md` | [manage/backup-restore.md](manage/backup-restore.md) |
| `en/topics/quickstart.md` | [get-started/go.md](get-started/go.md) |
| `en/topics/research/datasets.md` | [research/datasets.md](research/datasets.md) |
| `en/topics/research/fingerprint.md` | [research/duplicates.md](research/duplicates.md) |
| `en/topics/research/reviews.md` | [research/reviews.md](research/reviews.md) |
| `en/troubleshooting.md` | [manage/troubleshooting.md](manage/troubleshooting.md) · [reference/error-codes.md](reference/error-codes.md) |
| `en/write.md` | [write-data/README.md](write-data/README.md) |
| `en/topics/contributing.md` | [contributing.md](contributing.md) |
| `README.md` | [README.en.md](../../README.en.md#documentation) |
| `en/README.md` | [README.en.md](../../README.en.md#documentation) |
| `reference/python.md` | [generated/python-api.md](../generated/python-api.md) |
| `reference/go.md` | [generated/go-api.md](../generated/go-api.md) |
