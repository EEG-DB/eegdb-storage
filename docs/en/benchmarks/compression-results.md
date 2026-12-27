# Lossless EDB measurements

[Documentation](../../../README.en.md#documentation) · [Benchmarks](README.md) · [简体中文](../../zh-CN/benchmarks/compression-results.md)

The file benchmark contains 79 INT16 EDF and four INT24 BDF recordings, totaling 1,067,039,984 source bytes and 1,064,290,240 digital signal bytes. Runs used Windows amd64, Go 1.26.12, CGO and eight Go processors. Times average two imports of the entire corpus per configuration with dynamic window caps and shared Huffman disabled.

Fast minimized import and verified scan times. Smallest with a 30-second cap minimized EDB bytes. Ratios divide digital signal bytes by complete EDB sizes including headers, dictionaries, indexes and checksums. Other database files are excluded. Units are decimal. Import includes parsing, source SHA-256, compression, synchronization and metadata. Scanning includes sample checks. Go TotalAlloc measures cumulative allocation. For application write throughput, run the write and flush benchmark separately.

| Cap (s) | Profile | EDB MB | Ratio | Import s | Scan s | Alloc GB |
| --- | --- | --- | --- | --- | --- | --- |
| 10 | fast | 551.940 | 1.928× | 5.92 | 1.554 | 1.726 |
| 10 | balanced | 371.992 | 2.861× | 11.27 | 3.869 | 2.097 |
| 10 | smallest | 360.080 | 2.956× | 22.10 | 4.507 | 4.702 |
| 30 | balanced | 363.842 | 2.925× | 10.96 | 3.848 | 2.910 |
| 30 | smallest | 351.693 | 3.026× | 22.64 | 4.493 | 6.289 |

[Cohort results](compression-cohorts.md)
