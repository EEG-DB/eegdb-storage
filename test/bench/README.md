# Storage 基准 / Storage benchmarks

统一入口、场景、计时边界和指标见 [基准指南](../../docs/BENCHMARK.md)。

See the [benchmark guide](../../docs/BENCHMARK.md) for the runner, workloads, timing boundaries and metrics.

```bash
go test ./test/bench -run '^$' -bench '^BenchmarkStorage' -benchtime=1x -cpu=1
python3 scripts/benchmark.py --output /tmp/storage-benchmark --count 3
```

合成数据固定且可重复；使用 `--input FILE` 或 `--edf-dir DIR` 提供真实 EDF/BDF。输入和运行结果不提交到仓库。

Synthetic data is deterministic. Use `--input FILE` or `--edf-dir DIR` for real EDF/BDF input. Keep recordings and run outputs outside version control.
