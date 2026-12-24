# 从一段记录理解数据模型 / Recording model

一次睡眠监测可以包含两条 EEG、一条眼电和一条心电。在 EEGDB 中，这次记录是一个 `Study`。同一个人第二晚的监测使用另一个 Study，两晚通过[人员登记](PEOPLE.md)关联。

## 三种坐标 / Coordinates

| 对象 | 坐标 | 示例 |
| --- | --- | --- |
| 样本、覆盖范围与质量标记 | 每条通道自己的索引 | 256 Hz 通道的 `[256,512)` 是第 2 秒 |
| 研究标注、时间窗口 | 相对记录起点的微秒 | `[1000000,2000000)` 在 512 Hz 通道对应 `[512,1024)` |
| 采集事件 | 采集时钟 | 先扣除记录原点，再与上面两条通道对齐 |

区间左闭右开。研究标注允许起止相同，表示一个点。窗口必须有正宽度。`StudyID` 标识记录，`ChannelID` 在本记录内选择通道，0 是有效编号。`subject_id` 与 `patient_id` 是描述字段，不能用来替代已经复核的人员关联。

## 写入一条 Study / Ingest

1. 在 `CreateStudy` 时给出通道定义，包括采样率、样本类型、单位和所需的标定端点。`UpdateStudyMetadata` 可调整描述字段。未传入的字段保持原值，传入 `Attributes` 会整体替换属性集合。
2. 新建时省略导入状态会得到 `ready`。分批导入应在写入前显式调用 `SetIngestState` 标记 `importing`，避免其他流程过早冻结。每批核对返回点数，逐通道检查 `SignalCoverage`，事件单独确认。
3. 完成写入并成功 `Flush` 后由调用方设为 `ready`。失败时记录 `failed` 和至多 512 字节的说明。续传前重新设为 `importing` 并核对已有覆盖。切到 `importing` 或 `ready` 会清除失败说明。
4. 非空信号写入会推进 `signal_revision`。保存标注时记录当时的信号修订。继续写信号后，冻结前需要重新核对并保存、发布适用于新信号的标注版本。

| 类型 / Type | Go 容器 / Slice | 注意事项 |
| --- | --- | --- |
| INT16 | `[]int16` | ADC 数字值，读取物理量时使用通道标定 |
| INT24 | `[]int32` | 有效范围 −8,388,608 至 8,388,607 |
| FLOAT32 / FLOAT64 | `[]float32` / `[]float64` | 保留通道定义的精度 |
| INT64 | `[]int64` | 保留整数位宽 |

## 事件、质量和标注 / Which record should I use?

- 刺激、触发或采集系统输出用 `AppendEvents` 和 `QueryEvents`。追加与信号批次分别提交，重试前检查已保存的事件。
- 通道 0 从索引 0 到 512 出现平线，可用 `AddQualityAnnotation` 保存 `flatline`，用 `QueryQualityOverview` 查询标记和汇总。质量等级不会改写样本或自动屏蔽读取。
- 睡眠分期、人工判读或共识结论用[独立标注集](ANNOTATIONS.md)。冻结可以选择一个已发布版本。需要完整事件和质控记录时须另外保存这些输入。

A study is a recording, while a person may have multiple studies. Index samples per channel, express research labels in relative microseconds and subtract the recording origin from acquisition events. Set multi-step imports to `importing` explicitly, flush and verify them, then set `ready`. Review labels again after signal changes.

[读取窗口 / Queries](engine/queries.md) · [源码 / Types](../internal/domain/types.go) · [文档目录 / Guides](README.md)
