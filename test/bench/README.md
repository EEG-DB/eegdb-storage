# Storage 基准

[English](README.en.md)

此目录包含测试用 EDF/BDF 解析与导入器。场景、计时边界和指标见 [基准指南](../../docs/zh-CN/benchmarks/README.md)。

```bash
# 从仓库根目录运行整文件压缩对比
python3 scripts/benchmark.py /data/recordings

# Go 存储基准
go test ./test/bench -run '^$' -bench '^BenchmarkStorage' -benchtime=1x -cpu=1
python3 scripts/benchmark.py --output /tmp/storage-benchmark --count 3
```

整文件对比只扫描目录的直接子文件，首次运行需要安装 Python `lz4` 和 `zstandard` 包，安装命令见基准指南。Go 基准使用固定的合成数据，也可通过 `--input FILE` 或 `--edf-dir DIR` 提供真实 EDF/BDF。输入和运行结果不提交到仓库。
