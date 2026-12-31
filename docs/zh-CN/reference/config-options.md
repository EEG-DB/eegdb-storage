# 配置参数参考

[文档目录](../../../README.md#文档目录) · [参考手册](README.md) · [English](../../en/reference/config-options.md)

下表列出嵌入式接口支持的全部键。要设置、验证或清除保存值，见[配置数据库](../manage/configuration.md)。

## 参数和单位

| 键 | 引擎默认值 | 类型与范围 | 可修改时间 |
| --- | --- | --- | --- |
| [compression](#compression) | `lz4` | 编码名 | 打开、运行中，可持久化 |
| [max_block_duration_sec](#max_block_duration_sec) | `60` | 0.001–4294967.295 秒，精确到毫秒 | 打开、运行中，可持久化 |
| `compact_block_codec` | `zstd` | L0 → L1 编码名 | 打开 |
| `compact_l2_block_codec` | `smallest` | L1 → L2 编码名 | 打开 |
| `memtable_size` | `67108864` | 每张表的字节阈值，1 至 2⁶³−1 | 打开 |
| `memtable_count` | `2` | 每条 Study 2 至 2147483647 张表 | 打开 |
| `flush_interval` | `5m` | 非负时长，0s 关闭定时刷盘 | 打开 |
| `compaction_interval` | `0s` | 非负时长，0s 关闭定时合并 | 打开 |

### compression

选择内存表刷盘时的无损编码策略。三个编码参数都接受 `lz4`、`zstd`、`fast`、`balanced`、`smallest`、`flac` 和 `wavpack`。压实按目标层使用独立参数。比较策略时用同一段数据测量大小、CPU 时间和读回速度。

### max_block_duration_sec

限定 SSTable 物理块的时长。L0 使用 `fast`、`balanced` 或 `smallest` 无损写入 INT16 和 INT24 通道时，按原始字节数与近期压缩结果[决定是否等分](../internals/write-path.md)。其他编码沿用原分块策略。L1 合并时兼顾短查询成本，对仅由信号变化触发的切分比较实际编码大小。L2 归档比较整块与候选分块的编码和索引开销。较大的块能减少索引开销，也可能增加短查询的解码量。此参数不改变采集批次、WAL 同步频率或刷盘间隔。

Delta+BitPack 在每个通道的连续数据内根据差分位宽、段头和对齐开销选择分段边界。平稳信号可以整块编码。其他算法按各自的帧结构编码。

运行中修改的块时长上限在下一次刷盘或合并读取策略时生效。已写文件不会因设置变更立即重写。Studio 新建库默认选择 `balanced`，块时长上限为 60 秒。

### memtable_size / memtable_count

大小以字节输入，128 MiB 写作 `134217728`。张数包含活动表和等待刷盘的不可变表。并行写入多条 Study 会分别使用缓冲区。估算内存还应计入编码器、索引和查询结果。表中范围是输入校验边界，请按实际可用资源取值。

### flush_interval / compaction_interval

使用 Go 时长字符串，例如 `500ms`、`30s`、`5m`。关闭定时刷盘后，容量阈值、显式刷盘和正常关闭仍可触发写文件。合并间隔为零时关闭自动压实。设为正值后，数据库启动和刷盘发布都会触发 L0 检查。同一 Study 有至少 4 个活动 L0 文件，或至少 2 个文件且合计达到压实目标文件大小时，后台执行 L0 → L1。每次最多处理 8 个文件，仍有积压时重新排队。每个数据库有一个后台压实工作线程，定时扫描继续处理少量余留文件和 L1 → L2。修改这些参数需要关闭再打开。

[性能测量](../manage/performance.md) · [错误排查](../manage/troubleshooting.md) · [校验实现](../../../internal/db/embedded.go)
