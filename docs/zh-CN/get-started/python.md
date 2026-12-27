# 保存并重新打开第一条记录

[文档目录](../../../README.md#文档目录) · [快速入门](README.md) · [English](../../en/get-started/python.md)

先[安装 Python 绑定](installation.md)，或直接运行[等价 Go 程序](go.md)。本例只使用合成数据。稍后的示例各自创建临时库，可独立运行。

把一晚监测记为一条 Study，取名 `night-1`。通道 0 是 256 Hz 的 C3，类型 1 表示 INT16 数字值。写入从索引 0 开始，读到索引 3 之前，共三个值。

<!-- run -->
```python
from tempfile import TemporaryDirectory
from eegdb_storage import Storage

with TemporaryDirectory() as path:
    with Storage(path) as db:
        db.create_study({
            "study_id": "night-1",
            "channels": [{"channel_id": 0, "label": "C3",
                          "sample_rate": 256, "data_type": 1}],
        })
        db.write_int16("night-1", 0, 0, [12, 0, -8])
        db.flush("night-1")

    with Storage(path) as db:
        assert db.list_studies() == ["night-1"]
        samples = db.read_int16("night-1", 0, 0, 3)
        assert samples == [12, 0, -8]
        print(samples)
```

应看到 `[12, 0, -8]`。第一个 `with` 结束时释放目录锁，第二次打开验证数据已保存。最外层退出会删除临时库。长期保存时，改用专用目录并在使用前确认路径，因为打开不存在的路径会创建新库。

**目录、文件和人员**　一个库容纳多条 Study，每条有自己的通道定义。同一个人第二晚使用新的 Study ID，通过[登记](../research/people.md)关联。只读某个 `.edb` 段用 `EDBFile`，读取整库用 `Storage`。

[下一步，写入多通道和事件](../write-data/README.md) · [理解时间和标定](../concepts/data-model.md)
