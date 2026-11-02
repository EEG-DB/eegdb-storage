import os
import tempfile
import unittest

from eegdb_storage import Storage


@unittest.skipUnless(os.environ.get("EEGDB_STORAGE_LIB"), "build the native library first")
class StorageTest(unittest.TestCase):
    def test_write_flush_reopen_read(self):
        with tempfile.TemporaryDirectory() as path:
            with Storage(path) as store:
                store.create_study({
                    "study_id": "python-test",
                    "name": "Python test",
                    "channels": [{"channel_id": 0, "label": "C3", "sample_rate": 256, "data_type": 1},
                                 {"channel_id": 1, "label": "F3", "sample_rate": 256, "data_type": 3}],
                })
                store.write_int16("python-test", 0, 0, [1, -2, 3, -4])
                store.write_float32("python-test", 1, 0, [1.5, -2.25, 3.75])
                store.append_events("python-test", [{"type": "marker", "onset_us": 100, "channel_id": 65535, "code": "stim-A"}])
                self.assertEqual(store.read_int16("python-test", 0, 0, 4), [1, -2, 3, -4])
                self.assertEqual(store.read_float32("python-test", 1, 0, 3), [1.5, -2.25, 3.75])
                store.flush("python-test")
            with Storage(path) as store:
                self.assertEqual(store.read_int16("python-test", 0, 0, 4), [1, -2, 3, -4])
                self.assertEqual(store.read_float32("python-test", 1, 0, 3), [1.5, -2.25, 3.75])
                self.assertEqual(store.list_studies(), ["python-test"])
                self.assertEqual(store.get_study("python-test")["name"], "Python test")
                self.assertEqual([event["code"] for event in store.query_events("python-test", {"code_prefix": "stim-"})], ["stim-A"])

    def test_invalid_sample_is_rejected(self):
        with tempfile.TemporaryDirectory() as path, Storage(path) as store:
            with self.assertRaises(ValueError):
                store.write_int16("x", 0, 0, [32768])
            with self.assertRaises(ValueError):
                store.write_float32("x", 1, 0, [float("nan")])


if __name__ == "__main__":
    unittest.main()
