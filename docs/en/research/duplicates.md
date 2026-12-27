# Duplicate detection

[Documentation](../../../README.en.md#documentation) · [Research](README.md) · [简体中文](../../zh-CN/research/duplicates.md)

Compare declared source files and visible signals separately. Empty signals and missing source digests do not form duplicate groups. A match does not imply matching labels, events or identity. Compare fingerprints only within a version.

### eegdb-signal-v1

Use little-endian fields without padding and prefix UTF-8 strings with uint64 byte lengths. Write the version string and uint64 channel count. In ascending channel ID order write label, type, unit, uint16 ID, uint8 data type, float64 sample rate and physical bounds, int32 digital bounds and uint64 merged span count. For each span write its two uint64 half-open endpoints and raw values (sign-extended int32 for INT24). Reads of up to 65,536 samples add no separators. Gaps retain their positions. The fingerprint excludes origin, identity, paths, study names, events, quality marks and compression. Cropping or recalibration can change a match.

[Implementation](../../../internal/db/duplicates.go) · [Freeze](datasets.md)

Pass 1–32 distinct study IDs to `Store.CheckDuplicates(ctx, ids, mode, limit)`. Select `file`, `signal` or `both`. Retry the full comparison if a study changes during the read.
