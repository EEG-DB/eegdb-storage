# eegdb-storage for Python

The Python binding opens a local EEGDB storage directory through a bundled
native library. Use a wheel built for your operating system and architecture
with Python 3.10 or newer.

## Build and install

From the storage repository root, install Go 1.25, Python, and a C compiler
with CGO support. Use GCC or Clang on Linux, and Xcode Command Line Tools on
macOS. The script builds a wheel for the current Linux architecture or a
universal2 wheel on macOS.

```bash
./scripts/build_python_wheel.sh
python -m pip install dist/python/eegdb_storage-*linux*.whl  # Linux
# On macOS: python -m pip install dist/python/eegdb_storage-*macosx*.whl
```

Use the filename for your exact platform if the output directory contains
more than one matching wheel. For Linux distribution, validate and repair
the wheel against the intended platform policy with `auditwheel`.

## Open a storage directory

```python
from eegdb_storage import Storage

with Storage("./recording-db") as store:
    print(store.list_studies())
```

Keep the directory exclusive to a single process. Open writable databases
with `Storage`. Use `EDBFile` to read a single immutable `.edb` file. For
development builds, point `EEGDB_STORAGE_LIB` to a compatible native library.
