# Python API

[中文说明](../zh-CN/reference/python.md) · [English](../en/reference/python.md)

## Storage

- `Storage(path, library_path=None, *, catalog=None, options=None)`
- `add_annotation(study_id, set_id, annotation)`
- `add_quality_annotation(annotation)`
- `annotation_history(study_id, set_id='')`
- `append_events(study_id, events)`
- `batch_add_annotations(study_id, set_id, labels)`
- `check_integrity(quick=False, cancel_event=None, poll_interval=0.05)`
- `close()`
- `create_annotation_set(study_id, name, labels=(), **metadata)`
- `create_study(study)`
- `delete_annotation(study_id, set_id, label_id)`
- `delete_annotation_set(study_id, set_id)`
- `delete_quality_annotation(study_id, annotation_id)`
- `delete_study(study_id)`
- `flush(study_id)`
- `get_annotation_revision(study_id, set_id, revision=0)`
- `get_config(key=None)`
- `get_study(study_id)`
- `ingest_state(study_id)`
- `list_annotation_sets(study_id)`
- `list_studies()`
- `quality_summaries(study_id)`
- `query_annotations(study_id, set_id, **filters)`
- `query_events(study_id, filter=None)`
- `query_quality_annotations(filter)`
- `query_quality_overview(filter)`
- `query_study_signal_snapshot(study_id, start_index, end_index, cancel_event=None, poll_interval=0.05)`
- `read_array(name, study_id, channel_id, start_index, end_index)`
- `read_float32(study_id, channel_id, start_index, end_index)`
- `read_float32_chunks(study_id, channel_id, start_index, end_index, chunk_size=65536)`
- `read_float64(study_id, channel_id, start_index, end_index)`
- `read_float64_chunks(study_id, channel_id, start_index, end_index, chunk_size=65536)`
- `read_int16(study_id, channel_id, start_index, end_index)`
- `read_int16_chunks(study_id, channel_id, start_index, end_index, chunk_size=65536)`
- `read_int24(study_id, channel_id, start_index, end_index)`
- `read_int24_chunks(study_id, channel_id, start_index, end_index, chunk_size=65536)`
- `read_int64(study_id, channel_id, start_index, end_index)`
- `read_int64_chunks(study_id, channel_id, start_index, end_index, chunk_size=65536)`
- `read_windows(windows, snapshot_id='', *, limit=0, timeout_ms=0, packed=False)`
- `research(op, **fields)`
- `reset_config(key, *, persist=False)`
- `restore_annotation_revision(study_id, set_id, base_revision, revision)`
- `save_annotation_revision(study_id, set_id, base_revision, labels=None)`
- `set_config(key, value, *, persist=False)`
- `set_ingest_state(study_id, state, detail='')`
- `signal_coverage(study_id)`
- `transfer_token(study_id)`
- `update_annotation(study_id, set_id, annotation)`
- `update_annotation_set(study_id, set_id, name, **metadata)`
- `update_quality_annotation(annotation)`
- `update_study(study)`
- `write_array(name, study_id, channel_id, start_index, values)`
- `write_channels(study_id, channels)`
- `write_float32(study_id, channel_id, start_index, samples)`
- `write_float32_chunks(study_id, channel_id, start_index, samples, chunk_size=65536)`
- `write_float64(study_id, channel_id, start_index, samples)`
- `write_float64_chunks(study_id, channel_id, start_index, samples, chunk_size=65536)`
- `write_int16(study_id, channel_id, start_index, samples)`
- `write_int16_chunks(study_id, channel_id, start_index, samples, chunk_size=65536)`
- `write_int24(study_id, channel_id, start_index, samples)`
- `write_int24_chunks(study_id, channel_id, start_index, samples, chunk_size=65536)`
- `write_int64(study_id, channel_id, start_index, samples)`
- `write_int64_chunks(study_id, channel_id, start_index, samples, chunk_size=65536)`

## EDBFile

- `EDBFile(path, library_path=None)`
- `channels()`
- `close()`
- `read_float32(channel_id, start_index, end_index)`
- `read_float64(channel_id, start_index, end_index)`
- `read_int16(channel_id, start_index, end_index)`
- `read_int24(channel_id, start_index, end_index)`
- `read_int64(channel_id, start_index, end_index)`
