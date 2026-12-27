# 参考手册

[文档目录](../../../README.md#文档目录) · [English](../../en/reference/README.md)

[配置参数与单位](config-options.md) · [错误码](error-codes.md) · [科研 JSON 操作](research-json.md)

| SDK | 用法 | 接口定义 |
| --- | --- | --- |
| Go | [Store 与读窗](go.md) | [自动生成的方法签名](../../generated/go-api.md) |
| Python | [类型与数组](python.md) | [自动生成的方法签名](../../generated/python-api.md) |
| C | [构建和释放缓冲区](../../../bindings/c/README.md) | [公开头文件](../../../bindings/c/eegdb_storage.h) |
| .NET | [加载与生命周期](../../../bindings/dotnet/README.md) | [绑定源码](../../../bindings/dotnet/Eegdb.Storage) |

## 请求限制

- 每次[读窗](../query-data/README.md)请求 1–256 窗。每窗中的通道必须同频且不重复。
- 每次[多通道写入](../write-data/README.md)最多 65536 条不同通道，每条提供一段连续样本。
- [查重](../research/duplicates.md)接受同库 1–32 个不同的 Study ID。
