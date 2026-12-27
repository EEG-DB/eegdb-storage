# eegdb-storage for Python

[简体中文](README.md)

[Python API](../../docs/en/reference/python.md)

[Configuration](../../docs/en/reference/config-options.md)

Start with the [first recording](../../docs/en/get-started/python.md). The Python binding opens a local EEGDB storage directory through a bundled native library. Use a wheel built for your operating system and architecture with Python 3.10 or newer.

<a id="build-and-install"></a>

## Build and install

From the storage repository root, install Go 1.25, Python, and a C compiler with CGO support. Use GCC or Clang on Linux, and Xcode Command Line Tools on macOS. The script builds a wheel for the current Linux architecture or a universal2 wheel on macOS.

```bash
./scripts/build_python_wheel.sh
python -m pip install dist/python/eegdb_storage-*linux*.whl  # Linux
# On macOS: python -m pip install dist/python/eegdb_storage-*macosx*.whl
```

Use the filename for your exact platform if the output directory contains more than one matching wheel. For Linux distribution, validate and repair the wheel against the intended platform policy with `auditwheel`.

<a id="open-a-storage-directory"></a>

## Open a storage directory

```python
from eegdb_storage import Storage

with Storage("./recording-db") as store:
    print(store.list_studies())
```

Keep the directory exclusive to a single process. Open writable databases with `Storage`. Use `EDBFile` to read a single immutable `.edb` file. For development builds, point `EEGDB_STORAGE_LIB` to a compatible native library.

[Research annotation API](../../docs/en/research/annotations.md)

## NumPy arrays

Install NumPy and pass a nonempty one-dimensional array with the exact dtype. Reads copy once before releasing native memory. The example writes the first three samples of an existing INT16 channel 0 in study `s1`.

```python
import numpy as np
from eegdb_storage import Storage

with Storage("./recording-db") as store:
    data = np.array([1, 2, 3], dtype=np.int16)
    store.write_array("int16", "s1", 0, 0, data)
    np.testing.assert_array_equal(store.read_array("int16", "s1", 0, 0, 3), data)
```

| Name | NumPy dtype |
| --- | --- |
| `int16` | `int16` |
| `int24` | `int32` |
| `float32` | `float32` |
| `float64` | `float64` |
| `int64` | `int64` |

For sparse channels, consult coverage to place samples. Use Studio for remote database connections.

[Guides](../../README.en.md#documentation)
