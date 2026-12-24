# C SDK / 本地存储接口

从 `example.c` 开始验证链接和读写，集成时重点检查返回码、缓冲区释放与句柄关闭。

[eegdb_storage.h](eegdb_storage.h) 提供不透明客户端句柄、类型化采样缓冲区、JSON 元数据、事件、标注、信号快照、完整性检查和 EDB 读取。使用 Go 1.25、CGO 和 C 编译器，从仓库根目录运行。构建脚本支持 Linux 和 macOS，以下链接示例适用于 Linux。

科研 JSON 接口还支持 `{"op":"ingest_state","study_id":"..."}` 查询导入状态，以及传入 `state` 和 `detail` 更新状态。冻结前 Storage 会检查状态为 `ready`。

`dist/c` 包含封装库 `libeegdb-storage-c`、原生库 `libeegdb-storage`、头文件和许可文本。`bash scripts/test_c_sdk.sh` 验证接口、运行示例和安装结果，完整测试还需要 Python 3、CMake 3.16 及以上和 pkg-config。CMake 安装命令及目标见下方。

成功返回 `EEGDB_STORAGE_OK` (0)，失败返回[分类错误码](../../docs/RESEARCH.md#binding-contract)（−1 到 −9）。对每个非空错误、JSON 结果和读取缓冲区调用 `eegdb_storage_client_free`。区间为 `[start,end)`，INT24 通过有符号 int32 传递。完成操作后关闭句柄，避免并发释放。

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

## English

Build from the repository root with Go 1.25, CGO and a C compiler on Linux or macOS. The example links on Linux. The wrapper and native library, headers and notices are in `dist/c`. Run `bash scripts/test_c_sdk.sh` for API, runtime and installation checks with Python 3, CMake 3.16 or later and pkg-config installed. The optional CMake installation supplies a target and pkg-config metadata.

Use opaque handles, typed sample buffers and JSON for metadata, events and [annotations](../../docs/ANNOTATIONS.md). The API includes snapshots, integrity checks and single-file readers. Check for zero on success or a [negative error code](../../docs/RESEARCH.md#binding-contract) on failure. Release every allocated error, JSON result and read buffer with `eegdb_storage_client_free`. Ranges are half-open and INT24 uses signed int32. Finish all calls before closing a handle.

[Storage 文档 / Guides](../../docs/README.md)
