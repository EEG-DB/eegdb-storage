#!/usr/bin/env python3
"""Run the TimescaleDB EDF benchmark in an isolated, versioned Docker container."""

from __future__ import annotations

import argparse
from datetime import datetime, timezone
import json
from pathlib import Path
import secrets
import subprocess
import sys
import time


IMAGE = "timescale/timescaledb:2.31.2-pg17"


def run(*args: str, check: bool = True) -> subprocess.CompletedProcess[str]:
    return subprocess.run(args, text=True, capture_output=True, check=check)


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("edf", type=Path)
    parser.add_argument("--queries", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True, help="new output directory")
    args = parser.parse_args()
    output = args.output.resolve()
    output.mkdir(parents=True, exist_ok=False)
    data_dir = output / "pgdata"
    data_dir.mkdir()
    name = "eegdb-paper-ts-" + secrets.token_hex(5)
    password = secrets.token_hex(16)
    image_digest = run("docker", "image", "inspect", IMAGE, "--format", "{{.Id}}").stdout.strip()
    started = datetime.now(timezone.utc).isoformat()
    container_started = False
    try:
        started_run = run("docker", "run", "-d", "--rm", "--name", name,
                          "--memory=4g", "--cpus=4", "--shm-size=256m",
                          "-e", f"POSTGRES_PASSWORD={password}",
                          "-e", "TIMESCALEDB_TELEMETRY=off",
                          "-p", "127.0.0.1::5432",
                          "-v", f"{data_dir}:/var/lib/postgresql/data", IMAGE)
        container_started = True
        container_id = started_run.stdout.strip()
        for _ in range(120):
            if run("docker", "exec", name, "pg_isready", "-U", "postgres",
                   check=False).returncode == 0:
                break
            time.sleep(1)
        else:
            raise RuntimeError("TimescaleDB container did not become ready")
        port_text = run("docker", "port", name, "5432/tcp").stdout.strip()
        port = int(port_text.rsplit(":", 1)[1])
        dsn = f"postgresql://postgres:{password}@127.0.0.1:{port}/postgres"
        report = output / "timescale.json"
        command = [sys.executable, str(Path(__file__).with_name("paper_timescale.py")),
                   str(args.edf.resolve()), "--queries", str(args.queries.resolve()),
                   "--dsn", dsn, "--output", str(report)]
        completed = subprocess.run(command, text=True, capture_output=True)
        (output / "benchmark.log").write_text(completed.stdout + completed.stderr, encoding="utf-8")
        if completed.returncode:
            raise RuntimeError(f"Timescale benchmark failed; see {output / 'benchmark.log'}")
        metadata = {"image": IMAGE, "image_id": image_digest, "container_id": container_id,
                    "started_utc": started, "memory_limit": "4g", "cpu_limit": 4,
                    "edf": str(args.edf.resolve()), "queries": str(args.queries.resolve())}
        (output / "container.json").write_text(json.dumps(metadata, indent=2) + "\n",
                                               encoding="utf-8")
        print(report)
        return 0
    finally:
        if container_started:
            run("docker", "stop", name, check=False)


if __name__ == "__main__":
    try:
        raise SystemExit(main())
    except (subprocess.CalledProcessError, RuntimeError) as exc:
        print(f"error: {exc}", file=sys.stderr)
        raise SystemExit(1)
