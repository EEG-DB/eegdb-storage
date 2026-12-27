# 配置数据库

[文档目录](../../../README.md#文档目录) · [数据库管理](README.md) · [English](../../en/manage/configuration.md)

对嵌入式 Python `Storage` 和 Go `OpenWithOptions` 生效。普通打开依次采用库内保存值和引擎默认值。打开时显式传入的键逐项覆盖这两层，运行时修改再覆盖当前值。未指定的键保留原值。服务端走低层 `OpenDatabase`，由部署配置决定。

## 比较临时值和持久值

<!-- run -->
```python
from tempfile import TemporaryDirectory
from eegdb_storage import Storage

with TemporaryDirectory() as path:
    with Storage(path) as db:
        print(db.get_config())
        db.set_config("compression", "balanced", persist=True)
        db.set_config("max_block_duration_ms", 60000, persist=True)
    with Storage(path, options={"compression": "fast", "flush_interval": "30s"}) as db:
        assert db.get_config("compression") == "fast"
        assert db.get_config("max_block_duration_ms") == 60000
        db.reset_config("compression")
        assert db.get_config("compression") == "lz4"
    with Storage(path) as db:
        assert db.get_config("compression") == "balanced"
        db.reset_config("compression", persist=True)
    with Storage(path) as db:
        assert db.get_config("compression") == "lz4"
```

`reset_config` 恢复引擎默认值。只有传入 `persist=True` 才会删除该键的保存值。保存位置为当前库的 `meta/meta.db`。共享 Catalog 不会同步设置。见 [Go 示例](../reference/go.md)。

运行示例时，第二次打开临时修改压缩算法和刷盘间隔，块时长沿用库内值。最后一次打开验证已删除持久化的压缩设置。若结果不同，请先检查打开时传入的键。

[参数、单位与生效范围](../reference/config-options.md) · [排查设置问题](troubleshooting.md)
