# Install EEGDB Storage

[Documentation](../../../README.en.md#documentation) · [Get started](README.md) · [简体中文](../../zh-CN/get-started/installation.md)

| Application | Requirements | Verify |
| --- | --- | --- |
| Python | Python 3.10+ and a matching wheel | [First recording](python.md) |
| Go | Go 1.25, CGO and a C compiler | [Full program](go.md) |
| C | C11 compiler, headers and both shared libraries | [Build and run example.c](../../../bindings/c/README.en.md) |
| C# | .NET 8 and a matching native library | [Run the Linux smoke test](../../../bindings/dotnet/README.en.md) |

## Python

If you already have a wheel, run `python -m pip install /path/to/package.whl` in a virtual environment with the actual filename. The wheel bundles the native library. To build from source, run the following at the repository root with Go 1.25, CGO and GCC on Linux or Xcode Command Line Tools on macOS.

```bash
python3 -m venv .venv
source .venv/bin/activate
out=$(mktemp -d)
./scripts/build_python_wheel.sh "$out"
python -m pip install "$out"/*.whl
python -c 'from eegdb_storage import Storage; print(Storage.__name__)'
```

The output `Storage` verifies the Python import. [First recording](python.md) also loads the native library. A development override in `EEGDB_STORAGE_LIB` takes precedence over the bundled library. Install NumPy with `python -m pip install numpy` for the array examples.

## Go, C and .NET

Start in an empty parent directory. The Go walkthrough sets up a workspace here. For C and .NET, enter `eegdb-storage` and follow the linked builds. Keep headers, wrappers and the native library from the same revision.

```bash
git clone https://github.com/EEG-DB/eegdb-codec.git
git clone https://github.com/EEG-DB/eegdb-storage.git
```

[Go walkthrough](go.md) · [Troubleshoot loading](../manage/troubleshooting.md)
