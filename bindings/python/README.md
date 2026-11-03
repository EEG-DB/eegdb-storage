# eegdb-storage for Python

Embedded access to a local EEGDB storage directory. The distribution wheel is
designed to include the native storage library, so using it does not require an
EEGDB server, Go toolchain, authentication, HTTP, or TCP.

```python
from eegdb_storage import Store

with Store("./recording-db") as store:
    print(store.list_studies())
```

Development builds may override the bundled native library with the
`EEGDB_STORAGE_LIB` environment variable.
