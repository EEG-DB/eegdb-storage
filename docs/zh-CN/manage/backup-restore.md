# 备份、恢复与完整性检查

[文档目录](../../../README.md#文档目录) · [数据库管理](README.md) · [English](../../en/manage/backup-restore.md)

先确定要恢复一份独立库、一份仍使用原 Catalog 的共享库，还是整个共享部署。保留现有目录，在隔离的空目录演练恢复。备份包含私有标注和身份材料，按原库权限保护。

## 演练独立库恢复

在临时目录创建原库、备份和恢复副本。核对完整性报告的 `ok`、样本和通道覆盖。示例结束后自动删除三个目录。

<!-- run -->
```python
from pathlib import Path
from tempfile import TemporaryDirectory
from eegdb_storage import Storage

with TemporaryDirectory() as root:
    live, backup, restored = [str(Path(root) / n) for n in ("live", "backup", "restored")]
    with Storage(live) as db:
        db.create_study(dict(study_id="night-1", channels=[
            dict(channel_id=0, label="C3", sample_rate=256, data_type=1)]))
        db.write_int16("night-1", 0, 0, [12, 0, -8])
        db.flush("night-1")
        before = db.signal_coverage("night-1")
        db.research("backup", dest=backup)
        db.research("restore", path=backup, dest=restored)
    with Storage(restored) as db:
        result = db.check_integrity(quick=False)
        assert result["ok"], result["issues"]
        assert db.signal_coverage("night-1") == before
        assert db.read_int16("night-1", 0, 0, 3) == [12, 0, -8]
```

快检 `quick=True` 跳过 SSTable 块读取和校验和验证。正式恢复到新的空目录，在切换前做完整检查，抽查标注、人员归属和冻结版本。备份包含私有数据和登记材料，需按原库权限保管。

## 恢复步骤

1. 使用 `Store.Backup(ctx, dest)` 将备份写入独立空目录。通过 `ReadBackupManifest(dest)` 检查备份信息。记录数据库实例、原 Catalog 及外部冷数据的位置。
2. 选择下表的恢复方法。元数据版本 8 需要兼容的备份。遇到版本不符时保留原始资料，不要手工修改 SQLite 版本。
3. 用与恢复模式匹配的 `Open` 或 `OpenWithCatalog` 打开目标。运行 `CheckIntegrity(ctx, true)` 快检，再用 `false` 完整检查，核对返回结果和错误。
4. 比较 Study、人员关联、已发布标注和快照清单，抽取相同窗口核对样本与覆盖区间。确认后交付目标库。

| 目标 | API | 身份范围 |
| --- | --- | --- |
| 恢复原库 | `RestoreBackup` | 保留实例 ID 和原 Catalog 关联 |
| 把有分组信息的备份恢复为独立库 | `RestoreStandalone` | 新建私有登记，可选择新实例 ID |
| 协调多个库和登记 | `BackupDeployment` | 同时保护 Catalog 与关联库，服务端操作见[部署恢复](https://github.com/EEG-DB/eeg-db/blob/main/docs/operations/backup.md) |

<a id="restore-scope"></a>

## 恢复范围

- `Backup` 和 `RestoreBackup` 保留库实例及原 Catalog 关联。独立库包含登记密钥。共享库离线备份只能恢复其数据，不能生成独立人员映射。
- 在线共享库的单库备份只用本库 Study ID 表示当前人员分组。`RestoreStandalone(ctx, src, dest, clone)` 创建私有登记和新密钥，`clone=true` 还会更换实例 ID。每条活跃记录必须且只能在 `links.groups` 或 `links.review` 中出现一次。缺漏、重复或外库记录会使恢复失败。待复核记录恢复后需重新登记。原清单保持不变，新密钥或新实例导致复查报告假名变化。训练前需复核。
- 服务端部署备份应锁定参与数据库，保存共享 Catalog、数据库清单、身份映射、信号文件和归档引用。独立 Storage 库不能通过恢复操作改绑到服务端 Catalog。保护备份中的身份材料和私人标注，账户、TLS、配置和外部冷数据另行保存。

## 归档校验

元数据版本 8 将清单 JSON 的 SHA-256 校验和与清单、引用一并提交。每个冻结副本在固定文件头与通道目录之间保存 32 字节信号指纹。读窗先检查清单、成员引用和请求预算，随后在用于读取的同一文件映像上核对归档标识。文件丢失、调换或清单损坏时返回 `ErrConflict`，不会改读实时信号。快速检查验证清单和归档标识。完整检查还会重算指纹并核对各通道的覆盖终点。校验和用于发现意外损坏，不能认证备份的来源。

回收正式副本前会检查仍在使用的清单与引用表。发现不一致时中止回收并保留文件。若在打开数据库时遇到此错误，请保留原目录，在新目录验证完整备份。

[备份入口](../../../pkg/storage/datasets.go)

<a id="compatibility"></a>

## 格式兼容性

遇到不兼容的库格式，保留原库和原始文件。用匹配版本在副本上导出、核对后再导入新库。
