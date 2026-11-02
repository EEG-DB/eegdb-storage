# eegdb-storage

Embedded storage component for EEGDB. This module currently provides a small
Go API over the existing storage core. It opens a local database directory,
which contains the metadata catalog, WAL, and immutable `.edb` data files.
The `.edb` extension names individual SSTable files, not the writable database.

Build the native library and generated C header on Ubuntu:

```sh
go build -buildmode=c-shared -o libeegdb-storage.so ./cmd/eegdb-storage
```

The exported C ABI has `open`, `close`, `create_study_json`, `write_int16`,
`read_int16`, and `flush` functions. Every function returns `0` on success.
On failure it returns `-1` and sets `errOut` to an allocated UTF-8 string.
Read buffers and error strings belong to the caller and must be released with
`eegdb_storage_free`. An empty read returns a null buffer and count zero.
Index ranges use `[start, end)` semantics. Callers must close a handle before
reusing its directory in another process. The generated `.h` file is the
authoritative declaration for Python ctypes and C# P/Invoke bindings.

This is an intermediate extraction stage. The module currently depends on
`github.com/eegdb/eegdb` and uses the adjacent source trees through local
`replace` directives. Copying this module alone into another checkout will
not build yet. Python and C# convenience packages are not yet implemented.

Next migration stages: move domain and SSTable format, WAL/MemTable, metadata
and database orchestration into this module; remove authentication and audit
dependencies from those packages; switch the server to this module; then add
the language bindings. Existing `.edb` compatibility is required.
