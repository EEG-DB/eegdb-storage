package sstable

import (
	"math"
	"math/rand"
	"path/filepath"
	"testing"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestArchiveGroupsJointReference(t *testing.T) {
	const n = 1024
	chunks := make([]domain.ColumnChunk, 3)
	for i := range chunks {
		chunks[i] = domain.ColumnChunk{ChannelID: uint16(i), DataType: domain.DataTypeADC_RAW_INT16, Samples: make([]int16, n)}
	}
	rng := rand.New(rand.NewSource(14))
	for i := range n {
		a, b := int16(rng.Intn(6001)-3000), int16(rng.Intn(6001)-3000)
		chunks[0].Samples[i], chunks[1].Samples[i], chunks[2].Samples[i] = a, b, a+b
	}
	idx := []int{0, 1, 2}
	require.Equal(t, [][]int{{0, 1, 2}}, appendCorrelatedGroups(nil, chunks, idx, true))
	defs := make([]domain.ChannelDef, len(chunks))
	for i, c := range chunks {
		defs[i] = domain.ChannelDef{ChannelID: c.ChannelID, DataType: c.DataType, SampleRate: n}
	}
	path := filepath.Join(t.TempDir(), "joint.edb")
	w, err := NewWriterWithCodec(path, 1000, eegcodec.BlockCodecSmallest)
	require.NoError(t, err)
	require.NoError(t, w.WriteChannelDirectory(defs))
	require.NoError(t, w.WriteBlock(0, chunks))
	require.NoError(t, w.Close())
	r, err := NewReader(path)
	require.NoError(t, err)
	defer r.Close()
	e := r.blockEntries[0]
	var bh BlockHeader
	require.NoError(t, bh.Deserialize(r.data[e.Offset:e.Offset+uint64(e.Size)]))
	require.True(t, blockHasBundle(bh))
	got, err := r.ReadChannel(2)
	require.NoError(t, err)
	require.Equal(t, chunks[2].Samples, got)
}

func TestWriterBuildsMultipleSamplingRateBundles(t *testing.T) {
	rates := []float64{1000, 1000, 250, 250}
	counts := []int{4000, 4000, 1000, 1000}
	channels := make([]domain.ChannelDef, 4)
	chunks := make([]domain.ColumnChunk, 4)
	for channel := range channels {
		channels[channel] = domain.ChannelDef{ChannelID: uint16(channel), DataType: domain.DataTypeADC_RAW_INT16, SampleRate: rates[channel]}
		samples := make([]int16, counts[channel])
		for i := range samples {
			samples[i] = int16(math.Round(1000*math.Sin(float64(i)*0.01)) + float64(channel%2))
		}
		chunks[channel] = domain.ColumnChunk{ChannelID: uint16(channel), DataType: domain.DataTypeADC_RAW_INT16, Samples: samples}
	}
	path := filepath.Join(t.TempDir(), "multi-rate.edb")
	writer, err := NewWriterWithCodec(path, 10000, eegcodec.BlockCodecBalanced)
	require.NoError(t, err)
	require.NoError(t, writer.WriteChannelDirectory(channels))
	require.NoError(t, writer.WriteBlock(0, chunks))
	require.NoError(t, writer.Close())
	reader, err := NewReader(path)
	require.NoError(t, err)
	defer reader.Close()
	for channel := range chunks {
		got, err := reader.ReadChannel(uint16(channel))
		require.NoError(t, err)
		require.Equal(t, chunks[channel].Samples, got)
	}
}

func TestWriterChoosesCorrelatedSubgroupsAndReference(t *testing.T) {
	const n = 1024
	channels := make([]domain.ChannelDef, 7)
	chunks := make([]domain.ColumnChunk, len(channels))
	for i := range channels {
		channels[i] = domain.ChannelDef{ChannelID: uint16(i), DataType: domain.DataTypeADC_RAW_INT16, SampleRate: n}
		chunks[i] = domain.ColumnChunk{ChannelID: uint16(i), DataType: channels[i].DataType, Samples: make([]int16, n)}
	}
	rng := rand.New(rand.NewSource(38))
	for i := range n {
		a, b := int16(rng.Intn(5000)-2500), int16(rng.Intn(6000)-3000)
		err := int16(rng.Intn(500) - 250)
		chunks[0].Samples[i] = int16(rng.Intn(32768))
		chunks[1].Samples[i] = a + err
		chunks[2].Samples[i] = b
		chunks[3].Samples[i] = a
		chunks[4].Samples[i] = b + 10
		chunks[5].Samples[i] = a - err
		chunks[6].Samples[i] = 5
	}
	path := filepath.Join(t.TempDir(), "subgroups.edb")
	w, err := NewWriterWithCodec(path, 1000, eegcodec.BlockCodecBalanced)
	require.NoError(t, err)
	require.NoError(t, w.WriteChannelDirectory(channels))
	groups := w.planBundleGroups(chunks)
	require.Len(t, groups, 2)
	require.Equal(t, []uint16{3, 1, 5}, groups[0].ids)
	require.Equal(t, []uint16{2, 4}, groups[1].ids)
	for block := range 4 {
		for i := range chunks {
			chunks[i].StartIndex = uint64(block * n)
		}
		require.NoError(t, w.WriteBlock(int64(block)*1_000_000, chunks))
	}
	require.NoError(t, w.Close())
	r, err := NewReader(path)
	require.NoError(t, err)
	defer r.Close()
	for _, e := range r.blockEntries {
		data := r.data[e.Offset : e.Offset+uint64(e.Size)]
		var bh BlockHeader
		require.NoError(t, bh.Deserialize(data))
		require.True(t, blockHasBundle(bh))
		off := BlockHeaderSize + int(bh.ChunkBitmapBytes)
		bundles := map[uint32][]int{}
		for ch := range chunks {
			var hdr ChunkHeader
			require.NoError(t, hdr.Deserialize(data[off:off+ChunkHeaderSize]))
			off += ChunkHeaderSize
			if hdr.CompressAlgo == domain.CompressMultiChannelRice || hdr.CompressAlgo == domain.CompressGraphRice {
				desc, err := eegcodec.ParseBundleChannelDesc(data[off : off+int(hdr.CompressedSize)])
				require.NoError(t, err)
				bundles[desc.BundleDataOffset] = append(bundles[desc.BundleDataOffset], ch)
			}
			off += int(hdr.CompressedSize)
		}
		var sets [][]int
		for _, set := range bundles {
			sets = append(sets, set)
		}
		require.ElementsMatch(t, [][]int{{1, 3, 5}, {2, 4}}, sets)
	}
	for _, c := range chunks {
		got, err := r.ReadChannelByIndex(c.ChannelID, 3*n+11, 4*n)
		require.NoError(t, err)
		require.Equal(t, c.Samples[11:], got)
	}
}

func TestMeasuredDiscreteMemberKeepsOwnBudget(t *testing.T) {
	g := bundleGroup{indices: []int{2, 0, 1}, ids: []uint16{5, 9, 2}, values24: [][]int32{{4}, {1}, {2}}, key: bundleHistoryKey{channelIDs: "all"}}
	separate := make([]encodedChunkResult, 3)
	h := ChunkHeader{CompressAlgo: domain.CompressColumnar}
	separate[0] = encodedChunkResult{header: h.Serialize(), data: []byte{1, 1}}
	kept := g.withoutDiscreteMembers(separate)
	require.Empty(t, kept.key.channelIDs)
	require.Equal(t, []int{2, 1}, kept.indices)
	require.Equal(t, []uint16{5, 2}, kept.ids)
	require.Equal(t, [][]int32{{4}, {2}}, kept.values24)
}

func TestUnrelatedMontageSkipsBundleTrials(t *testing.T) {
	const channels, samples = 64, 512
	rng := rand.New(rand.NewSource(37))
	chunks := make([]domain.ColumnChunk, channels)
	indices := make([]int, channels)
	for i := range chunks {
		indices[i] = i
		x := make([]int16, samples)
		for j := 1; j < len(x); j++ {
			x[j] = x[j-1] + int16(rng.Intn(121)-60)
		}
		chunks[i] = domain.ColumnChunk{ChannelID: uint16(i), DataType: domain.DataTypeADC_RAW_INT16, Samples: x}
	}
	var groups [][]int
	allocs := testing.AllocsPerRun(10, func() {
		groups = appendCorrelatedGroups(nil, chunks, indices, false)
	})
	require.Empty(t, groups)
	require.Zero(t, allocs)
}

func TestArchiveLayoutChargesUnbundledStreams(t *testing.T) {
	w := new(Writer)
	chunks := make([]domain.ColumnChunk, 3)
	separate := make([]encodedChunkResult, 3)
	for i, size := range []int{100, 100, 30} {
		separate[i] = encodedChunkResult{header: make([]byte, ChunkHeaderSize), data: make([]byte, size)}
	}
	broad, strict := newBundleLayout(), newBundleLayout()
	broad.add([]int{0, 1, 2}, eegcodec.BundleEncoding{Payload: make([]byte, 130)})
	strict.add([]int{0, 1}, eegcodec.BundleEncoding{Payload: make([]byte, 100)})
	require.Less(t, w.layoutBytes(strict, chunks, separate), w.layoutBytes(broad, chunks, separate))
	separate[2].data = make([]byte, 100)
	require.Greater(t, w.layoutBytes(strict, chunks, separate), w.layoutBytes(broad, chunks, separate))
}
