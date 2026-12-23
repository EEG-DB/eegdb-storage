# 嵌入式存储 / Embedded storage

当前格式为 Storage schema 8。每个数据库目录由 Storage 加锁并限制默认权限。Study 持久化 `ingest_state` 和 `signal_revision`，冻结只接受 `ready` Study，标注修订必须对应当前信号修订。独立库与服务端 Catalog 的交接通过重新导入原始记录完成。
[Go 快速使用 / Go quick start](../README.md) · [C](../bindings/c/README.md) · [Python](../bindings/python/README.md) · [.NET](../bindings/dotnet/README.md)

- [存储路径 / Storage paths](CODE_CALL_CHAIN.zh-CN.md)
- [并发和一致性 / Concurrency and consistency](CONCURRENCY.md)
- [人员登记 / Identity registry](PEOPLE.md)
- [标注层与版本 / Annotation layers and revisions](ANNOTATIONS.md)
- [共享 Huffman 模型 / Shared Huffman models](SHARED_HUFFMAN.md)
- [基准与指标 / Benchmarks and metrics](BENCHMARK.md)
- [EDB 体积和耗时 / EDB size and timing](COMPRESSION_V2.zh-CN.md)
- [分组数据与算法分布 / Cohorts and codec distribution](COMPRESSION_P0_P1.zh-CN.md)

[基准入口 / Benchmark suite](../test/bench/README.md) · [Codec](https://github.com/EEG-DB/eegdb-codec)
