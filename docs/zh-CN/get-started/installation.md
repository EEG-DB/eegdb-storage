# 安装 EEGDB Storage

[文档目录](../../../README.md#文档目录) · [快速入门](README.md) · [English](../../en/get-started/installation.md)

| 应用 | 需要准备 | 验证入口 |
| --- | --- | --- |
| Python | Python 3.10+ 和匹配平台的 wheel | [首条记录](python.md) |
| Go | Go 1.25、CGO、C 编译器 | [完整程序](go.md) |
| C | C11 编译器、头文件和两层动态库 | [编译并运行 example.c](../../../bindings/c/README.md) |
| C# | .NET 8、同架构原生库 | [运行 Linux 冒烟测试](../../../bindings/dotnet/README.md) |

## Python

已有 wheel 时，在虚拟环境中运行 `python -m pip install /path/to/package.whl`，替换为实际文件。wheel 包含原生库。需要从源码构建时，在本仓库根目录执行下面的命令。构建需要 Go 1.25、CGO 和 Linux GCC 或 macOS Xcode 命令行工具。

```bash
python3 -m venv .venv
source .venv/bin/activate
out=$(mktemp -d)
./scripts/build_python_wheel.sh "$out"
python -m pip install "$out"/*.whl
python -c 'from eegdb_storage import Storage; print(Storage.__name__)'
```

输出 `Storage` 表示 Python 找到了包。[首条记录](python.md) 还会实际加载原生库。若曾在开发环境设置 `EEGDB_STORAGE_LIB`，它会覆盖包内路径。只有数组写入等示例需要额外运行 `python -m pip install numpy`。

## Go、C 和 .NET

从空的父目录获取源码。Go 示例在此目录建立工作区。C 和 .NET 用户进入 `eegdb-storage` 后按上表构建，保留头文件、封装和原生库的配套版本。

```bash
git clone https://github.com/EEG-DB/eegdb-codec.git
git clone https://github.com/EEG-DB/eegdb-storage.git
```

[Go 快速入门](go.md) · [加载失败怎么办](../manage/troubleshooting.md)
