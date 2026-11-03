# eegdb-storage

Embedded storage component for EEGDB. This module owns the database core and
opens a local database directory,
which contains the metadata catalog, WAL, and immutable `.edb` data files.
It is transport-independent and can be embedded without the EEGDB server,
authentication, HTTP, or TCP packages. Native, Python, and .NET bindings live
under `bindings/` and are independently consumable artifacts.
The `.edb` extension names individual SSTable files, not the writable database.
See [docs/CONCURRENCY.md](docs/CONCURRENCY.md) for write visibility, flush,
compaction, export, deletion, and read consistency guarantees.
The shared `pkg/domain` model implementation lives in this module. The server
consumes its supported public model types and storage operations from the
module root (`github.com/eegdb/eegdb-storage`); internal engine packages may
continue to use `pkg/domain` directly.
The time-window and unique-channel block grouping utilities also live here,
under `pkg/sstable/blockseg`.
The `.edb` SSTable reader and writer now live in `pkg/sstable`.
Study records that connect public metadata with physical files live in
`pkg/storage`.
WAL, MemTable, ring buffer and compaction code now live in `pkg/engine`.
SQLite infrastructure and the metadata catalog now live in `internal/sqlite`
and `pkg/meta`.
Shared logging settings, timing and metrics live in `pkg/logging`; the server
logging package forwards to them while retaining access and audit log outputs.
The database facade and its import, query, quality, cold-storage, maintenance,
ID and storage-operation audit packages live in this module. Account, user,
permission, and process-administration audit actions are owned by EEGDB.

Go embedders use the module-root `Store` API directly, without importing the
EEGDB server:

```go
ctx := context.Background()
store, err := storage.Open("./recording-db")
if err != nil {
	return err
}
defer store.Close()

study := &storage.Study{
	StudyID: "recording-1",
	Name:    "Recording 1",
	Channels: []storage.ChannelDef{{
		ChannelID: 0, Label: "C3", SampleRate: 256,
		DataType: storage.DataTypeADC_RAW_INT16,
	}},
}
if err := store.CreateStudy(ctx, study); err != nil {
	return err
}
batch, err := storage.NewSampleBatch(storage.DataTypeADC_RAW_INT16, []int16{1, 2, 3})
if err != nil {
	return err
}
if _, err := store.WriteContinuousBatch(ctx, study.StudyID, 0, 0, batch); err != nil {
	return err
}
if err := store.Flush(ctx, study.StudyID); err != nil {
	return err
}
samples, err := store.ReadInt16ByIndex(ctx, study.StudyID, 0, 0, 3)
```

The example's imports are `context` and
`storage "github.com/eegdb/eegdb-storage"`. Close the Store when the owner is
done; do not open the same directory in another process concurrently.

Build the native library and generated C header on Ubuntu:

```sh
go build -buildmode=c-shared -o libeegdb-storage.so ./bindings/native
```

