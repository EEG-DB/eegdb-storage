# 标注层、工作标签与版本 / Layers, working labels and revisions

每个 Study 可有多个同名标注集，用 `set_id` 区分。采集事件、质量信息与科研标注彼此独立，编辑标注只影响所属结果集。下例演示编辑工作副本、保存修订以及从旧版恢复。若要让多位操作人分别提交结果，请使用[复核接口](research/reviews.md)。

## Python 示例

以下示例假设已有 Study `s1`，其中包含通道 0。

```python
from eegdb_storage import Storage

with Storage("./sleep") as db:
    first = db.create_annotation_set("s1", "人工复核", source="manual")
    sid = first["set_id"]
    point = db.add_annotation("s1", sid, {"label": "A", "start_us": 0, "end_us": 0})
    db.add_annotation("s1", sid, {
        "label": "B", "start_us": 100, "end_us": 500, "channel_id": 0,
        "confidence": 0.95, "description": "待复核",
    })
    db.update_annotation("s1", sid, dict(point, label="C"))
    working = db.query_annotations("s1", sid, start_us=0, end_us=200)
    assert len(working) == 2
    second = db.save_annotation_revision("s1", sid, base_revision=1)
    assert len(second["labels"]) == 2
    restored = db.restore_annotation_revision("s1", sid, base_revision=2, revision=1)
    assert restored["revision"] == 3 and restored["labels"] == []
    assert db.get_annotation_revision("s1", sid, 2) == second
```

## 工作内容和版本

- 创建时显式传入初始标签列表，Python 默认为空。创建操作同时生成第 1 版。
- 单条增删改和批量添加立即写入工作内容，重新打开仍可继续编辑。批量添加中任一项失败会回滚整批。查询工作内容使用 `QueryAnnotations`，读取快照使用 `GetAnnotationRevision`。
- 保存时省略 `labels` 或传 `null` 会保存当前工作内容。提供数组会先整体替换工作标签，再保存版本，传 `[]` 表示清空。恢复会用历史快照中的标注集信息和标签覆盖当前工作内容，并追加新版本。两种操作均在单个事务中完成。
- `base_revision` 必须等于当前最新版本号。冲突返回 `ErrConflict`。工作内容由同一个库的调用者共享，基础版本号只检测已保存版本的变化，调用者需协调同一工作内容的编辑。每个保存版本同时记录创建时的 `signal_revision`。追加或重写信号后，旧标注仍可查询，但冻结时会被拒绝，直到重新检查并保存对应当前信号的版本。
- 更新标注集信息会替换名称、描述、来源和属性。删除未发布的标注集会清除其历史。已有发布记录的标注集不能直接删除。已发布共识集禁止改名、修订、恢复和删除。删除 Study 也会清理对应标注集。
- Storage 管理归属、发布、盲标与共识事务。服务端负责认证、库权限和传入可信操作人。本地文件访问者能读取私人草稿，请保护目录和备份。

## 层与数据格式

`info.layer` 可定义 `layer_id`、`name`、`scope`、`modes`、`epoch_us`、`exclusive` 与 `labels`。同一 Study 内层规则固定，多份结果集可共用。`scope` 为 `global` 或 `channels`。时间模式有 `point`、`interval`、`epoch` 和 `entire`。Epoch 长度须为正，起点按长度对齐，持续时间恰好为一个 Epoch。整段标注从 0 开始，Studio 校验结束时间等于录制时长。互斥层中相同目标的标注不能重叠或共用起点。标注用 `definition_id` 和 `time_kind` 表明定义和时间类型。

`derivations` 中每个导联保存 `montage_id`、`version`、`id`、`name` 与 `inputs`。同一标注采用同一方案与版本。每条输入包含有效通道和有限非零权重，同一导联不得重复输入通道。

标注集信息 `info` 包含必填 `name` 和可选 `description`、`source`（默认 `manual`）、`attributes`（字符串键值表）。标注集按 Study 隔离。

