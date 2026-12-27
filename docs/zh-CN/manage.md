# 打开、备份和恢复数据库

[使用指南](README.md) · [English](../en/manage.md)

打开前核对目录。`Storage(path)` 和 `storage.Open(path)` 在路径不存在时可以建库。已有库应包含 `meta/meta.db`。每个目录只交给一个进程持有。进程内共享句柄，等读写任务结束再关闭。

## 演练独立库恢复

在临时目录创建原库、备份和恢复副本。核对完整性报告的 `ok`、样本和通道覆盖。示例结束后自动删除三个目录。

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

## 格式和身份边界

- 当前元数据 schema 为 8。缺少单库设置不会影响同版本库打开。遇到不兼容的 schema，请保留原库和原始文件，在副本上用兼容版本导出、核对，再导入新库。不要手改 `user_version`。
- 一份 `.edb` 仅包含一个段。迁移使用备份 API。已有共享 Catalog 的库仍绑定原登记。协调跨库恢复须保护外部 Catalog。需要独立副本时先看[恢复范围与限制](../operations/backup.md)。

[配置](configuration.md) · [目录结构与权限](../architecture.md) · [故障排查](troubleshooting.md)
