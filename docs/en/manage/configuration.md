# Configure a database

[Documentation](../../../README.en.md#documentation) · [Manage databases](README.md) · [简体中文](../../zh-CN/manage/configuration.md)

Applies to embedded Python `Storage` and Go `OpenWithOptions`. Opening loads saved values over engine defaults. Explicit opening options override individual keys. Runtime changes override current values. Unspecified keys retain their values. The server supplies its own settings through the lower-level `OpenDatabase`.

## Compare temporary and saved values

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

`reset_config` restores the engine default. Only `persist=True` removes the saved override from this database’s `meta/meta.db`. A shared catalog does not propagate settings. See the [Go example](../reference/go.md).

The second open overrides compression and the flush interval while retaining the saved block duration. The last open verifies removal of the saved codec. Check explicit opening options if the result differs.

[Options, units and lifetime](../reference/config-options.md) · [Troubleshoot settings](troubleshooting.md)
