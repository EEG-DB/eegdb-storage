# 配置参数参考

[使用指南](README.md) · [English](../en/configuration.md)

对嵌入式 Python `Storage` 和 Go `OpenWithOptions` 生效。普通打开依次采用库内保存值和引擎默认值。打开时显式传入的键逐项覆盖这两层，运行时修改再覆盖当前值。未指定的键保留原值。服务端走低层 `OpenDatabase`，由部署配置决定。

## 比较临时值和持久值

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

`reset_config` 恢复引擎默认值。只有传入 `persist=True` 才会删除该键的保存值。保存位置为当前库的 `meta/meta.db`。共享 Catalog 不会同步设置。见 [Go 示例](go.md)。

## 参数和单位

| 键 | 引擎默认值 | 类型与范围 | 可修改时间 |
| --- | --- | --- | --- |
| [compression](#compression) | `lz4` | 编码名 | 打开、运行中，可持久化 |
| [max_block_duration_ms](#max_block_duration_ms) | `1000` | 整数，1–4294967295 毫秒 | 打开、运行中，可持久化 |
| `compact_block_codec` | `zstd` | L0 → L1 编码名 | 打开 |
| `compact_l2_block_codec` | `smallest` | L1 → L2 编码名 | 打开 |
| `memtable_size` | `67108864` | 每张表的字节阈值，1 至 2⁶³−1 | 打开 |
| `memtable_count` | `2` | 每条 Study 2 至 2147483647 张表 | 打开 |
| `flush_interval` | `5m` | 非负时长，0s 关闭定时刷盘 | 打开 |
| `compaction_interval` | `0s` | 非负时长，0s 关闭定时合并 | 打开 |

### compression

选择内存表刷盘时的无损编码策略。三个编码参数都接受 `lz4`、`zstd`、`fast`、`balanced`、`smallest`、`flac` 和 `wavpack`。压实按目标层使用独立参数。比较策略时用同一段数据测量大小、CPU 时间和读回速度。

### max_block_duration_ms

限制单个写入块覆盖的时长。256 Hz 下，连续且对齐的 1 秒、10 秒、60 秒分别对应 256、2560、15360 个样本。提前刷盘或存在缺口时实际点数可能更少。较长块可能降低索引开销，也可能增加短查询的解码量。修改此值不会改变采集端每次提交的点数、WAL 同步频率或查询窗口长度。

两项在线修改从下一次获取写入策略的刷盘开始生效，可能覆盖尚在内存中的数据。已写文件保持不变。Studio 新建库的初始选择为 `balanced` 和 `60000`，可在创建时修改。没有保存过配置的兼容库使用引擎默认值。

### memtable_size / memtable_count

大小以字节输入，128 MiB 写作 `134217728`。张数包含活动表和等待刷盘的不可变表。并行写入多条 Study 会分别使用缓冲区。估算内存还应计入编码器、索引和查询结果。表中范围是输入校验边界，请按实际可用资源取值。

### flush_interval / compaction_interval

使用 Go 时长字符串，例如 `500ms`、`30s`、`5m`。关闭定时刷盘后，容量阈值、显式刷盘和正常关闭仍可触发写文件。合并间隔负责调度后台压实。修改这些参数需要关闭再打开。

[性能测量](performance.md) · [错误排查](troubleshooting.md) · [校验实现](../../internal/db/embedded.go)
