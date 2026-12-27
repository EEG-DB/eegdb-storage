# C SDK

[简体中文](README.md)

Build from the repository root with Go 1.25, CGO and a C compiler on Linux or macOS. The example links on Linux. The wrapper and native library, headers and notices are in `dist/c`. Run `bash scripts/test_c_sdk.sh` for API, runtime and installation checks with Python 3, CMake 3.16 or later and pkg-config installed. The optional CMake installation supplies a target and pkg-config metadata.

Use opaque handles, typed sample buffers and JSON for metadata, events and [annotations](../../docs/en/research/annotations.md). The API includes snapshots, integrity checks and single-file readers. Check for zero on success or a [negative error code](../../docs/en/reference/error-codes.md) on failure. Release every allocated error, JSON result and read buffer with `eegdb_storage_client_free`. Ranges are half-open and INT24 uses signed int32. Finish all calls before closing a handle.

```sh
./scripts/build_c_sdk.sh
```

```sh
cc -std=c11 -Wall -Wextra -Werror \
  -Idist/c bindings/c/example.c \
  -Ldist/c -Wl,-rpath,'$ORIGIN' \
  -leegdb-storage-c -o dist/c/example
dist/c/example ./recording-db
```

```sh
./scripts/build_c_sdk.sh
cmake -S bindings/c -B build/c \
  -DEEGDB_STORAGE_NATIVE_DIR="$PWD/dist/c" \
  -DCMAKE_INSTALL_PREFIX="$PWD/stage"
cmake --build build/c
cmake --install build/c
PKG_CONFIG_PATH="$PWD/stage/lib/pkgconfig" pkg-config --cflags --libs eegdb-storage-c
```

```cmake
find_package(eegdb-storage-c CONFIG REQUIRED)
target_link_libraries(my_app PRIVATE eegdb::storage-c)
```

[Guides](../../README.en.md#documentation)
