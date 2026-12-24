# eegdb-storage for .NET

先运行 Linux 冒烟测试，确认原生库可以加载，再按数据来源选择数据库句柄或单段读取器。

通过 .NET 8 绑定中的 `Storage` 打开本地数据库，或通过 `EDBFile` 读取单个不可变 `.edb` 文件。原生共享库的操作系统和架构应与 .NET 进程一致。

The .NET 8 binding opens a local database through `Storage` and reads a single immutable `.edb` file through `EDBFile`. The native shared library must match the operating system and architecture of the .NET process.

从 storage 仓库根目录，在 Linux 构建并运行冒烟测试。

From the storage repository root, build and run the smoke test on Linux:

```bash
./scripts/build_c_sdk.sh
LD_LIBRARY_PATH="$PWD/dist/c" dotnet run --project bindings/dotnet/SmokeTest/SmokeTest.csproj
```

引用 `Eegdb.Storage/Eegdb.Storage.csproj` 项目，并将原生库放入进程的动态库搜索路径。CI 在 Linux 验证此绑定。

Use the `Eegdb.Storage/Eegdb.Storage.csproj` project as a reference. Keep the native library on the process library search path. The CI job exercises this binding on Linux.

[科研标注、显式版本保存与恢复 / Research annotation API](../../docs/ANNOTATIONS.md)

[`ResearchJson`、`ReadWindows` 和错误码 / Research, packed windows and status codes](../../docs/RESEARCH.md#binding-contract)

`ResearchJson` 支持 `ingest_state` 操作。省略 `state` 时读取状态，传入 `importing`、`ready` 或 `failed` 时更新状态。`detail` 最多 512 字节。

## 生命周期 / Lifetime

一个数据库目录由一个进程独占。按通道索引读取半开区间，INT24 使用有符号 32 位容器。通过 `Storage.AnnotationsJson` 管理工作标签和版本。使用完毕后释放数据库和文件句柄。

Keep one owner process per database directory. Read half-open channel index ranges and use signed 32-bit containers for INT24. Manage labels and revisions with `Storage.AnnotationsJson`. Dispose of database and file handles after the last operation.

[Storage 文档 / Guides](../../docs/README.md)
