#!/usr/bin/env python3
"""InfluxDB 3 Core baseline using the shared EDF sample-index query manifest."""

from __future__ import annotations

import argparse
import hashlib
import json
import math
import os
from pathlib import Path
import statistics
import struct
import time
from urllib import error, parse, request

from paper_hdf5 import EDF, file_sha256


BASE_NS = 1704067200000000000  # 2024-01-01T00:00:00Z; no source timestamps are changed.
DB = "eeg_paper"


def timestamp(index: int, rate: float) -> int:
    return BASE_NS + round(index * 1_000_000_000 / rate)


def post(url: str, token: str, path: str, body: bytes,
         content_type: str, accept: str = "application/json"):
    req = request.Request(url + path, data=body, method="POST",
                          headers={"Authorization": "Bearer " + token,
                                   "Content-Type": content_type, "Accept": accept})
    try:
        return request.urlopen(req, timeout=300)
    except error.HTTPError as exc:
        details = exc.read(2000).decode("utf-8", errors="replace")
        raise RuntimeError(f"InfluxDB HTTP {exc.code}: {details}") from exc


def write_source(edf: EDF, url: str, token: str) -> tuple[float, int]:
    begin = time.perf_counter()
    points = 0
    for channel in edf.channels:
        rate = channel["sample_rate"]
        for start in range(0, channel["total_samples"], 50000):
            values = edf.read_range(channel["id"], start,
                                    min(start + 50000, channel["total_samples"]))
            lines = "".join(f"eeg,channel={channel['id']} value={int(value)}i "
                            f"{timestamp(start + i, rate)}\n"
                            for i, value in enumerate(values))
            path = "/api/v3/write_lp?" + parse.urlencode({"db": DB, "precision": "nanosecond",
                                                          "accept_partial": "false", "no_sync": "false"})
            with post(url, token, path, lines.encode("ascii"), "text/plain") as response:
                if response.status != 204:
                    raise RuntimeError(f"unexpected InfluxDB write status {response.status}")
            points += len(values)
    return time.perf_counter() - begin, points


def count_points(url: str, token: str) -> int:
    payload = json.dumps({"db": DB, "format": "jsonl", "q": "SELECT COUNT(*) AS n FROM eeg"},
                         separators=(",", ":")).encode("utf-8")
    with post(url, token, "/api/v3/query_sql", payload, "application/json") as response:
        rows = [json.loads(line) for line in response if line.strip()]
    if len(rows) != 1 or "n" not in rows[0]:
        raise ValueError(f"unexpected InfluxDB count result: {rows[:1]}")
    return int(rows[0]["n"])


def run_query(edf: EDF, query: dict, url: str, token: str) -> float:
    elapsed_ns = 0
    for part in query["slices"]:
        channel = edf.by_id[part["channel_id"]]
        rate = channel["sample_rate"]
        lower = timestamp(part["start"], rate)
        upper = timestamp(part["end"], rate)
        sql = ("SELECT value FROM eeg WHERE channel = '" + str(part["channel_id"]) +
               "' AND time >= to_timestamp_nanos(" + str(lower) +
               ") AND time < to_timestamp_nanos(" + str(upper) + ") ORDER BY time")
        payload = json.dumps({"db": DB, "format": "jsonl", "q": sql},
                             separators=(",", ":")).encode("utf-8")
        begin = time.perf_counter_ns()
        response = post(url, token, "/api/v3/query_sql", payload,
                        "application/json", "application/json")
        elapsed_ns += time.perf_counter_ns() - begin
        hasher = hashlib.sha256()
        count = 0
        pack_format = "<h" if edf.sample_bytes == 2 else "<i"
        with response:
            while True:
                begin = time.perf_counter_ns()
                line = response.readline()
                elapsed_ns += time.perf_counter_ns() - begin
                if not line:
                    break
                row = json.loads(line)
                hasher.update(struct.pack(pack_format, int(row["value"])))
                count += 1
        if count != part["end"] - part["start"] or hasher.hexdigest() != part["sha256"]:
            raise ValueError(f"Influx query mismatch: {query['id']} channel {part['channel_id']}; rows={count}")
    return elapsed_ns / 1000


