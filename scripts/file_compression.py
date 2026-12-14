"""Compare whole-file compression with persisted EEGDB imports."""
import argparse
import csv
import gzip
import hashlib
import json
import lzma
import os
import platform
import shutil
import statistics
import subprocess
import sys
import tempfile
from datetime import datetime, timezone
from pathlib import Path
from time import perf_counter_ns

from benchmark import ROOT, capture, sha256


def measure_file(source, target, name, opener, options):
    start = perf_counter_ns()
    with source.open("rb") as src, opener(target, "wb", **options) as dst:
        shutil.copyfileobj(src, dst, 1024 * 1024)
    elapsed = perf_counter_ns() - start
    result = measure_read(target, opener, name)
    result["write_ns"] = elapsed
    return result


def measure_read(path, opener, name):
    start = perf_counter_ns()
    with opener(path, "rb") as stream:
        data = stream.read()
    elapsed = perf_counter_ns() - start
    return dict(method=name, compressed_bytes=path.stat().st_size, write_ns=None,
                read_ns=elapsed, digest=hashlib.sha256(data).hexdigest())


def metrics(dataset, method, original, compressed, write_ns, read_ns):
    return dict(dataset=dataset, method=method, original_bytes=original,
                compressed_bytes=compressed, ratio=original / compressed,
                saving_pct=100 * (1 - compressed / original),
                write_s=write_ns / 1e9 if write_ns else None,
                write_MB_s=original * 1000 / write_ns if write_ns else None,
                read_s=read_ns / 1e9, read_MB_s=original * 1000 / read_ns)


def report(output, datasets, rows, count):
    groups = {}
    for row in rows:
        groups.setdefault((row["dataset"], row["method"]), []).append(row)
    details = []
    totals = {}
    for (name, method), samples in groups.items():
        if len(samples) != count:
            raise ValueError(f"incomplete repetitions: {name} {method}")
        values = [datasets[name]["bytes"]]
        for key in ("compressed_bytes", "write_ns", "read_ns"):
            values.append(statistics.median(s[key] for s in samples) if samples[0][key] is not None else 0)
        details.append(metrics(name, method, *values))
        total = totals.setdefault(method, [0] * 4)
        for i, value in enumerate(values):
            total[i] += value
    summary = [metrics("Total", method, *values) for method, values in totals.items()]
    for filename, records in [("summary.csv", summary), ("details.csv", details)]:
        with (output / filename).open("w", newline="") as stream:
            writer = csv.DictWriter(stream, fieldnames=list(records[0]))
            writer.writeheader()
            writer.writerows(records)
    (output / "results.json").write_text(json.dumps(dict(rows=rows, details=details, summary=summary),
                                                   ensure_ascii=False, indent=2))
    lines = ["# 文件压缩对比", "",
             f"共 {len(datasets)} 个文件，每项 {count} 次取中位数。汇总按文件累加字节与耗时，速度以原始文件大小计算，1 MB = 10⁶ 字节。",
             "原始行计完整文件读取。通用算法计整文件压缩写出与解压，校验 SHA-256。EEGDB 计导入和重开后全通道读取，逐点校验数字信号。校验在计时外。",
             "EDB 仅统计有效文件，导入窗口固定 10 秒，共享 Huffman 关闭。未清空系统缓存。"]
    def number(value):
        return "—" if value is None else f"{value:.4f}"
    def table(title, records):
        lines.extend(["", f"## {title}", "", "|方法|原始 MB|结果 MB|倍率|节省|写入 s|写入 MB/s|读取 s|读取 MB/s|",
                      "|---|---:|---:|---:|---:|---:|---:|---:|---:|"])
        for r in records:
            lines.append(f"|{r['method']}|{r['original_bytes']/1e6:.3f}|{r['compressed_bytes']/1e6:.3f}|"
                         f"{r['ratio']:.2f}×|{r['saving_pct']:.2f}%|{number(r['write_s'])}|"
                         f"{number(r['write_MB_s'])}|{number(r['read_s'])}|{r['read_MB_s']:.2f}|")
    table("目录汇总", summary)
    for name in datasets:
        table(name, [r for r in details if r["dataset"] == name])
    (output / "report.md").write_text("\n".join(lines) + "\n")


