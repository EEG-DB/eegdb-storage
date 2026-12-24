# 固定一次实验的输入 / Frozen datasets

假设同一名受试者有两晚记录。把第一晚分入训练集、第二晚分入测试集会让两个集合共享人员。冻结时先核对人员，再固定当时的信号和选中的标注。一次成功的 `Freeze` 返回一份具有唯一 `snapshot_id` 的清单。

## 发布前检查 / Before publication

- 在同一数据库中选择不重复的 Study，给出唯一的数据集名称与版本组合。每个成员显式指定 `train`、`validation` 或 `test`。可选的种子和权重记录分组依据，调用方计算分组。
- 每条记录都必须是 `ready`、有有效信号，并已[登记到明确人员](../PEOPLE.md)。同一个人只能出现在一个集合。核对[重复来源与重复信号](fingerprint.md)。
- 需要标签时同时提供已发布的 `set_id` 与 `revision`。版本必须属于该记录，且保存时的信号修订仍然匹配。未指定时冻结空标签数组。

## 发布后保留什么 / Snapshot contents

清单记录 Study ID、集合、按库与数据集名称限定的人员假名、信号指纹及版本、通道定义、覆盖终点和选定的标签。Storage 将信号无损复制到 `snapshots/`，同库可复用相同信号。发布前重新检查来源和人员归属。修改或删除实时记录不会修改已发布副本。

完整采集事件、质量记录、原文件和原始身份登记信息不随清单交付。依赖事件的分析应另存相应版本的事件、时间原点和预处理参数。

| 何时 | Go 操作 | 使用结果 |
| --- | --- | --- |
| 发布完成或调用超时 | `ListDatasets`、`Manifest` | 核对版本和快照 ID，避免重复提交 |
| 人员归属有变化 | `CheckDataset` | 查看 `clear`、`unresolved`、`overlap`、`assignment_changed`，处理冲突后按需发布新版本 |
| 训练或评估 | `WindowCost`、`ReadWindows` | 指定快照 ID 和固定的[窗口](../engine/queries.md)，不要混用实时数据 |
| 确认不再保留该版本 | `DeleteDataset`、`Collect` | 显式解除引用，在没有其他引用和活动读者后回收副本 |

A snapshot pins signals and selected published labels for explicit, person-disjoint splits. Keep acquisition events and quality data separately. Check assignments before each run. After an interrupted freeze, list versions before retrying. Edits to live studies leave published inputs intact.

[示例 / Example](../RESEARCH.md) · [冻结实现 / Freeze](../../internal/db/datasets.go) · [恢复 / Recovery](../operations/backup.md)
