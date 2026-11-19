#!/usr/bin/env python3
"""Compare EEGDB balanced/best with standalone Zstd, Gzip and LZ4.

Runs the storage package's compare-compression command for balanced and
smallest (the current best mode) with 60-second storage windows. It runs a raw
file compression baselines on the complete EDF and on valid, independently
readable one-minute EDF files made from the original data records. The baseline
uses the Go libraries already available in eegdb-storage.

Requires Python 3 and Go dependencies for eegdb-storage.
"""

from __future__ import annotations

import argparse
from datetime import datetime, timedelta
import json
import math
import os
from pathlib import Path
import tempfile
import subprocess
import sys


MODES = "balanced,smallest"


def go_env() -> dict[str, str]:
    env = os.environ.copy()
    env.setdefault("GOCACHE", str(Path(tempfile.gettempdir()) / "eegdb-edf-benchmark-gocache"))
    return env


def ascii_int(data: bytes, start: int, end: int, label: str) -> int:
    try:
        return int(data[start:end].decode("ascii").strip())
    except (UnicodeDecodeError, ValueError) as exc:
        raise ValueError(f"invalid EDF {label} field at [{start}:{end}]") from exc


def parse_edf(path: Path) -> tuple[bytes, int, int, float, int, int, datetime]:
    with path.open("rb") as f:
        header = f.read(256)
        if len(header) != 256:
            raise ValueError("input is shorter than the fixed 256-byte EDF/BDF header")
        header_bytes = ascii_int(header, 184, 192, "header length")
        records = ascii_int(header, 236, 244, "data-record count")
        try:
            record_duration = float(header[244:252].decode("ascii").strip())
        except (UnicodeDecodeError, ValueError) as exc:
            raise ValueError("invalid EDF data-record duration") from exc
        signals = ascii_int(header, 252, 256, "signal count")
        if header_bytes < 256 or signals <= 0 or record_duration <= 0:
            raise ValueError("invalid EDF/BDF header dimensions")
        if records <= 0:
            raise ValueError("EDF/BDF must declare a positive, known data-record count")
        try:
            day, month, short_year = (int(part) for part in header[168:176].decode("ascii").split("."))
            hour, minute, second = (int(part) for part in header[176:184].decode("ascii").split("."))
            year = 1900 + short_year if short_year >= 85 else 2000 + short_year
            start_time = datetime(year, month, day, hour, minute, second)
        except (UnicodeDecodeError, ValueError) as exc:
            raise ValueError("invalid EDF/BDF start date or time") from exc
        full_header = header + f.read(header_bytes - 256)
        if len(full_header) != header_bytes:
            raise ValueError("truncated EDF/BDF signal header")
        # EDF fixed signal-header fields before samples-per-record total 216 bytes/signal.
        samples_offset = 256 + 216 * signals
        if samples_offset + 8 * signals > header_bytes:
            raise ValueError("EDF/BDF signal header is too short for samples-per-record")
        samples_per_record = [
            ascii_int(full_header, samples_offset + i * 8, samples_offset + (i + 1) * 8,
                      f"samples-per-record[{i}]")
            for i in range(signals)
        ]
        if any(n < 0 for n in samples_per_record):
            raise ValueError("negative samples-per-record value")
        bytes_per_sample = 3 if path.suffix.lower() == ".bdf" or full_header[:8].startswith(b"\xffBIOSEMI") else 2
        record_bytes = sum(samples_per_record) * bytes_per_sample
        actual_size = os.fstat(f.fileno()).st_size
        expected_size = header_bytes + records * record_bytes
        if actual_size != expected_size:
            raise ValueError(
                f"file size does not match declared EDF records: {actual_size} != {expected_size}"
            )
        return full_header, records, record_bytes, record_duration, header_bytes, actual_size, start_time


