# C SDK

C SDK 对原生存储 ABI 提供轻量封装，包含不透明客户端句柄、带类型的采样缓冲区、使用 JSON 的元数据和事件操作，以及用于释放返回字符串、错误和读取缓冲区的统一函数。

The C SDK is a small C library over the native storage ABI. It provides an opaque client handle, typed sample buffers, JSON-based metadata and event operations, and one allocator-release function for returned strings, errors, and read buffers.

在仓库根目录构建，需要 Go 1.25、CGO 和 C 编译器。脚本支持 Linux 与 macOS。

Build from the repository root with Go 1.25, CGO, and a C compiler. The script supports Linux and macOS:

```sh
./scripts/build_c_sdk.sh
```

构建产物写入 `dist/c/`。

The build writes these files to `dist/c/`:

- `eegdb_storage.h`: C SDK declarations.
- `libeegdb-storage-c`和`libeegdb-storage`:包装和原生库,有`.so`在Linux上或`.dylib`在macOS上.<br>`libeegdb-storage-c` and `libeegdb-storage`: wrapper and native library, with `.so` on Linux or `.dylib` on macOS.
- `libeegdb-storage.h`:生成了低层 ABI 头文件.<br>`libeegdb-storage.h`: generated low-level ABI header.
- 项目许可、商业授权说明、版权声明以及 WavPack 和 EDFlib 的第三方许可文本。<br>Project license, commercial licensing information, notices, and third-party licenses for WavPack and EDFlib.

在 Linux 上构建并运行示例 :

Build and run the example on Linux:

```sh
cc -std=c11 -Wall -Wextra -Werror \
  -Idist/c bindings/c/example.c \
  -Ldist/c -Wl,-rpath,'$ORIGIN' \
  -leegdb-storage-c -o dist/c/example
dist/c/example ./recording-db
```

调用成功返回 `EEGDB_STORAGE_OK`（`0`），失败返回 `EEGDB_STORAGE_ERROR`（`-1`）。EDF 导入还可能返回 `EEGDB_STORAGE_IMPORT_INCOMPLETE`（`1`），部分结果包含可恢复任务 ID，可用 `eegdb_storage_client_resume_edf_import` 继续或显式取消。通过 `char **error` 接收分配的错误消息。每个非空错误、JSON 结果和读取缓冲区都用 `eegdb_storage_client_free` 释放。读取区间为 `[start, end)`，INT24 使用有符号 `int32_t` 传递，数值须在 `[-8388608, 8388607]` 内。

Calls return `EEGDB_STORAGE_OK` (`0`) on success and `EEGDB_STORAGE_ERROR` (`-1`) on failure. EDF import can also return `EEGDB_STORAGE_IMPORT_INCOMPLETE` (`1`) with a partial result containing a resume job ID; continue it with `eegdb_storage_client_resume_edf_import`, or cancel it explicitly. Pass a `char **error` to receive an allocated error message. Release every non-null error, JSON result, or read buffer with `eegdb_storage_client_free`. Read ranges use `[start, end)` semantics; int24 values are passed as signed `int32_t` values and must fit `[-8388608, 8388607]`.

封装覆盖 Study 的创建、更新、删除和查找，EDF 导入、恢复、取消及导出任务，事件访问，带类型的采样读写，一致多通道快照，质量分析，完整性检查及只读 `.edb` 读取器。需要低层 ABI 的调用方仍可使用生成的 `libeegdb-storage.h`。

The wrapper covers study create/update/delete and lookup, EDF import/resume/ cancel and export jobs, event access, typed sample reads and writes, stable multi-channel snapshots, quality analysis, integrity-check jobs, and read-only `.edb` readers. The generated `libeegdb-storage.h` remains available for callers that need the lower-level ABI directly.

轮询函数在任务仍运行时返回 `0`，此时 `done` 为零且结果为空；结果就绪时返回 `0` 且 `done` 非零；任务失败时返回 `-1`。取消为异步请求，释放相关应用状态前应轮询至任务结束。关闭或释放客户端、EDB 读取器时，应确保没有其他调用正在使用相同句柄。

Poll functions return `0` while a job is still running (`done` is zero and the result is null), `0` when a result is ready (`done` is nonzero), or `-1` when the job failed. Cancellation is requested asynchronously; poll until it finishes before releasing related application state. Do not close or free a client or EDB reader concurrently with calls using that handle.

原生构建产物生成后，可用附带的 CMake 项目安装封装库、原生库、头文件和 `pkg-config` 元数据。

An optional CMake project can install the wrapper, native library, headers, and `pkg-config` metadata after the native artifacts are built:

```sh
./scripts/build_c_sdk.sh
cmake -S bindings/c -B build/c \
  -DEEGDB_STORAGE_NATIVE_DIR="$PWD/dist/c" \
  -DCMAKE_INSTALL_PREFIX="$PWD/stage"
cmake --build build/c
cmake --install build/c
PKG_CONFIG_PATH="$PWD/stage/lib/pkgconfig" pkg-config --cflags --libs eegdb-storage-c
```

使用已安装 SDK 的 CMake 项目可引用以下导出目标。

Installed CMake consumers can use the exported target:

```cmake
find_package(eegdb-storage-c CONFIG REQUIRED)
target_link_libraries(my_app PRIVATE eegdb::storage-c)
```

用 `./scripts/test_c_sdk.sh` 运行 C SDK 冒烟及集成检查。未设置 `EEGDB_REAL_EDF` 时，脚本生成合成测试数据；设置后使用指定录音。检查覆盖无效句柄、同一存活客户端的并发调用、空半开区间、带类型的读写往返、重复关闭、直接读取 `.edb`、CMake 安装和 `pkg-config` 消费端。

Run the C SDK smoke and integration checks with `./scripts/test_c_sdk.sh`. It generates a synthetic fixture unless `EEGDB_REAL_EDF` points to an existing recording. The checks cover invalid-handle errors, concurrent calls on a live client, empty half-open reads, typed write/read roundtrips, repeated close, direct `.edb` reads, CMake installation, and `pkg-config` consumption.

运行时将两个共享库放在同一目录。macOS 使用 `-Wl,-rpath,@loader_path`，对应 Linux 示例中的 `$ORIGIN` 选项。

Keep both shared libraries beside each other at runtime. On macOS, use `-Wl,-rpath,@loader_path` in place of the Linux example’s `$ORIGIN` flag.
