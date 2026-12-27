# First recording in Go

[Documentation](../../../README.en.md#documentation) · [Get started](README.md) · [简体中文](../../zh-CN/get-started/go.md)

[Go API and multichannel example](../reference/go.md)

Install Go 1.25 and a C compiler for CGO. Clone [Storage](https://github.com/EEG-DB/eegdb-storage) and [Codec](https://github.com/EEG-DB/eegdb-codec) as siblings. Start in the parent of both source checkouts. The demo creates and removes its own temporary database. It never opens a production directory.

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

Save this as `main.go` and run `CGO_ENABLED=1 go run .`. The log should include `[1 2 3]` after reopening.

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

Index ranges use `[start, end)`. A database directory should be held by one process at a time. Close `Store` when finished. Use `Store` for events, quality marks and `CheckIntegrity`. The module also provides `ReadBackupManifest` and `RestoreBackup`.

## Read two channels

Use the next fragment with a separate open study containing two channels.

`Store.ReadChannelsByIndex` reads multiple channels in one call. For channels 0 and 1 sampled at 256 Hz and 512 Hz, this example reads the interval from 1 to 2 seconds. Ranges use each channel’s own sample indices. Results are keyed by channel ID, skip gaps and omit channels without matching samples.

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

[Time and gaps](../concepts/data-model.md)
