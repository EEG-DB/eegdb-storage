# Frozen datasets

[Documentation](../../../README.en.md#documentation) · [Research](README.md) · [简体中文](../../zh-CN/research/datasets.md)

Two nights from one person must stay in one split. A successful `Freeze` produces a manifest with a unique `snapshot_id`.

## Before publication

Select distinct ready studies with signal and verified assignments. Choose a unique name and version pair and assign every member to train, validation or test. The caller computes the split. Seed and weights document that choice. Check [duplicates](duplicates.md). To include labels, supply both a published set ID and revision matching the study’s current signal revision. Omit both for an empty label list.

## Snapshot contents

The manifest includes study IDs, splits, scoped pseudonyms, signal fingerprints and versions, channel definitions, coverage endpoints and selected labels. Lossless signal archives under `snapshots/` can be shared by versions. Live edits and deletions leave the frozen copy intact. Save source files, events, quality data and preprocessing parameters separately.

Use `Manifest` and `CheckDataset` to verify membership and review registry changes. Read by snapshot ID and inspect spans before training. Deleting a dataset permits later collection of unreferenced archives. See [recovery](../manage/backup-restore.md).
