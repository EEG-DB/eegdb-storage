# eegdb-storage for Python

Embedded access to a local EEGDB storage directory. A Linux wheel bundles the
native storage library, so an installed wheel does not require an EEGDB server,
Go toolchain, authentication, HTTP, or TCP.

```python
from eegdb_storage import Store

with Store("./recording-db") as store:
    print(store.list_studies())
```

Development builds may override the bundled native library with the
`EEGDB_STORAGE_LIB` environment variable.

Build a wheel from the repository root on Ubuntu with Go, CGO, and Python
installed:

```sh
./scripts/build_python_wheel.sh
```

The wheel is written to `dist/python/`. The native library is built into the
package temporarily and removed after wheel creation. Linux wheels should be
tagged with `auditwheel` before publishing; this script does not publish or
retag artifacts.