def run():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directory", type=Path)
    parser.add_argument("--output", type=Path)
    parser.add_argument("--count", type=int, default=3)
    args = parser.parse_args()
    if not args.directory.is_dir() or args.count < 1:
        parser.error("expected an existing directory and positive --count")
    files = sorted(p for p in args.directory.absolute().iterdir()
                   if p.is_file() and p.suffix.lower() in (".edf", ".bdf"))
    if not files:
        parser.error("no EDF/BDF files directly in directory")
    sys.path.append(str(ROOT / "scripts/.benchmark-deps"))
    try:
        import lz4.frame
        import zstandard
    except ImportError:
        parser.error("install with python3 -m pip install --target scripts/.benchmark-deps lz4 zstandard")
    methods = [
        ("LZ4", lz4.frame.open, {}),
        ("Gzip", gzip.open, {"compresslevel": 6}),
        ("Zstd", zstandard.open, {"cctx": zstandard.ZstdCompressor(level=3)}),
        ("Zstd-19", zstandard.open, {"cctx": zstandard.ZstdCompressor(level=19)}),
        ("XZ", lzma.open, {"preset": 6}),
    ]
    output = args.output or ROOT / "benchmark-results" / datetime.now().strftime("%Y%m%d-%H%M%S-%f")
    if output.exists():
        parser.error("output directory already exists")
    datasets = {p.name: dict(path=str(p), bytes=p.stat().st_size, sha256=sha256(p)) for p in files}
    command = ["go", "test", "./test/bench", "-run", "^TestFileCompression$", "-cpu=1",
               f"-count={args.count}", "-timeout=120m"]
    meta = dict(status="running", started_at=datetime.now(timezone.utc).isoformat(),
                git_commit=capture("git", "rev-parse", "HEAD"), git_status=capture("git", "status", "--porcelain"),
                platform=platform.platform(), go=capture("go", "version"), python=sys.version,
                lz4=lz4.__version__, zstandard=zstandard.__version__, count=args.count,
                command=command, datasets=datasets, window_s=10, shared_huffman=False)
    output.mkdir(parents=True)
    print(output.resolve(), flush=True)
    rows = []
    try:
        for path in files:
            print(path.name, flush=True)
            expected = datasets[path.name]["sha256"]
            with tempfile.TemporaryDirectory() as temp:
                target = Path(temp) / "compressed"
                for i in range(args.count):
                    measurements = [measure_read(path, open, "Original")]
                    for name, opener, options in methods:
                        print(f"  {i+1}/{args.count} {name}", flush=True)
                        measurements.append(measure_file(path, target, name, opener, options))
                    for item in measurements:
                        if item.pop("digest") != expected:
                            raise ValueError(f"{path}: {item['method']} checksum mismatch")
                        rows.append(dict(dataset=path.name, repetition=i+1, **item))
                print("  EEGDB fast / balanced / smallest", flush=True)
                result = Path(temp) / "edb.jsonl"
                subprocess.run(command + ["-args", f"-compression-output={result}"], cwd=ROOT,
                               env=dict(os.environ, EEGDB_BENCH_INPUT=str(path), GOMAXPROCS="1"), check=True)
                records = result.read_text().splitlines()
                if len(records) != 3 * args.count:
                    raise ValueError(f"{path}: incomplete EEGDB measurements")
                for i, line in enumerate(records):
                    rows.append(dict(dataset=path.name, repetition=i//3+1, **json.loads(line)))
            if sha256(path) != expected:
                raise ValueError(f"{path}: input changed")
        report(output, datasets, rows, args.count)
        meta["status"] = "passed"
        return 0
    except Exception as exc:
        meta.update(status="failed", error=str(exc))
        print(exc, file=sys.stderr)
        return 1
    finally:
        meta["finished_at"] = datetime.now(timezone.utc).isoformat()
        (output / "metadata.json").write_text(json.dumps(meta, indent=2, ensure_ascii=False))
