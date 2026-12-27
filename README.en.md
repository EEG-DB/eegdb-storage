# EEGDB Storage

[简体中文](README.md) · [Quick start](#quick-start) · [Documentation](#documentation) · [Measurements](#measurements)

**EEGDB Storage is an embedded database for EEG, MEG and other multichannel physiological signals.** Open a directory in your application to store raw samples, query waveforms by time, review annotations and freeze research datasets. No separate database service is required.

[Python](docs/en/reference/python.md) · [Go](docs/en/reference/go.md) · [C](bindings/c/README.en.md) · [.NET](bindings/dotnet/README.en.md) · [Installation](docs/en/get-started/installation.md)

## Why EEGDB Storage

Consider the 101st 30-second epoch of an eight-hour sleep recording. At 256 Hz, C3 should have 7,680 samples. At 512 Hz, the EOG channel should have 15,360. If C3 drops a second, concatenating its remaining samples shifts the waveform relative to the EOG and sleep stages.

Request a window for each rate over the same time interval. Storage returns samples and their covered ranges (`spans`). Your application can align traces, build a mask or reject the epoch. A recorded zero remains a valid sample.

| Goal | Storage choice | Design considerations |
| --- | --- | --- |
| Exchange data with acquisition tools | EDF/BDF | Retain source files and headers. Manage cross-recording search and review history in the application. |
| Store custom multidimensional arrays | HDF5 | Define the layout, chunking, time coordinates and version relationships. |
| Aggregate timestamped metrics | General time-series database | Map channels, calibration and research labels to the product’s data model. |
| Query waveforms and reproduce experiments | EEGDB Storage | Use one API for channel definitions, coverage, annotation revisions and dataset snapshots. |

## Features

- **Ingestion** — Store INT16, INT24, FLOAT32, FLOAT64 or INT64 samples. Channels can have different rates. Verify coverage per channel after batch writes.
- **Queries** — Read by sample index or relative microseconds. Windows preserve request order. Calibrated INT16 and INT24 channels can return physical values.
- **Events and quality** — Store triggers and channel quality marks separately. Inspect the original waveform after marking a flatline or artifact.
- **Research** — Register participants, identify duplicates, version annotations, conduct blinded reviews and freeze training inputs with published labels.
- **Recovery** — Replay the write-ahead log, migrate databases with the backup API and verify coverage and archive integrity after restoration.

## Architecture

Go applications call `pkg/storage` directly. Python, C and .NET use the same engine through a native library. One process owns a database directory and shares its handle internally. The application controls authentication and file access.

```mermaid
flowchart TD
    G[Go] --> S[Store]
    B[Python / C / .NET] --> N[Native library] --> S
    S --> M[SQLite metadata]
    S --> W[WAL and MemTables]
    W --> E[EDB segments]
    E <--> C[EEGDB Codec]
    S --> A[Frozen archives]
    S --> P[Local registry or shared Catalog]
```

## Data model

A `Study` typically represents one night. Assign a new Study ID to a second night and link both to the same participant through the registry. Channel IDs are local to a Study and can start at zero.

```mermaid
flowchart LR
    D[Database] --> A[Study 1]
    D --> B[Study 2]
    P[Person] --> A
    P --> B
    A --> C[Channels]
    C --> S[Samples]
    C --> Q[Quality marks]
    A --> E[Events]
    A --> L[Annotation sets] --> R[Revisions]
    D --> F[Dataset snapshot]
    F --> H[Archived signals]
    F --> V[Selected published labels]
```

| Object | Time coordinate | Example |
| --- | --- | --- |
| Signals and quality marks | Channel sample index | At 256 Hz the interval from 1 to 2 seconds covers `[256, 512)`. |
| Research annotations and windows | Microseconds from recording start | The same interval is `[1000000, 2000000)`. |
| Acquisition events | Acquisition clock | Subtract the recording origin before aligning events with windows. |

## Storage engine

`Storage(path)` or `storage.Open(path)` opens a database. A database can hold many recordings, and a recording can span several files.

```text
my-database/
├── meta/
│   └── meta.db
├── wal/
├── sstables/
│   └── *.edb
└── snapshots/
```

1. **Write** — The engine logs batches in `wal/` and updates memory tables. Later writes replace earlier values at overlapping indices.
2. **Flush** — Memory tables become immutable EDB segments. `meta/meta.db` tracks channel definitions, live segments and annotations. Background compaction consolidates segments.
3. **Read** — The engine merges matching samples from memory and disk. To inspect a single segment, open it read-only with `EDBFile` or `storage.OpenEDB`.
4. **Freeze** — `snapshots/` retains signal copies for experiments. Use [backup and restore](docs/en/manage/backup-restore.md) to migrate the database. Copying EDB files alone omits metadata and annotations.

## Signal compression

The engine compresses signal blocks losslessly. `fast`, `balanced` and `smallest` select codecs per block. Range queries use indexes to locate overlapping blocks for decoding. Block duration affects compression and the work required for short reads. Test with representative window sizes.

Lossless verification covers digital samples. Retain the original EDF/BDF files for byte-for-byte reproduction.

## Measurements

The corpus contains 79 INT16 EDF and four INT24 BDF recordings with 1,064,290,240 bytes of digital samples. Tests ran on Windows amd64 with Go 1.26.12, CGO, `GOMAXPROCS=8` and shared Huffman disabled. Times average two runs.

| Cap (s) | Profile | EDB MB | Ratio | Import s | Scan s | Alloc GB |
| --- | --- | --- | --- | --- | --- | --- |
| 10 | fast | 551.940 | 1.928× | 5.92 | 1.554 | 1.726 |
| 10 | balanced | 371.992 | 2.861× | 11.27 | 3.869 | 2.097 |
| 10 | smallest | 360.080 | 2.956× | 22.10 | 4.507 | 4.702 |
| 30 | balanced | 363.842 | 2.925× | 10.96 | 3.848 | 2.910 |
| 30 | smallest | 351.693 | 3.026× | 22.64 | 4.493 | 6.289 |

On this corpus, 10-second `fast` imported fastest and 30-second `smallest` produced the smallest segments. Ratios divide digital sample bytes by complete EDB bytes including indexes and checksums. Other database files are excluded.

**Scope** — Direct imports bypass the WAL and memory tables. Scan times include sample verification. Run `BenchmarkStorageWriteFlush` for application writes and the read benchmarks for window queries.

[Measurements](docs/en/benchmarks/compression-results.md) · [Reproduction](docs/en/benchmarks/README.md) · [Application profiling](docs/en/manage/performance.md)

<a id="first-recording"></a>

## Quick start

### Python

Follow the [installation guide](docs/en/get-started/installation.md) to install the wheel for Python 3.10+. This program uses synthetic samples and removes its temporary database on exit.

<!-- run -->
```python
from tempfile import TemporaryDirectory
from eegdb_storage import Storage

with TemporaryDirectory() as path:
    with Storage(path) as db:
        db.create_study(dict(study_id="night-1", channels=[
            dict(channel_id=0, label="C3", sample_rate=256, data_type=1)
        ]))
        db.write_int16("night-1", 0, 0, [0] * (10 * 256))
        db.write_int16("night-1", 0, 11 * 256, [12] * (19 * 256))
        db.flush("night-1")

    with Storage(path) as db:
        window, = db.read_windows([dict(
            study_id="night-1", channels=[0], start_us=0, end_us=30_000_000
        )])
        channel, = window["channels"]
        spans = [(s["start"], s["end"]) for s in channel["spans"]]
        assert spans == [(0, 2560), (2816, 7680)]
        assert channel["samples"][0] == 0
        assert channel["sample_count"] == 7424
        print(channel["sample_count"], spans)
```

The output is `7424 [(0, 2560), (2816, 7680)]`. All ten seconds of recorded zeros survive. The 256 missing samples between seconds 10 and 11 remain absent. See [how to reconstruct the timeline](docs/en/query-data/README.md).

### Go

Use Go 1.25 and a C compiler with CGO enabled. Set up the [Go workspace](docs/en/get-started/go.md), save the program as `main.go` and run `CGO_ENABLED=1 go run .`.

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

After reopening, the program reads `[1 2 3]`. The range `[0, 3)` covers the first three samples. For persistence, use a dedicated directory and omit temporary cleanup.

## Configuration

Each database stores its own settings. Save a compression strategy and block duration limit, override compression for one session and reopen to verify the saved value.

<!-- run -->
```python
from tempfile import TemporaryDirectory
from eegdb_storage import Storage

with TemporaryDirectory() as path:
    with Storage(path) as db:
        db.set_config("compression", "balanced", persist=True)
        db.set_config("max_block_duration_ms", 60000, persist=True)
    with Storage(path, options={"compression": "fast"}) as db:
        assert db.get_config("compression") == "fast"
    with Storage(path) as db:
        assert db.get_config("compression") == "balanced"
        assert db.get_config("max_block_duration_ms") == 60000
```

Engine defaults are `lz4` and 1,000 ms. The example caps block duration at 60,000 ms. A separate option, `flush_interval`, controls scheduled flushing. Changing compression settings leaves existing files intact.

[Precedence and resets](docs/en/manage/configuration.md) · [Options and units](docs/en/reference/config-options.md)

## Research workflow

Reproducing a sleep staging experiment requires knowing which participants were in training, which signal revision was used and which staging decisions were accepted.

1. [Register participants](docs/en/research/people.md) and [check duplicates](docs/en/research/duplicates.md). Keep all nights from a participant in the same split to prevent leakage.
2. [Mark quality issues](docs/en/research/quality.md), save [annotation revisions](docs/en/research/annotations.md) for each scorer and [publish reviewed labels](docs/en/research/reviews.md). Recheck labels after signal changes.
3. [Freeze a dataset](docs/en/research/datasets.md). Specify members, splits and selected published revisions. Save the returned `snapshot_id`. Later edits to live recordings leave the frozen signal intact.
4. Use the same snapshot ID for training and evaluation with [30-second epochs](docs/en/tutorials/sleep-epochs.md). Save acquisition events, quality records and preprocessing rules separately if your analysis uses them.

[Run the full Python freeze example](docs/en/tutorials/research-workflow.md)

## Documentation

| Section | What you can do |
| --- | --- |
| [Get started](docs/en/get-started/README.md) | Install an SDK, write three samples and verify them after reopening. |
| [Concepts](docs/en/concepts/README.md) | Relate recordings and channels to sample indices and acquisition time. |
| [Write data](docs/en/write-data/README.md) | Write signals and events, then resume interrupted imports. |
| [Query data](docs/en/query-data/README.md) | Read by index or time and distinguish missing data from zero. |
| [Research](docs/en/research/README.md) | Verify identities, review annotations and freeze training inputs. |
| [Manage databases](docs/en/manage/README.md) | Configure writes, verify backups and diagnose problems. |
| [Reference](docs/en/reference/README.md) | Look up options, methods, data types and status codes. |
| [Tutorials](docs/en/tutorials/README.md) | Read 30-second epochs and build a reproducible dataset. |
| [Internals](docs/en/internals/README.md) | Follow a write through the log, memory and segment files. |
| [Benchmarks](docs/en/benchmarks/README.md) | Reproduce measurements and distinguish application writes from direct imports. |

**Quick links**　[Options](docs/en/reference/config-options.md) · [Status codes](docs/en/reference/error-codes.md) · [Recovery](docs/en/manage/backup-restore.md) · [Python](docs/en/reference/python.md) · [Go](docs/en/reference/go.md)

## EEGDB ecosystem

| Component | When to use it |
| --- | --- |
| [Codec](https://github.com/EEG-DB/eegdb-codec) | Encode and decode signal blocks in your own format. |
| [Storage](pkg/storage) | Embed a database in a local application or analysis script. |
| [Server](https://github.com/EEG-DB/eeg-db) | Manage multiple databases, accounts and remote access. |
| [Studio](https://github.com/EEG-DB/eegdb-studio) | Import EDF/BDF, browse waveforms and annotate recordings on the desktop. |

## Development and testing

Set up Storage and Codec in a [Go workspace](docs/en/get-started/go.md). Run tests from the Storage root. Install the Python wheel and NumPy before running documentation examples.

```bash
go test ./...
python3 scripts/check_docs.py --examples
```

[Source guide](docs/en/internals/architecture.md) · [Documentation maintenance and path migration](docs/en/contributing.md)

## License

[PolyForm Noncommercial 1.0.0](LICENSE) · [Commercial licensing](COMMERCIAL_LICENSE.md)
