"""Local EEGDB storage through the native eegdb-storage C ABI."""

import ctypes
import json
import itertools
import math
import os
from pathlib import Path
import time


class StorageError(RuntimeError):
    pass


def _unsigned(value, bits, name):
    if not isinstance(value, int) or not 0 <= value < 1 << bits:
        raise ValueError(f"{name} must be an unsigned {bits}-bit integer")
    return value


class Storage:
    def __init__(self, path, library_path=None):
        if os.name == "nt":
            name = "eegdb-storage.dll"
        elif os.uname().sysname == "Darwin":
            name = "libeegdb-storage.dylib"
        else:
            name = "libeegdb-storage.so"
        packaged_library = Path(__file__).with_name("native") / name
        library_path = (library_path or os.environ.get("EEGDB_STORAGE_LIB")
                        or (packaged_library if packaged_library.is_file() else name))
        self._lib = ctypes.CDLL(str(library_path))
        u64 = ctypes.c_uint64
        u16 = ctypes.c_uint16
        size = ctypes.c_size_t
        ptr = ctypes.c_void_p
        err = ctypes.POINTER(ptr)
        self._lib.eegdb_storage_open.argtypes = [ctypes.c_char_p, ctypes.POINTER(u64), err]
        self._lib.eegdb_storage_close.argtypes = [u64, err]
        self._lib.eegdb_storage_create_study_json.argtypes = [u64, ctypes.c_char_p, err]
        self._lib.eegdb_storage_export_edf.argtypes = [u64, ctypes.c_char_p, ctypes.c_char_p, err, err]
        self._lib.eegdb_storage_export_edf_start.argtypes = [u64, ctypes.c_char_p, ctypes.c_char_p, ctypes.POINTER(u64), err]
        self._lib.eegdb_storage_export_edf_poll.argtypes = [u64, u64, err, ctypes.POINTER(ctypes.c_int), err]
        self._lib.eegdb_storage_export_edf_status.argtypes = [u64, u64, err, err]
        self._lib.eegdb_storage_cancel_edf_export.argtypes = [u64, u64, err]
        self._lib.eegdb_storage_update_study_json.argtypes = [u64, ctypes.c_char_p, err]
        self._lib.eegdb_storage_delete_study.argtypes = [u64, ctypes.c_char_p, err]
        self._lib.eegdb_storage_transfer_token_json.argtypes = [u64, ctypes.c_char_p, err, err]
        self._lib.eegdb_storage_signal_coverage_json.argtypes = [u64, ctypes.c_char_p, err, err]
        self._lib.eegdb_storage_get_study_json.argtypes = [u64, ctypes.c_char_p, err, err]
        self._lib.eegdb_storage_list_studies_json.argtypes = [u64, err, err]
        self._lib.eegdb_storage_append_events_json.argtypes = [u64, ctypes.c_char_p, ctypes.c_char_p, err]
        self._lib.eegdb_storage_query_events_json.argtypes = [u64, ctypes.c_char_p, ctypes.c_char_p, err, err]
        self._lib.eegdb_storage_query_study_signal_snapshot_json.argtypes = [u64, ctypes.c_char_p, u64, u64, err, err]
        self._lib.eegdb_storage_query_study_signal_snapshot_start.argtypes = [u64, ctypes.c_char_p, u64, u64, ctypes.POINTER(u64), err]
        self._lib.eegdb_storage_query_study_signal_snapshot_poll.argtypes = [u64, u64, err, ctypes.POINTER(ctypes.c_int), err]
        self._lib.eegdb_storage_query_study_signal_snapshot_cancel.argtypes = [u64, u64, err]
        self._lib.eegdb_storage_scan_quality_json.argtypes = [u64, ctypes.c_char_p, ctypes.c_char_p, err, err]
        self._lib.eegdb_storage_scan_quality_start.argtypes = [u64, ctypes.c_char_p, ctypes.c_char_p, ctypes.POINTER(u64), err]
        self._lib.eegdb_storage_scan_quality_poll.argtypes = [u64, u64, err, ctypes.POINTER(ctypes.c_int), err]
        self._lib.eegdb_storage_cancel_quality_scan.argtypes = [u64, u64, err]
        self._lib.eegdb_storage_query_quality_annotations_json.argtypes = [u64, ctypes.c_char_p, err, err]
        self._lib.eegdb_storage_query_quality_overview_json.argtypes = [u64, ctypes.c_char_p, err, err]
        self._lib.eegdb_storage_quality_summaries_json.argtypes = [u64, ctypes.c_char_p, err, err]
        self._lib.eegdb_storage_quality_score_json.argtypes = [u64, ctypes.c_char_p, err, err]
        self._lib.eegdb_storage_annotations_json.argtypes = [u64, ctypes.c_char_p, err, err]
        self._lib.eegdb_storage_add_quality_annotation_json.argtypes = [u64, ctypes.c_char_p, err, err]
        self._lib.eegdb_storage_update_quality_annotation_json.argtypes = [u64, ctypes.c_char_p, err, err]
        self._lib.eegdb_storage_delete_quality_annotation.argtypes = [u64, ctypes.c_char_p, ctypes.c_int64, err]
        self._lib.eegdb_storage_write_int16.argtypes = [u64, ctypes.c_char_p, u16, u64, ctypes.POINTER(ctypes.c_int16), size, err]
        self._lib.eegdb_storage_write_float32.argtypes = [u64, ctypes.c_char_p, u16, u64, ctypes.POINTER(ctypes.c_float), size, err]
        for name, value_type in (("int24", ctypes.c_int32), ("float64", ctypes.c_double), ("int64", ctypes.c_int64)):
            getattr(self._lib, f"eegdb_storage_write_{name}").argtypes = [u64, ctypes.c_char_p, u16, u64, ctypes.POINTER(value_type), size, err]
        self._lib.eegdb_storage_read_int16.argtypes = [u64, ctypes.c_char_p, u16, u64, u64, ctypes.POINTER(ptr), ctypes.POINTER(size), err]
        self._lib.eegdb_storage_read_float32.argtypes = [u64, ctypes.c_char_p, u16, u64, u64, ctypes.POINTER(ptr), ctypes.POINTER(size), err]
        for name in ("int24", "float64", "int64"):
            getattr(self._lib, f"eegdb_storage_read_{name}").argtypes = [u64, ctypes.c_char_p, u16, u64, u64, ctypes.POINTER(ptr), ctypes.POINTER(size), err]
        self._lib.eegdb_storage_flush.argtypes = [u64, ctypes.c_char_p, err]
        self._lib.eegdb_storage_check_integrity.argtypes = [u64, ctypes.c_int, err, err]
        self._lib.eegdb_storage_check_integrity_start.argtypes = [u64, ctypes.c_int, ctypes.POINTER(u64), err]
        self._lib.eegdb_storage_check_integrity_poll.argtypes = [u64, u64, err, ctypes.POINTER(ctypes.c_int), err]
        self._lib.eegdb_storage_cancel_integrity_check.argtypes = [u64, u64, err]
        self._lib.eegdb_storage_free.argtypes = [ptr]
        for function in ("open", "close", "create_study_json", "export_edf", "export_edf_start", "export_edf_poll", "export_edf_status", "cancel_edf_export", "update_study_json", "delete_study", "get_study_json", "signal_coverage_json", "transfer_token_json", "list_studies_json", "append_events_json", "query_events_json", "query_study_signal_snapshot_json", "query_study_signal_snapshot_start", "query_study_signal_snapshot_poll", "query_study_signal_snapshot_cancel", "scan_quality_json", "scan_quality_start", "scan_quality_poll", "cancel_quality_scan", "query_quality_annotations_json", "query_quality_overview_json", "quality_summaries_json", "quality_score_json", "annotations_json", "add_quality_annotation_json", "update_quality_annotation_json", "delete_quality_annotation", "write_int16", "write_float32", "write_int24", "write_float64", "write_int64", "read_int16", "read_float32", "read_int24", "read_float64", "read_int64", "flush", "check_integrity", "check_integrity_start", "check_integrity_poll", "cancel_integrity_check"):
            getattr(self._lib, f"eegdb_storage_{function}").restype = ctypes.c_int
        self._handle = u64()
        error = ptr()
        self._check(self._lib.eegdb_storage_open(os.fsencode(Path(path)), ctypes.byref(self._handle), ctypes.byref(error)), error)

    def _check(self, result, error):
        if result == 0:
            return
        try:
            message = ctypes.string_at(error).decode("utf-8") if error.value else "storage operation failed"
        finally:
            if error.value:
                self._lib.eegdb_storage_free(error)
        raise StorageError(message)

    def _id(self):
        if not self._handle.value:
            raise StorageError("storage is closed")
        return self._handle

    def close(self):
        if not self._handle.value:
            return
        handle = self._handle
        self._handle = ctypes.c_uint64()
        error = ctypes.c_void_p()
        self._check(self._lib.eegdb_storage_close(handle, ctypes.byref(error)), error)

    def __enter__(self):
        return self

    def __exit__(self, *_):
        self.close()

    def create_study(self, study):
        if not study.get("study_id"):
            raise ValueError("study_id is required")
        payload = json.dumps(study, ensure_ascii=False).encode("utf-8")
        error = ctypes.c_void_p()
        self._check(self._lib.eegdb_storage_create_study_json(self._id(), payload, ctypes.byref(error)), error)

    def export_edf(self, study_id, output_path, cancel_event=None, poll_interval=0.05, progress_callback=None):
        if poll_interval <= 0:
            raise ValueError("poll_interval must be positive")
        job_id, error = ctypes.c_uint64(), ctypes.c_void_p()
        self._check(self._lib.eegdb_storage_export_edf_start(
            self._id(), study_id.encode("utf-8"), os.fsencode(Path(output_path)),
            ctypes.byref(job_id), ctypes.byref(error)), error)
        try:
            previous_status = None
            while True:
                if cancel_event is not None and cancel_event.is_set():
                    raise InterruptedError("EDF/BDF export cancelled")
                if progress_callback is not None:
                    status_json, status_error = ctypes.c_void_p(), ctypes.c_void_p()
                    self._check(self._lib.eegdb_storage_export_edf_status(
                        self._id(), job_id, ctypes.byref(status_json), ctypes.byref(status_error)), status_error)
                    try:
                        status = json.loads(ctypes.string_at(status_json).decode("utf-8"))
                    finally:
                        if status_json.value: self._lib.eegdb_storage_free(status_json)
                    if status != previous_status:
                        progress_callback(status)
                        previous_status = status
                result, done, error = ctypes.c_void_p(), ctypes.c_int(), ctypes.c_void_p()
                status = self._lib.eegdb_storage_export_edf_poll(
                    self._id(), job_id, ctypes.byref(result), ctypes.byref(done), ctypes.byref(error))
                if status != 0:
                    self._check(status, error)
                if done.value:
                    try:
                        return json.loads(ctypes.string_at(result).decode("utf-8"))
                    finally:
                        if result.value: self._lib.eegdb_storage_free(result)
                time.sleep(poll_interval)
        except BaseException:
            try:
                self._cancel_export(job_id.value)
            except StorageError:
                pass
            raise

    def _cancel_export(self, job_id):
        error = ctypes.c_void_p()
        status = self._lib.eegdb_storage_cancel_edf_export(self._id(), job_id, ctypes.byref(error))
        if status != 0:
            self._check(status, error)
        while True:
            result, done, error = ctypes.c_void_p(), ctypes.c_int(), ctypes.c_void_p()
            status = self._lib.eegdb_storage_export_edf_poll(
                self._id(), job_id, ctypes.byref(result), ctypes.byref(done), ctypes.byref(error))
            if result.value: self._lib.eegdb_storage_free(result)
            if status != 0:
                try: self._check(status, error)
                except StorageError: return
            if done.value: return
            time.sleep(0.01)

    def update_study(self, study):
        if not study.get("study_id"):
            raise ValueError("study_id is required")
        payload = json.dumps(study, ensure_ascii=False).encode("utf-8")
        error = ctypes.c_void_p()
        self._check(self._lib.eegdb_storage_update_study_json(self._id(), payload, ctypes.byref(error)), error)

    def delete_study(self, study_id):
        error = ctypes.c_void_p()
        self._check(self._lib.eegdb_storage_delete_study(self._id(), study_id.encode("utf-8"), ctypes.byref(error)), error)

    def _json_result(self, function, *args):
        result = ctypes.c_void_p()
        error = ctypes.c_void_p()
        self._check(function(self._id(), *args, ctypes.byref(result), ctypes.byref(error)), error)
        try:
            return json.loads(ctypes.string_at(result).decode("utf-8"))
        finally:
            if result.value:
                self._lib.eegdb_storage_free(result)

    def transfer_token(self, study_id):
        return self._json_result(self._lib.eegdb_storage_transfer_token_json, study_id.encode("utf-8"))

    def signal_coverage(self, study_id):
        return self._json_result(self._lib.eegdb_storage_signal_coverage_json, study_id.encode("utf-8"))

    def get_study(self, study_id):
        return self._json_result(self._lib.eegdb_storage_get_study_json, study_id.encode("utf-8"))

    def list_studies(self):
        return self._json_result(self._lib.eegdb_storage_list_studies_json)

    def append_events(self, study_id, events):
        payload = json.dumps(list(events), ensure_ascii=False).encode("utf-8")
        error = ctypes.c_void_p()
        self._check(self._lib.eegdb_storage_append_events_json(self._id(), study_id.encode("utf-8"), payload, ctypes.byref(error)), error)

    def query_events(self, study_id, filter=None):
        field_names = {"start_us": "StartUS", "end_us": "EndUS", "channel_id": "ChannelID",
                       "code_prefix": "CodePrefix", "type": "Type", "trial_id": "TrialID", "source": "Source"}
        encoded = None
        if filter is not None:
            unknown = set(filter) - set(field_names)
            if unknown:
                raise ValueError(f"unknown event filter fields: {sorted(unknown)}")
            encoded = json.dumps({field_names[key]: value for key, value in filter.items()}).encode("utf-8")
        return self._json_result(self._lib.eegdb_storage_query_events_json, study_id.encode("utf-8"), encoded)

    def query_study_signal_snapshot(self, study_id, start_index, end_index, cancel_event=None, poll_interval=0.05):
        """Read every channel at one stable database point; optionally cancel with a threading.Event."""
        _unsigned(start_index, 64, "start_index")
        _unsigned(end_index, 64, "end_index")
        if end_index < start_index:
            raise ValueError("end_index must be >= start_index")
        if poll_interval <= 0:
            raise ValueError("poll_interval must be positive")
        job_id, error = ctypes.c_uint64(), ctypes.c_void_p()
        self._check(self._lib.eegdb_storage_query_study_signal_snapshot_start(
            self._id(), study_id.encode("utf-8"), start_index, end_index,
            ctypes.byref(job_id), ctypes.byref(error)), error)
        try:
            while True:
                if cancel_event is not None and cancel_event.is_set():
                    raise InterruptedError("signal snapshot cancelled")
                result, done, error = ctypes.c_void_p(), ctypes.c_int(), ctypes.c_void_p()
                status = self._lib.eegdb_storage_query_study_signal_snapshot_poll(
                    self._id(), job_id, ctypes.byref(result), ctypes.byref(done), ctypes.byref(error))
                if status != 0:
                    self._check(status, error)
                if done.value:
                    try:
                        return json.loads(ctypes.string_at(result).decode("utf-8"))
                    finally:
                        if result.value: self._lib.eegdb_storage_free(result)
                time.sleep(poll_interval)
        except BaseException:
            self._cancel_signal_snapshot(job_id.value)
            raise

    def _cancel_signal_snapshot(self, job_id):
        error = ctypes.c_void_p()
        status = self._lib.eegdb_storage_query_study_signal_snapshot_cancel(self._id(), job_id, ctypes.byref(error))
        if status != 0:
            try: self._check(status, error)
            except StorageError: return
        while True:
            result, done, error = ctypes.c_void_p(), ctypes.c_int(), ctypes.c_void_p()
            status = self._lib.eegdb_storage_query_study_signal_snapshot_poll(
                self._id(), job_id, ctypes.byref(result), ctypes.byref(done), ctypes.byref(error))
            if result.value: self._lib.eegdb_storage_free(result)
            if status != 0:
                try: self._check(status, error)
                except StorageError: return
            if done.value: return
            time.sleep(0.01)

    def scan_quality(self, study_id, options=None, cancel_event=None, poll_interval=0.05):
        """Run quality detection; optionally cancel with a threading.Event."""
        if poll_interval <= 0:
            raise ValueError("poll_interval must be positive")
        options_json = json.dumps(options or {}, ensure_ascii=False).encode("utf-8")
        job_id, error = ctypes.c_uint64(), ctypes.c_void_p()
        self._check(self._lib.eegdb_storage_scan_quality_start(
            self._id(), study_id.encode("utf-8"), options_json,
            ctypes.byref(job_id), ctypes.byref(error)), error)
        try:
            while True:
                if cancel_event is not None and cancel_event.is_set():
                    raise InterruptedError("quality scan cancelled")
                result, done, error = ctypes.c_void_p(), ctypes.c_int(), ctypes.c_void_p()
                status = self._lib.eegdb_storage_scan_quality_poll(
                    self._id(), job_id, ctypes.byref(result), ctypes.byref(done), ctypes.byref(error))
                if status != 0:
                    self._check(status, error)
                if done.value:
                    try:
                        return json.loads(ctypes.string_at(result).decode("utf-8"))
                    finally:
                        if result.value: self._lib.eegdb_storage_free(result)
                time.sleep(poll_interval)
        except BaseException:
            self._cancel_quality_scan(job_id.value)
            raise

    def _cancel_quality_scan(self, job_id):
        error = ctypes.c_void_p()
        status = self._lib.eegdb_storage_cancel_quality_scan(self._id(), job_id, ctypes.byref(error))
        if status != 0:
            try: self._check(status, error)
            except StorageError: return
        while True:
            result, done, error = ctypes.c_void_p(), ctypes.c_int(), ctypes.c_void_p()
            status = self._lib.eegdb_storage_scan_quality_poll(
                self._id(), job_id, ctypes.byref(result), ctypes.byref(done), ctypes.byref(error))
            if result.value: self._lib.eegdb_storage_free(result)
            if status != 0:
                try: self._check(status, error)
                except StorageError: return
            if done.value: return
            time.sleep(0.01)

    def _annotations(self, op, study_id, set_id="", **fields):
        request = dict(op=op, study_id=study_id, set_id=set_id, **fields)
        return self._json_result(self._lib.eegdb_storage_annotations_json,
                                 json.dumps(request, ensure_ascii=False, allow_nan=False).encode("utf-8"))

    def create_annotation_set(self, study_id, name, labels=(), **metadata):
        return self._annotations("create_set", study_id, info=dict(name=name, **metadata), labels=labels)

    def list_annotation_sets(self, study_id):
        return self._annotations("list_sets", study_id)

    def update_annotation_set(self, study_id, set_id, name, **metadata):
        self._annotations("update_set", study_id, set_id, info=dict(name=name, **metadata))

    def delete_annotation_set(self, study_id, set_id):
        self._annotations("delete_set", study_id, set_id)

    def add_annotation(self, study_id, set_id, annotation):
        return self._annotations("add", study_id, set_id, annotation=annotation)

    def batch_add_annotations(self, study_id, set_id, labels):
        return self._annotations("batch_add", study_id, set_id, labels=labels)

    def update_annotation(self, study_id, set_id, annotation):
        self._annotations("update", study_id, set_id, annotation=annotation)

    def delete_annotation(self, study_id, set_id, label_id):
        self._annotations("delete", study_id, set_id, label_id=label_id)

    def query_annotations(self, study_id, set_id, **filters):
        return self._annotations("query", study_id, set_id, filter=filters)

    def save_annotation_revision(self, study_id, set_id, base_revision, labels=None):
        """Snapshot working labels, or atomically replace them with the supplied list."""
        return self._annotations("save", study_id, set_id, base_revision=base_revision, labels=labels)

    def restore_annotation_revision(self, study_id, set_id, base_revision, revision):
        return self._annotations("restore", study_id, set_id, base_revision=base_revision, revision=revision)

    def get_annotation_revision(self, study_id, set_id, revision=0):
        return self._annotations("get", study_id, set_id, revision=revision)

    def annotation_history(self, study_id, set_id=""):
        return self._annotations("history", study_id, set_id)

    def query_quality_annotations(self, filter):
        return self._json_result(self._lib.eegdb_storage_query_quality_annotations_json,
                                 json.dumps(filter, ensure_ascii=False).encode("utf-8"))

    def query_quality_overview(self, filter):
        return self._json_result(self._lib.eegdb_storage_query_quality_overview_json,
                                 json.dumps(filter, ensure_ascii=False).encode("utf-8"))

    def quality_summaries(self, study_id):
        return self._json_result(self._lib.eegdb_storage_quality_summaries_json,
                                 study_id.encode("utf-8"))

    def quality_score(self, filter):
        return self._json_result(self._lib.eegdb_storage_quality_score_json,
                                 json.dumps(filter, ensure_ascii=False).encode("utf-8"))

    def add_quality_annotation(self, annotation):
        return self._json_result(self._lib.eegdb_storage_add_quality_annotation_json,
                                 json.dumps(annotation, ensure_ascii=False).encode("utf-8"))

    def update_quality_annotation(self, annotation):
        return self._json_result(self._lib.eegdb_storage_update_quality_annotation_json,
                                 json.dumps(annotation, ensure_ascii=False).encode("utf-8"))

    def delete_quality_annotation(self, study_id, annotation_id):
        if not isinstance(annotation_id, int) or not 0 < annotation_id < 1 << 63:
            raise ValueError("annotation_id must be a positive signed int64")
        error = ctypes.c_void_p()
        self._check(self._lib.eegdb_storage_delete_quality_annotation(
            self._id(), study_id.encode("utf-8"), annotation_id, ctypes.byref(error)), error)

    @staticmethod
    def _chunk_size(chunk_size):
        if not isinstance(chunk_size, int) or chunk_size <= 0:
            raise ValueError("chunk_size must be a positive integer")

    def _write_chunks(self, write, study_id, channel_id, start_index, samples, chunk_size):
        self._chunk_size(chunk_size)
        _unsigned(channel_id, 16, "channel_id")
        _unsigned(start_index, 64, "start_index")
        cursor = start_index
        iterator = iter(samples)
        while True:
            chunk = list(itertools.islice(iterator, chunk_size))
            if not chunk:
                return cursor - start_index
            if cursor + len(chunk) > (1 << 64) - 1:
                raise ValueError("sample range exceeds uint64 index space")
            write(study_id, channel_id, cursor, chunk)
            cursor += len(chunk)

    def _read_chunks(self, read, study_id, channel_id, start_index, end_index, chunk_size):
        self._chunk_size(chunk_size)
        _unsigned(channel_id, 16, "channel_id")
        _unsigned(start_index, 64, "start_index")
        _unsigned(end_index, 64, "end_index")
        if end_index < start_index:
            raise ValueError("end_index must be >= start_index")
        cursor = start_index
        while cursor < end_index:
            next_index = min(cursor + chunk_size, end_index)
            yield read(study_id, channel_id, cursor, next_index)
            cursor = next_index

    def write_int16_chunks(self, study_id, channel_id, start_index, samples, chunk_size=65536):
        return self._write_chunks(self.write_int16, study_id, channel_id, start_index, samples, chunk_size)

    def write_int24_chunks(self, study_id, channel_id, start_index, samples, chunk_size=65536):
        return self._write_chunks(self.write_int24, study_id, channel_id, start_index, samples, chunk_size)

    def write_float32_chunks(self, study_id, channel_id, start_index, samples, chunk_size=65536):
        return self._write_chunks(self.write_float32, study_id, channel_id, start_index, samples, chunk_size)

    def write_float64_chunks(self, study_id, channel_id, start_index, samples, chunk_size=65536):
        return self._write_chunks(self.write_float64, study_id, channel_id, start_index, samples, chunk_size)

    def write_int64_chunks(self, study_id, channel_id, start_index, samples, chunk_size=65536):
        return self._write_chunks(self.write_int64, study_id, channel_id, start_index, samples, chunk_size)

    def read_int16_chunks(self, study_id, channel_id, start_index, end_index, chunk_size=65536):
        return self._read_chunks(self.read_int16, study_id, channel_id, start_index, end_index, chunk_size)

    def read_int24_chunks(self, study_id, channel_id, start_index, end_index, chunk_size=65536):
        return self._read_chunks(self.read_int24, study_id, channel_id, start_index, end_index, chunk_size)

    def read_float32_chunks(self, study_id, channel_id, start_index, end_index, chunk_size=65536):
        return self._read_chunks(self.read_float32, study_id, channel_id, start_index, end_index, chunk_size)

    def read_float64_chunks(self, study_id, channel_id, start_index, end_index, chunk_size=65536):
        return self._read_chunks(self.read_float64, study_id, channel_id, start_index, end_index, chunk_size)

    def read_int64_chunks(self, study_id, channel_id, start_index, end_index, chunk_size=65536):
        return self._read_chunks(self.read_int64, study_id, channel_id, start_index, end_index, chunk_size)

    def write_int16(self, study_id, channel_id, start_index, samples):
        _unsigned(channel_id, 16, "channel_id")
        _unsigned(start_index, 64, "start_index")
        values = list(samples)
        if any(not isinstance(value, int) or not -32768 <= value <= 32767 for value in values):
            raise ValueError("samples must contain int16 values")
        if len(values) > 0:
            data = (ctypes.c_int16 * len(values))(*values)
        else:
            data = None
        error = ctypes.c_void_p()
        self._check(self._lib.eegdb_storage_write_int16(self._id(), study_id.encode("utf-8"), channel_id, start_index, data, len(values), ctypes.byref(error)), error)

    def read_int16(self, study_id, channel_id, start_index, end_index):
        _unsigned(channel_id, 16, "channel_id")
        _unsigned(start_index, 64, "start_index")
        _unsigned(end_index, 64, "end_index")
        if end_index < start_index:
            raise ValueError("end_index must be >= start_index")
        result = ctypes.c_void_p()
        count = ctypes.c_size_t()
        error = ctypes.c_void_p()
        self._check(self._lib.eegdb_storage_read_int16(self._id(), study_id.encode("utf-8"), channel_id, start_index, end_index, ctypes.byref(result), ctypes.byref(count), ctypes.byref(error)), error)
        try:
            if not count.value:
                return []
            return list(ctypes.cast(result, ctypes.POINTER(ctypes.c_int16 * count.value)).contents)
        finally:
            if result.value:
                self._lib.eegdb_storage_free(result)

    def write_float32(self, study_id, channel_id, start_index, samples):
        _unsigned(channel_id, 16, "channel_id")
        _unsigned(start_index, 64, "start_index")
        values = [float(value) for value in samples]
        if not values or any(not math.isfinite(value) or abs(value) > 3.4028235e38 for value in values):
            raise ValueError("samples must contain finite float32 values")
        data = (ctypes.c_float * len(values))(*values)
        error = ctypes.c_void_p()
        self._check(self._lib.eegdb_storage_write_float32(self._id(), study_id.encode("utf-8"), channel_id, start_index, data, len(values), ctypes.byref(error)), error)

    def read_float32(self, study_id, channel_id, start_index, end_index):
        _unsigned(channel_id, 16, "channel_id")
        _unsigned(start_index, 64, "start_index")
        _unsigned(end_index, 64, "end_index")
        if end_index < start_index:
            raise ValueError("end_index must be >= start_index")
        result = ctypes.c_void_p()
        count = ctypes.c_size_t()
        error = ctypes.c_void_p()
        self._check(self._lib.eegdb_storage_read_float32(self._id(), study_id.encode("utf-8"), channel_id, start_index, end_index, ctypes.byref(result), ctypes.byref(count), ctypes.byref(error)), error)
        try:
            if not count.value:
                return []
            return list(ctypes.cast(result, ctypes.POINTER(ctypes.c_float * count.value)).contents)
        finally:
            if result.value:
                self._lib.eegdb_storage_free(result)

    def _write_wide(self, name, value_type, study_id, channel_id, start_index, values):
        _unsigned(channel_id, 16, "channel_id")
        _unsigned(start_index, 64, "start_index")
        data = (value_type * len(values))(*values)
        error = ctypes.c_void_p()
        function = getattr(self._lib, f"eegdb_storage_write_{name}")
        self._check(function(self._id(), study_id.encode("utf-8"), channel_id, start_index, data, len(values), ctypes.byref(error)), error)

    def _read_wide(self, name, value_type, study_id, channel_id, start_index, end_index):
        _unsigned(channel_id, 16, "channel_id")
        _unsigned(start_index, 64, "start_index")
        _unsigned(end_index, 64, "end_index")
        if end_index < start_index:
            raise ValueError("end_index must be >= start_index")
        result = ctypes.c_void_p()
        count = ctypes.c_size_t()
        error = ctypes.c_void_p()
        function = getattr(self._lib, f"eegdb_storage_read_{name}")
        self._check(function(self._id(), study_id.encode("utf-8"), channel_id, start_index, end_index, ctypes.byref(result), ctypes.byref(count), ctypes.byref(error)), error)
        try:
            if not count.value:
                return []
            return list(ctypes.cast(result, ctypes.POINTER(value_type * count.value)).contents)
        finally:
            if result.value:
                self._lib.eegdb_storage_free(result)

    def write_int24(self, study_id, channel_id, start_index, samples):
        values = list(samples)
        if not values or any(not isinstance(value, int) or not -(1 << 23) <= value < 1 << 23 for value in values):
            raise ValueError("samples must contain signed int24 values")
        self._write_wide("int24", ctypes.c_int32, study_id, channel_id, start_index, values)

    def read_int24(self, study_id, channel_id, start_index, end_index):
        return self._read_wide("int24", ctypes.c_int32, study_id, channel_id, start_index, end_index)

    def write_float64(self, study_id, channel_id, start_index, samples):
        values = [float(value) for value in samples]
        if not values or any(not math.isfinite(value) for value in values):
            raise ValueError("samples must contain finite float64 values")
        self._write_wide("float64", ctypes.c_double, study_id, channel_id, start_index, values)

    def read_float64(self, study_id, channel_id, start_index, end_index):
        return self._read_wide("float64", ctypes.c_double, study_id, channel_id, start_index, end_index)

    def write_int64(self, study_id, channel_id, start_index, samples):
        values = list(samples)
        if not values or any(not isinstance(value, int) or not -(1 << 63) <= value < 1 << 63 for value in values):
            raise ValueError("samples must contain signed int64 values")
        self._write_wide("int64", ctypes.c_int64, study_id, channel_id, start_index, values)

    def read_int64(self, study_id, channel_id, start_index, end_index):
        return self._read_wide("int64", ctypes.c_int64, study_id, channel_id, start_index, end_index)

    def flush(self, study_id):
        error = ctypes.c_void_p()
        self._check(self._lib.eegdb_storage_flush(self._id(), study_id.encode("utf-8"), ctypes.byref(error)), error)

    def check_integrity(self, quick=False, cancel_event=None, poll_interval=0.05):
        """Return an integrity report; optionally cancel with a threading.Event."""
        if poll_interval <= 0:
            raise ValueError("poll_interval must be positive")
        job_id, error = ctypes.c_uint64(), ctypes.c_void_p()
        self._check(self._lib.eegdb_storage_check_integrity_start(
            self._id(), int(bool(quick)), ctypes.byref(job_id), ctypes.byref(error)), error)
        try:
            while True:
                if cancel_event is not None and cancel_event.is_set():
                    raise InterruptedError("integrity check cancelled")
                result, done, error = ctypes.c_void_p(), ctypes.c_int(), ctypes.c_void_p()
                status = self._lib.eegdb_storage_check_integrity_poll(
                    self._id(), job_id, ctypes.byref(result), ctypes.byref(done), ctypes.byref(error))
                if status != 0:
                    self._check(status, error)
                if done.value:
                    try:
                        return json.loads(ctypes.string_at(result).decode("utf-8"))
                    finally:
                        if result.value: self._lib.eegdb_storage_free(result)
                time.sleep(poll_interval)
        except BaseException:
            self._cancel_integrity_check(job_id.value)
            raise

    def _cancel_integrity_check(self, job_id):
        error = ctypes.c_void_p()
        status = self._lib.eegdb_storage_cancel_integrity_check(self._id(), job_id, ctypes.byref(error))
        if status != 0:
            try: self._check(status, error)
            except StorageError: return
        while True:
            result, done, error = ctypes.c_void_p(), ctypes.c_int(), ctypes.c_void_p()
            status = self._lib.eegdb_storage_check_integrity_poll(
                self._id(), job_id, ctypes.byref(result), ctypes.byref(done), ctypes.byref(error))
            if result.value: self._lib.eegdb_storage_free(result)
            if status != 0:
                try: self._check(status, error)
                except StorageError: return
            if done.value: return
            time.sleep(0.01)


