# Project boundary

`eegdb-storage` is an embeddable storage project. It owns local EEG data,
metadata, WAL recovery, immutable EDB segments, compaction, import/export,
quality analysis, maintenance, backup, and cold-storage integration.

The project does not own network listeners, HTTP or TCP protocols, server
configuration, access tokens, user authentication, or database authorization.
Those capabilities belong to the `eegdb` server, which consumes this module.

The supported dependency direction is:

```text
Python / .NET / EEGDB server
            |
            v
      eegdb-storage
            |
            v
       eegdb-codec
```

Language bindings are located under `bindings/`:

- `bindings/native` exports the stable C ABI.
- `bindings/c` provides an opaque-handle C SDK over that ABI.
- `bindings/python` provides the `eegdb_storage` package and loads a native
  library bundled in a wheel when present.
- `bindings/dotnet` provides the `Eegdb.Storage` managed wrapper.

Code in this module must not import `github.com/eegdb/eegdb`. Server-specific
records and persistence must remain in the server repository.
