# 核心概念

[文档目录](../../../README.md#文档目录) · [English](../../en/concepts/README.md)

一个数据库可以容纳多晚记录。一晚通常对应一条 Study。通道定义属于 Study，样本索引属于通道。

| 问题 | 选择依据 |
| --- | --- |
| 两晚记录属于同一个人吗？ | 通过[人员登记](../research/people.md)核实，保留不同的 Study ID。 |
| 两个通道的索引 256 表示同一时刻吗？ | 先比较采样率和原点。见[数据模型与三种坐标](data-model.md)。 |
| 零值表示设备掉线吗？ | 查看[信号有效区间](../query-data/README.md)。缺失位置与数值零分开处理。 |
| 数据类型怎么选？ | 根据采集精度、[类型编号和容器](../reference/python.md#write_channels--write_array--read_array)选择，保留原始标定。 |
