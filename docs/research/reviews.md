# 发布个人标注与盲标共识 / Publication and review

一名研究者复核自己的标注时，可以直接发布一个确定的修订。两名标注人需要独立提交、再由第三人裁定时，创建盲标任务。两条路径都产生可供[数据集冻结](datasets.md)引用的 `set_id` 和 `revision`。

## 操作人和可见范围 / Actor scope

使用 `store.Reviews(studyID, actor)`。嵌入式应用提供操作人标识，服务端使用通过认证的账号。数据库通过该标识判断归属与任务角色。能打开本地文件的用户可以绕过应用界面读取草稿，因此还需要保护目录和备份。

| 目的 | Go 调用 | 保存的内容 |
| --- | --- | --- |
| 建立个人结果 | `Create` 或 `CreateInLayer` | 第 1 版和所有者在同一事务提交 |
| 修改结果 | `Revise` | 提交当前基线和完整标签，冲突时重新读取 |
| 发布 | `Publish` | 发布自己的最新修订，后续草稿不改变已发布内容 |
| 选择可见版本 | `History`、`Version` | 操作人可读自己的草稿及公开版本 |

## 一次双人盲标 / Two independent submissions

1. 复核人通过 `CreateTask` 指定至少两名不同的其他操作人。`Tasks` 和 `Task` 列出本人参与的工作。
2. `collecting` 阶段，每名标注人通过 `SubmitLabels` 提交一次。只看到自己的提交，复核人能看到进度。空标签数组表示已检查且未发现目标。
3. 全员提交进入 `ready`。复核人查看提交差异，调用 `ReviewLabels` 提供理由和完整共识。此时状态为 `reviewed`，决定锁定。
4. `PublishConsensus` 在同一事务创建共识集、发布第 1 版并将任务标为 `published`。其他标注人无法借此查看彼此的原始提交。纠错另建任务。

任务外的已公开标签、采集事件和质量标记仍然可见。需要严格独立判读时，安排在所有任务完成后再发布个人结果。

Use the actor-scoped review API for private drafts and independent submissions. The reviewer supplies the full consensus and a reason after everyone submits. Publishing produces an immutable first revision. The application authenticates actors and protects local files.

[工作标签 / Working copy](../ANNOTATIONS.md) · [事务实现 / Transactions](../../internal/meta/reviews.go) · [文档目录 / Guides](../README.md)
