# 创建和打开数据库

[文档目录](../../../README.md#文档目录) · [数据库管理](README.md) · [English](../../en/manage/databases.md)

打开前核对目录。`Storage(path)` 和 `storage.Open(path)` 在路径不存在时可以建库。已有库应包含 `meta/meta.db`。每个目录只交给一个进程持有。进程内共享句柄，等读写任务结束再关闭。

| 用途 | Python | Go |
| --- | --- | --- |
| 打开独立库 | `Storage(path)` | `storage.Open(path)` |
| 本次启动指定参数 | `Storage(path, options=options)` | `storage.OpenWithOptions(path, options)` |
| 多个库共享人员登记 | `Storage(path, catalog=directory)` | `storage.OpenWithCatalog(path, catalog)` |
| 只读单个不可变段 | `EDBFile(file)` | `storage.OpenEDB(file)` |

在空目录中试用[首条记录](../get-started/python.md)。重开时核对绝对路径和实例 ID。若记录列表意外为空，先检查是否因路径拼写错误创建了同名新库。需要共享登记时核对 [Catalog 身份](../research/people.md)，不要用另一个 Catalog 替换原登记。

[配置数据库](configuration.md) · [备份和恢复](backup-restore.md)
