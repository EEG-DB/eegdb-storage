# Research JSON operations

[Documentation](../../../README.en.md#documentation) · [Reference](README.md) · [简体中文](../../zh-CN/reference/research-json.md)

Run the [freeze walkthrough](../tutorials/research-workflow.md) for example requests and responses.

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
| `freeze`, `list`, `manifest`, `check`, `delete`, `cost` | Explicit `members` as in the walkthrough, optional `seed` and `weights`. Use `snapshot_id` for existing versions. Cost takes `windows`. |
| `backup`, `restore`, `restore_standalone`, `collect` | `dest` for an empty destination, `path` for the backup source on restore, optional `clone` for standalone recovery. |

`eegdb_storage_client_windows` and `ReadWindows` return metadata plus one packed little-endian buffer. For each channel use `byte_offset` and `sample_count`. INT24 uses signed int32 slots, physical values use float64. Map samples to half-open `spans` in order. Release both C outputs and error strings with `eegdb_storage_client_free`. Managed wrappers copy the results and release native allocations. Python returns lists by default. Pass `packed=True` to `read_windows` for per-channel `samples_le` bytes in place of `samples`. The bytes remain valid after the store closes. Run `bindings/python/tests/research_fixture.py NEW_DIR` and pass `--fixture NEW_DIR` to the C and .NET smoke programs sequentially. The fixture retains two frozen label revisions after deleting the live recording. It exercises sparse samples, optional zero values, read limits and cancellation of an integrity check.

An optional `timeout_ms` sets a cooperative deadline of up to one day. `limit` bounds sample work for freeze, duplicate checks and reads. Zero leaves the limit unset. See [native status codes](error-codes.md) for error handling.

[Recovery](../manage/backup-restore.md)