class EDBFile:
    """Read-only access to one immutable .edb segment."""

    def __init__(self, path, library_path=None):
        if os.name == "nt":
            name = "eegdb-storage.dll"
        elif os.uname().sysname == "Darwin":
            name = "libeegdb-storage.dylib"
        else:
            name = "libeegdb-storage.so"
        packaged_library = Path(__file__).with_name("native") / name
        library_path = (library_path or os.environ.get("EEGDB_STORAGE_LIB")
                        or (packaged_library if packaged_library.is_file() else name))
        self._lib = ctypes.CDLL(str(library_path))
        u64, ptr, size = ctypes.c_uint64, ctypes.c_void_p, ctypes.c_size_t
        err = ctypes.POINTER(ptr)
        self._lib.eegdb_edb_open.argtypes = [ctypes.c_char_p, ctypes.POINTER(u64), err]
        self._lib.eegdb_edb_close.argtypes = [u64, err]
        self._lib.eegdb_edb_channels_json.argtypes = [u64, err, err]
        self._lib.eegdb_edb_read_int16.argtypes = [u64, ctypes.c_uint16, u64, u64, err, ctypes.POINTER(size), err]
        for name, sample_type in (("int24", ctypes.c_int32), ("float32", ctypes.c_float), ("float64", ctypes.c_double), ("int64", ctypes.c_int64)):
            fn = getattr(self._lib, f"eegdb_edb_read_{name}")
            fn.argtypes = [u64, ctypes.c_uint16, u64, u64, err, ctypes.POINTER(size), err]
        self._lib.eegdb_storage_free.argtypes = [ptr]
        self._handle = u64()
        error = ptr()
        Storage._check(self, self._lib.eegdb_edb_open(os.fsencode(Path(path)), ctypes.byref(self._handle), ctypes.byref(error)), error)

    def _json(self, fn, *args):
        out, error = ctypes.c_void_p(), ctypes.c_void_p()
        Storage._check(self, fn(self._id(), *args, ctypes.byref(out), ctypes.byref(error)), error)
        try: return json.loads(ctypes.string_at(out).decode("utf-8"))
        finally:
            if out.value: self._lib.eegdb_storage_free(out)

    def _id(self):
        if not self._handle.value: raise StorageError("EDB file is closed")
        return self._handle

    def channels(self): return self._json(self._lib.eegdb_edb_channels_json)

    def read_int16(self, channel_id, start_index, end_index):
        _unsigned(channel_id, 16, "channel_id")
        _unsigned(start_index, 64, "start_index")
        _unsigned(end_index, 64, "end_index")
        if end_index < start_index: raise ValueError("end_index must be >= start_index")
        out, count, error = ctypes.c_void_p(), ctypes.c_size_t(), ctypes.c_void_p()
        Storage._check(self, self._lib.eegdb_edb_read_int16(self._id(), channel_id, start_index, end_index, ctypes.byref(out), ctypes.byref(count), ctypes.byref(error)), error)
        try:
            return list(ctypes.cast(out, ctypes.POINTER(ctypes.c_int16 * count.value)).contents) if count.value else []
        finally:
            if out.value: self._lib.eegdb_storage_free(out)

    def _read_typed(self, name, sample_type, channel_id, start_index, end_index):
        _unsigned(channel_id, 16, "channel_id")
        _unsigned(start_index, 64, "start_index")
        _unsigned(end_index, 64, "end_index")
        if end_index < start_index: raise ValueError("end_index must be >= start_index")
        out, count, error = ctypes.c_void_p(), ctypes.c_size_t(), ctypes.c_void_p()
        fn = getattr(self._lib, f"eegdb_edb_read_{name}")
        Storage._check(self, fn(self._id(), channel_id, start_index, end_index, ctypes.byref(out), ctypes.byref(count), ctypes.byref(error)), error)
        try:
            return list(ctypes.cast(out, ctypes.POINTER(sample_type * count.value)).contents) if count.value else []
        finally:
            if out.value: self._lib.eegdb_storage_free(out)

    def read_int24(self, channel_id, start_index, end_index): return self._read_typed("int24", ctypes.c_int32, channel_id, start_index, end_index)
    def read_float32(self, channel_id, start_index, end_index): return self._read_typed("float32", ctypes.c_float, channel_id, start_index, end_index)
    def read_float64(self, channel_id, start_index, end_index): return self._read_typed("float64", ctypes.c_double, channel_id, start_index, end_index)
    def read_int64(self, channel_id, start_index, end_index): return self._read_typed("int64", ctypes.c_int64, channel_id, start_index, end_index)

    def close(self):
        if self._handle.value:
            handle, self._handle = self._handle, ctypes.c_uint64()
            error = ctypes.c_void_p()
            Storage._check(self, self._lib.eegdb_edb_close(handle, ctypes.byref(error)), error)

    def __enter__(self): return self
    def __exit__(self, *_): self.close()