The exported C ABI has `open`, `close`, `create_study_json`, `import_edf`,
`resume_edf_import`, `list_edf_import_jobs`,
`cancel_edf_import`, `export_edf`, `export_edf_start`, `export_edf_poll`,
`export_edf_status`, `cancel_edf_export`, `update_study_json`, `delete_study`,
`check_integrity`, `check_integrity_start`, `check_integrity_poll`,
`cancel_integrity_check`,
`scan_quality_json`, `query_quality_annotations_json`,
`scan_quality_start`, `scan_quality_poll`, `cancel_quality_scan`,
`query_quality_overview_json`, `quality_summaries_json`,
`quality_score_json`, `add_quality_annotation_json`,
`update_quality_annotation_json`, `delete_quality_annotation`,
`get_study_json`, `list_studies_json`, `append_events_json`,
`query_events_json`, `query_study_signal_snapshot_json`,
`query_study_signal_snapshot_start`, `query_study_signal_snapshot_poll`,
`query_study_signal_snapshot_cancel`, `write_int16`,
`read_int16`, `write_float32`,
`read_float32`, `write_int24`, `read_int24`, `write_float64`, `read_float64`,
`write_int64`, `read_int64`, and `flush` functions.
Integrity checks are read-only and return a report with per-file issues;
`quick=true` checks metadata and file presence without reading SSTable blocks.
Functions return `0` on success. `eegdb_storage_import_edf` also returns `1`
when an interrupted import was saved as a resumable job; other failures return
`-1`.
On failure it returns `-1` and sets `errOut` to an allocated UTF-8 string.
Read buffers and error strings belong to the caller and must be released with
`eegdb_storage_free`. An empty read returns a null buffer and count zero.
Single-segment read-only functions are `eegdb_edb_open`, `eegdb_edb_close`,
`eegdb_edb_channels_json`, and `eegdb_edb_read_{int16,int24,float32,float64,int64}`. Python's
`EDBFile(path)` and C#'s `EDBFile` expose channel metadata and int16 index-range
reads plus int24, float32, float64 and int64 typed index-range reads from an
existing `.edb` segment. Both wrappers support managed cleanup
(`with` in Python, `using` in C#).
JSON result strings also belong to the caller. Event query filters use Go's
field names in JSON, for example `{"CodePrefix":"stim-"}`; Python maps
snake_case keys such as `code_prefix` to those names.
Int24 values use signed int32 buffers at the C boundary and must fit
`[-8388608, 8388607]`. Int64 uses signed 64-bit buffers.
Index ranges use `[start, end)` semantics. Callers must close a handle before
reusing its directory in another process. The generated `.h` file is the
authoritative declaration for Python ctypes and C# P/Invoke bindings.

Python usage (set `PYTHONPATH=bindings/python` and `EEGDB_STORAGE_LIB` to the built
library path):

Build a Linux Python wheel from the repository root with
`./scripts/build_python_wheel.sh`; see `bindings/python/README.md` for packaging
notes.

```python
from eegdb_storage import Storage

with Storage("./recording-db") as db:
    db.create_study({
        "study_id": "recording-1", "name": "Recording 1",
        "channels": [{"channel_id": 0, "label": "C3", "sample_rate": 256, "data_type": 1}],
    })
    db.write_int16("recording-1", 0, 0, [1, 2, 3])
    db.append_events("recording-1", [{"type": "marker", "onset_us": 100,
                                      "channel_id": 65535, "code": "stim-A"}])
    db.flush("recording-1")
    print(db.read_int16("recording-1", 0, 0, 3))
    print(db.list_studies(), db.get_study("recording-1"))
    print(db.query_events("recording-1", {"code_prefix": "stim-"}))

    imported = db.import_edf("./recording.edf", {"lab": "neuro-lab"})
    if not imported["complete"]:
        imported = db.resume_edf_import(imported["resume_job_id"])
    print(imported["study"]["study_id"])
    print(db.export_edf(imported["study"]["study_id"], "./recording.edf"))
```

`import_edf` detects EDF/BDF from file contents and imports it as a new Study;
its optional attributes object populates Study attributes. It returns an object
with `study`, `resume_job_id`, and `complete` fields. Use
`resume_edf_import(resume_job_id)` to continue an incomplete import, and
`list_edf_import_jobs()` to recover outstanding job IDs after reconnecting.
`cancel_edf_import(resume_job_id)` removes the pending job and logically deletes
its partial Study; physical segment cleanup follows the database GC policy.
It also removes a temporary source file when the import job owns that file.
Job summaries omit local source paths. The C# wrapper offers the same
operations as `ImportEDFJson(path, attributesJson)`,
`ResumeEDFImportJson(resumeJobId)`, `ListEDFImportJobsJson()`, and
`CancelEDFImport(resumeJobId)`, plus `ExportEDFJson(studyId, outputPath)` and
cancellable `ExportEDFAsync(studyId, outputPath, cancellationToken, progress)`.
Import and resume return the JSON result object; export returns its output
path and record counts.

Python's `export_edf` accepts an optional `threading.Event` as `cancel_event`
and `progress_callback(status)` for status dictionaries. C# accepts
`IProgress<ExportProgress>`. Progress stages include `preparing`, `spooling`,
`writing`, `finalizing`, `completed`, `cancelled`, and `failed`; `total` is zero
when a stage has no known total. Cancellation waits for temporary-file cleanup.
Python exposes the read-only database check as `check_integrity(quick=False)`;
it accepts `cancel_event` and waits for the check job to stop when cancelled.
The C# wrapper exposes `CheckIntegrityJson(quick)` and
`CheckIntegrityAsync(quick, cancellationToken)`; closing a storage handle also
cancels and waits for its active checks.
Python exposes `scan_quality`, `query_quality_annotations`,
`query_quality_overview`, `quality_summaries`, `quality_score`,
`add_quality_annotation`, `update_quality_annotation`, and
`delete_quality_annotation`. `scan_quality` uses the conservative int16
detector, persists automatic annotations and mirrored artifact events, and
returns updated summaries. Python accepts `cancel_event` and waits for the
scan job to stop on cancellation. C# exposes cancellable `ScanQualityAsync`
alongside `ScanQualityJson`. C# also exposes
the corresponding JSON methods `ScanQualityJson`,
`QueryQualityAnnotationsJson`, `QueryQualityOverviewJson`,
`QualitySummariesJson`, `QualityScoreJson`, `AddQualityAnnotationJson`,
`UpdateQualityAnnotationJson`, and `DeleteQualityAnnotation`.
Python exposes `query_study_signal_snapshot(..., cancel_event=...)`; C# exposes
`QueryStudySignalSnapshotAsync(..., cancellationToken)` and the synchronous
`QueryStudySignalSnapshotJson` convenience method. The snapshot reads a half-open index interval
from every channel at one stable point and preserves sparse gaps in typed spans;
it pauses writes, imports, compaction, deletion, and garbage collection across
the database while running.

Run the integration test with
`PYTHONPATH=bindings/python EEGDB_STORAGE_LIB=./libeegdb-storage.so python3 -m unittest discover -s bindings/python/tests`.

C# usage: reference `bindings/dotnet/Eegdb.Storage/Eegdb.Storage.csproj` and put the
native `libeegdb-storage.so` on the library search path. The wrapper exposes
`Storage.CreateStudyJson`, `ImportEDFJson`, `ResumeEDFImportJson`,
`ListEDFImportJobsJson`, `CancelEDFImport`, `ExportEDFJson`, `GetStudyJson`, `ListStudiesJson`,
`AppendEventsJson`, `QueryEventsJson`, `ScanQualityJson`,
`QueryStudySignalSnapshotJson`, `QueryStudySignalSnapshotAsync`,
`QueryQualityAnnotationsJson`, `QueryQualityOverviewJson`,
`QualitySummariesJson`, `QualityScoreJson`, `AddQualityAnnotationJson`,
`UpdateQualityAnnotationJson`, `DeleteQualityAnnotation`, `WriteInt16`,
`ReadInt16`, `Flush`,
and `CheckIntegrityJson(quick)`; dispose the
storage handle with `using`. A roundtrip test is available at
`bindings/dotnet/SmokeTest`:

```sh
LD_LIBRARY_PATH=. dotnet run --project bindings/dotnet/SmokeTest/SmokeTest.csproj
```

The C# projects target .NET 8. On a machine with only .NET 10 installed, set
`DOTNET_ROLL_FORWARD=Major` for the test command.

The module has no dependency on `github.com/eegdb/eegdb` and resolves
`github.com/eegdb/eegdb-codec` as a normal versioned module. A local multi-repo
checkout can use an uncommitted Go workspace when developing both together.
The Python and C# wrappers support Study update/delete and int16, int24,
float32, float64 and int64 samples. Existing `.edb` compatibility is required.
EDF/BDF export reads bounded sample windows and spools merged sample data to
temporary files before writing records. It uses bounded memory but needs
temporary disk space proportional to the exported raw signals.

Both wrappers provide typed `write_*_chunks` / `Write*Chunks` methods that
consume samples incrementally and typed `read_*_chunks` / `Read*Chunks`
methods that yield arrays of at most 65,536 values by default. Pass
`chunk_size` to change that limit. Chunked writes are a sequence of ordinary
writes, so an error can occur after earlier chunks have been stored.
