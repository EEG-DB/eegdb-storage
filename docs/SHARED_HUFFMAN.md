# Opt-in shared Huffman EDF import

This source change requires the codec module containing
`wire.AlgoSharedHuffman (0x1D)` and `SharedHuffmanOptions`. The pinned published
codec dependency predates it. Publish/update that dependency before a storage
release; for paired local development use a Go workspace containing both
`eegdb-codec` and `eegdb-storage`. No unpublished version is added to go.mod.

```go
options := storage.DefaultOptions()
options.DataDir = "./recording-db"
options.ImportBlockCodec = codec.BlockCodecSmallest
options.ImportSharedHuffman = true
// Existing import API and automatic import-window selection then apply.
```

The option is false by default. It requires lossless adaptive import compression
and is passed from the public Options alias through the EDF importer to the
SSTable writer. The writer tries shared-model PCM only when at least four
four-second maximum spans fit in a single channel chunk, and retains the smaller of
the complete SHF1 candidate and the already encoded scalar payload. Existing
multi-channel bundle selection remains active and can supersede scalar chunks.
Streaming flush and compaction are not enabled by this import-specific option.

EDF import pretrains at most 32,768 samples and at most 256 seconds per channel.
Selected SHR1 chunks
reference a CRC-protected `SMD1` model dictionary stored in the SSTable extended
metadata area; they never depend on decoding a previous block. SHF1 remains a
self-contained fallback for callers that do not install a dictionary model.
The first referenced chunk must save enough to pay for its dictionary entry,
and unused models are not written. Older reader binaries cannot decode SHR1:
deploy the updated storage reader before enabling import writers.

The lower-level SSTable writer also supports `EnableSharedHuffman(seconds)` before
its first WriteBlock. It does not aggregate consecutive WriteBlock calls;
callers retain control over window and chunk boundaries. Unsupported very
large chunks retain the ordinary path. EDF import currently passes `4`: this
reduces the per-frame directory and warmup cost while bounding a range read to
at most four seconds of predictor reconstruction. Actual SHF1 boundaries are
selected automatically within that maximum. Frame sizes must fit codec limits.

Validation includes INT16 actual-file write/range-read, INT24 decode, ordinary
EDF fixture import, public option validation, and an opt-in real-data test:

```bash
EEGDB_BENCH_EDF_DIR=/path/to/recordings GOWORK=/path/to/local/go.work \
  go test ./internal/ingest -run '^TestRealEDFSharedHuffmanImport$' -v -count=1
```

S001 end-to-end SSTable size was 24,846,542 → 15,218,641 bytes (-38.75%),
with 27 blocks and exact equality of every sample of all 64 channels.
The other four real INT24 recordings retained the ordinary codec and identical
SSTable sizes: close_eyes 1,033,056 B; dance 1,948,294 B; poetry 1,722,170 B;
unstoppable 1,780,303 B. Every decoded chunk and selected ranges were compared.
Model usage is committed after bundle selection, so models for chunks replaced
by bundles are omitted from the final dictionary.
See codec `docs/SHARED_HUFFMAN.md` for the SHF1 wire specification and
the codec repository's archived [selection experiments](https://github.com/eegdb/eegdb-codec/blob/main/docs/archive/SHARED_HUFFMAN_RESULTS.md) for benchmarks and comparison caveats.
