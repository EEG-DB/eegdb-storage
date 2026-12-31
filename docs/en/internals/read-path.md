# Window planning and the read path

[Documentation](../../../README.en.md#documentation) · [Internals](README.md) · [简体中文](../../zh-CN/internals/read-path.md)

For reader selection, missing samples and real zeros, start with [Query data](../query-data/README.md).

## Plan and execute

Request 1–256 nonempty windows. Use distinct channels at one rate per window. Both relative microsecond bounds round up to sample indices. Two repeated windows of 512 positions on two channels cost 2048 positions even with gaps. `WindowCost` estimates work. Set `physical` to convert calibrated INT16 or INT24 samples.

Readers capture memory generations before resolving active files, then merge overlapping samples in write order. Publication precedes generation release. Live writes may occur between windows. A missing archive, an archive identity mismatch or a decoding error returns a conflict.

## Queries and integrity checks

Ordinary queries, including frozen windows and individual file reads, skip EDB CRCs and still check formats, indexes, offsets and lengths. File lookup uses sorted sample starts and prefix maxima of exclusive ends. The range cache holds up to 4,096 active references per study and 16,384 per database. Larger studies fall back to linear filtering. Legacy mixed-rate files with unknown aggregate bounds remain candidates. DeltaBitPack, LPC-Rice, Predictive Rice and Ranked Columnar streams use lazy partition indexes to decode overlapping partitions. Each reader budgets about 2 MiB for indexes. A batch uses up to four workers for independent channels.

Decodable corruption can silently change results. Run `CheckIntegrity(ctx, false)` or `check_integrity(quick=False)` periodically and inspect the report. Full checks cover blocks and chunks in active files and frozen archives. Quick checks skip the block scan. Compaction and freezing verify input files. Backup and restore retain integrity checks. WAL, transport frame and native codec checks remain in place.
