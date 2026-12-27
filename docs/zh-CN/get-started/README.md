# 快速入门

[文档目录](../../../README.md#文档目录) · [English](../../en/get-started/README.md)

选择一种语言，用临时库完成第一次读写。示例使用合成样本，无需真实记录或服务器。

1. [安装 SDK](installation.md)，确认工具链与原生库平台匹配。
2. [Python](python.md) 应读回 `[12, 0, -8]`，[Go](go.md) 应读回 `[1 2 3]`。两者都会先关闭再打开数据库。
3. [理解时间和索引](../concepts/data-model.md)，再[写入两条通道](../write-data/README.md)，[按有效区间读回](../query-data/README.md)。

若包加载或打开目录失败，先查[常见问题](../manage/troubleshooting.md)。
