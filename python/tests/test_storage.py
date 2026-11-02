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
                store.flush("python-test")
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


if __name__ == "__main__":
    unittest.main()