def benchmark(edf: EDF, manifest: dict, url: str, token: str) -> list[dict]:
    warmed = {}
    for query in manifest["queries"]:
        key = (query["group"], query["window_seconds"])
        if warmed.get(key, 0) < 32:
            run_query(edf, query, url, token)
            warmed[key] = warmed.get(key, 0) + 1
    groups = {}
    for query in manifest["queries"]:
        duration = run_query(edf, query, url, token)
        groups.setdefault((query["group"], query["window_seconds"]), []).append(duration)
    result = []
    for (group, seconds), values in sorted(groups.items()):
        values.sort()
        result.append({"group": group, "window_seconds": seconds, "queries": len(values),
                       "p50_us": statistics.median(values),
                       "p95_us": values[math.ceil(0.95 * len(values)) - 1]})
    return result


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("edf", type=Path)
    parser.add_argument("--queries", type=Path, required=True)
    parser.add_argument("--url", required=True)
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--query-limit-per-group", type=int, default=0,
                        help="development-only cap; 0 runs the full manifest")
    parser.add_argument("--max-window-seconds", type=int, default=0,
                        help="development-only cap; 0 includes full-record queries")
    parser.add_argument("--require-parquet-dir", type=Path,
                        help="wait for at least one persisted Parquet file before queries")
    args = parser.parse_args()
    token = os.environ.get("EEGDB_PAPER_INFLUX_TOKEN")
    if not token:
        parser.error("EEGDB_PAPER_INFLUX_TOKEN is required")
    manifest = json.loads(args.queries.read_text(encoding="utf-8"))
    if manifest["version"] != 1 or manifest["source_sha256"] != file_sha256(args.edf):
        raise ValueError("query manifest does not match source EDF")
    edf = EDF(args.edf)
    try:
        with post(args.url, token, "/api/v3/configure/database",
                  json.dumps({"db": DB}).encode("utf-8"), "application/json") as response:
            response.read()
        write_seconds, rows = write_source(edf, args.url, token)
        expected = sum(ch["total_samples"] for ch in edf.channels)
        persisted = count_points(args.url, token)
        if rows != expected or persisted != expected:
            raise ValueError(f"sent {rows} rows, query returned {persisted}, expected {expected}")
        parquet_files_before_query = 0
        if args.require_parquet_dir:
            deadline = time.monotonic() + 180
            while time.monotonic() < deadline:
                parquet_files_before_query = sum(1 for _ in args.require_parquet_dir.rglob("*.parquet"))
                if parquet_files_before_query:
                    break
                time.sleep(1)
            if not parquet_files_before_query:
                raise RuntimeError("InfluxDB did not persist Parquet within 180 seconds")
        selected = []
        counts = {}
        for query in manifest["queries"]:
            seconds = query["window_seconds"]
            if args.max_window_seconds and (seconds == 0 or seconds > args.max_window_seconds):
                continue
            key = (query["group"], seconds)
            if args.query_limit_per_group and counts.get(key, 0) >= args.query_limit_per_group:
                continue
            selected.append(query)
            counts[key] = counts.get(key, 0) + 1
        if not selected:
            raise ValueError("query filters selected no queries")
        selected_manifest = {**manifest, "queries": selected}
        result = {"source": str(args.edf), "queries_file": str(args.queries),
                  "rows": rows, "raw_B": rows * edf.sample_bytes,
                  "write_seconds": write_seconds, "query_results": benchmark(edf, selected_manifest, args.url, token),
                  "selected_query_ids": [query["id"] for query in selected],
                  "round_trip": True, "parquet_files_before_query": parquet_files_before_query,
                  "timestamp_mapping": "recording-relative index/rate + 2024-01-01"}
        args.output.write_text(json.dumps(result, indent=2) + "\n", encoding="utf-8")
        print(args.output)
        return 0
    finally:
        edf.close()


if __name__ == "__main__":
    raise SystemExit(main())
