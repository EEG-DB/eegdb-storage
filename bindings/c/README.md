# C SDK

The C SDK is a small C library over the native storage ABI. It provides an
opaque client handle, typed sample buffers, JSON-based metadata and event
operations, and one allocator-release function for returned strings, errors,
and read buffers.

Build on Linux with Go, GCC, and CGO enabled:

```sh
./scripts/build_c_sdk.sh
```

The build writes these files to `dist/c/`:

- `eegdb_storage.h`: C SDK declarations.
- `libeegdb-storage-c.so`: C convenience wrapper.
- `libeegdb-storage.so` and `libeegdb-storage.h`: native library and generated
  low-level ABI header.

Build and run the example:

```sh
cc -std=c11 -Wall -Wextra -Werror \
  -Idist/c bindings/c/example.c \
  -Ldist/c -Wl,-rpath,'$ORIGIN' \
  -leegdb-storage-c -o dist/c/example
dist/c/example ./recording-db
```

The SDK returns `0` on success and `-1` on failure. Pass a `char **error` to
receive an allocated error message. Release every non-null error, JSON result,
or read buffer with `eegdb_storage_client_free`. Read ranges use `[start, end)`
semantics; int24 values are passed as signed `int32_t` values and must fit
`[-8388608, 8388607]`.

The wrapper covers common embedded operations: study create/update/delete and
lookup, EDF import/export, event access, typed sample reads and writes, flush,
and integrity checks. The generated `libeegdb-storage.h` exposes the full
native C ABI, including asynchronous jobs, quality analysis, and single-segment
`.edb` reads.

Keep both shared libraries beside each other at runtime. The current packaging
script targets Ubuntu/Linux; it does not create Windows or macOS artifacts.
