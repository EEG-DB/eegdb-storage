# eegdb-storage for Python

Python 绑定通过打包的原生库打开本地 EEGDB 数据库目录。需要 Python 3.10 或更新版本，以及匹配操作系统和架构的 wheel。

The Python binding opens a local EEGDB storage directory through a bundled native library. Use a wheel built for your operating system and architecture with Python 3.10 or newer.

<a id="build-and-install"></a>

## 构建与安装 / Build and install

从 storage 仓库根目录构建，需要 Go 1.25、Python 和支持 CGO 的 C 编译器。Linux 使用 GCC 或 Clang，macOS 安装 Xcode Command Line Tools。脚本在 Linux 构建当前架构的 wheel，在 macOS 构建 universal2 wheel。

From the storage repository root, install Go 1.25, Python, and a C compiler with CGO support. Use GCC or Clang on Linux, and Xcode Command Line Tools on macOS. The script builds a wheel for the current Linux architecture or a universal2 wheel on macOS.

```bash
./scripts/build_python_wheel.sh
python -m pip install dist/python/eegdb_storage-*linux*.whl  # Linux
# On macOS: python -m pip install dist/python/eegdb_storage-*macosx*.whl
```

输出目录中存在多个 wheel 时，应选择匹配目标平台的文件。分发 Linux wheel 前，使用 `auditwheel` 按目标平台策略检查和修复。

Use the filename for your exact platform if the output directory contains more than one matching wheel. For Linux distribution, validate and repair the wheel against the intended platform policy with `auditwheel`.

<a id="open-a-storage-directory"></a>

## 打开存储目录 / Open a storage directory

```python
from eegdb_storage import Storage

with Storage("./recording-db") as store:
    print(store.list_studies())
```

数据库目录应由单个进程独占。用 `Storage` 打开可写数据库，用 `EDBFile` 读取单个不可变 `.edb` 文件。开发环境可通过 `EEGDB_STORAGE_LIB` 指向兼容的原生库。

Keep the directory exclusive to a single process. Open writable databases with `Storage`. Use `EDBFile` to read a single immutable `.edb` file. For development builds, point `EEGDB_STORAGE_LIB` to a compatible native library.

[科研标注、显式版本保存与恢复 / Research annotation API](../../docs/ANNOTATIONS.md)
