# eegdb-storage

Embedded storage component for EEGDB. This module currently provides a small
Go API over the existing storage core. It opens a local database directory,
which contains the metadata catalog, WAL, and immutable `.edb` data files.
The `.edb` extension names individual SSTable files, not the writable database.

This is the first stage of extracting the storage core from `eegdb`. The
current dependency on `github.com/eegdb/eegdb` is temporary. C ABI, Python,
and C# bindings are not yet implemented.

Next migration stages: move domain and SSTable format, WAL/MemTable, metadata
and database orchestration into this module; remove authentication and audit
dependencies from those packages; switch the server to this module; then add
the C ABI and language bindings. Existing `.edb` compatibility is required.
