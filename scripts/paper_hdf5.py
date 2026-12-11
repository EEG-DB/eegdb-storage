#!/usr/bin/env python3
"""EDF digital samples -> chunked HDF5; verify and benchmark shared queries.

Requires numpy==2.5.5 and h5py==3.16.0. This is a file-format baseline,
not an NWB implementation: it intentionally stores only raw signal channels.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import math
import mmap
import os
from pathlib import Path
import random
import statistics
import time

import h5py
import numpy as np


def ascii_int(data: bytes, start: int, end: int) -> int:
    return int(data[start:end].decode("ascii").strip())


class EDF:
    def __init__(self, path: Path):
        self.path = path
        self.file = path.open("rb")
        self.data = mmap.mmap(self.file.fileno(), 0, access=mmap.ACCESS_READ)
        data = self.data
        if len(data) < 256:
            raise ValueError("short EDF header")
        signals = ascii_int(data, 252, 256)
        self.header_bytes = ascii_int(data, 184, 192)
        self.record_seconds = float(data[244:252].decode("ascii").strip())
        self.sample_bytes = 3 if data[:8] == b"\xffBIOSEMI" else 2
        if signals < 1 or self.header_bytes < 256 + 256 * signals or self.record_seconds <= 0:
            raise ValueError("invalid EDF header dimensions")
        if self.sample_bytes == 2 and data[:8].strip() != b"0":
            raise ValueError("unsupported EDF version")
        counts = [ascii_int(data, 256 + 216 * signals + 8 * ch,
                            256 + 216 * signals + 8 * (ch + 1)) for ch in range(signals)]
        if any(count < 1 for count in counts):
            raise ValueError("invalid samples per record")
        self.record_bytes = sum(counts) * self.sample_bytes
        sample_area = len(data) - self.header_bytes
        if sample_area < 0 or sample_area % self.record_bytes:
            raise ValueError("EDF data size mismatch")
        self.records = sample_area // self.record_bytes
        declared = ascii_int(data, 236, 244)
        if declared not in (-1, self.records):
            raise ValueError("EDF record count mismatch")
        offsets = []
        offset = 0
        for count in counts:
            offsets.append(offset)
            offset += count * self.sample_bytes
        self.channels = []
        for ch, count in enumerate(counts):
            label = data[256 + 16 * ch:256 + 16 * (ch + 1)].decode("ascii", errors="replace").strip()
            if label in ("EDF Annotations", "BDF Annotations"):
                continue
            self.channels.append({"id": ch, "label": label, "samples_per_record": count,
                                  "sample_rate": count / self.record_seconds,
                                  "record_offset": offsets[ch], "total_samples": count * self.records})
        if not self.channels:
            raise ValueError("no signal channels")
        self.by_id = {channel["id"]: channel for channel in self.channels}
        self.seconds = self.records * self.record_seconds

    def close(self) -> None:
        self.data.close()
        self.file.close()

    def read_range(self, channel_id: int, start: int, end: int) -> np.ndarray:
        ch = self.by_id[channel_id]
        count = ch["samples_per_record"]
        if start < 0 or end < start or end > ch["total_samples"]:
            raise ValueError("sample index outside channel")
        parts = []
        for rec in range(start // count, (end - 1) // count + 1):
            low = max(start - rec * count, 0)
            high = min(end - rec * count, count)
            offset = self.header_bytes + rec * self.record_bytes + ch["record_offset"]
            offset += low * self.sample_bytes
            view = memoryview(self.data)[offset:offset + (high - low) * self.sample_bytes]
            if self.sample_bytes == 2:
                part = np.frombuffer(view, dtype="<i2").copy()
            else:
                raw = np.frombuffer(view, dtype="u1").reshape(-1, 3).astype(np.int32)
                part = (raw[:, 0] | (raw[:, 1] << 8) | (raw[:, 2] << 16))
                part = (part << 8) >> 8
            parts.append(part)
        if not parts:
            return np.empty(0, dtype="<i2" if self.sample_bytes == 2 else "<i4")
        return np.concatenate(parts)


def digest(values: np.ndarray, sample_bytes: int) -> str:
    dtype = "<i2" if sample_bytes == 2 else "<i4"
    return hashlib.sha256(values.astype(dtype, copy=False).tobytes()).hexdigest()


def make_queries(edf: EDF, seed: int) -> dict:
    rng = random.Random(seed)
    queries = []
    for seconds, single_count, all_count in ((1, 128, 32), (10, 128, 32),
                                              (60, 64, 16), (0, 3, 1)):
        for group, count in (("single", single_count), ("all", all_count)):
            for index in range(count):
                selected = [edf.channels[index % len(edf.channels)]] if group == "single" else edf.channels
                span = edf.seconds if seconds == 0 else min(seconds, edf.seconds)
                start_time = 0 if seconds == 0 else rng.random() * max(0, edf.seconds - span)
                slices = []
                for ch in selected:
                    start = min(ch["total_samples"], round(start_time * ch["sample_rate"]))
                    end = ch["total_samples"] if seconds == 0 else min(
                        ch["total_samples"], start + max(1, round(span * ch["sample_rate"])))
                    values = edf.read_range(ch["id"], start, end)
                    slices.append({"channel_id": ch["id"], "start": start, "end": end,
                                   "sha256": digest(values, edf.sample_bytes)})
                queries.append({"id": f"{group}-{seconds or 'full'}-{index:03d}",
                                "group": group, "window_seconds": seconds,
                                "slices": slices})
    return {"version": 1, "source_sha256": file_sha256(edf.path),
            "sample_bytes": edf.sample_bytes, "queries": queries}


def file_sha256(path: Path) -> str:
    result = hashlib.sha256()
    with path.open("rb") as stream:
        for block in iter(lambda: stream.read(1024 * 1024), b""):
            result.update(block)
    return result.hexdigest()


def write_hdf5(edf: EDF, output: Path, chunk_seconds: int) -> dict:
    if output.exists():
        raise ValueError(f"output exists: {output}")
    begin = time.perf_counter()
    with h5py.File(output, "w") as h5:
        h5.attrs["source_sha256"] = file_sha256(edf.path)
        h5.attrs["sample_bytes"] = edf.sample_bytes
        h5.attrs["record_seconds"] = edf.record_seconds
        for ch in edf.channels:
            total = ch["total_samples"]
            chunk = min(total, max(1, round(ch["sample_rate"] * chunk_seconds)))
            dataset = h5.create_dataset(f"channels/{ch['id']}", shape=(total,),
                                        dtype="<i2" if edf.sample_bytes == 2 else "<i4",
                                        chunks=(chunk,), compression="gzip",
                                        compression_opts=4, shuffle=True)
            dataset.attrs["label"] = ch["label"]
            dataset.attrs["sample_rate"] = ch["sample_rate"]
            for start in range(0, total, chunk):
                end = min(total, start + chunk)
                dataset[start:end] = edf.read_range(ch["id"], start, end)
        h5.flush()
    with output.open("rb") as stream:
        os.fsync(stream.fileno())
    write_seconds = time.perf_counter() - begin
    # The full-channel check is outside the write timer.
    with h5py.File(output, "r") as h5:
        for ch in edf.channels:
            dataset = h5[f"channels/{ch['id']}"]
            chunk = dataset.chunks[0]
            for start in range(0, ch["total_samples"], chunk):
                end = min(ch["total_samples"], start + chunk)
                if not np.array_equal(dataset[start:end], edf.read_range(ch["id"], start, end)):
                    raise ValueError(f"round-trip mismatch in channel {ch['id']} at {start}")
    return {"hdf5_B": output.stat().st_size, "write_seconds": write_seconds,
            "raw_B": sum(ch["total_samples"] * edf.sample_bytes for ch in edf.channels),
            "round_trip": True, "chunk_seconds": chunk_seconds, "compression": "gzip-4+shuffle"}


def benchmark_queries(output: Path, manifest: dict) -> list[dict]:
    if manifest["version"] != 1:
        raise ValueError("unsupported query manifest")
    groups: dict[tuple[str, int], list[float]] = {}
    with h5py.File(output, "r") as h5:
        queries = manifest["queries"]
        warmed: dict[tuple[str, int], int] = {}
        for query in queries:
            key = (query["group"], query["window_seconds"])
            if warmed.get(key, 0) < 32:
                for part in query["slices"]:
                    _ = h5[f"channels/{part['channel_id']}"][part["start"]:part["end"]]
                warmed[key] = warmed.get(key, 0) + 1
        for query in queries:
            start = time.perf_counter_ns()
            values = [h5[f"channels/{part['channel_id']}"][part["start"]:part["end"]]
                      for part in query["slices"]]
            elapsed_us = (time.perf_counter_ns() - start) / 1000
            for part, actual in zip(query["slices"], values):
                if digest(actual, manifest["sample_bytes"]) != part["sha256"]:
                    raise ValueError(f"query mismatch: {query['id']} channel {part['channel_id']}")
            groups.setdefault((query["group"], query["window_seconds"]), []).append(elapsed_us)
    results = []
    for (group, seconds), values in sorted(groups.items()):
        values.sort()
        results.append({"group": group, "window_seconds": seconds, "queries": len(values),
                        "p50_us": statistics.median(values),
                        "p95_us": values[math.ceil(0.95 * len(values)) - 1]})
    return results


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("edf", type=Path)
    parser.add_argument("--output", type=Path, required=True, help="new .h5 file")
    parser.add_argument("--queries", type=Path, required=True, help="shared JSON query manifest")
    parser.add_argument("--chunk-seconds", type=int, default=10)
    parser.add_argument("--seed", type=int, default=20261125)
    args = parser.parse_args()
    if args.chunk_seconds < 1:
        parser.error("--chunk-seconds must be positive")
    source = args.edf.resolve()
    output = args.output.resolve()
    queries_path = args.queries.resolve()
    output.parent.mkdir(parents=True, exist_ok=True)
    queries_path.parent.mkdir(parents=True, exist_ok=True)
    edf = EDF(source)
    try:
        if queries_path.exists():
            manifest = json.loads(queries_path.read_text(encoding="utf-8"))
            if manifest["source_sha256"] != file_sha256(source):
                raise ValueError("query manifest belongs to a different EDF")
        else:
            manifest = make_queries(edf, args.seed)
            queries_path.write_text(json.dumps(manifest, separators=(",", ":")) + "\n",
                                    encoding="utf-8")
        result = write_hdf5(edf, output, args.chunk_seconds)
        result.update({"source": str(source), "hdf5": str(output),
                       "queries_file": str(queries_path), "query_results": benchmark_queries(output, manifest),
                       "h5py_version": h5py.__version__, "numpy_version": np.__version__})
        report = output.with_suffix(".json")
        report.write_text(json.dumps(result, indent=2) + "\n", encoding="utf-8")
        print(report)
        return 0
    finally:
        edf.close()


if __name__ == "__main__":
    raise SystemExit(main())
