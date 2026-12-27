# Cohorts and encoding choices

[Documentation](../../../README.en.md#documentation) · [Benchmarks](README.md) · [简体中文](../../zh-CN/benchmarks/compression-cohorts.md)

Cohort rows break down the [83-recording benchmark](compression-results.md). Compare profiles with the same input and window limits. The selection table counts each directly stored channel block at most once per feature when it contains a matching frame or partition. Nested codecs are excluded. Counts do not measure attributable savings.

The single-thread test uses an Intel Core i9-12900H with AVX2 disabled or enabled. Each value is the median of five 150 ms runs on synthetic signals. The timings exclude parsing and disk I/O.

| Cap (s) | Profile | Cohort (n) | EDB MB | Import s |
| --- | --- | --- | --- | --- |
| 10 | balanced | chbmit（5） | 80.389 | 2.00 |
| 10 | balanced | eegmmidb（70） | 61.633 | 3.10 |
| 10 | balanced | sleep-edfx（3） | 209.092 | 5.64 |
| 10 | balanced | Recorded EEG (5) | 20.878 | 0.53 |
| 10 | smallest | chbmit（5） | 76.304 | 4.27 |
| 10 | smallest | eegmmidb（70） | 55.865 | 7.00 |
| 10 | smallest | sleep-edfx（3） | 207.141 | 9.24 |
| 10 | smallest | Recorded EEG (5) | 20.770 | 1.59 |
| 30 | balanced | chbmit（5） | 78.895 | 1.67 |
| 30 | balanced | eegmmidb（70） | 59.767 | 3.79 |
| 30 | balanced | sleep-edfx（3） | 205.141 | 4.85 |
| 30 | balanced | Recorded EEG (5) | 20.040 | 0.66 |
| 30 | smallest | chbmit（5） | 74.901 | 3.86 |
| 30 | smallest | eegmmidb（70） | 54.495 | 7.48 |
| 30 | smallest | sleep-edfx（3） | 202.417 | 8.64 |
| 30 | smallest | Recorded EEG (5) | 19.881 | 2.66 |

## Block counts

| s | Profile | Dictionary | Rice zero runs | rANS | Dual Graph Rice | Shift |
| --- | --- | --- | --- | --- | --- | --- |
| 10 | fast | 0 | 0 | 0 | 0 | 3109 |
| 10 | balanced | 11145 | 214 | 0 | 0 | 165 |
| 10 | smallest | 11100 | 113 | 3323 | 28217 | 1694 |
| 30 | balanced | 3773 | 207 | 0 | 0 | 40 |
| 30 | smallest | 3689 | 98 | 1432 | 12634 | 146 |

## SIMD

| Operation | AVX2 off µs | AVX2 on µs | Reduction |
| --- | --- | --- | --- |
| Delta pack 10,000 | 24.884 | 19.456 | 21.8% |
| Rice estimate 256 | 1.422 | 0.848 | 40.4% |
| Rice encode 256 | 2.476 | 1.860 | 24.9% |
| Rice estimate 4,096 | 29.015 | 19.525 | 32.7% |
| Rice encode 4,096 | 45.293 | 35.276 | 22.1% |
