# Querying sparse signals

[简体中文](../../../engine/queries.md)

A request for `[1,5)` can return `[12, 0, -8]` with spans `[1,3)` and `[4,5)`. Position 2 is zero and position 3 is missing. Scatter compact values at offsets relative to the requested start. See the [working example](../../query.md).

## Select a read

Use a typed reader for compact values, `ReadChannelsByIndex` for separate index ranges, or `QueryStudySignalSnapshot` for one consistent view across channels under an exclusive lock. Check `SignalCoverage` when channels are absent. Use `ReadWindows` to retrieve live windows or a frozen snapshot.

## Plan and execute

Request 1–256 nonempty windows. Use distinct channels at one rate per window. Both relative microsecond bounds round up to sample indices. Two repeated windows of 512 positions on two channels cost 2048 positions even with gaps. `WindowCost` estimates work. Set `physical` to convert calibrated INT16 or INT24 samples.

Readers capture memory generations before resolving active files, then merge overlapping samples in write order. Publication precedes generation release. Live writes may occur between windows. A damaged frozen archive returns a conflict.
