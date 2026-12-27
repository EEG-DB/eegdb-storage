# 科研 JSON 操作

[文档目录](../../../README.md#文档目录) · [参考手册](README.md) · [English](../../en/reference/research-json.md)

先运行[冻结示例](../tutorials/research-workflow.md)，了解每个请求的输入和返回值。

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

`timeout_ms` 指定协作超时，最长一天。`limit` 限制冻结、查重和读取的样本工作量。0 表示不设置对应限制。参见[错误码](error-codes.md)和[恢复](../manage/backup-restore.md)。
