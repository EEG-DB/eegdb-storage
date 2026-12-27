# Window planning and the read path

[Documentation](../../../README.en.md#documentation) · [Internals](README.md) · [简体中文](../../zh-CN/internals/read-path.md)

For reader selection, missing samples and real zeros, start with [Query data](../query-data/README.md).

## Plan and execute

Request 1–256 nonempty windows. Use distinct channels at one rate per window. Both relative microsecond bounds round up to sample indices. Two repeated windows of 512 positions on two channels cost 2048 positions even with gaps. `WindowCost` estimates work. Set `physical` to convert calibrated INT16 or INT24 samples.

Readers capture memory generations before resolving active files, then merge overlapping samples in write order. Publication precedes generation release. Live writes may occur between windows. A damaged frozen archive returns a conflict.
