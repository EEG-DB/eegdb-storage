#!/usr/bin/env python3
"""Run the repository's Go benchmarks and retain reproducible measurements."""
from __future__ import annotations

import argparse
import csv
import hashlib
import json
import os
from pathlib import Path
import platform
import statistics
import subprocess
import sys
from datetime import datetime, timezone

ROOT = Path(__file__).resolve().parents[1]
LAYER = "storage"


def capture(*args: str) -> str:
    return subprocess.check_output(args, cwd=ROOT, text=True).strip()


def sha256(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def parse_result(line: str) -> dict | None:
    fields = line.split()
    if len(fields) < 4 or not fields[0].startswith("Benchmark") or not fields[1].isdigit():
        return None
    if (len(fields) - 2) % 2:
        return None
    metrics = {}
    try:
        for index in range(2, len(fields), 2):
            metrics[fields[index + 1]] = float(fields[index])
    except ValueError:
        return None
    if "ns/op" not in metrics:
        return None
    return {"benchmark": fields[0], "iterations": int(fields[1]), "metrics": metrics}


class ResultStream:
    """Go JSON output events can split one benchmark line across events."""
    def __init__(self):
        self.pending = ""

    def feed(self, text: str) -> list[dict]:
        self.pending += text
        lines = self.pending.split("\n")
        self.pending = lines.pop()
        return [row for line in lines if (row := parse_result(line)) is not None]


def summarize(rows: list[dict]) -> list[dict]:
    grouped: dict[tuple[str, str], list[dict]] = {}
    for row in rows:
        grouped.setdefault((row["dataset"], row["benchmark"]), []).append(row)
    result = []
    for (dataset, benchmark), samples in sorted(grouped.items()):
        metrics = {}
        for unit in sorted(set().union(*(s["metrics"].keys() for s in samples))):
            values = [s["metrics"][unit] for s in samples if unit in s["metrics"]]
            metrics[unit] = {"min": min(values), "median": statistics.median(values), "max": max(values)}
        result.append({"dataset": dataset, "benchmark": benchmark, "repeats": len(samples), "metrics": metrics})
    return result


def main() -> int:
    if len(sys.argv) > 1 and not sys.argv[1].startswith("-"):
        from file_compression import run
        return run()
    parser = argparse.ArgumentParser(description=__doc__, epilog="File comparison: python3 scripts/benchmark.py DIRECTORY [--count N] [--output DIR]")
    parser.add_argument("--output", type=Path, required=True, help="new output directory; never overwritten")
    parser.add_argument("--input", type=Path, action="append", default=[], help="EDF/BDF file; repeat for multiple inputs")
    parser.add_argument("--edf-dir", type=Path, help="directory of EDF/BDF files (case insensitive)")
    parser.add_argument("--count", type=int, default=3, help="benchmark repetitions within one Go process")
    parser.add_argument("--benchtime", default="200ms" if LAYER == "codec" else "1x")
    parser.add_argument("--cpu", type=int, default=1, help="Go GOMAXPROCS during measurements")
    parser.add_argument("--filter", default="^BenchmarkCodec" if LAYER == "codec" else "^BenchmarkStorage")
    parser.add_argument("--flush-window", choices=("1s", "10s", "30s", "60s", "auto"), default="auto",
                        help="write/read/compaction storage window cap, auto uses the engine default (60s)")
    parser.add_argument("--timeout", default="30m")
    args = parser.parse_args()
    if args.count < 1 or args.cpu < 1:
        parser.error("--count and --cpu must be positive")
    paths = args.input[:]
    if args.edf_dir:
        if not args.edf_dir.is_dir():
            parser.error("--edf-dir must be a directory")
        discovered = sorted(p for p in args.edf_dir.iterdir() if p.is_file() and p.suffix.lower() in {".edf", ".bdf"})
        if not discovered:
            parser.error("--edf-dir contains no EDF/BDF files")
        paths += discovered
    resolved = []
    for path in paths:
        path = path.resolve()
        if not path.is_file() or path.suffix.lower() not in {".edf", ".bdf"}:
            parser.error(f"invalid EDF/BDF input: {path}")
        if path not in resolved:
            resolved.append(path)
    output = args.output.resolve()
    if output.exists():
        parser.error("output directory already exists; choose a new directory")
    output.mkdir(parents=True)
    command = ["go", "test", "-json", "./test/bench", "-run", "^$", "-bench", args.filter,
               "-benchmem", f"-benchtime={args.benchtime}", f"-count={args.count}",
               f"-cpu={args.cpu}", f"-timeout={args.timeout}", "-args", f"-flush-window={args.flush_window}"]
    datasets = [{"id": "synthetic", "fixture": "deterministic-v1"}] if not resolved else [
        {"id": f"{index:03d}-{path.name}", "path": str(path), "bytes": path.stat().st_size, "sha256": sha256(path)}
        for index, path in enumerate(resolved, 1)]
    metadata = {
        "schema_version": 1, "layer": LAYER, "status": "running", "started_at": datetime.now(timezone.utc).isoformat(),
        "git_commit": capture("git", "rev-parse", "HEAD"), "git_status": capture("git", "status", "--porcelain"),
        "platform": platform.platform(), "processor": platform.processor(),
        "go_env": json.loads(capture("go", "env", "-json", "GOOS", "GOARCH", "GOVERSION", "CGO_ENABLED", "GOWORK")),
        "modules": capture("go", "list", "-m", "all"), "command": command, "datasets": datasets,
        "count": args.count, "benchtime": args.benchtime, "gomaxprocs": args.cpu,
        "cache_policy": "warm OS cache; no cache eviction; storage reads use flushed and reopened databases",
        "allocation_scope": "Go allocations only; native allocations and process RSS are not measured",
    }
    if Path("/proc/cpuinfo").is_file():
        metadata["cpu_info"] = next((line.split(":", 1)[1].strip() for line in Path("/proc/cpuinfo").read_text().splitlines() if line.startswith("model name")), "")
    # Record every local main module when a Go workspace replaces pinned versions.
    decoder = json.JSONDecoder()
    remaining = capture("go", "list", "-m", "-json")
    sources = []
    while remaining.strip():
        module, end = decoder.raw_decode(remaining.lstrip())
        remaining = remaining.lstrip()[end:]
        directory = module.get("Dir")
        if directory:
            def git(*arguments):
                return subprocess.check_output(["git", "-C", directory, *arguments], text=True).strip()
            sources.append({"module": module["Path"], "directory": directory, "commit": git("rev-parse", "HEAD"), "status": git("status", "--porcelain"), "diff_sha256": hashlib.sha256(git("diff", "HEAD").encode()).hexdigest()})
    metadata["local_modules"] = sources
    workfile = metadata["go_env"].get("GOWORK", "")
    if workfile and workfile != "off" and Path(workfile).is_file():
        metadata["go_workspace"] = Path(workfile).read_text()
    metadata_path = output / "metadata.json"
    def save_metadata():
        metadata_path.write_text(json.dumps(metadata, indent=2, ensure_ascii=False) + "\n")
    save_metadata()
    rows = []
    try:
        for index, dataset in enumerate(datasets):
            env = os.environ.copy()
            env.pop("EEGDB_BENCH_INPUT", None)
            if "path" in dataset:
                env["EEGDB_BENCH_INPUT"] = dataset["path"]
            env["GOMAXPROCS"] = str(args.cpu)
            before = len(rows)
            result_stream = ResultStream()
            with (output / f"{index:03d}.events.jsonl").open("w") as events, (output / f"{index:03d}.log").open("w") as log:
                process = subprocess.Popen(command, cwd=ROOT, env=env, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
                assert process.stdout is not None
                for line in process.stdout:
                    events.write(line)
                    try:
                        event = json.loads(line)
                        message = event.get("Output", "")
                    except json.JSONDecodeError:
                        message = line
                    log.write(message)
                    print(message, end="", flush=True)
                    for row in result_stream.feed(message):
                        row["dataset"] = dataset["id"]
                        rows.append(row)
                returncode = process.wait()
            if "path" in dataset and sha256(Path(dataset["path"])) != dataset["sha256"]:
                raise RuntimeError(f"input changed during benchmark: {dataset['path']}")
            if returncode:
                raise RuntimeError(f"benchmark failed for {dataset['id']} (exit {returncode}); see raw log")
            if before == len(rows):
                raise RuntimeError(f"no benchmark measurements for {dataset['id']}; filter matched nothing or all cases skipped")
        summary = summarize(rows)
        if any(row["repeats"] != args.count for row in summary):
            raise RuntimeError("incomplete repetitions; inspect raw logs")
        (output / "results.json").write_text(json.dumps({"schema_version": 1, "rows": rows, "summary": summary}, indent=2) + "\n")
        units = sorted(set().union(*(row["metrics"].keys() for row in rows)))
        with (output / "results.csv").open("w", newline="") as file:
            writer = csv.DictWriter(file, fieldnames=["dataset", "benchmark", "iterations"] + units)
            writer.writeheader()
            for row in rows:
                writer.writerow({"dataset": row["dataset"], "benchmark": row["benchmark"], "iterations": row["iterations"], **row["metrics"]})
        with (output / "summary.csv").open("w", newline="") as file:
            writer = csv.writer(file)
            writer.writerow(["dataset", "benchmark", "repeats", "metric", "min", "median", "max"])
            for row in summary:
                for unit, values in row["metrics"].items():
                    writer.writerow([row["dataset"], row["benchmark"], row["repeats"], unit, values["min"], values["median"], values["max"]])
        metadata["status"] = "passed"
    except Exception as exc:
        metadata["status"] = "failed"
        metadata["error"] = str(exc)
        print(str(exc), file=sys.stderr)
    finally:
        metadata["finished_at"] = datetime.now(timezone.utc).isoformat()
        save_metadata()
    return 0 if metadata["status"] == "passed" else 1


if __name__ == "__main__":
    raise SystemExit(main())
