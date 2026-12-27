# 从两条记录到第一次冻结

[English](en/topics/RESEARCH.md)

安装 [Python 绑定](../bindings/python/README.md)，运行下例。程序在临时目录创建两名虚构受试者的不同信号，为第一条记录发布一次人工检查结果，然后固定一条训练记录和一条测试记录。退出时删除示例目录。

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

[人员](PEOPLE.md) → [查重](research/fingerprint.md) → [发布](research/reviews.md) → [冻结](research/datasets.md) → [读窗](engine/queries.md)

<a id="binding-contract"></a>

## 绑定接口

C 使用 `eegdb_storage_client_research_json`，.NET 使用 `ResearchJson`，Python 使用 `research(op, **fields)`。C 和 .NET 传入包含操作名 `op` 的 UTF-8 JSON 对象。共享登记时由句柄持有 Catalog，关闭句柄时释放。

| 操作 | 字段 |
| --- | --- |
| `identity`, `link`, `lookup`, `unlink`, `assignments` | 记录操作传 `study_id`。关联传 `issuer`、`identifier` 和可选 `match_hint`。解除关联传预期 `person_id` 和 `reason`。 |
| `merge`, `distinct`, `undo`, `history`, `studies` | 复核指定两个人员 ID 和理由。撤销传 `merge_id` 和理由。历史与反查用 `person_id`。 |
| `create`, `revise`, `version`, `versions`, `publish` | 创建时传记录、名称和可选层。后续操作传 `set_id`，修改传 `labels` 和 `base_revision`，发布或查询传 `revision`。 |
| `create_task`, `tasks`, `task`, `submit`, `review`, `consensus` | 传记录和操作人，创建时传名称和标注人，已有任务用 `task_id`。提交和复核传标签，复核加说明。 |
| `fingerprint`, `duplicates` | 传 `study_id` 或 `study_ids`，查重模式为 `file`、`signal` 或 `both`。 |
| `update_study_metadata` | 传 `study_id` 和 `patch`。省略字段保留原值，空标识清空，属性整表替换。 |
| `ingest_state` | 传 `study_id` 读取，更新传 `state` 和不超过 512 字节的 `detail`。 |
| `freeze`, `list`, `manifest`, `check`, `delete`, `cost` | 冻结传 `members`，可选 `seed` 和 `weights`。已有版本用 `snapshot_id`，估算传 `windows`。 |
| `backup`, `restore`, `restore_standalone`, `collect` | `dest` 为新目标，恢复时 `path` 为备份源，独立恢复可传 `clone`。 |

C 的 `eegdb_storage_client_windows` 和 .NET 的 `ReadWindows` 返回元数据和小端缓冲区。按各通道的 `byte_offset` 与 `sample_count` 取值。INT24 占 4 字节，物理量为 float64，按 `spans` 恢复位置。C 使用 `eegdb_storage_client_free` 释放两个输出和错误字符串。Python 设置 `packed=True` 读取 `samples_le` 字节串。

`timeout_ms` 指定协作超时，最长一天。`limit` 限制冻结、查重和读取的样本工作量。0 表示不设置对应限制。参见[错误码](zh-CN/troubleshooting.md)和[恢复](operations/backup.md)。
