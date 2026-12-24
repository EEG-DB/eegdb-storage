# 从两条记录到第一次冻结 / Freeze your first dataset

安装 [Python 绑定](../bindings/python/README.md)，运行下例。程序在临时目录创建两名虚构受试者的不同信号，为第一条记录发布一次人工检查结果，然后固定一条训练记录和一条测试记录。退出时删除示例目录。

Run this self-contained example with the Python binding. It creates two synthetic studies, publishes an empty review for one, freezes explicit splits and reads back one window. The temporary directory is removed on exit.

```python
from tempfile import TemporaryDirectory
from eegdb_storage import Storage

with TemporaryDirectory() as path, Storage(path) as s:
    for study, values in [("a", [12, 0, -8]), ("b", [2, 4, 6])]:
        s.create_study(dict(study_id=study, channels=[
            dict(channel_id=0, label="C3", sample_rate=256, data_type=1)]))
        s.set_ingest_state(study, "importing")
        s.write_int16(study, 0, 0, values)
        s.flush(study)
        s.set_ingest_state(study, "ready")
        s.research("link", study_id=study, issuer="demo", identifier=study)

    print(s.research("duplicates", study_ids=["a", "b"], mode="both"))
    v = s.research("create", study_id="a", name="review", labels=[])
    s.research("publish", study_id="a", set_id=v["set_id"], revision=1)
    frozen = s.research("freeze", name="sleep", version="v1", members=[
        dict(study_id="a", split="train", set_id=v["set_id"], revision=1),
        dict(study_id="b", split="test"),
    ])
    sid = frozen["snapshot_id"]
    print(s.research("check", snapshot_id=sid))
    windows = [dict(study_id="a", channels=[0], idx_start=0, idx_end=3)]
    print(s.research("cost", windows=windows, snapshot_id=sid))
    assert s.read_windows(windows, sid)[0]["channels"][0]["samples"] == [12, 0, -8]
```

示例为方便复现使用虚构编号。实际研究先核验签发来源和人员编号。空数组表示已复核且没有标签。Go 应用通过 `Store.People()`、`Store.Reviews(study, actor)` 和 `Store.Freeze` 完成相同流程。原生绑定默认操作人为 `local`，服务端从会话提供身份。

[人员 / People](PEOPLE.md) → [查重 / Duplicates](research/fingerprint.md) → [发布 / Review](research/reviews.md) → [冻结 / Freeze](research/datasets.md) → [读窗 / Windows](engine/queries.md)

## Binding contract

Use `eegdb_storage_client_research_json` in C, `ResearchJson` in .NET or `research(op, **fields)` in Python. C and .NET take one UTF-8 JSON object with `op` and the same fields as the example. For a shared registry use `eegdb_storage_client_open_with_catalog` or the optional `catalog` constructor argument. A handle owns its catalog until close.

| Operations | Fields |
| --- | --- |
| `identity`, `link`, `lookup`, `unlink`, `assignments` | Study operations take `study_id`. Link takes `issuer`, `identifier` and optional `match_hint`. Unlink takes expected `person_id` and `reason`. |
| `merge`, `distinct`, `undo`, `history`, `studies` | Decisions take `person_id`, `other_id` and `reason`. Pass the decision ID as `merge_id` with a reason to undo. History and reverse lookup take `person_id`. |
| `create`, `revise`, `version`, `versions`, `publish` | `study_id`, `name` and optional `layer` on creation, `set_id` for later edits, `labels` for writes, `base_revision` for edits, `revision` for publication or lookup. |
| `create_task`, `tasks`, `task`, `submit`, `review`, `consensus` | `study_id`, `operator`, `name` and `annotators` on creation, `task_id` for an existing task, `labels` for submissions and review, `note` for review. |
| `fingerprint`, `duplicates` | `study_id` or `study_ids` with `mode` of `file`, `signal` or `both`. |
| `update_study_metadata` | Supply `study_id` and a `patch` object with optional `name`, `subject_id`, `patient_id` and `attributes`. Omitted fields retain their values. An empty identifier clears it. Attributes replace the full set. Person assignments and signal data are unaffected. |
| `ingest_state` | Read with `study_id`, or set with `state` equal to `importing`, `ready` or `failed` and an optional `detail` up to 512 bytes. |
| `freeze`, `list`, `manifest`, `check`, `delete`, `cost` | Explicit `members` as above, optional `seed` and `weights`. Use `snapshot_id` for existing versions. Cost takes `windows`. |
| `backup`, `restore`, `restore_standalone`, `collect` | `dest` for an empty destination, `path` for the backup source on restore, optional `clone` for standalone recovery. |

`eegdb_storage_client_windows` and `ReadWindows` return metadata plus one packed little-endian buffer. For each channel use `byte_offset` and `sample_count`. INT24 uses signed int32 slots, physical values use float64. Map samples to half-open `spans` in order. Release both C outputs and error strings with `eegdb_storage_client_free`. Managed wrappers copy the results and release native allocations. Python returns lists by default. Pass `packed=True` to `read_windows` for per-channel `samples_le` bytes in place of `samples`. The bytes remain valid after the store closes. Run `bindings/python/tests/research_fixture.py NEW_DIR` and pass `--fixture NEW_DIR` to the C and .NET smoke programs sequentially. The fixture retains two frozen label revisions after deleting the live recording. It exercises sparse samples, optional zero values, read limits and cancellation of an integrity check.

An optional `timeout_ms` sets a cooperative deadline of up to one day. `limit` bounds sample work for freeze, duplicate checks and reads. Zero leaves the limit unset. C returns zero on success or a negative status. Python exposes `StorageError.code` and .NET exposes `Exception.Data["StorageCode"]`. Codes are -1 general, -2 invalid, -3 missing, -4 conflict, -5 limit, -6 cancelled, -7 registry, -8 closed and -9 busy.

[备份与归档校验 / Recovery](operations/backup.md) · [文档目录 / Guides](README.md)
