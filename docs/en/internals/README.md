# Storage internals

[Documentation](../../../README.en.md#documentation) · [简体中文](../../zh-CN/internals/README.md)

Start with the [architecture and directory layout](architecture.md), then trace a batch of samples.

1. [Write path](write-path.md) covers WAL sync, generation changes, publication and recovery.
2. [EDB format](edb-format.md) describes blocks, channel indexes and encoding boundaries.
3. [Read path](read-path.md) explains query budgets and merging memory with files.
4. [Concurrency](concurrency.md) covers visibility, handle lifetime and file reclamation.
5. [L0 block planning proposal](block-planning-proposal.md) covers integer flush experiments, the proposed algorithm and acceptance criteria.

See the [option reference](../reference/config-options.md) for application codecs and the [shared model experiment](../benchmarks/shared-huffman.md) for benchmark-only controls.
