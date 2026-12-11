#!/usr/bin/env python3
"""Load EDF digital samples into a dedicated TimescaleDB benchmark database.

Run against an isolated container. The script creates new schemas and never
deletes existing database objects. Requires numpy, h5py and psycopg[binary].
"""

from __future__ import annotations

import argparse
import hashlib
import json
import math
import re
import statistics
import time
from pathlib import Path

import numpy as np
import psycopg
from psycopg import sql

from paper_hdf5 import EDF, file_sha256


def query_duration(cursor, schema: str, query: dict, sample_bytes: int,
                   verify: bool = True) -> float:
    table = sql.Identifier(schema, "eeg_samples")
    elapsed_ns = 0
    dtype = "<i2" if sample_bytes == 2 else "<i4"
    for part in query["slices"]:
        begin = time.perf_counter_ns()
        cursor.execute(sql.SQL("SELECT value FROM {} WHERE channel_id=%s "
                               "AND sample_index >= %s AND sample_index < %s "
                               "ORDER BY sample_index").format(table),
                       (part["channel_id"], part["start"], part["end"]))
        elapsed_ns += time.perf_counter_ns() - begin
        hasher = hashlib.sha256()
        count = 0
        while True:
            begin = time.perf_counter_ns()
            rows = cursor.fetchmany(8192)
            elapsed_ns += time.perf_counter_ns() - begin
            if not rows:
                break
            count += len(rows)
            if verify:
                samples = np.fromiter((row[0] for row in rows), dtype=dtype, count=len(rows))
                hasher.update(samples.tobytes())
        if verify and (count != part["end"] - part["start"] or hasher.hexdigest() != part["sha256"]):
            raise ValueError(f"query mismatch: {query['id']} channel {part['channel_id']}")
    return elapsed_ns / 1000


def query_benchmark(conn, schema: str, manifest: dict) -> list[dict]:
    with conn.cursor() as cursor:
        warmed = {}
        for query in manifest["queries"]:
            key = (query["group"], query["window_seconds"])
            if warmed.get(key, 0) < 32:
                query_duration(cursor, schema, query, manifest["sample_bytes"])
                warmed[key] = warmed.get(key, 0) + 1
        groups = {}
        for query in manifest["queries"]:
            elapsed = query_duration(cursor, schema, query, manifest["sample_bytes"])
            groups.setdefault((query["group"], query["window_seconds"]), []).append(elapsed)
    rows = []
    for (group, seconds), values in sorted(groups.items()):
        values.sort()
        rows.append({"group": group, "window_seconds": seconds, "queries": len(values),
                     "p50_us": statistics.median(values),
                     "p95_us": values[math.ceil(len(values) * 0.95) - 1]})
    return rows


def load_mode(conn, edf: EDF, manifest: dict, schema: str, compress: bool) -> dict:
    table = sql.Identifier(schema, "eeg_samples")
    with conn.cursor() as cursor:
        cursor.execute(sql.SQL("CREATE SCHEMA {}").format(sql.Identifier(schema)))
        cursor.execute(sql.SQL("CREATE TABLE {} (channel_id SMALLINT NOT NULL, "
                               "sample_index BIGINT NOT NULL, value INTEGER NOT NULL)").format(table))
        cursor.execute("SELECT create_hypertable(%s, 'sample_index', "
                       "chunk_time_interval => 60000::bigint)", (f"{schema}.eeg_samples",))
        cursor.execute(sql.SQL("CREATE INDEX ON {} (channel_id, sample_index)").format(table))
    begin = time.perf_counter()
    with conn.transaction():
        with conn.cursor() as cursor:
            with cursor.copy(sql.SQL("COPY {} (channel_id,sample_index,value) FROM STDIN").format(table)) as copy:
                for channel in edf.channels:
                    total = channel["total_samples"]
                    for start in range(0, total, 8192):
                        values = edf.read_range(channel["id"], start, min(total, start + 8192))
                        rows = "".join(f"{channel['id']}\t{start + i}\t{int(value)}\n"
                                       for i, value in enumerate(values))
                        copy.write(rows.encode("ascii"))
    conn.execute("CHECKPOINT")
    write_seconds = time.perf_counter() - begin
    compression_seconds = 0.0
    if compress:
        begin = time.perf_counter()
        with conn.cursor() as cursor:
            cursor.execute(sql.SQL("ALTER TABLE {} SET (timescaledb.compress, "
                                   "timescaledb.compress_segmentby='channel_id', "
                                   "timescaledb.compress_orderby='sample_index')").format(table))
            cursor.execute("SELECT compress_chunk(chunk, if_not_compressed => true) "
                           "FROM show_chunks(%s::regclass) AS chunk",
                           (f"{schema}.eeg_samples",))
        conn.execute("CHECKPOINT")
        compression_seconds = time.perf_counter() - begin
    with conn.cursor() as cursor:
        cursor.execute("SELECT hypertable_size(%s::regclass), pg_database_size(current_database())",
                       (f"{schema}.eeg_samples",))
        table_bytes, database_bytes = cursor.fetchone()
        cursor.execute(sql.SQL("SELECT count(*) FROM {}").format(table))
        row_count = cursor.fetchone()[0]
    expected_rows = sum(ch["total_samples"] for ch in edf.channels)
    if row_count != expected_rows:
        raise ValueError(f"loaded {row_count} samples, expected {expected_rows}")
    return {"schema": schema, "compressed": compress, "rows": row_count,
            "raw_B": expected_rows * edf.sample_bytes,
            "hypertable_B": table_bytes, "database_B_cumulative": database_bytes,
            "write_seconds": write_seconds, "compression_seconds": compression_seconds,
            "query_results": query_benchmark(conn, schema, manifest), "round_trip": True}


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("edf", type=Path)
    parser.add_argument("--queries", type=Path, required=True)
    parser.add_argument("--dsn", required=True, help="isolated TimescaleDB connection string")
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--schema-prefix", default="paper_bench")
    args = parser.parse_args()
    if not re.fullmatch(r"[a-z][a-z0-9_]{0,40}", args.schema_prefix):
        parser.error("--schema-prefix must be a short lowercase SQL identifier")
    manifest = json.loads(args.queries.read_text(encoding="utf-8"))
    if manifest["version"] != 1 or manifest["source_sha256"] != file_sha256(args.edf):
        raise ValueError("query manifest does not match source EDF")
    edf = EDF(args.edf)
    try:
        with psycopg.connect(args.dsn, autocommit=True) as conn:
            with conn.cursor() as cursor:
                cursor.execute("CREATE EXTENSION IF NOT EXISTS timescaledb")
                cursor.execute("SELECT extversion FROM pg_extension WHERE extname='timescaledb'")
                version = cursor.fetchone()[0]
            rows = [load_mode(conn, edf, manifest, f"{args.schema_prefix}_{mode}", mode == "compressed")
                    for mode in ("row", "compressed")]
        result = {"source": str(args.edf), "queries_file": str(args.queries),
                  "timescaledb_version": version, "psycopg_version": psycopg.__version__,
                  "results": rows}
        args.output.parent.mkdir(parents=True, exist_ok=True)
        args.output.write_text(json.dumps(result, indent=2) + "\n", encoding="utf-8")
        print(args.output)
        return 0
    finally:
        edf.close()


if __name__ == "__main__":
    raise SystemExit(main())
