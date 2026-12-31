# 测量写入、查询和内存

[文档目录](../../../README.md#文档目录) · [数据库管理](README.md) · [English](../../en/manage/performance.md)

从一段有代表性的合成记录开始。记录通道数、采样率、样本类型、缺口分布、磁盘、可用内存和 `get_config()`。每次使用新目录、相同输入和相同刷盘边界，只改变一个参数。

| 现象 | 实验 | 同时核对 |
| --- | --- | --- |
| 采集写入延迟高 | 固定每通道批次大小，比较逐通道调用和一次 `WriteChannels` | WAL 同步次数、写入延迟分布和最大等待时间 |
| 文件偏大 | 固定编码，比较 1000 和 60000 毫秒的块上限，再固定上限比较编码 | 关闭后 EDB 总字节、整个目录大小、CPU 时间 |
| 拖动波形缓慢 | 对同一记录交替读 1 秒和 30 秒，分开记录首读和重复读 | 每次请求的通道数、解码和数组转换时间 |
| 内存偏高 | 分别降低读窗批量、活动 Study 数和内存表阈值 | 进程峰值内存、写入阻塞和刷盘频率 |

每次重开核对样本和覆盖，区分真实零值与缺口。比较压缩率时注明分母是样本字节还是完整源文件。一次刷盘不足以评价 L1/L2 合并编码。

## 运行仓库基准

在项目根目录运行，先验证基准可执行，再增加重复次数。

```bash
go test ./test/bench -run '^$' -bench '^BenchmarkStorageWriteFlush$' -benchtime=1x -count=1
```

`BenchmarkStorageImport` 还包含文件导入路径。[共享 Huffman](../benchmarks/shared-huffman.md) 中的导入器开关只控制该实验。普通 SDK 刷盘可选项见[配置参考](../reference/config-options.md)。

[基准方法和已有结果](../benchmarks/README.md) · [写入路径](../internals/write-path.md)

## 对比 L1 压实和短读

固定 L0 为 LZ4，分别用 Zstd 和 Balanced 合并 8 个 L0 文件。每轮重开数据库核对样本，预热后测量 1 秒单通道和全通道查询 P95。压实计时排除写入、重开和查询。

```bash
for mode in zstd balanced; do
  go test ./test/bench -run '^$' -bench '^BenchmarkStorageCompaction$/.*/lz4$' -benchtime=1x -count=3 -cpu=4 -args -compact-codec "$mode" -flush-short-reads
done
```

用 `EEGDB_BENCH_INPUT` 指定同一份 EDF/BDF。对比 `live-edb-B`、`ns/op`、`single-p95-ns` 和 `batch-p95-ns`。Smallest 在两种相关性分组不同时复用独立通道编码，比较含描述符和未入组通道的实际大小。Balanced 的 Graph Rice 父通道选择会计入单通道读取时需要重建的祖先数量。

Smallest 为严格分组单独维护选择历史，同一块内成员和顺序相同的通道组只评估一次。两次不同分组方案的比较都由独立编码胜出后，稳定输入最多跳过接下来 7 次双方案试压，第 8 次重新评估。通道、采样率、样本数或连续性改变，单通道编码大小变化超过 25%，或相邻通道平均绝对差分相关性变化超过 0.25 时，提前恢复比较。跳过试压可能错过局部更小的编码，样本仍无损。
