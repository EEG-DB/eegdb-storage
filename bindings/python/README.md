# eegdb-storage for Python

[单库参数和持久化](../../docs/configuration.md)

第一次使用先打开临时库，再运行[完整的合成数据示例](../../docs/RESEARCH.md)。下面的 NumPy 片段适合已有记录的应用。

Python 绑定通过打包的原生库打开本地 EEGDB 数据库目录。需要 Python 3.10 或更新版本，以及匹配操作系统和架构的 wheel。

The Python binding opens a local EEGDB storage directory through a bundled native library. Use a wheel built for your operating system and architecture with Python 3.10 or newer.

通过 [科研接口](../../docs/RESEARCH.md) 冻结和读取快照。`read_windows(windows, snapshot_id, packed=True)` 在每个通道返回小端字节串 `samples_le`，按 `spans` 还原有效位置。省略 `packed` 时，`samples` 为 Python 列表。

`set_ingest_state(study_id, state, detail="")` 用于记录导入生命周期。状态只能是 `importing`、`ready` 或 `failed`。只有 `ready` Study 可以冻结。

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

## NumPy 数组 / NumPy arrays

安装 NumPy 后，`write_array` 接受非空一维数组，类型须与下表完全匹配。`read_array` 在释放原生内存前复制一次。示例要求已有 Study `s1` 且通道 0 为 INT16，会写入前三点。

Install NumPy and pass a nonempty one-dimensional array with the exact dtype. Reads copy once before releasing native memory. The example writes the first three samples of an existing INT16 channel 0 in study `s1`.

```python
import numpy as np
from eegdb_storage import Storage

with Storage("./recording-db") as store:
    data = np.array([1, 2, 3], dtype=np.int16)
    store.write_array("int16", "s1", 0, 0, data)
    np.testing.assert_array_equal(store.read_array("int16", "s1", 0, 0, 3), data)
```

| 类型名 / Name | NumPy dtype |
| --- | --- |
| `int16` | `int16` |
| `int24` | `int32` |
| `float32` | `float32` |
| `float64` | `float64` |
| `int64` | `int64` |

稀疏通道请结合覆盖区间定位样本。使用 Studio 连接远程数据库。

For sparse channels, consult coverage to place samples. Use Studio for remote database connections.

[Storage 文档 / Guides](../../docs/README.md)
