#!/usr/bin/env python3
"""Build an aggregate summary from the per-file compression and resource reports."""

import csv
import json
from collections import defaultdict
from pathlib import Path
from statistics import median
import sys


def span(values, digits=2):
    return f"{median(values):.{digits}f} [{min(values):.{digits}f}, {max(values):.{digits}f}]"


def main(root):
    sources = {}
    for path in root.glob('*/comparison.json'):
        report = json.loads(path.read_text(encoding='utf-8'))
        sources[Path(report['source']).name] = report['source_bytes']
    with (root / 'resources/resource-results.csv').open(newline='') as file:
        measurements = list(csv.DictReader(file))
    groups = defaultdict(list)
    for row in measurements:
        key = (row['method'], row['mode'], row['window'])
        groups[key].append({
            'ratio': 100 * int(row['compressed_bytes']) / sources[row['input']],
            'wall': float(row['wall_s']),
            'cpu': float(row['user_cpu_s']) + float(row['system_cpu_s']),
            'rss': int(row['peak_rss_kib']) / 1024,
        })
    lines = [
        '# EEGDB compression benchmark: aggregate summary',
        '',
        f'{len(sources)} recordings; one process measurement per recording and method. Values are median [minimum, maximum]. '
        'The five recordings differ in size and format, so these descriptive statistics are not a cross-dataset performance ranking.',
        '',
        'Compression ratio uses each original EDF/BDF file as its denominator. CPU is user plus system time; '
        'RSS is peak resident memory. Process times include input reading and output writing for file-level methods; '
        'EDB includes import and report generation. Candidate measurements also include whole-record parsing into memory.',
        '',
        '## Standalone files and EDB',
        '',
        '| Method | Window | N | Compressed % | Wall s | CPU s | Peak RSS MiB |',
        '|---|---|---:|---:|---:|---:|---:|',
    ]
    for method, mode, window in sorted((k for k in groups if k[0] != 'candidate'),
                                       key=lambda k: (k[0] != 'file', k[1], k[2])):
        values = groups[method, mode, window]
        label = mode if method == 'file' else f'EDB {mode}'
        lines.append(f"| {label} | {window} | {len(values)} | "
                     f"{span([v['ratio'] for v in values])} | "
                     f"{span([v['wall'] for v in values])} | "
                     f"{span([v['cpu'] for v in values])} | "
                     f"{span([v['rss'] for v in values], 1)} |")
    lines.extend([
        '',
        '## Individual codec candidates',
        '',
        'Candidate sizes retain original headers and annotations, replace digital samples with encoded payloads, '
        'and add estimated framing. They are estimates, not generated EDF or EDB files.',
        '',
        '| Candidate | Window | N | Estimated % | Wall s | CPU s | Peak RSS MiB |',
        '|---|---|---:|---:|---:|---:|---:|',
    ])
    for method, mode, window in sorted(k for k in groups if k[0] == 'candidate'):
        values = groups[method, mode, window]
        lines.append(f"| {mode} | {window} | {len(values)} | "
                     f"{span([v['ratio'] for v in values])} | "
                     f"{span([v['wall'] for v in values])} | "
                     f"{span([v['cpu'] for v in values])} | "
                     f"{span([v['rss'] for v in values], 1)} |")
    lines.extend([
        '',
        'Detailed measurements: [resource-results.csv](resources/resource-results.csv). '
        'Per-record compression results: each recording directory’s `comparison.json` and `candidates.json`. '
        'The process resource benchmark is a single run for each case; short operations need repeated measurements '
        'before drawing speed conclusions.',
        '',
    ])
    path = root / 'summary.md'
    path.write_text('\n'.join(lines), encoding='utf-8')
    print(path)


if __name__ == '__main__':
    if len(sys.argv) != 2:
        raise SystemExit('usage: summarize_benchmark.py RESULT_DIR')
    main(Path(sys.argv[1]))
