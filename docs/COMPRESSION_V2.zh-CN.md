# EDB 无损存储测量 / Lossless EDB measurements

这组文件基准涵盖 79 个 INT16 EDF 和 4 个 INT24 BDF。源文件共 1,067,039,984 字节，数字信号共 1,064,290,240 字节。测试环境为 Windows amd64、Go 1.26.12、CGO、`GOMAXPROCS=8`。每种配置独立导入 83 个文件，耗时为两轮平均。动态窗口上限按秒计，共享 Huffman 关闭。

Fast 的导入和校验最快，30 秒 Smallest 的完整 EDB 体积最小。以数字信号字节数除以完整段大小得到压缩倍数。体积含段头、字典、索引和校验，排除其余目录文件。MB 和 GB 均用十进制。

导入计时包含解析、源文件 SHA-256、压缩、同步落盘和元数据写入。读计时包含逐样本核对。累计分配量取 Go TotalAlloc 差值，峰值内存须另测。应用写入吞吐请按[存储基准](BENCHMARK.md)单独测量。

| 上限 / s | 档位 / Profile | EDB MB | 倍数 / Ratio | 导入 / Import s | 读与校验 / Scan s | 累计分配 / Alloc GB |
| --- | --- | --- | --- | --- | --- | --- |
| 10 | fast | 551.940 | 1.928× | 5.92 | 1.554 | 1.726 |
| 10 | balanced | 371.992 | 2.861× | 11.27 | 3.869 | 2.097 |
| 10 | smallest | 360.080 | 2.956× | 22.10 | 4.507 | 4.702 |
| 30 | balanced | 363.842 | 2.925× | 10.96 | 3.848 | 2.910 |
| 30 | smallest | 351.693 | 3.026× | 22.64 | 4.493 | 6.289 |

[分组测量 / Cohort results](COMPRESSION_P0_P1.zh-CN.md)

## English

The file benchmark contains 79 INT16 EDF and four INT24 BDF recordings, totaling 1,067,039,984 source bytes and 1,064,290,240 digital signal bytes. Runs used Windows amd64, Go 1.26.12, CGO and eight Go processors. Times average two imports of the entire corpus per configuration with dynamic window caps and shared Huffman disabled.

Fast minimized import and verified scan times. Smallest with a 30-second cap minimized EDB bytes. Ratios divide digital signal bytes by complete EDB sizes including headers, dictionaries, indexes and checksums. Other database files are excluded. Units are decimal. Import includes parsing, source SHA-256, compression, synchronization and metadata. Scanning includes sample checks. Go TotalAlloc measures cumulative allocation. For application write throughput, run the write and flush benchmark separately.
