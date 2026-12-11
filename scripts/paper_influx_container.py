#!/usr/bin/env python3
"""Run the pinned InfluxDB 3 Core comparison in its own local Docker container."""

from __future__ import annotations

import argparse
from datetime import datetime, timezone
import json
import os
from pathlib import Path
import re
import secrets
import subprocess
import sys
import time
from urllib import error, request


IMAGE = "influxdb:3.12.3-core"


def run(*args: str, check: bool = True) -> subprocess.CompletedProcess[str]:
    return subprocess.run(args, text=True, capture_output=True, check=check)


def disk_bytes(root: Path, suffix: str | None = None) -> int:
    return sum(path.stat().st_size for path in root.rglob("*")
               if path.is_file() and (suffix is None or path.suffix == suffix))


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("edf", type=Path)
    parser.add_argument("--queries", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True, help="new output directory")
    parser.add_argument("--query-limit-per-group", type=int, default=0,
                        help="development-only query cap; 0 runs all")
    parser.add_argument("--max-window-seconds", type=int, default=0,
                        help="development-only duration cap; 0 includes full record")
    parser.add_argument("--parquet-snapshot", action="store_true",
                        help="use a fast snapshot configuration and require Parquet before queries")
    args = parser.parse_args()
    output = args.output.resolve()
    output.mkdir(parents=True, exist_ok=False)
    data_dir = output / "influx-data"
    data_dir.mkdir()
    name = "eegdb-paper-influx-" + secrets.token_hex(5)
    image_id = run("docker", "image", "inspect", IMAGE, "--format", "{{.Id}}").stdout.strip()
    started_utc = datetime.now(timezone.utc).isoformat()
    container_started = False
    succeeded = False
    try:
        serve_args = ["influxdb3", "serve", "--node-id=paper-node", "--object-store=file",
                      "--data-dir=/var/lib/influxdb3/data", "--disable-package-management"]
        if args.parquet_snapshot:
            serve_args += ["--wal-files-per-snapshot=2", "--snapshotted-wal-files-to-keep=0",
                           "--force-snapshot-max-age=10s"]
        started = run("docker", "run", "-d", "--name", name,
                      "--memory=4g", "--cpus=4", "--shm-size=256m",
                      "--user", f"{os.getuid()}:{os.getgid()}",
                      "-p", "127.0.0.1::8181",
                      "-v", f"{data_dir}:/var/lib/influxdb3/data", IMAGE, *serve_args)
        container_started = True
        container_id = started.stdout.strip()
        port = int(run("docker", "port", name, "8181/tcp").stdout.strip().rsplit(":", 1)[1])
        url = f"http://127.0.0.1:{port}"
        for _ in range(120):
            state = run("docker", "inspect", name, "--format", "{{.State.Running}}", check=False)
            if state.returncode != 0 or state.stdout.strip() != "true":
                raise RuntimeError("InfluxDB container exited during startup")
            try:
                request.urlopen(url + "/ping", timeout=1).close()
                break
            except error.HTTPError as exc:
                if exc.code == 401:  # Auth is active; the HTTP server is ready.
                    break
                time.sleep(1)
            except OSError:
                time.sleep(1)
        else:
            raise RuntimeError("InfluxDB did not become ready")
        for _ in range(20):
            token_result = run("docker", "exec", name, "influxdb3", "create", "token",
                               "--admin", "--format", "json", check=False)
            if token_result.returncode == 0:
                break
            time.sleep(1)
        else:
            raise RuntimeError("could not create InfluxDB admin token")
        match = re.search(r"apiv3_[A-Za-z0-9_\-]+", token_result.stdout)
        if not match:
            raise RuntimeError("InfluxDB token output did not contain an apiv3 token")
        env = os.environ.copy()
        env["EEGDB_PAPER_INFLUX_TOKEN"] = match.group(0)
        report = output / "influx.json"
        bench_args = [sys.executable, str(Path(__file__).with_name("paper_influx.py")),
                                    str(args.edf.resolve()), "--queries", str(args.queries.resolve()),
                                    "--url", url, "--output", str(report),
                                    "--query-limit-per-group", str(args.query_limit_per_group),
                                    "--max-window-seconds", str(args.max_window_seconds)]
        if args.parquet_snapshot:
            bench_args += ["--require-parquet-dir", str(data_dir)]
        completed = subprocess.run(bench_args,
                                   env=env, text=True, capture_output=True)
        (output / "benchmark.log").write_text(completed.stdout + completed.stderr, encoding="utf-8")
        if completed.returncode:
            raise RuntimeError(f"InfluxDB benchmark failed; see {output / 'benchmark.log'}")
        succeeded = True
        print(report)
        return 0
    finally:
        if container_started:
            run("docker", "stop", name, check=False)
            logs = run("docker", "logs", name, check=False)
            (output / "container.log").write_text(logs.stdout + logs.stderr, encoding="utf-8")
            run("docker", "rm", name, check=False)
        if succeeded:
            report_data = json.loads((output / "influx.json").read_text(encoding="utf-8"))
            report_data["storage_dir_B_after_stop"] = disk_bytes(data_dir)
            report_data["parquet_B_after_stop"] = disk_bytes(data_dir, ".parquet")
            (output / "influx.json").write_text(json.dumps(report_data, indent=2) + "\n",
                                                 encoding="utf-8")
            metadata = {"image": IMAGE, "image_id": image_id, "container_id": container_id,
                        "started_utc": started_utc, "memory_limit": "4g", "cpu_limit": 4,
                        "serve_args": serve_args, "parquet_snapshot": args.parquet_snapshot,
                        "edf": str(args.edf.resolve()), "queries": str(args.queries.resolve())}
            (output / "container.json").write_text(json.dumps(metadata, indent=2) + "\n",
                                                   encoding="utf-8")


if __name__ == "__main__":
    try:
        raise SystemExit(main())
    except (subprocess.CalledProcessError, RuntimeError) as exc:
        print(f"error: {exc}", file=sys.stderr)
        raise SystemExit(1)
