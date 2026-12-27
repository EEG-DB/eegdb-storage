# Reference

[Documentation](../../../README.en.md#documentation) · [简体中文](../../zh-CN/reference/README.md)

[Options and units](config-options.md) · [Status codes](error-codes.md) · [Research JSON](research-json.md)

| SDK | Usage | Definitions |
| --- | --- | --- |
| Go | [Store and window reads](go.md) | [Generated methods](../../generated/go-api.md) |
| Python | [Types and arrays](python.md) | [Generated methods](../../generated/python-api.md) |
| C | [Build and release buffers](../../../bindings/c/README.en.md) | [Public header](../../../bindings/c/eegdb_storage.h) |
| .NET | [Loading and lifetime](../../../bindings/dotnet/README.en.md) | [Binding source](../../../bindings/dotnet/Eegdb.Storage) |

## Request limits

- Each [window request](../query-data/README.md) takes 1–256 windows. Each window needs distinct channels at one rate.
- A [group write](../write-data/README.md) accepts up to 65,536 distinct channels with one continuous run each.
- [Duplicate checks](../research/duplicates.md) accept 1–32 distinct Study IDs from one database.
