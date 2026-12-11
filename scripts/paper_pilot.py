#!/usr/bin/env python3
"""Reproducible exploratory EDF compression and EDB range-read experiment.

Inputs may be replaced with public EDF recordings without changing this script.
The two underlying benchmarks have different timing boundaries; their times
must not be compared as if they measured the same operation.
"""

from __future__ import annotations

import argparse
import csv
import hashlib
import json
import os
from pathlib import Path
import platform
import re
import subprocess
import sys
import tempfile
from datetime import datetime, timezone


REPO = Path(__file__).resolve().parents[1]
CODEC = REPO.parent / "eegdb-codec"
ARCHIVE_PATTERN = re.compile(r"ARCHIVE_RESULT (\{.*\})")
ESTIMATE_PATTERN = re.compile(r"ESTIMATE_RESULT (\{.*\})")


def sha256(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        for block in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(block)
    return digest.hexdigest()


def command_output(*args: str, cwd: Path = REPO) -> str:
    completed = subprocess.run(args, cwd=cwd, text=True, capture_output=True, check=True)
    return completed.stdout.strip()


def optional_output(*args: str) -> str | None:
    try:
        return command_output(*args)
    except (OSError, subprocess.CalledProcessError):
        return None


def host_resources(output: Path) -> dict[str, object]:
    cpu_model = None
    cpu_governor = None
    for line in Path("/proc/cpuinfo").read_text(encoding="utf-8").splitlines():
        if line.startswith("model name"):
            cpu_model = line.partition(":")[2].strip()
            break
    governor = Path("/sys/devices/system/cpu/cpu0/cpufreq/scaling_governor")
    if governor.exists():
        cpu_governor = governor.read_text(encoding="ascii").strip()
    memory = {}
    for line in Path("/proc/meminfo").read_text(encoding="ascii").splitlines():
        if line.startswith(("MemTotal:", "SwapTotal:")):
            key, value = line.split(":", 1)
            memory[key + "_kib"] = int(value.strip().split()[0])
    disk = os.statvfs(output)
    return {"cpu_model": cpu_model, "cpu_governor": cpu_governor, **memory,
            "filesystem_available_B": disk.f_bavail * disk.f_frsize,
            "filesystem_type": optional_output("findmnt", "-no", "FSTYPE", "--target", str(output)),
            "filesystem_source": optional_output("findmnt", "-no", "SOURCE", "--target", str(output)),
            "docker_server_version": optional_output("docker", "info", "--format", "{{.ServerVersion}}")}


def git_state(directory: Path) -> dict[str, object]:
    diff = subprocess.run(["git", "diff", "--binary", "HEAD"], cwd=directory,
                          capture_output=True, check=True).stdout
    untracked = command_output("git", "ls-files", "--others", "--exclude-standard",
                               cwd=directory).splitlines()
    untracked_digest = hashlib.sha256()
    for name in sorted(untracked):
        file = directory / name
        if file.is_file():
            untracked_digest.update(name.encode("utf-8"))
            untracked_digest.update(sha256(file).encode("ascii"))
    return {
        "commit": command_output("git", "rev-parse", "HEAD", cwd=directory),
        "dirty": bool(diff or untracked),
        "tracked_diff_sha256": hashlib.sha256(diff).hexdigest(),
        "untracked_files_sha256": untracked_digest.hexdigest(),
    }


def run_logged(args: list[str], cwd: Path, log: Path, env: dict[str, str]) -> str:
    with log.open("w", encoding="utf-8") as stream:
        stream.write("command: " + " ".join(args) + "\n\n")
        stream.flush()
        completed = subprocess.run(args, cwd=cwd, env=env, text=True,
                                   stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
        stream.write(completed.stdout)
    if completed.returncode:
        raise RuntimeError(f"command failed ({completed.returncode}); see {log}")
    return completed.stdout


def load_inputs(paths: list[Path], manifest: Path | None) -> list[dict[str, str]]:
    rows = [{"id": path.stem, "path": str(path), "provenance": "unverified"}
            for path in paths]
    if manifest:
        with manifest.open(newline="", encoding="utf-8-sig") as stream:
            reader = csv.DictReader(stream)
            if not {"id", "path"}.issubset(reader.fieldnames or []):
                raise ValueError("manifest requires id,path columns")
            for row in reader:
                source = Path(row["path"])
                if not source.is_absolute():
                    source = manifest.parent / source
                rows.append({"id": row["id"], "path": str(source),
                             "provenance": row.get("provenance", "unverified")})
    if not rows:
        raise ValueError("provide EDF paths or --manifest")
    ids = set()
    for row in rows:
        name = row["id"]
        if not re.fullmatch(r"[A-Za-z0-9_.-]+", name) or name in ids:
            raise ValueError(f"IDs must be unique and filename-safe: {name!r}")
        ids.add(name)
        source = Path(row["path"]).expanduser().resolve()
        if not source.is_file() or source.suffix.lower() != ".edf":
            raise ValueError(f"expected an EDF file: {source}")
        row["path"] = str(source)
    return rows


def write_csv(path: Path, rows: list[dict[str, object]]) -> None:
    if not rows:
        return
    columns = list(dict.fromkeys(key for row in rows for key in row))
    with path.open("w", encoding="utf-8", newline="") as stream:
        writer = csv.DictWriter(stream, fieldnames=columns)
        writer.writeheader()
        writer.writerows(rows)


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("edf", nargs="*", type=Path, help="EDF recordings")
    parser.add_argument("--manifest", type=Path,
                        help="CSV with id,path,provenance; paths relative to CSV")
    parser.add_argument("--output", type=Path, required=True, help="new result directory")
    parser.add_argument("--repeats", type=int, default=1,
                        help="independent repeated runs per recording (default: 1)")
    parser.add_argument("--gomaxprocs", type=int, default=4)
    parser.add_argument("--hdf5-python", type=Path,
                        help="Python interpreter with pinned numpy/h5py; enables shared HDF5/EDB queries")
    parser.add_argument("--timescale", action="store_true",
                        help="run pinned TimescaleDB container against shared queries")
    parser.add_argument("--estimate-audit", action="store_true",
                        help="measure real codec decision estimate error and winner reuse")
    parser.add_argument("--influx", action="store_true",
                        help="run pinned InfluxDB 3 Core container against shared queries")
    parser.add_argument("--influx-parquet-snapshot", action="store_true",
                        help="use and record an accelerated Influx Parquet snapshot configuration")
    parser.add_argument("--influx-query-limit-per-group", type=int, default=0,
                        help="development-only Influx query cap; 0 runs all")
    parser.add_argument("--influx-max-window-seconds", type=int, default=0,
                        help="development-only Influx duration cap; 0 includes full record")
    args = parser.parse_args()
    if args.repeats < 1 or args.gomaxprocs < 1:
        parser.error("--repeats and --gomaxprocs must be positive")
    if (args.timescale or args.influx) and not args.hdf5_python:
        parser.error("--timescale and --influx require --hdf5-python for shared queries")
    if args.influx_parquet_snapshot and not args.influx:
        parser.error("--influx-parquet-snapshot requires --influx")
    inputs = load_inputs(args.edf, args.manifest.resolve() if args.manifest else None)
    output = args.output.resolve()
    output.mkdir(parents=True, exist_ok=False)
    env = os.environ.copy()
    env["GOMAXPROCS"] = str(args.gomaxprocs)
    env.setdefault("GOCACHE", str(Path(tempfile.gettempdir()) / "eegdb-paper-gocache"))
    metadata: dict[str, object] = {
        "created_utc": datetime.now(timezone.utc).isoformat(),
        "protocol": "paper-pilot-v1",
        "platform": platform.platform(),
        "machine": platform.machine(),
        "logical_cpus": os.cpu_count(),
        "host_resources": host_resources(output),
        "go_version": command_output("go", "version"),
        "python_version": platform.python_version(),
        "gomaxprocs": args.gomaxprocs,
        "repeats": args.repeats,
        "influx_parquet_snapshot": args.influx_parquet_snapshot,
        "storage_git": git_state(REPO),
        "codec_git": git_state(CODEC),
        "inputs": [],
        "timing_note": "comparison.json and ARCHIVE_RESULT use different timing boundaries",
    }
    metadata_path = output / "run.json"
    for item in inputs:
        source = Path(item["path"])
        metadata["inputs"].append({**item, "bytes": source.stat().st_size,
                                   "sha256": sha256(source)})
    metadata_path.write_text(json.dumps(metadata, ensure_ascii=False, indent=2) + "\n",
                             encoding="utf-8")

    size_rows: list[dict[str, object]] = []
    query_rows: list[dict[str, object]] = []
    shared_query_rows: list[dict[str, object]] = []
    estimate_rows: list[dict[str, object]] = []
    if args.hdf5_python and not args.hdf5_python.resolve().is_file():
        parser.error("--hdf5-python must be a Python executable")
    for item in inputs:
        source = Path(item["path"])
        for repeat in range(1, args.repeats + 1):
            folder = output / item["id"] / f"run-{repeat:02d}"
            folder.mkdir(parents=True)
            print(f"[{item['id']} {repeat}/{args.repeats}] compression comparison", flush=True)
            run_logged([sys.executable, str(REPO / "scripts/benchmark_edf_comparison.py"),
                        str(source), "--output", str(folder / "comparison")],
                       REPO, folder / "comparison.log", env)
            comparison = json.loads((folder / "comparison/comparison.json").read_text(encoding="utf-8"))
            for row in comparison["comparison_rows"]:
                if row["method"] in {"candidate-signal-encoding-full",
                                     "candidate-signal-encoding-1min"}:
                    continue  # Projected candidate bytes are not physical files.
                size_rows.append({"dataset": item["id"], "repeat": repeat,
                                  "source_B": comparison["source_bytes"], **row})

            print(f"[{item['id']} {repeat}/{args.repeats}] EDB range-query benchmark", flush=True)
            with tempfile.TemporaryDirectory(prefix="eegdb-paper-edf-") as temporary:
                link = Path(temporary) / source.name
                link.symlink_to(source)
                query_env = dict(env, EEGDB_BENCH_EDF_DIR=temporary,
                                 EEGDB_BENCH_ARCHIVE_MODES="auto-base")
                result = run_logged(["go", "test", "./internal/sstable",
                                     "-run", "^TestRealArchiveBenchmark$",
                                     "-count=1", "-timeout=45m", "-v"],
                                    REPO, folder / "archive.log", query_env)
            matches = ARCHIVE_PATTERN.findall(result)
            if len(matches) != 1:
                raise RuntimeError(f"expected one ARCHIVE_RESULT, got {len(matches)}; see {folder / 'archive.log'}")
            report = json.loads(matches[0])
            if not report.get("round_trip"):
                raise RuntimeError(f"round-trip check failed: {folder / 'archive.log'}")
            query_rows.append({"dataset": item["id"], "repeat": repeat, **report})
            if args.estimate_audit:
                with source.open("rb") as stream:
                    header = stream.read(256)
                source_signals = int(header[252:256].decode("ascii").strip())
                duration = comparison["duration_seconds"]
                estimate_window = 10 if duration <= 10 else 60 if source_signals >= 32 and duration >= 60 else 30 if duration >= 30 else 10
                with tempfile.TemporaryDirectory(prefix="eegdb-paper-estimate-") as temporary:
                    (Path(temporary) / source.name).symlink_to(source)
                    estimate_env = dict(env, EEGDB_BENCH_EDF_DIR=temporary,
                                        EEGDB_BENCH_WINDOW_SECONDS=str(estimate_window))
                    result = run_logged(["go", "test", "./test/bench", "-run",
                                         "^TestRealEstimateAudit$", "-count=1", "-timeout=30m", "-v"],
                                        CODEC, folder / "estimate.log", estimate_env)
                matches = ESTIMATE_PATTERN.findall(result)
                if len(matches) != 2:
                    raise RuntimeError(f"expected two ESTIMATE_RESULT rows; see {folder / 'estimate.log'}")
                for match in matches:
                    estimate_rows.append({"dataset": item["id"], "repeat": repeat,
                                          **json.loads(match)})
            if args.hdf5_python:
                print(f"[{item['id']} {repeat}/{args.repeats}] shared HDF5/EDB queries", flush=True)
                query_manifest = folder / "shared-queries.json"
                for chunk_seconds in (10, 60):
                    h5_file = folder / f"signal-{chunk_seconds}s.h5"
                    run_logged([str(args.hdf5_python.absolute()),
                                str(REPO / "scripts/paper_hdf5.py"), str(source),
                                "--output", str(h5_file), "--queries", str(query_manifest),
                                "--chunk-seconds", str(chunk_seconds)], REPO,
                               folder / f"hdf5-{chunk_seconds}s.log", env)
                    h5_report = json.loads(h5_file.with_suffix(".json").read_text(encoding="utf-8"))
                    for query_result in h5_report["query_results"]:
                        shared_query_rows.append({"dataset": item["id"], "repeat": repeat,
                                                  "system": "hdf5", "config": f"gzip4-shuffle-{chunk_seconds}s",
                                                  "file_B": h5_report["hdf5_B"], **query_result})
                edb_files = list((folder / "comparison/eegdb-1min/edb").glob("*/smallest/*.edb"))
                if len(edb_files) != 1:
                    raise RuntimeError(f"expected one smallest EDB, got {len(edb_files)}")
                edb_report_path = folder / "shared-edb-queries.json"
                run_logged(["go", "run", "./cmd/paper-edb-query",
                            "--edb", str(edb_files[0]), "--queries", str(query_manifest),
                            "--output", str(edb_report_path)], REPO,
                           folder / "shared-edb-queries.log", env)
                edb_report = json.loads(edb_report_path.read_text(encoding="utf-8"))
                for query_result in edb_report["query_results"]:
                    shared_query_rows.append({"dataset": item["id"], "repeat": repeat,
                                              "system": "edb", "config": "smallest-60s",
                                              "file_B": edb_report["edb_B"], **query_result})
                if args.timescale:
                    timescale_dir = folder / "timescale"
                    run_logged([str(args.hdf5_python.absolute()),
                                str(REPO / "scripts/paper_timescale_container.py"), str(source),
                                "--queries", str(query_manifest), "--output", str(timescale_dir)],
                               REPO, folder / "timescale.log", env)
                    timescale = json.loads((timescale_dir / "timescale.json").read_text(encoding="utf-8"))
                    for mode in timescale["results"]:
                        for query_result in mode["query_results"]:
                            shared_query_rows.append({"dataset": item["id"], "repeat": repeat,
                                                      "system": "timescale",
                                                      "config": "compressed" if mode["compressed"] else "row",
                                                      "file_B": mode["hypertable_B"], **query_result})
                if args.influx:
                    influx_dir = folder / "influx"
                    influx_command = [str(args.hdf5_python.absolute()),
                                str(REPO / "scripts/paper_influx_container.py"), str(source),
                                "--queries", str(query_manifest), "--output", str(influx_dir),
                                "--query-limit-per-group", str(args.influx_query_limit_per_group),
                                "--max-window-seconds", str(args.influx_max_window_seconds)]
                    if args.influx_parquet_snapshot:
                        influx_command.append("--parquet-snapshot")
                    run_logged(influx_command,
                               REPO, folder / "influx.log", env)
                    influx = json.loads((influx_dir / "influx.json").read_text(encoding="utf-8"))
                    for query_result in influx["query_results"]:
                        shared_query_rows.append({"dataset": item["id"], "repeat": repeat,
                                                  "system": "influx3",
                                                  "config": "accelerated-parquet-snapshot" if args.influx_parquet_snapshot else "default-hot-buffer",
                                                  "storage_dir_B": influx["storage_dir_B_after_stop"],
                                                  "parquet_B": influx["parquet_B_after_stop"],
                                                  **query_result})
            write_csv(output / "size_results.csv", size_rows)
            write_csv(output / "archive_results.csv", query_rows)
            write_csv(output / "shared_query_results.csv", shared_query_rows)
            write_csv(output / "estimate_results.csv", estimate_rows)

    lines = ["# EDF pilot experiment", "",
             f"Datasets: {len(inputs)}; runs per dataset: {args.repeats}.",
             "All byte counts and raw logs are retained under each dataset/run directory.",
             "The comparison script fixes 60-second EDB windows. The archive query test uses",
             "the EDF-derived 10/30/60-second window and the `smallest` codec policy.",
             "These are separate experiments; their EDB sizes must not be paired as one run.",
             "File compression times exclude EDF parsing and EDB writing; EDB import times include both.",
             "Archive write times exclude EDF parsing and verification. Query percentiles are",
             "warm-cache, one-second, single-channel reads from the EDB reader (512 measured queries).",
             "Do not interpret these pilot measurements as cross-system performance rankings.", "",
             "- `run.json`: hashes, versions, parameters, input paths and provenance labels.",
             "- `size_results.csv`: physical file sizes; excludes projected codec candidates.",
             "- `archive_results.csv`: EDB size, write time and range-query percentiles.", ""]
    if args.hdf5_python:
        lines.extend(["- `shared_query_results.csv`: EDB and HDF5 against identical query IDs and sample indices.", ""])
    if args.estimate_audit:
        lines.extend(["- `estimate_results.csv`: estimator error on comparable explored chunks and cache reuse.", ""])
    lines.extend(["## Per-record observations", "",
                  "| EDF | EDB best/source, fixed 60 s | Zstd whole EDF/source | "
                  "EDB auto window/raw samples | 1 s query P50/P95 (µs) |",
                  "|---|---:|---:|---:|---:|"])
    for item in inputs:
        name = item["id"]
        edb = next(row for row in size_rows if row["dataset"] == name
                   and row["repeat"] == 1 and row["method"] == "eegdb-1min-blocks"
                   and row["mode"] == "best")
        zstd = next(row for row in size_rows if row["dataset"] == name
                    and row["repeat"] == 1 and row["method"] == "standalone-zstd-full-edf")
        archive = next(row for row in query_rows if row["dataset"] == name
                       and row["repeat"] == 1)
        lines.append(f"| {name} | {float(edb['ratio_of_original_percent']):.2f}% | "
                     f"{float(zstd['ratio_of_original_percent']):.2f}% | "
                     f"{100 * int(archive['edb_B']) / int(archive['raw_B']):.2f}% | "
                     f"{float(archive['query_p50_us']):.1f}/{float(archive['query_p95_us']):.1f} |")
    lines.extend(["", "Percentages in the second and third columns share the EDF source-file denominator. "
                  "The fourth column uses raw digital sample bytes; it is a separate experiment.", ""])
    (output / "README.md").write_text("\n".join(lines), encoding="utf-8")
    print(f"Results: {output}")
    return 0


if __name__ == "__main__":
    try:
        raise SystemExit(main())
    except (OSError, ValueError, RuntimeError, subprocess.CalledProcessError) as exc:
        print(f"error: {exc}", file=sys.stderr)
        raise SystemExit(1)
