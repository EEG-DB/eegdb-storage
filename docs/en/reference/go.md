# Go API reference

[Documentation](../../../README.en.md#documentation) · [Reference](README.md) · [简体中文](../../zh-CN/reference/go.md)

[Setup and first recording](../get-started/go.md) · [All method signatures](../../generated/go-api.md) · [Public package](../../../pkg/storage)

Use `github.com/EEG-DB/eegdb-storage/pkg/storage`. In the [walkthrough](../get-started/go.md) demo module, replace `main.go` with this program and run `go run .`. It writes two channels from index 0, checks the window budget and actual count, and prints `6 6`.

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

| Entry point | Arguments and results |
| --- | --- |
| `Open`, `OpenWithOptions`, `OpenWithCatalog` | Return `*Store, error`. The caller owns the supplied catalog and closes it last. |
| `GetConfig`, `SetConfig`, `ResetConfig` | Read effective settings or change one key. The last boolean controls persistence. [Settings](config-options.md) |
| `WriteContinuousBatch` | Supply a channel-relative start index. Compare the accepted count with `batch.Count()` and check the error. |
| `WriteChannels` | One run per distinct channel. Returns only an error. Inspect `SignalCoverage` after I/O failure. |
| `ReadChannelsByIndex` | Provide per-channel `IndexRange` values. Channels without data can be absent from the result map. |
| `ReadWindows` | Set either `IndexStart/IndexEnd` or `StartUS/EndUS`. Pass a pointer even for zero. Empty snapshot ID reads live data. Budgets bound output and read work respectively. |
| `QueryStudySignalSnapshot` | All channels over one index range. [Concurrency](../internals/concurrency.md) |
| `People`, `Reviews`, `Freeze` | [Identity](../research/people.md), [review](../research/reviews.md), [freeze](../research/datasets.md) |
| `Backup`, `CheckIntegrity` | See [restore scopes](../manage/backup-restore.md). Check both the error and the report. |

Run `go doc -all ./pkg/storage.Store` from the repository root for your checkout. Test sentinel errors with calls such as `errors.Is(err, storage.ErrClosed)` and preserve the original error context.
