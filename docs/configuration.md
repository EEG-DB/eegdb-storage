# 单库配置

直接使用 `Storage(path)` 或 `storage.Open(path)` 即可打开单库。旧库没有保存过设置时沿用原默认值。显式传入的 options 优先级最高，之后依次是保存在本库 `meta/meta.db` 的写入策略、引擎默认值。打开时传入的配置只影响本次使用。

```python
from eegdb_storage import Storage

with Storage("./sleep", options={
    "compression": "balanced",
    "max_block_duration_ms": 60000,
    "memtable_size": 128 * 1024 * 1024,
    "flush_interval": "30s",
}) as db:
    print(db.get_config())
    db.set_config("compression", "zstd", persist=True)
    db.set_config("max_block_duration_ms", 5000)

with Storage("./sleep") as db:
    assert db.get_config("compression") == "zstd"
    db.reset_config("compression", persist=True)
```

Go 使用相同的键名。可以在 EmbeddedOptions.Catalog 传入已打开的共享人员目录。保存的配置只属于当前单库。

```go
store, err := storage.OpenWithOptions("./sleep", storage.EmbeddedOptions{
    Options: map[string]any{"flush_interval": "30s"},
})
if err != nil {
    return err
}
defer store.Close()
if err := store.SetConfig("compression", "balanced", true); err != nil {
    return err
}
cfg, err := store.GetConfig()
if err != nil {
    return err
}
fmt.Println(cfg)
return store.ResetConfig("compression", true)
```

使用新接口需要配套版本的原生动态库。

## 参数和单位

| 键 | 取值 | 生效时间 |
| --- | --- | --- |
| compression | 刷盘编码，默认 lz4 | 打开或运行时，可持久化 |
| max_block_duration_ms | 1 至 4294967295 的整数，单位毫秒，默认 1000 | 打开或运行时，可持久化 |
| compact_block_codec | L0 到 L1 合并编码，默认 zstd | 打开时 |
| compact_l2_block_codec | L1 到 L2 合并编码，默认 smallest | 打开时 |
| memtable_size | 每张内存表的字节阈值，正整数，默认 67108864 | 打开时 |
| memtable_count | 每个 Study 的内存表数量，至少 2，默认 2 | 打开时 |
| flush_interval | 定时刷盘间隔，默认 5m | 打开时 |
| compaction_interval | 定时合并间隔，默认 0s | 打开时 |

编码可选 lz4、zstd、fast、balanced、smallest、flac、wavpack。间隔使用 Go 时长字符串，如 500ms、30s、5m，0s 表示关闭对应定时任务。内存表阈值按表计算，进程总内存还取决于活跃 Study 数量、编码和查询负载。

运行时修改从下一次获取写入策略的刷盘开始生效，可能包含仍在内存中的样本。已经写入的文件保持原样。set_config 和 reset_config 默认只影响当前打开的库。reset_config 将当前值恢复为引擎默认值，指定 persist=True 时同时删除保存的覆盖值。再次打开库时仍按上述优先级解析。

低层 OpenDatabase 继续采用部署方提供的 Options。EEGDB Server、自动过期删除、冷存储路径和账号权限由部署方配置。共享 Catalog 不会传播写入策略。
