# eegdb-storage for .NET

[简体中文](README.md)

The .NET 8 binding opens a local database through `Storage` and reads a single immutable `.edb` file through `EDBFile`. The native shared library must match the operating system and architecture of the .NET process.

From the storage repository root, build and run the smoke test on Linux:

```bash
./scripts/build_c_sdk.sh
LD_LIBRARY_PATH="$PWD/dist/c" dotnet run --project bindings/dotnet/SmokeTest/SmokeTest.csproj
```

Use the `Eegdb.Storage/Eegdb.Storage.csproj` project as a reference. Keep the native library on the process library search path. The CI job exercises this binding on Linux.

[Research annotation API](../../docs/en/research/annotations.md)

[Research, packed windows and status codes](../../docs/en/reference/research-json.md)

## Lifetime

Keep one owner process per database directory. Read half-open channel index ranges and use signed 32-bit containers for INT24. Manage labels and revisions with `Storage.AnnotationsJson`. Dispose of database and file handles after the last operation.

[Guides](../../README.en.md#documentation)
