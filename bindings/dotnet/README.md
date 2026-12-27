# eegdb-storage for .NET

[English](README.en.md)

先运行 Linux 冒烟测试，确认原生库可以加载，再按数据来源选择数据库句柄或单段读取器。

通过 .NET 8 绑定中的 `Storage` 打开本地数据库，或通过 `EDBFile` 读取单个不可变 `.edb` 文件。原生共享库的操作系统和架构应与 .NET 进程一致。

从 storage 仓库根目录，在 Linux 构建并运行冒烟测试。

```bash
./scripts/build_c_sdk.sh
LD_LIBRARY_PATH="$PWD/dist/c" dotnet run --project bindings/dotnet/SmokeTest/SmokeTest.csproj
```

引用 `Eegdb.Storage/Eegdb.Storage.csproj` 项目，并将原生库放入进程的动态库搜索路径。CI 在 Linux 验证此绑定。

[科研标注、显式版本保存与恢复](../../docs/zh-CN/research/annotations.md)

[`ResearchJson`、`ReadWindows` 和错误码](../../docs/zh-CN/reference/research-json.md)

`ResearchJson` 支持 `ingest_state` 操作。省略 `state` 时读取状态，传入 `importing`、`ready` 或 `failed` 时更新状态。`detail` 最多 512 字节。

## 生命周期

一个数据库目录由一个进程独占。按通道索引读取半开区间，INT24 使用有符号 32 位容器。通过 `Storage.AnnotationsJson` 管理工作标签和版本。使用完毕后释放数据库和文件句柄。

[Storage 文档](../../docs/zh-CN/README.md)
