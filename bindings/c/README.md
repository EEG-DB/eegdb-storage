# C SDK

The C SDK is a small C library over the native storage ABI. It provides an
opaque client handle, typed sample buffers, JSON-based metadata and event
operations, and one allocator-release function for returned strings, errors,
and read buffers.

Build from the repository root with Go 1.25, CGO, and a C compiler. The script supports Linux and macOS:

```sh
./scripts/build_c_sdk.sh
```

The build writes these files to `dist/c/`:

- `eegdb_storage.h`: C SDK declarations.
- `libeegdb-storage-c` and `libeegdb-storage`: wrapper and native library, with `.so` on Linux or `.dylib` on macOS.
- `libeegdb-storage.h`: generated low-level ABI header.
- `LICENSE` and third-party license texts for WavPack and EDFlib.

Build and run the example on Linux:

```sh
cc -std=c11 -Wall -Wextra -Werror \
  -Idist/c bindings/c/example.c \
  -Ldist/c -Wl,-rpath,'$ORIGIN' \
  -leegdb-storage-c -o dist/c/example
dist/c/example ./recording-db
```

Calls return `EEGDB_STORAGE_OK` (`0`) on success and
`EEGDB_STORAGE_ERROR` (`-1`) on failure. EDF import can also return
`EEGDB_STORAGE_IMPORT_INCOMPLETE` (`1`) with a partial result containing a
resume job ID; continue it with `eegdb_storage_client_resume_edf_import`, or
cancel it explicitly. Pass a `char **error` to receive an allocated error
message. Release every non-null error, JSON result, or read buffer with
`eegdb_storage_client_free`. Read ranges use `[start, end)` semantics; int24
values are passed as signed `int32_t` values and must fit `[-8388608, 8388607]`.

The wrapper covers study create/update/delete and lookup, EDF import/resume/
cancel and export jobs, event access, typed sample reads and writes, stable
multi-channel snapshots, quality analysis, integrity-check jobs, and
read-only `.edb` readers. The generated `libeegdb-storage.h` remains available
for callers that need the lower-level ABI directly.

Poll functions return `0` while a job is still running (`done` is zero and the
result is null), `0` when a result is ready (`done` is nonzero), or `-1` when
the job failed. Cancellation is requested asynchronously; poll until it
finishes before releasing related application state. Do not close or free a
client or EDB reader concurrently with calls using that handle.

An optional CMake project can install the wrapper, native library, headers,
and `pkg-config` metadata after the native artifacts are built:

```sh
./scripts/build_c_sdk.sh
cmake -S bindings/c -B build/c \
  -DEEGDB_STORAGE_NATIVE_DIR="$PWD/dist/c" \
  -DCMAKE_INSTALL_PREFIX="$PWD/stage"
cmake --build build/c
cmake --install build/c
PKG_CONFIG_PATH="$PWD/stage/lib/pkgconfig" pkg-config --cflags --libs eegdb-storage-c
```

Installed CMake consumers can use the exported target:

```cmake
find_package(eegdb-storage-c CONFIG REQUIRED)
target_link_libraries(my_app PRIVATE eegdb::storage-c)
```

Run the C SDK smoke and integration checks with `./scripts/test_c_sdk.sh`.
It generates a synthetic fixture unless `EEGDB_REAL_EDF` points to an existing
recording. The checks cover invalid-handle errors, concurrent calls on a live client, empty
half-open reads, typed write/read roundtrips, repeated close, direct `.edb`
reads, CMake installation, and `pkg-config` consumption.

Keep both shared libraries beside each other at runtime. On macOS, use
`-Wl,-rpath,@loader_path` in place of the Linux example’s `$ORIGIN` flag.
