# Recording model

[Documentation](../../../README.en.md#documentation) · [Concepts](README.md) · [简体中文](../../zh-CN/concepts/data-model.md)

A night of EEG, EOG and ECG is one Study. Assign a new Study ID to the next night and link both through [person registration](../research/people.md). Descriptive `patient_id` and `subject_id` fields do not establish verified identity.

## Three clocks

| Object | Coordinate | Example |
| --- | --- | --- |
| Samples, coverage, quality marks | Per-channel sample index | At 256 Hz, [256,512) covers seconds 1 to 2 |
| Annotations and windows | Microseconds from recording start | [1000000,2000000) corresponds to [512,1024) at 512 Hz |
| Acquisition events | Acquisition clock | Subtract the recording origin before alignment |

Channel 0 is valid. Ranges include the start and exclude the end. Equal annotation bounds denote a point. Windows require positive width.

## Ingest

1. Define rates, types, units and calibration endpoints in `CreateStudy`. `UpdateStudyMetadata` retains omitted fields and replaces the entire attributes map when supplied.
2. New studies default to `ready`. Set `importing` before a multi-step import. Verify coverage per channel and check events separately.
3. Flush before setting `ready`. On failure, record `failed` and up to 512 bytes of detail. Recheck coverage before resuming. Moving to `importing` or `ready` clears the failure message.
4. Nonempty signal writes advance `signal_revision`. Recheck, save and publish labels against the current revision before freezing.

INT16 uses `[]int16`. INT24 occupies `[]int32` with values from −8388608 to 8388607. Use channel calibration to convert ADC values. FLOAT32, FLOAT64 and INT64 use their corresponding Go widths.

## Events, quality and labels

Use `AppendEvents` and `QueryEvents` for triggers. Events commit separately. Use `AddQualityAnnotation` and `QueryQualityOverview` for flatlines. Flags preserve samples and do not automatically mask reads. Store human scores in [annotation sets](../research/annotations.md). A snapshot can include a published revision. Archive complete event and quality histories separately.
