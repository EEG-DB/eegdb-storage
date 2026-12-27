# Layers, working labels and revisions

[Documentation](../../../README.en.md#documentation) · [Research](README.md) · [简体中文](../../zh-CN/research/annotations.md)

Within a study, set IDs distinguish results even when names match. An optional immutable layer defines global or channel scope, allowed time modes, exclusivity, epoch duration and label definitions. Its sets share rules. Epochs align to the grid and last exactly one epoch. Entire-record labels start at zero and Studio checks the end against the duration. Exclusive layers reject overlapping labels and equal starts on the same target. Use `definition_id` and `time_kind` for individual labels. Target at most one of a single channel, a channel list or derived leads. Each derivation records a common montage ID and version plus a lead ID, name and distinct inputs with finite nonzero weights.

The Python example creates study `s1` with channel 0. Creation saves revision 1. Working edits are shared and do not append revisions. Save against the latest `base_revision` or handle `ErrConflict`. Omitting labels snapshots the working copy. Supplying an array replaces it atomically, including an empty array to clear it. Restore copies saved metadata and labels into a new head. Deleting an unpublished set removes its history. Sets with publications cannot be deleted directly. Published consensus is immutable.

Use nonnegative relative microseconds, equal endpoints for points and half-open intervals otherwise. Preserve label IDs on update. Query by overlap, exact channel and label. Confidence is in [0,1]. The table maps Go calls to JSON operations for C and .NET. Use `study_id` and the relevant `set_id`. Free C results with `eegdb_storage_client_free`. Local access includes private drafts. Storage maintains ownership, publication and review. A server authenticates callers and enforces database grants.

<!-- run -->
```python
from tempfile import TemporaryDirectory
from eegdb_storage import Storage

with TemporaryDirectory() as path, Storage(path) as db:
    db.create_study(dict(study_id="s1", channels=[
        dict(channel_id=0, label="C3", sample_rate=256, data_type=1)]))
    first = db.create_annotation_set("s1", "Manual review", source="manual")
    sid = first["set_id"]
    point = db.add_annotation("s1", sid, {"label": "A", "start_us": 0, "end_us": 0})
    db.add_annotation("s1", sid, {
        "label": "B", "start_us": 100, "end_us": 500, "channel_id": 0,
        "confidence": 0.95, "description": "Needs review",
    })
    db.update_annotation("s1", sid, dict(point, label="C"))
    working = db.query_annotations("s1", sid, start_us=0, end_us=200)
    assert len(working) == 2
    second = db.save_annotation_revision("s1", sid, base_revision=1)
    assert len(second["labels"]) == 2
    restored = db.restore_annotation_revision("s1", sid, base_revision=2, revision=1)
    assert restored["revision"] == 3 and restored["labels"] == []
    assert db.get_annotation_revision("s1", sid, 2) == second
```

## Go, C and .NET

Use `eegdb_storage_client_annotations_json` or `Storage.AnnotationsJson`. Supply `study_id` and, except for creation, listing and study-wide history, `set_id`. After a signal change, recheck and save labels before freezing.

```json
{"op":"create_set","study_id":"s1","info":{"name":"review"},"labels":[]}
```

| Method | JSON op | Input | Result |
|---|---|---|---|
| CreateAnnotationSet | create_set | info, labels | Revision 1 |
| ListAnnotationSets | list_sets | | Set metadata |
| UpdateAnnotationSet | update_set | info | {} |
| DeleteAnnotationSet | delete_set | | {} |
| AddAnnotation | add | annotation | Label with ID |
| BatchAddAnnotations | batch_add | labels | Labels with IDs |
| UpdateAnnotation | update | annotation | {} |
| DeleteAnnotation | delete | label_id | {} |
| QueryAnnotations | query | optional filter | Working labels |
| SaveAnnotationRevision | save | base_revision, optional labels | New revision |
| RestoreAnnotationRevision | restore | base_revision, revision | New revision |
| GetAnnotationRevision | get | revision, zero or omitted for latest | Snapshot |
| AnnotationHistory | history | | Newest first per set, null labels |

[Publication](reviews.md)