def write_minute_edfs(source: Path, output: Path, suffix: str, header: bytes, records: int,
                      record_bytes: int, record_duration: float, start_time: datetime) -> tuple[int, int]:
    records_per_minute_float = 60.0 / record_duration
    records_per_minute = round(records_per_minute_float)
    if records_per_minute <= 0 or not math.isclose(records_per_minute_float, records_per_minute,
                                                   rel_tol=0, abs_tol=1e-8):
        raise ValueError(
            "60 seconds is not an integer number of EDF data records; choose a compatible segment length"
        )
    output.mkdir(parents=True, exist_ok=True)
    segment_count = 0
    total_segment_source_bytes = 0
    with source.open("rb") as src:
        src.seek(len(header))
        first_record = 0
        while first_record < records:
            count = min(records_per_minute, records - first_record)
            segment_header = bytearray(header)
            segment_header[236:244] = f"{count:8d}".encode("ascii")
            segment_start = start_time + timedelta(seconds=first_record * record_duration)
            segment_header[168:176] = segment_start.strftime("%d.%m.%y").encode("ascii")
            segment_header[176:184] = segment_start.strftime("%H.%M.%S").encode("ascii")
            segment_path = output / f"segment-{segment_count + 1:06d}{suffix}"
            segment_bytes = len(segment_header)
            with segment_path.open("wb") as dst:
                dst.write(segment_header)
                remaining = count * record_bytes
                while remaining:
                    chunk = src.read(min(8 * 1024 * 1024, remaining))
                    if not chunk:
                        raise ValueError("unexpected EOF while splitting EDF data records")
                    dst.write(chunk)
                    remaining -= len(chunk)
                    segment_bytes += len(chunk)
            total_segment_source_bytes += segment_bytes
            segment_count += 1
            first_record += count
    return segment_count, total_segment_source_bytes


def compress_file_batch(repo: Path, sources: list[Path], output: Path, algo: str) -> dict[str, dict]:
    output.mkdir(parents=True, exist_ok=True)
    cmd = ["go", "run", "./cmd/file-compress", "-outdir", str(output), "-algo", algo]
    cmd.extend(str(source) for source in sources)
    print("+", " ".join(cmd[:7]), f"... ({len(sources)} files)", flush=True)
    completed = subprocess.run(cmd, cwd=repo, check=True, text=True, capture_output=True, env=go_env())
    rows = json.loads(completed.stdout)
    return {str(Path(row["input"]).resolve()): row for row in rows}


