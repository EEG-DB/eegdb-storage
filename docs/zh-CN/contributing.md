# 维护文档

[文档目录](../../README.md#文档目录) · [English](../en/contributing.md)

中英文目录按相同相对路径维护，文件名使用小写英文和短横线。每章以 `README.md` 作为入口。新增章节时，从项目根目录对应语言的 README链接到该章。新增页面时，在本章入口添加链接。教程、操作说明、参数参考、引擎原理和实验结果各有独立用途。同一知识点只保留一份正文，其他位置链接到该页。

先说明任务、输入和前提，再给可独立运行的示例、预期结果、一个常见失败原因和下一步。标明时间原点、单位、区间边界、数据类型及配置生效范围。只用临时目录和合成数据。写入与查询面向应用开发者，内部文件布局和编码实验单独链接。

## 检查

使用 Python 3.10+ 在仓库根目录运行。签名来自 Python 源码和 Go 1.25 的 `go doc`。只有公开接口变更时才需要 `--update`。脚本检查目录结构、语言切换和章节导航。链接检查覆盖仓库内 Markdown 行内链接和常用标题锚点。

```bash
python3 scripts/check_docs.py --update
python3 scripts/check_docs.py
```

执行示例前[安装 wheel](get-started/installation.md)和 NumPy。检查器逐页比对中英文代码块和运行标记，只执行一份带标记的 Python 和 Go 示例。不会执行 shell 命令或未标记的片段。

```bash
python3 scripts/check_docs.py --examples
```

在独立 Python 示例的代码块前单独写一行 `<!-- run -->`。Go 示例还需给出预期输出，例如 `<!-- run: 6 6 -->`。两种语言使用相同的代码和标记。

## 旧路径对照

旧路径相对于 `docs/`，新页面位于 `zh-CN/`，点击链接即可跳转。旧链接需要手动替换。自动生成的签名统一放在 `generated/`。

| 旧路径 | 新位置 |
| --- | --- |
| `ANNOTATIONS.md` | [research/annotations.md](research/annotations.md) |
| `BENCHMARK.md` | [benchmarks/README.md](benchmarks/README.md) |
| `COMPRESSION_P0_P1.zh-CN.md` | [benchmarks/compression-cohorts.md](benchmarks/compression-cohorts.md) |
| `COMPRESSION_V2.zh-CN.md` | [benchmarks/compression-results.md](benchmarks/compression-results.md) |
| `CONCURRENCY.md` | [internals/concurrency.md](internals/concurrency.md) |
| `PEOPLE.md` | [research/people.md](research/people.md) |
| `RESEARCH.md` | [tutorials/research-workflow.md](tutorials/research-workflow.md) · [reference/research-json.md](reference/research-json.md) |
| `SHARED_HUFFMAN.md` | [benchmarks/shared-huffman.md](benchmarks/shared-huffman.md) |
| `architecture.md` | [internals/architecture.md](internals/architecture.md) |
| `configuration.md` | [manage/configuration.md](manage/configuration.md) |
| `data-model.md` | [concepts/data-model.md](concepts/data-model.md) |
| `engine/edb.md` | [internals/edb-format.md](internals/edb-format.md) |
| `engine/lsm.md` | [internals/write-path.md](internals/write-path.md) |
| `engine/queries.md` | [internals/read-path.md](internals/read-path.md) |
| `operations/backup.md` | [manage/backup-restore.md](manage/backup-restore.md) |
| `quickstart.md` | [get-started/go.md](get-started/go.md) |
| `research/datasets.md` | [research/datasets.md](research/datasets.md) |
| `research/fingerprint.md` | [research/duplicates.md](research/duplicates.md) |
| `research/reviews.md` | [research/reviews.md](research/reviews.md) |
| `zh-CN/configuration.md` | [manage/configuration.md](manage/configuration.md) · [reference/config-options.md](reference/config-options.md) |
| `zh-CN/epochs.md` | [tutorials/sleep-epochs.md](tutorials/sleep-epochs.md) |
| `zh-CN/first-recording.md` | [get-started/python.md](get-started/python.md) |
| `zh-CN/go.md` | [reference/go.md](reference/go.md) |
| `zh-CN/install.md` | [get-started/installation.md](get-started/installation.md) |
| `zh-CN/manage.md` | [manage/databases.md](manage/databases.md) · [manage/backup-restore.md](manage/backup-restore.md) |
| `zh-CN/performance.md` | [manage/performance.md](manage/performance.md) |
| `zh-CN/python.md` | [reference/python.md](reference/python.md) |
| `zh-CN/query.md` | [query-data/README.md](query-data/README.md) |
| `zh-CN/troubleshooting.md` | [manage/troubleshooting.md](manage/troubleshooting.md) · [reference/error-codes.md](reference/error-codes.md) |
| `zh-CN/write.md` | [write-data/README.md](write-data/README.md) |
| `contributing.md` | [contributing.md](contributing.md) |
| `README.md` | [README.md](../../README.md#文档目录) |
| `zh-CN/README.md` | [README.md](../../README.md#文档目录) |
| `reference/python.md` | [generated/python-api.md](../generated/python-api.md) |
| `reference/go.md` | [generated/go-api.md](../generated/go-api.md) |