每条标注需要非空 `label`、`start_us`、`end_us`，时间为相对录制起点的非负整数微秒，起止相同为点，其余使用左闭右开区间。重叠限制取决于层的互斥规则。可选字段包括 `label_id`、`channel_id`、`confidence`（0 到 1）、`description` 和 `attributes`。目标可以是全局、单一 `channel_id`、`channel_ids` 数组或 `derivations` 数组，不能同时提供多类目标。未指定的标签 ID 自动生成，更新时须保留 ID。描述与属性中的同名描述不得冲突。

查询条件为 `filter` 中可选的 `start_us`、`end_us`、`channel_id` 和 `label`。区间按相交匹配，点包含查询起点，排除终点。通道与标签使用精确匹配，省略时包含全部。查询顺序为添加顺序。

## Go、C 和 .NET

Go 从 `pkg/storage` 调用下表的 Store 方法。C 调用 `eegdb_storage_client_annotations_json(client, request_json, &json, &error)`，使用 `eegdb_storage_client_free` 释放返回字符串。.NET 调用 `Storage.AnnotationsJson(requestJson)`。两种绑定使用同一 JSON 请求格式。

```json
{"op":"create_set","study_id":"s1","info":{"name":"review"},"labels":[]}
```

每个请求都需要 `study_id`。除了创建和列表，其余操作还需要 `set_id`，历史查询可省略它来列出该 Study 全部版本。

| Go Store 方法 / Method | JSON op | 输入 / Input | 返回 / Result |
|---|---|---|---|
| CreateAnnotationSet | create_set | info, labels | 第 1 版 / Revision 1 |
| ListAnnotationSets | list_sets | | 标注集信息数组 / Set metadata |
| UpdateAnnotationSet | update_set | info | {} |
| DeleteAnnotationSet | delete_set | | {} |
| AddAnnotation | add | annotation | 含 ID 的标注 / Label with ID |
| BatchAddAnnotations | batch_add | labels | 含 ID 的标注数组 / Labels with IDs |
| UpdateAnnotation | update | annotation | {} |
| DeleteAnnotation | delete | label_id | {} |
| QueryAnnotations | query | filter 可选 / optional | 工作标签数组 / Working labels |
| SaveAnnotationRevision | save | base_revision, labels 可选 | 新版本 / New revision |
| RestoreAnnotationRevision | restore | base_revision, revision | 新版本 / New revision |
| GetAnnotationRevision | get | revision 为 0 或省略表示最新 / Zero or omitted for latest | 完整版本 / Snapshot |
| AnnotationHistory | history | | 每个标注集按版本倒序排列的元数据，labels 为 null / Newest first per set, null labels |

## English

Within a study, set IDs distinguish results even when names match. An optional immutable layer defines global or channel scope, allowed time modes, exclusivity, epoch duration and label definitions. Its sets share rules. Epochs align to the grid and last exactly one epoch. Entire-record labels start at zero and Studio checks the end against the duration. Exclusive layers reject overlapping labels and equal starts on the same target. Use `definition_id` and `time_kind` for individual labels. Target at most one of a single channel, a channel list or derived leads. Each derivation records a common montage ID and version plus a lead ID, name and distinct inputs with finite nonzero weights.

Use the Python example with an existing `s1` containing channel 0. Creation saves revision 1. Working edits are shared and do not append revisions. Save against the latest `base_revision` or handle `ErrConflict`. Omitting labels snapshots the working copy. Supplying an array replaces it atomically, including an empty array to clear it. Restore copies saved metadata and labels into a new head. Deleting an unpublished set removes its history. Sets with publications cannot be deleted directly. Published consensus is immutable.

Use nonnegative relative microseconds, equal endpoints for points and half-open intervals otherwise. Preserve label IDs on update. Query by overlap, exact channel and label. Confidence is in [0,1]. The table maps Go calls to JSON operations for C and .NET. Use `study_id` and the relevant `set_id`. Free C results with `eegdb_storage_client_free`. Local access includes private drafts. Storage maintains ownership, publication and review. A server authenticates callers and enforces database grants.

[下一步，发布与复核 / Publication](research/reviews.md) · [文档目录 / Guides](README.md)
