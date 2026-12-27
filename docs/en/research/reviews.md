# Publication and review

[Documentation](../../../README.en.md#documentation) · [Research](README.md) · [简体中文](../../zh-CN/research/reviews.md)

Use `store.Reviews(studyID, actor)`. Embedded applications supply the actor. Server sessions authenticate it. Protect files and backups because local file access exposes drafts.

## Personal results

`Create` or `CreateInLayer` saves revision 1 with its owner. Pass the current base and complete labels to `Revise`. Reload on conflict. `Publish` publishes your latest revision. New drafts leave existing publications intact. `History` and `Version` expose your drafts and public versions.

## Independent submissions

1. The reviewer uses `CreateTask` to select at least two distinct other actors. Find assigned work with `Tasks` or `Task`.
2. During `collecting`, each annotator calls `SubmitLabels` once. Empty labels mean the check found nothing. Participants see their own submissions and the reviewer sees progress.
3. Once `ready`, the reviewer compares submissions and calls `ReviewLabels` with the complete consensus and a reason. The decision locks at `reviewed`.
4. `PublishConsensus` creates the consensus set, publishes revision 1 and marks the task `published` atomically. Use another task for corrections.

Events, quality marks and prior publications remain visible. Delay personal publication until independent reviews finish. Use the resulting set and revision for [freezing](datasets.md).
