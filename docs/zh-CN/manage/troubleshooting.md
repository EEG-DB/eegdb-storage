# 故障排查

[文档目录](../../../README.md#文档目录) · [数据库管理](README.md) · [English](../../en/manage/troubleshooting.md)

## 从现象开始

| 现象 | 先检查 | 下一步 |
| --- | --- | --- |
| Python 能导入包，打开时报加载错误 | 操作系统、CPU 架构、`EEGDB_STORAGE_LIB` | 清除旧路径覆盖，用配套 wheel 运行[首条记录](../get-started/python.md) |
| 库正忙 | Studio、Server 或脚本是否仍持有目录 | 先关闭占用者。多人访问请走 Server，避免手动删除锁 |
| 列表意外为空 | 当前绝对路径及 `research("identity")` 返回的实例 ID | 核对是否误建了同名新库，保留两边内容 |
| 元数据版本错误 | 报错中的实际和预期版本 | 保留原目录，按[兼容与恢复说明](backup-restore.md#compatibility)处理 |
| 写入后没看到新文件 | 先按索引读回，查看刷盘间隔 | 显式 `flush(study_id)` 并检查错误，保留 WAL |
| 样本数少或通道错位 | 核对 `spans`、采样率、索引和时间单位 | [按有效段还原](../query-data/README.md)，按采样率拆窗 |
| 保存配置后重开值不同 | 是否指定 `persist=True`，打开时是否又传入同一键 | 比较省略 `options` 时的 `get_config()`。[配置顺序](configuration.md) |
| 无法冻结 | 检查 `ready`、人员登记、分组与标注修订 | 按[冻结检查表](../research/datasets.md)复查，写入后重新核验标签 |

[按错误码查找原因](../reference/error-codes.md)
