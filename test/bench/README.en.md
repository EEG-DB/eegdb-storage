# Storage benchmarks

[简体中文](README.md)

EDF/BDF parsing and import in this directory serve benchmark fixtures. See the [benchmark guide](../../docs/en/benchmarks/README.md) for the runner, workloads, timing boundaries and metrics.

```bash
# Whole-file comparison from the repository root
python3 scripts/benchmark.py /data/recordings

# Go storage benchmarks
go test ./test/bench -run '^$' -bench '^BenchmarkStorage' -benchtime=1x -cpu=1
python3 scripts/benchmark.py --output /tmp/storage-benchmark --count 3
```

The whole-file comparison scans immediate directory entries and requires the Python `lz4` and `zstandard` packages; see the benchmark guide for setup. The Go benchmarks use deterministic synthetic data or accept real EDF/BDF via `--input FILE` and `--edf-dir DIR`. Keep recordings and run outputs outside version control.
