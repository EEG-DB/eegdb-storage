# EDB 信号段 / Inside an EDB segment

一个 `.edb` 是一个不可变 SSTable。`storage.OpenEDB(path)` 可检查一个文件的通道目录，按样本类型调用 `ReadInt16`、`ReadInt24` 等方法，完成后关闭 Reader。跨段重叠、未刷盘数据和标注需要通过 `Store` 读取。

## 文件布局 / On-disk layout

[序列化定义](../../internal/sstable/layout.go)使用小端字段。按文件头和尾部给出的偏移定位各区域，避免将 Go 结构体的内存尺寸当作落盘长度。

| 顺序 | 内容 | 作用 |
| --- | --- | --- |
| 1 | 文件头，64 字节 | `EEGS`、格式版本 `0x02`、标志、索引上下界、通道数、块数、时长、偏移和 CRC32 |
| 2 | 冻结归档可附加 32 字节指纹 | 读取冻结副本时与清单核对，普通段从文件头指示的位置读通道目录 |
| 3 | 通道目录 | 解析各通道定义和采样网格 |
| 4 | 数据块 | 24 字节块头、通道位图、通道数据块及 4 字节块校验 |
| 5 | 块索引与通道索引 | 先缩小候选范围，再读取指定通道相交的数据 |
| 6 | 可选的模型目录与 Bloom 过滤器 | 供使用相应特性的文件读取 |
| 7 | 文件尾，32 字节 | 各索引与可选区域的偏移 |

## 为什么一个块里有多个索引网格 / Mixed sample rates

一个从 2 秒开始、持续 1 秒的完整时间块，可同时容纳 256 Hz 通道的 `[512,768)` 和 512 Hz 通道的 `[1024,1536)`。块头用相对微秒定位窗口，时长用毫秒。每个 chunk 的 18 字节头记录通道、类型、算法、样本数、压缩字节数、窗口内样本偏移与 CRC16。偏移按所属通道的采样率解释。

例如第一条通道缺少开头四个点，首段有效值在索引 516，窗口内偏移为 4。解码后必须按偏移还原位置。文件头的最小与最大索引也不能直接当作所有通道共有的时间范围。

## 三种粒度 / Granularity

- MemTable 容量影响一次刷盘包含多少数据。
- 存储窗口决定哪些时间相近的通道片段进入同一个块，支持固定或动态窗口。
- 编码分段在块内划分载荷。算法号和载荷由 [Codec](https://github.com/EEG-DB/eegdb-codec) 解释。文件布局由 Storage 的 [Writer](../../internal/sstable/writer.go) 与 [Reader](../../internal/sstable/reader.go) 共同维护。

Read the directory and footer offsets from the file. A block has a shared time origin, while each chunk carries a sample offset on its channel grid. Use the store when several files or memory generations contribute to the result.

[单段 API / Reader](../../pkg/storage/edb.go) · [写入过程 / LSM](lsm.md) · [文档目录 / Guides](../README.md)
