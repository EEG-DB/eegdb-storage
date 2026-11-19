#!/usr/bin/env python3
"""Measure process CPU, peak RSS and wall time for EDF compression methods."""

import csv
import argparse
import json
import os
from pathlib import Path
import subprocess
import sys


REPO = Path(__file__).resolve().parents[1]
SOURCE_DIR = None
RESULT_DIR = None
RESOURCE_DIR = None
FORMATS = ['method', 'input', 'mode', 'window', 'wall_s', 'user_cpu_s', 'system_cpu_s',
           'peak_rss_kib', 'filesystem_reads', 'filesystem_writes', 'compressed_bytes']


def run_timed(method, source, mode, window, command, compressed_bytes=None):
    tag = f'{source.stem}-{method}-{mode}-{window}'
    timing = RESOURCE_DIR / f'{tag}.time'
    result = subprocess.run(['/usr/bin/time', '-f', '%e,%U,%S,%M,%I,%O', '-o', str(timing), *map(str, command)],
                            cwd=REPO, capture_output=True, text=True)
    if result.returncode:
        raise RuntimeError(f'{tag}: {result.stderr[-2000:]}')
    wall, user, system, rss, reads, writes = timing.read_text().strip().split(',')
    if compressed_bytes is None:
        if method == 'candidate':
            compressed_bytes = json.loads(result.stdout)[0]['total_bytes']
        elif method == 'file':
            compressed_bytes = sum(item['compressed_bytes'] for item in json.loads(result.stdout))
        else:
            compressed_bytes = next(item['edb_bytes'] for item in json.loads(
                (RESOURCE_DIR / f'{tag}.json').read_text())['results'] if item['status'] == 'OK')
    return dict(zip(FORMATS, [method, source.name, mode, window, float(wall), float(user),
                             float(system), int(rss), int(reads), int(writes), compressed_bytes]))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('source_dir', type=Path, help='directory containing EDF/BDF inputs')
    parser.add_argument('result_dir', type=Path, help='result directory from benchmark_edf_comparison.py')
    args = parser.parse_args()
    global SOURCE_DIR, RESULT_DIR, RESOURCE_DIR
    SOURCE_DIR = args.source_dir.resolve()
    RESULT_DIR = args.result_dir.resolve()
    RESOURCE_DIR = RESULT_DIR / 'resources'
    RESOURCE_DIR.mkdir(parents=True, exist_ok=True)
    cache = os.environ.copy()
    cache['GOCACHE'] = '/tmp/eegdb-edf-benchmark-gocache'
    binaries = {}
    for name in ('file-compress', 'codec-candidates', 'compare-compression'):
        binary = RESOURCE_DIR / name
        subprocess.run(['go', 'build', '-o', str(binary), f'./cmd/{name}'], cwd=REPO,
                       env=cache, check=True)
        binaries[name] = binary
    rows = []
    sources = sorted([*SOURCE_DIR.glob('*.edf'), *SOURCE_DIR.glob('*.bdf')])
    for source in sources:
        print(source.name, flush=True)
        segments = sorted(path for path in (RESULT_DIR / source.stem / 'zstd-1min-edf/source').iterdir()
                          if path.is_file() and path.suffix.lower() in ('.edf', '.bdf'))
        if not segments:
            raise RuntimeError(f'no one-minute segments for {source}')
        for algo in ('zstd', 'gzip', 'lz4'):
            for window, files in (('full', [source]), ('1min', segments)):
                out = RESOURCE_DIR / source.stem / algo / window
                rows.append(run_timed('file', source, algo, window,
                                      [binaries['file-compress'], '-algo', algo, '-outdir', out, *files]))
        candidates = json.loads((RESULT_DIR / source.stem / 'candidates.json').read_text())
        names = list(dict.fromkeys(item['algorithm'] for item in candidates))
        for name in names:
            for window, seconds in (('full', 0), ('1min', 60)):
                rows.append(run_timed('candidate', source, name, window,
                                      [binaries['codec-candidates'], '-algorithm', name,
                                       '-window', str(seconds), source]))
        for mode in ('balanced', 'smallest'):
            tag = f'{source.stem}-edb-{mode}-1min'
            report = RESOURCE_DIR / f'{tag}.json'
            display_mode = 'best' if mode == 'smallest' else mode
            measurement = run_timed('edb', source, display_mode, '1min',
                                  [binaries['compare-compression'], '-modes', mode, '-block-ms', '60000',
                                   '-tmp', RESOURCE_DIR / 'temp' / tag,
                                   '-report', RESOURCE_DIR / f'{tag}.xlsx',
                                   '-json', report, source], compressed_bytes=0)
            measurement['compressed_bytes'] = next(item['edb_bytes'] for item in
                                                   json.loads(report.read_text())['results']
                                                   if item['status'] == 'OK')
            rows.append(measurement)
        with (RESOURCE_DIR / 'resource-results.csv').open('w', newline='') as f:
            writer = csv.DictWriter(f, FORMATS)
            writer.writeheader()
            writer.writerows(rows)
    (RESOURCE_DIR / 'resource-results.json').write_text(json.dumps(rows, indent=2) + '\n')
    print(f'{len(rows)} measurements: {RESOURCE_DIR / "resource-results.csv"}')


if __name__ == '__main__':
    try:
        main()
    except (RuntimeError, subprocess.CalledProcessError) as exc:
        print(exc, file=sys.stderr)
        sys.exit(1)
