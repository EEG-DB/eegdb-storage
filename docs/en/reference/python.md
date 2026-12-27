# Python API reference

[Documentation](../../../README.en.md#documentation) · [Reference](README.md) · [简体中文](../../zh-CN/reference/python.md)

[Install](../get-started/installation.md) · [All method signatures](../../generated/python-api.md) · [Source](../../../bindings/python/eegdb_storage/__init__.py) · [Status codes](error-codes.md)

## Storage

`Storage(path, library_path=None, *, catalog=None, options=None)` opens or creates a database. Supply a native library in `library_path`, a shared registry directory in `catalog` and a [settings dictionary](config-options.md) in `options`. Use a context manager or call `close()`. Use `EDBFile` to inspect one read-only segment.

| Task | Methods | Contract |
| --- | --- | --- |
| Discover | `list_studies()`, `get_study(study_id)` | ID list and one study dictionary |
| Add a recording | `create_study(study)` | Set `study_id` and `channels` as in [First recording](../get-started/python.md) |
| Ingest | `set_ingest_state`, `ingest_state`, `flush` | [States and retries](../write-data/README.md). Flush one Study by ID |
| Events | `append_events`, `query_events` | Pass a list for writes or a filter such as `{"code_prefix": "stim"}` for reads |
| Quality | `add_quality_annotation`, `query_quality_overview` | Flag channel index ranges without altering samples |
| Labels | `create_annotation_set`, `save_annotation_revision` | [Working labels and revisions](../research/annotations.md) in relative microseconds |
| Research and backups | `research(op, **fields)` | [Operation names and fields](research-json.md), [restore example](../manage/backup-restore.md) |

## write_channels / write_array / read_array

`write_channels(study_id, channels)` synchronously writes 1–65536 distinct channels as `(channel_id, data_type, start_index, ndarray)` tuples and returns `None` on success. `write_array(name, study_id, channel_id, start_index, values)` writes one channel. Use nonempty, one-dimensional arrays of the exact native dtype. Float samples must be finite.

| data_type | name | NumPy | Go |
| --- | --- | --- | --- |
| 1 | `int16` | `np.int16` | `[]int16` |
| 2 | `int24` | `np.int32` | `[]int32` |
| 3 | `float32` | `np.float32` | `[]float32` |
| 4 | `float64` | `np.float64` | `[]float64` |
| 5 | `int64` | `np.int64` | `[]int64` |

INT24 ranges from −8388608 to 8388607. `read_array(name, study_id, channel_id, start_index, end_index)` returns a NumPy copy. Typed readers like `read_int16` return lists. Both skip missing samples. The dictionary from `signal_coverage(study_id)` uses string channel IDs as keys.

## read_windows

`read_windows(windows, snapshot_id="", *, limit=0, timeout_ms=0, packed=False)`

- `windows` takes 1–256 dictionaries. Provide `study_id`, distinct equal-rate `channels`, one pair of time or index bounds and optional `physical`. See [inputs and results](../query-data/README.md).
- Leave `snapshot_id` empty for live data. `limit` bounds requested sample work. `timeout_ms` sets a cooperative timeout up to 86400000. Zero leaves that limit unset.
- Each result includes `idx_start`, `idx_end`, `sample_rate` and `channels`. Each channel reports actual `sample_count` and `spans` for placement. With `packed=True`, `samples_le` holds little-endian bytes in place of the `samples` list. INT24 occupies four bytes and `physical` uses float64.

Local validation can raise `TypeError` or `ValueError`. When catching `StorageError`, keep both `code` and the message to distinguish invalid input, resource limits and data conflicts.
