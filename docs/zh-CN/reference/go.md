# Go API 参考

[文档目录](../../../README.md#文档目录) · [参考手册](README.md) · [English](../../en/reference/go.md)

[安装和首条记录](../get-started/go.md) · [完整方法签名](../../generated/go-api.md) · [公开包](../../../pkg/storage)

使用 `github.com/EEG-DB/eegdb-storage/pkg/storage`。在[快速入门](../get-started/go.md)的示例模块内用以下代码替换 `main.go`，执行 `go run .`。它从 0 开始写入两个通道，校验窗口预算和实际点数，输出 `6 6`。

<!-- run: 6 6 -->
```go
package main

import (
    "context"
    "fmt"
    "os"

    "github.com/EEG-DB/eegdb-storage/pkg/storage"
)

func check(err error) {
    if err != nil {
        panic(err)
    }
}

func main() {
    ctx := context.Background()
    path, err := os.MkdirTemp("", "eegdb-")
    check(err)
    defer os.RemoveAll(path)
    db, err := storage.OpenWithOptions(path, storage.EmbeddedOptions{
        Options: map[string]any{"flush_interval": "30s"},
    })
    check(err)
    defer func() { check(db.Close()) }()
    check(db.SetConfig("compression", "balanced", true))
    const kind = storage.DataTypeADC_RAW_INT16
    check(db.CreateStudy(ctx, &storage.Study{
        StudyID: "night-1", Name: "Night 1",
        Channels: []storage.ChannelDef{
            {ChannelID: 0, Label: "C3", SampleRate: 256, DataType: kind},
            {ChannelID: 1, Label: "C4", SampleRate: 256, DataType: kind},
        },
    }))
    left, err := storage.NewSampleBatch(kind, []int16{12, 0, -8})
    check(err)
    right, err := storage.NewSampleBatch(kind, []int16{10, 1, -5})
    check(err)
    check(db.WriteChannels(ctx, "night-1", []storage.ChannelWrite{
        {ChannelID: 0, StartIndex: 0, Samples: left},
        {ChannelID: 1, StartIndex: 0, Samples: right},
    }))
    check(db.Flush(ctx, "night-1"))
    start, end := uint64(0), uint64(3)
    windows := []storage.SignalWindow{{
        StudyID: "night-1", Channels: []uint16{0, 1},
        IndexStart: &start, IndexEnd: &end,
    }}
    cost, err := db.WindowCost(ctx, "", windows)
    check(err)
    results, err := db.ReadWindows(ctx, "", windows, 6, 6)
    check(err)
    fmt.Println(cost, results[0].SampleCount)
}
```

## Store

| 入口 | 参数和返回值 |
| --- | --- |
| `Open`, `OpenWithOptions`, `OpenWithCatalog` | 返回 `*Store, error`。传入的 Catalog 由调用方持有，最后关闭。 |
| `GetConfig`, `SetConfig`, `ResetConfig` | 读取当前映射，设置或重置单个键。末尾布尔值决定是否持久化。[参数表](config-options.md) |
| `WriteContinuousBatch` | 起始索引按通道计算。返回接收点数和错误，核对 `batch.Count()`。 |
| `WriteChannels` | 一组连续区间，每个通道最多一次。只返回错误。I/O 失败先检查 `SignalCoverage`。 |
| `ReadChannelsByIndex` | 输入各通道独立的 `IndexRange`，没有数据时结果映射可缺少该键。 |
| `ReadWindows` | `IndexStart/IndexEnd` 和 `StartUS/EndUS` 只填一组。0 也要传指针。快照 ID 为空时读取实时记录。两个预算分别约束输出和读取工作量。 |
| `QueryStudySignalSnapshot` | 全部通道，相同索引范围。[并发边界](../internals/concurrency.md) |
| `People`, `Reviews`, `Freeze` | [人员登记](../research/people.md)、[标注发布](../research/reviews.md)、[固定实验输入](../research/datasets.md) |
| `Backup`, `CheckIntegrity` | [恢复范围](../manage/backup-restore.md)。在检查错误后还需检查报告。 |

在仓库根目录执行 `go doc -all ./pkg/storage.Store` 查看本地版本。检查可识别的错误用 `errors.Is(err, storage.ErrClosed)` 等；保留原始错误上下文。
