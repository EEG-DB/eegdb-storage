# 用 Go 保存第一条记录

[文档目录](../../../README.md#文档目录) · [快速入门](README.md) · [English](../../en/get-started/go.md)

[Go API 与多通道示例](../reference/go.md)

准备 Go 1.25 和支持 CGO 的 C 编译器。在同一父目录放置 [eegdb-storage](https://github.com/EEG-DB/eegdb-storage) 和 [eegdb-codec](https://github.com/EEG-DB/eegdb-codec) 的源码。下面用新的示例模块和工作区直接引用这两份源码。已有工作区时用 `go work use` 加入示例。

```bash
set -e
mkdir storage-demo
cd storage-demo
go mod init example.com/storage-demo
cd ..
if [ -f go.work ]; then
    go work use ./storage-demo ./eegdb-storage ./eegdb-codec
else
    go work init ./storage-demo ./eegdb-storage ./eegdb-codec
fi
cd storage-demo
```

将以下程序保存为 `main.go`，运行 `CGO_ENABLED=1 go run .`。日志应含 `[1 2 3]`。`[0,3)` 包含索引 0、1 和 2。第二次打开成功也验证了第一次关闭已释放目录锁。

<!-- run: [1 2 3] -->
```go
package main

import (
    "context"
    "log"
    "os"

    storage "github.com/EEG-DB/eegdb-storage/pkg/storage"
)

func main() {
    ctx := context.Background()
    dir, err := os.MkdirTemp("", "eegdb-storage-demo-")
    if err != nil {
        log.Fatal(err)
    }
    defer os.RemoveAll(dir)

    store, err := storage.Open(dir)
    if err != nil {
        log.Fatal(err)
    }

    study := &storage.Study{
        StudyID: "recording-1", Name: "Recording 1",
        Channels: []storage.ChannelDef{{
            ChannelID: 0, Label: "C3", SampleRate: 256,
            DataType: storage.DataTypeADC_RAW_INT16,
        }},
    }
    if err := store.CreateStudy(ctx, study); err != nil {
        log.Fatal(err)
    }
    batch, err := storage.NewSampleBatch(storage.DataTypeADC_RAW_INT16, []int16{1, 2, 3})
    if err != nil {
        log.Fatal(err)
    }
    if n, err := store.WriteContinuousBatch(ctx, study.StudyID, 0, 0, batch); err != nil || n != 3 {
        log.Fatalf("wrote %d samples, error %v", n, err)
    }
    if err := store.Flush(ctx, study.StudyID); err != nil {
        log.Fatal(err)
    }
    if err := store.Close(); err != nil {
        log.Fatal(err)
    }

    store, err = storage.Open(dir)
    if err != nil {
        log.Fatal(err)
    }

    values, err := store.ReadInt16ByIndex(ctx, study.StudyID, 0, 0, 3)
    if err != nil {
        log.Fatal(err)
    }
    log.Println(values)
    if err := store.Close(); err != nil {
        log.Fatal(err)
    }
}
```

索引区间使用 `[start, end)`。同一目录应由一个进程持有，使用后关闭 `Store`。通过 `Store` 访问事件和质量标注，以 `CheckIntegrity` 检查完整性。备份清单和恢复入口分别是 `ReadBackupManifest`、`RestoreBackup`。

## 扩展到两条通道

下面是独立片段。请对另一个已打开且包含两条通道的 Study 使用，保留其 `store`、`study` 和 `ctx`。

`Store.ReadChannelsByIndex` 一次读取多个通道。假设通道 0 和 1 分别为 256 Hz 和 512 Hz，以下示例读取它们的第 2 秒。每个区间按相应通道的样本序号指定。结果以通道 ID 为键，跳过数据缺口，没有匹配样本的通道不返回。

```go
samples, err := store.ReadChannelsByIndex(ctx, study.StudyID, map[uint16]storage.IndexRange{
    0: {Start: 256, End: 512},
    1: {Start: 512, End: 1024},
})
if err != nil {
    log.Fatal(err)
}
for id, values := range samples {
    log.Println(id, values.Count())
}
```

[下一步，理解时间和缺口](../concepts/data-model.md)
