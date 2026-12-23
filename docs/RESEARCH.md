# 科研操作与备份 / Research and recovery

元数据版本 8。一个数据库目录同时只由一个进程持有，Storage 在打开目录时负责加锁。服务端从认证会话确定操作人。本地 `operator` 默认为 `local`，只记录来源，直接读取数据库的用户可以看到私人标注。

## 从登记到读窗 / From registration to windows

Study 的 `ingest_state` 是 `importing`、`ready` 或 `failed`。完整上传后由调用方设置为 `ready`。恢复任务在续传前重设为 `importing`。Freeze 仅接受 `ready` 状态，失败说明最多 512 字节，重新标记为 importing 或 ready 时会清除旧说明。每次信号写入都会推进 Study 的 `signal_revision`。标注修订会保存创建时的信号修订号。冻结带标注的成员时，Storage 要求标注修订仍对应当前信号，否则返回冲突并要求重新复核。

示例使用已导入的记录 `a` 和 `b`，分别属于两个已核验的受试者。请替换示例标识。发布时固定确切修订，重复冻结同名同版本会返回冲突。

```python
from eegdb_storage import Storage

with Storage("lab") as s:
    for sid, value in [("a", "001"), ("b", "002")]:
        s.research("link", study_id=sid, issuer="site", identifier=value)
    print(s.research("duplicates", study_ids=["a", "b"], mode="both"))
    v = s.research("create", study_id="a", name="review", labels=[])
    s.research("publish", study_id="a", set_id=v["set_id"], revision=1)
    frozen = s.research("freeze", name="sleep", version="v1", members=[
        dict(study_id="a", split="train", set_id=v["set_id"], revision=1),
        dict(study_id="b", split="test"),
    ])
    sid = frozen["snapshot_id"]
    print(s.research("check", snapshot_id=sid))
    windows = [dict(study_id="a", channels=[0], idx_start=0, idx_end=256)]
    print(s.research("cost", windows=windows, snapshot_id=sid))
    print(s.read_windows(windows, sid)[0]["channels"][0]["spans"])
```

Go 通过 `Store.People()`、`Reviews(study, actor)`、`CheckDuplicates`、`Freeze`、`ListDatasets`、`Manifest`、`CheckDataset`、`WindowCost` 和 `ReadWindows` 操作同一数据。Go 的 `context.Context` 负责取消。窗口必须在同一采样率下使用一对索引或相对微秒边界，左闭右开。每批最多 256 窗，预算包含缺口。空 `snapshot_id` 读取实时记录。冻结清单不包含完整采集事件或质量记录。`DeleteDataset` 显式解除引用，`Collect` 回收未引用的副本。

## 归档校验

元数据版本 8 将清单 JSON 的 SHA-256 校验和与清单、引用一并提交。每个冻结副本在固定文件头与通道目录之间保存 32 字节信号指纹。读窗先检查清单、成员引用和请求预算，随后在用于读取的同一文件映像上核对归档标识。文件丢失、调换或清单损坏时返回 `ErrConflict`，不会改读实时信号。快速检查验证清单和归档标识。完整检查还会重算指纹并核对各通道的覆盖终点。校验和用于发现意外损坏，不能认证备份的来源。

回收正式副本前会检查仍在使用的清单与引用表。发现不一致时中止回收并保留文件。若在打开数据库时遇到此错误，请保留原目录，在新目录验证完整备份。

## Binding contract

Use `eegdb_storage_client_research_json` in C, `ResearchJson` in .NET or `research(op, **fields)` in Python. C and .NET take one UTF-8 JSON object with `op` and the same fields as the example. For a shared registry use `eegdb_storage_client_open_with_catalog` or the optional `catalog` constructor argument. A handle owns its catalog until close.

| Operations | Fields |
| --- | --- |
| `identity`, `link`, `lookup`, `unlink`, `assignments` | Study operations take `study_id`. Link takes `issuer`, `identifier` and optional `match_hint`. Unlink takes expected `person_id` and `reason`. |
| `merge`, `distinct`, `undo`, `history`, `studies` | Decisions take `person_id`, `other_id` and `reason`. Pass the decision ID as `merge_id` with a reason to undo. History and reverse lookup take `person_id`. |
| `create`, `revise`, `version`, `versions`, `publish` | `study_id`, `name` and optional `layer` on creation, `set_id` for later edits, `labels` for writes, `base_revision` for edits, `revision` for publication or lookup. |
| `create_task`, `tasks`, `task`, `submit`, `review`, `consensus` | `study_id`, `operator`, `name` and `annotators` on creation, `task_id` for an existing task, `labels` for submissions and review, `note` for review. |
| `fingerprint`, `duplicates` | `study_id` or `study_ids` with `mode` of `file`, `signal` or `both`. |
| `ingest_state` | Read with `study_id`, or set with `state` equal to `importing`, `ready` or `failed` and an optional `detail` up to 512 bytes. |
| `freeze`, `list`, `manifest`, `check`, `delete`, `cost` | Explicit `members` as above, optional `seed` and `weights`. Use `snapshot_id` for existing versions. Cost takes `windows`. |
| `backup`, `restore`, `restore_standalone`, `collect` | `dest` for an empty destination, `path` for the backup source on restore, optional `clone` for standalone recovery. |

`eegdb_storage_client_windows` and `ReadWindows` return metadata plus one packed little-endian buffer. For each channel use `byte_offset` and `sample_count`. INT24 uses signed int32 slots, physical values use float64. Map samples to half-open `spans` in order. Release both C outputs and error strings with `eegdb_storage_client_free`. Managed wrappers copy the results and release native allocations. Python returns lists by default. Pass `packed=True` to `read_windows` for per-channel `samples_le` bytes in place of `samples`. The bytes remain valid after the store closes. Run `bindings/python/tests/research_fixture.py NEW_DIR` and pass `--fixture NEW_DIR` to the C and .NET smoke programs sequentially. The fixture retains two frozen label revisions after deleting the live recording. It exercises sparse samples, optional zero values, read limits and cancellation of an integrity check.

An optional `timeout_ms` sets a cooperative deadline of up to one day. `limit` bounds sample work for freeze, duplicate checks and reads. Zero leaves the limit unset. C returns zero on success or a negative status. Python exposes `StorageError.code` and .NET exposes `Exception.Data["StorageCode"]`. Codes are -1 general, -2 invalid, -3 missing, -4 conflict, -5 limit, -6 cancelled, -7 registry, -8 closed and -9 busy.

## 恢复范围 / Recovery scope

- `Backup` 和 `RestoreBackup` 保留库实例及原 Catalog 关联。独立库包含登记密钥。共享库离线备份只能恢复其数据，不能生成独立人员映射。
- 在线共享库的单库备份只用本库 Study ID 表示当前人员分组。`RestoreStandalone(ctx, src, dest, clone)` 创建私有登记和新密钥，`clone=true` 还会更换实例 ID。每条活跃记录必须且只能在 `links.groups` 或 `links.review` 中出现一次。缺漏、重复或外库记录会使恢复失败。待复核记录恢复后需重新登记。原清单保持不变，新密钥或新实例导致复查报告假名变化。训练前需复核。
- 服务端部署备份应锁定参与数据库，保存共享 Catalog、数据库清单、身份映射、信号文件和归档引用。独立 Storage 库不能通过恢复操作改绑到服务端 Catalog。保护备份中的身份材料和私人标注，账户、TLS、配置和外部冷数据另行保存。
