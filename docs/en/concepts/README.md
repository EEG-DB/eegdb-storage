# Concepts

[Documentation](../../../README.en.md#documentation) · [简体中文](../../zh-CN/concepts/README.md)

A database can hold many nights. A Study usually represents one night. Each Study defines its channels and each channel has its own sample indices.

| Question | Decision |
| --- | --- |
| Are two nights from one person? | Verify [registry assignments](../research/people.md) and keep distinct Study IDs. |
| Does index 256 denote the same time on two channels? | Compare rates and origins first. See the [data model](data-model.md). |
| Does a zero mean a dropout? | Inspect [signal spans](../query-data/README.md). Handle missing positions separately from zeros. |
| Which type should I use? | Match acquisition precision to [type IDs and containers](../reference/python.md#write_channels--write_array--read_array) and retain calibration. |
