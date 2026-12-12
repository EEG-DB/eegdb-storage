"""Report parser tests: no benchmarking subprocesses required."""
import unittest
from benchmark import ResultStream, parse_result, summarize

class ReportTests(unittest.TestCase):
    def test_parse_units_and_scientific_notation(self):
        row = parse_result("BenchmarkCodec/sample/encode-4 12 1.25e+06 ns/op 2.0 MB/s 24 payload-B 0.5 payload/raw 8 B/op 1 allocs/op")
        self.assertEqual(row["iterations"], 12)
        self.assertEqual(row["metrics"]["ns/op"], 1250000)
        self.assertEqual(row["metrics"]["payload/raw"], 0.5)
        self.assertIsNone(parse_result("BenchmarkCodec/sample"))
        self.assertIsNone(parse_result("PASS"))

    def test_split_json_output_events(self):
        stream = ResultStream()
        self.assertEqual(stream.feed("BenchmarkRead/test\t"), [])
        rows = stream.feed(" 2 100 ns/op 8 B/op 1 allocs/op\nPASS\n")
        self.assertEqual(len(rows), 1)
        self.assertEqual(rows[0]["benchmark"], "BenchmarkRead/test")
        self.assertEqual(rows[0]["iterations"], 2)

    def test_summary_never_pools_datasets(self):
        rows = [{"dataset": dataset, "benchmark": "BenchmarkRead", "metrics": {"ns/op": value}} for dataset, value in [("a", 1), ("a", 3), ("b", 100)]]
        summary = summarize(rows)
        self.assertEqual(summary[0]["repeats"], 2)
        self.assertEqual(summary[0]["metrics"]["ns/op"], {"min": 1, "median": 2, "max": 3})
        self.assertEqual(summary[1]["metrics"]["ns/op"]["median"], 100)

if __name__ == "__main__":
    unittest.main()
