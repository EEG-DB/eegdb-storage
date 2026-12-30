import os
import struct
from pathlib import Path
import tempfile
import threading
import unittest

from eegdb_storage import EDBFile, Storage, StorageError


@unittest.skipUnless(os.environ.get("EEGDB_STORAGE_LIB"), "build the native library first")
class StorageTest(unittest.TestCase):
    def test_public_api_surface_is_accounted_for(self):
        expected_storage = {
            "get_config", "set_config", "reset_config", "write_channels",
            "research", "read_windows", "close", "create_study", "read_array", "write_array",
            "update_study", "delete_study", "get_study", "signal_coverage", "transfer_token", "list_studies",
            "create_annotation_set", "list_annotation_sets", "update_annotation_set",
            "delete_annotation_set", "add_annotation", "batch_add_annotations",
            "update_annotation", "delete_annotation", "query_annotations",
            "save_annotation_revision", "get_annotation_revision", "annotation_history", "restore_annotation_revision",
            "append_events", "query_events", "query_study_signal_snapshot",
            "query_quality_annotations", "query_quality_overview",
            "quality_summaries", "add_quality_annotation",
            "update_quality_annotation", "delete_quality_annotation",
            "write_int16_chunks", "write_int24_chunks", "write_float32_chunks",
            "write_float64_chunks", "write_int64_chunks", "read_int16_chunks",
            "read_int24_chunks", "read_float32_chunks", "read_float64_chunks",
            "read_int64_chunks", "write_int16", "read_int16", "write_int24",
            "read_int24", "write_float32", "read_float32", "write_float64",
            "read_float64", "write_int64", "read_int64", "flush",
            "check_integrity", "ingest_state", "set_ingest_state",
        }
        expected_edb = {
            "channels", "read_int16", "read_int24", "read_float32",
            "read_float64", "read_int64", "close",
        }
        actual_storage = {
            name for name, value in Storage.__dict__.items()
            if callable(value) and not name.startswith("_")
        }
        actual_edb = {
            name for name, value in EDBFile.__dict__.items()
            if callable(value) and not name.startswith("_")
        }
        self.assertEqual(actual_storage, expected_storage)
        self.assertEqual(actual_edb, expected_edb)

    def test_embedded_configuration(self):
        with tempfile.TemporaryDirectory() as path:
            with Storage(path) as db:
                defaults = db.get_config()
                self.assertNotIn("max_segment_duration_sec", defaults)
                with self.assertRaises(StorageError):
                    db.set_config("max_segment_duration_sec", 4)
                db.set_config("compression", "zstd", persist=True)
                db.set_config("max_block_duration_sec", 8, persist=True)
                db.set_config("compression", "fast")
                self.assertEqual(db.get_config("compression"), "fast")
                with self.assertRaises(StorageError):
                    db.set_config("max_block_duration_sec", -1, persist=True)
                with self.assertRaises(StorageError):
                    db.set_config("memtable_size", 32)
            with Storage(path, options={"compression": "smallest"}) as db:
                self.assertEqual(db.get_config("compression"), "smallest")
                self.assertEqual(db.get_config("max_block_duration_sec"), 8)
            with Storage(path, options={"memtable_size": 8000000}) as db:
                self.assertEqual(db.get_config("memtable_size"), 8000000)
                self.assertEqual(db.get_config("compression"), "zstd")
                self.assertEqual(db.get_config("max_block_duration_sec"), 8)
                db.reset_config("compression", persist=True)
                db.reset_config("max_block_duration_sec", persist=True)
            with Storage(path) as db:
                self.assertEqual(db.get_config(), defaults)
            with self.assertRaises(StorageError):
                Storage(path, options={"unknown": 1})

    def test_ingest_state_persists_and_blocks_freeze(self):
        with tempfile.TemporaryDirectory() as path:
            with Storage(path) as store:
                store.create_study({
                    "study_id": "ingest", "name": "import lifecycle",
                    "channels": [{"channel_id": 0, "label": "C3", "sample_rate": 256, "data_type": 1}],
                })
                store.write_int16("ingest", 0, 0, [1, 2, 3])
                store.research("link", study_id="ingest", issuer="test", identifier="p1")
                store.set_ingest_state("ingest", "importing")
                with self.assertRaises(Exception) as caught:
                    store.research("freeze", name="import", version="1",
                                   members=[dict(study_id="ingest", split="train")])
                self.assertEqual(caught.exception.code, -4)
                store.set_ingest_state("ingest", "failed", "source read failed")
            with Storage(path) as store:
                self.assertEqual(store.ingest_state("ingest"),
                                 dict(state="failed", detail="source read failed"))
                store.set_ingest_state("ingest", "ready")
                self.assertEqual(store.ingest_state("ingest"), dict(state="ready", detail=""))
                store.flush("ingest")
                snapshot = store.research("freeze", name="import", version="1",
                                         members=[dict(study_id="ingest", split="train")])
                self.assertTrue(snapshot["snapshot_id"])

    def test_write_flush_reopen_read(self):
        with tempfile.TemporaryDirectory() as path:
            with Storage(path) as store:
                store.create_study({
                    "study_id": "python-test",
                    "name": "Python test",
                    "channels": [{"channel_id": 0, "label": "C3", "sample_rate": 256, "data_type": 1},
                                 {"channel_id": 1, "label": "F3", "sample_rate": 256, "data_type": 3},
                                 {"channel_id": 2, "label": "P3", "sample_rate": 256, "data_type": 2},
                                 {"channel_id": 3, "label": "O3", "sample_rate": 256, "data_type": 4},
                                 {"channel_id": 4, "label": "T3", "sample_rate": 256, "data_type": 5}],
                })
                store.write_int16("python-test", 0, 0, [1, -2, 3, -4])
                store.write_float32("python-test", 1, 0, [1.5, -2.25, 3.75])
                store.write_int24("python-test", 2, 0, [-8388608, 0, 8388607])
                store.write_float64("python-test", 3, 0, [1.125, -2.5, 3.75])
                store.write_int64("python-test", 4, 0, [-(1 << 40), 0, 1 << 40])
                store.append_events("python-test", [{"type": "marker", "onset_us": 100, "channel_id": 65535, "code": "stim-A"}])
                self.assertEqual(store.read_int16("python-test", 0, 0, 4), [1, -2, 3, -4])
                self.assertEqual(store.read_float32("python-test", 1, 0, 3), [1.5, -2.25, 3.75])
                self.assertEqual(store.read_int24("python-test", 2, 0, 3), [-8388608, 0, 8388607])
                self.assertEqual(store.read_float64("python-test", 3, 0, 3), [1.125, -2.5, 3.75])
                self.assertEqual(store.read_int64("python-test", 4, 0, 3), [-(1 << 40), 0, 1 << 40])
                self.assertEqual(store.signal_coverage("python-test")["0"], [{"start": 0, "end": 4}])
                token = store.transfer_token("python-test")
                store.flush("python-test")
                self.assertEqual(token, store.transfer_token("python-test"))
            with Storage(path) as store:
                self.assertEqual(store.read_int16("python-test", 0, 0, 4), [1, -2, 3, -4])
                self.assertEqual(store.read_float32("python-test", 1, 0, 3), [1.5, -2.25, 3.75])
                self.assertEqual(store.read_int24("python-test", 2, 0, 3), [-8388608, 0, 8388607])
                self.assertEqual(store.read_float64("python-test", 3, 0, 3), [1.125, -2.5, 3.75])
                self.assertEqual(store.read_int64("python-test", 4, 0, 3), [-(1 << 40), 0, 1 << 40])
                self.assertEqual(store.list_studies(), ["python-test"])
                self.assertEqual(store.get_study("python-test")["name"], "Python test")
                self.assertEqual([event["code"] for event in store.query_events("python-test", {"code_prefix": "stim-"})], ["stim-A"])

    def test_invalid_sample_is_rejected(self):
        with tempfile.TemporaryDirectory() as path, Storage(path) as store:
            with self.assertRaises(ValueError):
                store.write_int16("x", 0, 0, [32768])
            with self.assertRaises(ValueError):
                store.write_float32("x", 1, 0, [float("nan")])
            with self.assertRaises(ValueError):
                store.write_int24("x", 2, 0, [1 << 23])
            with self.assertRaises(ValueError):
                store.write_float64("x", 3, 0, [float("inf")])
            with self.assertRaises(ValueError):
                store.write_int64("x", 4, 0, [1 << 63])

    def test_research_labels_and_explicit_revisions(self):
        with tempfile.TemporaryDirectory() as path:
            with Storage(path) as store:
                store.create_study({"study_id": "s", "channels": [
                    {"channel_id": 0, "label": "C3", "sample_rate": 256, "data_type": 1}]})
                first = store.create_annotation_set("s", "研究")
                sid = first["set_id"]
                store.update_annotation_set("s", sid, "复核", source="manual")
                point = store.add_annotation("s", sid, dict(label="A", start_us=0, end_us=0))
                store.batch_add_annotations("s", sid, [dict(label="B", start_us=0, end_us=10)])
                store.update_annotation("s", sid, dict(point, label="C"))
                self.assertEqual(store.query_annotations("s", sid, label="C")[0]["label_id"], point["label_id"])
                self.assertEqual(store.get_annotation_revision("s", sid), first)
                second = store.save_annotation_revision("s", sid, 1)
                self.assertEqual(len(second["labels"]), 2)
                store.delete_annotation("s", sid, point["label_id"])
            with Storage(path) as store:
                self.assertEqual(store.list_annotation_sets("s")[0]["name"], "复核")
                self.assertEqual(len(store.query_annotations("s", sid)), 1)
                self.assertEqual(store.get_annotation_revision("s", sid, 2), second)
                self.assertEqual([v["revision"] for v in store.annotation_history("s")], [2, 1])
                restored = store.restore_annotation_revision("s", sid, 2, 1)
                self.assertEqual(restored["name"], "研究")
                self.assertEqual(restored["revision"], 3)
                self.assertEqual(restored["labels"], [])
                store.delete_annotation_set("s", sid)
                self.assertEqual(store.list_annotation_sets("s"), [])

    def test_research(self):
        from eegdb_storage import StorageError
        with tempfile.TemporaryDirectory() as root:
            with Storage(Path(root)/"db", catalog=Path(root)/"people") as store:
                store.create_study(dict(study_id="a", channels=[
                    dict(channel_id=0, label="A", sample_rate=256, data_type=5)]))
                store.write_int64("a", 0, 0, [0, (1 << 60) + 1])
                store.write_int64("a", 0, 3, [-1])
                store.research("link", study_id="a", issuer="test", identifier="1")
                v = store.research("create", study_id="a", name="set", labels=[])
                store.research("publish", study_id="a", set_id=v["set_id"], revision=1)
                req = dict(name="test", version="a", members=[dict(
                    study_id="a", split="test", set_id=v["set_id"], revision=1)])
                snapshot = store.research("freeze", **req)["snapshot_id"]
                with self.assertRaises(StorageError) as err:
                    store.research("freeze", **req)
                self.assertEqual(err.exception.code, -4)
                windows = [dict(study_id="a", channels=[0], idx_start=0, idx_end=4)]
                live = store.read_windows(windows)
                self.assertEqual(live[0]["channels"][0]["samples"], [0, (1 << 60) + 1, -1])
                packed = store.read_windows(windows, snapshot, packed=True)[0]["channels"][0]
                self.assertEqual(packed["samples_le"], struct.pack("<3q", 0, (1 << 60) + 1, -1))
                self.assertEqual(packed["spans"], live[0]["channels"][0]["spans"])
                store.delete_study("a")
            with Storage(Path(root)/"db") as store:
                self.assertEqual(store.read_windows(windows, snapshot), live)
                self.assertEqual(store.research("manifest", snapshot_id=snapshot)["members"][0]["revision"], 1)
            with self.assertRaises(StorageError):
                store.read_windows(windows)

    def test_complete_public_api_workflow(self):
        with tempfile.TemporaryDirectory() as path:
            with Storage(path) as store:
                store.create_study({
                    "study_id": "public-api",
                    "name": "Public API",
                    "channels": [
                        {"channel_id": 0, "label": "I16", "sample_rate": 256, "data_type": 1},
                        {"channel_id": 1, "label": "F32", "sample_rate": 256, "data_type": 3},
                        {"channel_id": 2, "label": "I24", "sample_rate": 256, "data_type": 2},
                        {"channel_id": 3, "label": "F64", "sample_rate": 256, "data_type": 4},
                        {"channel_id": 4, "label": "I64", "sample_rate": 256, "data_type": 5},
                    ],
                })
                self.assertEqual(store.write_int16_chunks("public-api", 0, 0, [1, -2, 3, -4], 2), 4)
                self.assertEqual(store.write_float32_chunks("public-api", 1, 0, [1.5, -2.25, 3.75], 2), 3)
                self.assertEqual(store.write_int24_chunks("public-api", 2, 0, [-8388608, 0, 8388607], 2), 3)
                self.assertEqual(store.write_float64_chunks("public-api", 3, 0, [1.125, -2.5, 3.75], 2), 3)
                self.assertEqual(store.write_int64_chunks("public-api", 4, 0, [-(1 << 40), 0, 1 << 40], 2), 3)
                self.assertEqual(list(store.read_int16_chunks("public-api", 0, 0, 4, 2)), [[1, -2], [3, -4]])
                self.assertEqual(sum(store.read_int24_chunks("public-api", 2, 0, 3, 2), []), [-8388608, 0, 8388607])
                self.assertEqual(sum(store.read_float32_chunks("public-api", 1, 0, 3, 2), []), [1.5, -2.25, 3.75])
                self.assertEqual(sum(store.read_float64_chunks("public-api", 3, 0, 3, 2), []), [1.125, -2.5, 3.75])
                self.assertEqual(sum(store.read_int64_chunks("public-api", 4, 0, 3, 2), []), [-(1 << 40), 0, 1 << 40])

                study = store.get_study("public-api")
                study["name"] = "Updated API"
                store.update_study(study)
                self.assertEqual(store.get_study("public-api")["name"], "Updated API")
                self.assertEqual(store.list_studies(), ["public-api"])
                store.append_events("public-api", [{"type": "marker", "onset_us": 100, "channel_id": 65535, "code": "api-A"}])
                self.assertEqual(store.query_events("public-api", {"code_prefix": "api-"})[0]["code"], "api-A")
                store.flush("public-api")

                snapshot = store.query_study_signal_snapshot("public-api", 0, 3)
                self.assertEqual(len(snapshot["channels"]), 5)
                annotation = store.add_quality_annotation({
                    "study_id": "public-api", "channel_id": 0,
                    "start_index": 1, "end_index": 3, "type": "flatline",
                    "severity": "bad", "confidence": 1, "source": "manual",
                })
                annotation["severity"] = "warning"
                annotation = store.update_quality_annotation(annotation)
                quality_filter = {"study_id": "public-api"}
                self.assertEqual(len(store.query_quality_annotations(quality_filter)), 1)
                self.assertEqual(len(store.query_quality_overview(quality_filter)["annotations"]), 1)
                self.assertTrue(store.quality_summaries("public-api"))
                self.assertTrue(store.check_integrity()["ok"])
                store.delete_quality_annotation("public-api", annotation["id"])
                self.assertEqual(store.query_quality_annotations(quality_filter), [])

            edb_path = next((Path(path) / "sstables").glob("*.edb"))
            with EDBFile(edb_path) as edb:
                self.assertEqual(len(edb.channels()), 5)
                self.assertEqual(edb.read_int16(0, 0, 4), [1, -2, 3, -4])
                self.assertEqual(edb.read_float32(1, 0, 3), [1.5, -2.25, 3.75])
                self.assertEqual(edb.read_int24(2, 0, 3), [-8388608, 0, 8388607])
                self.assertEqual(edb.read_float64(3, 0, 3), [1.125, -2.5, 3.75])
                self.assertEqual(edb.read_int64(4, 0, 3), [-(1 << 40), 0, 1 << 40])

            with Storage(path) as store:
                store.delete_study("public-api")
                self.assertEqual(store.list_studies(), [])

if __name__ == "__main__":
    unittest.main()
