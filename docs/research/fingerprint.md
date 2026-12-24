# 判断两条记录是否重复 / Duplicate detection

同一个 EDF 文件导入两次，之后只在一份记录上补写了信号。按来源文件比较依然命中，按当前波形比较可能不再命中。反过来，文件头不同也可能包含完全相同的波形。两项结果都不能自行确定人员身份。

调用 `Store.CheckDuplicates(ctx, ids, mode, limit)`，传入同库 1–32 个不同的 Study ID。`file` 使用来源声明的 SHA-256，缺失或无效时跳过。`signal` 对可见信号计算摘要，空信号不参与分组。`both` 分别计算两组。`Store.Fingerprint` 读取单条记录的指纹。读取中检测到变更时重新获取完整结果，跨批比较需核对版本。

## 信号摘要 eegdb-signal-v1

按通道 ID 升序和每个通道自己的样本索引读取可见值，包含尚未刷盘的写入。每次最多读取 65536 点。缺口保留原始位置，既不插值也不填零。文件路径、Study 名称、人员信息、绝对时间原点、事件、质量标注和压缩方式均不参与摘要。裁剪、重新采样、通道重命名或重新标定后的记录可能不匹配。

SHA-256 输入采用小端编码，无填充。字符串为 uint64 字节数和对应 UTF-8 字节。

1. 写入版本字符串 `eegdb-signal-v1` 和 uint64 通道数。
2. 对每个通道写入标签、类型和单位字符串，然后依次写入通道 ID（uint16）、数据类型（uint8）、采样率与物理上下限（float64，先下限再上限）、数字下限及上限（int32）和连续区间数（uint64）。采用原始标定端点，省略由端点推导的 scale 和 offset。
3. 按升序写入合并相邻区间后的每段起止索引（两个 uint64，左闭右开），随即写入该段原始样本。INT24 用符号扩展的 int32，其余类型用原始位宽。分块读取不引入额外分隔符。

## English

Compare declared source files and visible signals separately. Empty signals and missing source digests do not form duplicate groups. A match does not imply matching labels, events or identity. Compare fingerprints only within a version.

### eegdb-signal-v1

Use little-endian fields without padding and prefix UTF-8 strings with uint64 byte lengths. Write the version string and uint64 channel count. In ascending channel ID order write label, type, unit, uint16 ID, uint8 data type, float64 sample rate and physical bounds, int32 digital bounds and uint64 merged span count. For each span write its two uint64 half-open endpoints and raw values (sign-extended int32 for INT24). Reads of up to 65,536 samples add no separators. Gaps retain their positions. The fingerprint excludes origin, identity, paths, study names, events, quality marks and compression. Cropping or recalibration can change a match.

[指纹计算 / Implementation](../../internal/db/duplicates.go) · [冻结 / Freeze](datasets.md) · [文档目录 / Guides](../README.md)
