# EDF/BDF compression comparison

The benchmark compares 60-second EEGDB `balanced` and `smallest` (`best`) imports
with whole-file and independent one-minute Zstd, Gzip, and LZ4 compression.
It also measures each eligible lossless signal codec candidate over the full
recording and independent 60-second signal windows. Candidate sizes retain the
source header and annotations and add estimated framing; they are not EDB files.

Run once per recording, using a separate output directory for each file:

```bash
python3 scripts/benchmark_edf_comparison.py /path/to/recording.edf \
  --output benchmark-results/run/recording
```

After running every input in a directory, measure process resources and write
the aggregate summary:

```bash
python3 scripts/benchmark_resources.py /path/to/recordings benchmark-results/run
python3 scripts/summarize_benchmark.py benchmark-results/run
```

`summary.md` reports medians and ranges across recordings. Individual files
retain `comparison.json` and `candidates.json`; `resources/resource-results.csv`
contains each process measurement. The resource pass runs compiled binaries
individually and measures wall time, user plus system CPU time, and peak RSS.
Candidate process memory includes parsing the whole input into memory. Results
from a single run are descriptive; repeat measurements for timing conclusions.