def run_eegdb(repo: Path, source: Path, output: Path, block_ms: int, label: str) -> tuple[Path, Path]:
    output.mkdir(parents=True, exist_ok=True)
    report = output / f"{label}.xlsx"
    json_report = output / f"{label}.json"
    cmd = [
        "go", "run", "./cmd/compare-compression",
        "-block-ms", str(block_ms), "-modes", MODES, "-keep",
        "-tmp", str(output / "edb"), "-report", str(report), "-json", str(json_report), str(source),
    ]
    print("+", " ".join(cmd), flush=True)
    subprocess.run(cmd, cwd=repo, check=True, env=go_env())
    return report, json_report


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("edf", type=Path, help="EDF or BDF input")
    parser.add_argument("--output", type=Path, default=Path("benchmark-results/edf-comparison"))
    args = parser.parse_args()

    source = args.edf.resolve()
    repo = Path(__file__).resolve().parents[1]
    output = args.output.resolve()
    if not source.is_file():
        parser.error(f"input file does not exist: {source}")
    header, records, record_bytes, record_duration, header_bytes, source_bytes, start_time = parse_edf(source)
    output.mkdir(parents=True, exist_ok=True)

    segment_dir = output / "zstd-1min-edf"
    segment_count, split_input_bytes = write_minute_edfs(
        source, segment_dir / "source", source.suffix or ".edf", header, records,
        record_bytes, record_duration, start_time
    )
    segment_files = sorted(path for path in (segment_dir / "source").iterdir() if path.is_file())
    zstd_segment_dir = segment_dir / "compressed"
    compressed_rows = compress_file_batch(repo, [source, *segment_files], zstd_segment_dir, "zstd")
    full_zstd = compressed_rows[str(source)]
    full_bytes = full_zstd["compressed_bytes"]
    full_seconds = full_zstd["elapsed_seconds"]
    segment_rows = [compressed_rows[str(path.resolve())] for path in segment_files]
    segment_zstd_bytes = sum(row["compressed_bytes"] for row in segment_rows)
    segment_seconds = sum(row["elapsed_seconds"] for row in segment_rows)
    zstd_version = "github.com/klauspost/compress v1.18.6; encoder concurrency 1"
    other_baselines = []
    for algo, setting in (("gzip", "Go gzip default level 6"), ("lz4", "pierrec/lz4 default frame settings")):
        compressed = compress_file_batch(repo, [source, *segment_files], segment_dir / algo, algo)
        whole = compressed[str(source)]
        pieces = [compressed[str(path.resolve())] for path in segment_files]
        for method, byte_count, elapsed in (
            (f"standalone-{algo}-full-edf", whole["compressed_bytes"], whole["elapsed_seconds"]),
            (f"standalone-{algo}-summed-1min-edf-files", sum(r["compressed_bytes"] for r in pieces), sum(r["elapsed_seconds"] for r in pieces)),
        ):
            other_baselines.append({"method": method, "mode": setting, "compressed_bytes": byte_count,
                                    "ratio_of_original_percent": 100 * byte_count / source_bytes,
                                    "elapsed_seconds": elapsed})

    minute_report, minute_json = run_eegdb(repo, source, output / "eegdb-1min", 60_000, "one-minute")
    comparison_rows = [
        {
            "method": "standalone-zstd-full-edf",
            "mode": f"zstd-level-{3}",
            "compressed_bytes": full_bytes,
            "ratio_of_original_percent": 100 * full_bytes / source_bytes,
            "elapsed_seconds": full_seconds,
        },
        {
            "method": "standalone-zstd-summed-1min-edf-files",
            "mode": f"zstd-level-{3}",
            "compressed_bytes": segment_zstd_bytes,
            "ratio_of_original_percent": 100 * segment_zstd_bytes / source_bytes,
            "ratio_of_segment_inputs_percent": 100 * segment_zstd_bytes / split_input_bytes,
            "elapsed_seconds": segment_seconds,
            "segments": segment_count,
        },
    ]
    comparison_rows.extend(other_baselines)
    for granularity, report_path in (("eegdb-1min-blocks", minute_json),):
        report_data = json.loads(report_path.read_text(encoding="utf-8"))
        for row in report_data["results"]:
            comparison_rows.append({
                "method": granularity,
                "mode": "best" if row["mode"] == "smallest" else row["mode"],
                "storage_mode": row["mode"],
                "status": row["status"],
                "compressed_bytes": row["edb_bytes"],
                "ratio_of_original_percent": 100 * row["edb_source_ratio"],
                "payload_bytes": row["payload_bytes"],
                "payload_raw_ratio_percent": 100 * row["payload_raw_ratio"],
                "elapsed_seconds": row["import_millis"] / 1000,
                "decode_ch0_millis": row["decode_ch0_millis"],
                "actual_block_ms": row["actual_block_ms"],
                "algorithms": row["algorithms"],
                "error": row.get("error"),
            })
    candidate_path = output / "candidates.json"
    candidate_cmd = ["go", "run", "./cmd/codec-candidates", str(source)]
    completed = subprocess.run(candidate_cmd, cwd=repo, check=True, text=True,
                               capture_output=True, env=go_env())
    candidate_path.write_text(completed.stdout, encoding="utf-8")
    candidates = json.loads(completed.stdout)
    for candidate in candidates:
        comparison_rows.append({
            "method": "candidate-signal-encoding-full" if candidate["window_seconds"] == 0
                      else "candidate-signal-encoding-1min",
            "mode": candidate["algorithm"],
            "compressed_bytes": candidate["total_bytes"],
            "ratio_of_original_percent": 100 * candidate["total_bytes"] / source_bytes,
            "payload_bytes": candidate["payload_bytes"],
            "retained_source_bytes": candidate["retained_source_bytes"],
            "framing_bytes": candidate["framing_bytes"],
            "chunks": candidate["chunks"],
            "actual_algorithms": candidate["actual_algorithms"],
            "elapsed_seconds": candidate["elapsed_seconds"],
        })
    result = {
        "source": str(source),
        "source_bytes": source_bytes,
        "edf_header_bytes": header_bytes,
        "data_records": records,
        "data_record_duration_seconds": record_duration,
        "duration_seconds": records * record_duration,
        "record_bytes": record_bytes,
        "eegdb_modes": MODES.split(","),
        "eegdb_one_minute_report": str(minute_report),
        "comparison_rows": comparison_rows,
        "candidate_report": str(candidate_path),
        "standalone_settings": {"zstd": "level 3, one thread", "gzip": "Go gzip level 6", "lz4": "pierrec/lz4 default frame"},
        "zstd": {
            "version": zstd_version,
            "level": 3,
            "threads": 1,
            "full_file": {
                "compressed_bytes": full_bytes,
                "ratio_of_original_percent": 100 * full_bytes / source_bytes,
                "elapsed_seconds": full_seconds,
            },
            "one_minute_edf_files": {
                "segments": segment_count,
                "sum_input_bytes_including_repeated_headers": split_input_bytes,
                "sum_compressed_bytes": segment_zstd_bytes,
                "ratio_of_original_percent": 100 * segment_zstd_bytes / source_bytes,
                "ratio_of_segment_inputs_percent": 100 * segment_zstd_bytes / split_input_bytes,
                "elapsed_seconds_sum": segment_seconds,
                "source_directory": str(segment_dir / "source"),
                "compressed_directory": str(zstd_segment_dir),
            },
        },
    }
    result_path = output / "comparison.json"
    result_path.write_text(json.dumps(result, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
    markdown = [
        "# EDF standalone compression vs EEGDB",
        "",
        f"- Input: `{source}` ({source_bytes:,} bytes)",
        f"- Duration: {records * record_duration:g} s; EDF data record: {record_duration:g} s",
        f"- Zstd: {zstd_version}; level {3}; one thread",
        "- All `ratio_of_original_percent` values use the original EDF byte size as denominator.",
        "- Each standalone algorithm compresses each valid one-minute EDF independently and sums compressed file sizes; repeated EDF headers are included.",
        "- EEGDB uses 60-second blocks: balanced and best (called smallest by the current storage API). EDB bytes include indexes and metadata.",
        "- Candidate totals retain the original EDF header and annotation bytes, then add candidate payloads and estimated 16-byte scalar or 24-byte plus channel-descriptor bundle framing. They are estimates, not an implemented EDF archive format.",
        "- Standalone times cover in-memory encoding only; EEGDB import time includes parsing and writing, so timings are diagnostic and not directly equivalent.",
        "",
        "| Method | Mode | Compressed bytes | Original size % | Time (s) |",
        "|---|---|---:|---:|---:|",
    ]
    for row in comparison_rows:
        size = row.get("compressed_bytes", 0)
        ratio = row.get("ratio_of_original_percent", 0)
        elapsed = row.get("elapsed_seconds", 0)
        markdown.append(
            f"| {row['method']} | {row['mode']} | {size:,} | {ratio:.2f}% | {elapsed:.3f} |"
        )
    markdown.extend([
        "",
        "The separate Zstd rows measure file-level compression. EEGDB rows measure signal-aware encoding plus EDB storage and indexing. The two ratios share the original EDF denominator, while EDB additionally includes its query indexes. Zstd time covers in-memory encoding only; EEGDB import time includes parsing and writing, so timings are not directly equivalent.",
        "",
    ])
    markdown_path = output / "comparison.md"
    markdown_path.write_text("\n".join(markdown), encoding="utf-8")
    print(f"\nSummary: {result_path}")
    print(f"Comparison table: {markdown_path}")
    print(f"EDF full-file Zstd: {full_bytes:,} bytes ({100 * full_bytes / source_bytes:.2f}%), {full_seconds:.2f}s")
    print(f"EDF one-minute Zstd: {segment_zstd_bytes:,} bytes ({100 * segment_zstd_bytes / source_bytes:.2f}%), "
          f"{segment_count} segments, {segment_seconds:.2f}s accumulated")
    print(f"EEGDB report: {minute_report}")
    return 0


if __name__ == "__main__":
    try:
        raise SystemExit(main())
    except (OSError, ValueError, subprocess.CalledProcessError) as exc:
        print(f"error: {exc}", file=sys.stderr)
        raise SystemExit(1)
