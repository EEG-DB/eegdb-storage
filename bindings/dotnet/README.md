# eegdb-storage for .NET

The .NET 8 binding opens a local database through `Storage` and reads a single
immutable `.edb` file through `EDBFile`. The native shared library must match
the operating system and architecture of the .NET process.

From the storage repository root, build and run the smoke test on Linux:

```bash
./scripts/build_c_sdk.sh
LD_LIBRARY_PATH="$PWD/dist/c" dotnet run --project bindings/dotnet/SmokeTest/SmokeTest.csproj
```

Use the `Eegdb.Storage/Eegdb.Storage.csproj` project as a reference. Keep the
native library on the process library search path. The CI job exercises this
binding on Linux.
