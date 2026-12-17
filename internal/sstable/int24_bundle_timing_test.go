package sstable

import (
	"fmt"
	"math/rand"
	"testing"
	"time"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
)

func TestInt24WriteBlock67chWithGraphRice(t *testing.T) {
	if testing.Short() {
		t.Skip("scale timing")
	}
	const (
		numChannels     = 67
		samplesPerBlock = 10000
	)
	dir := t.TempDir()
	path := dir + "/bench.edb"
	channels := make([]domain.ChannelDef, numChannels)
	for i := 0; i < numChannels; i++ {
		channels[i] = domain.ChannelDef{
			ChannelID:  uint16(i),
			Label:      fmt.Sprintf("ch%d", i),
			DataType:   domain.DataTypeADC_RAW_INT24,
			SampleRate: 1000,
		}
	}
	w, err := NewWriterWithCodecAndLossy(path, 10000, eegcodec.BlockCodecBalanced, eegcodec.LossyCodecNone)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.WriteChannelDirectory(channels); err != nil {
		t.Fatal(err)
	}
	chunks := make([]domain.ColumnChunk, numChannels)
	x := rand.Uint32()
	for i := 0; i < numChannels; i++ {
		s := make([]int32, samplesPerBlock)
		for j := range s {
			x = x*1664525 + 1013904223
			s[j] = int32((x>>8)&0xFFFFFF) - 8388608
		}
		chunks[i] = domain.ColumnChunk{
			ChannelID:  uint16(i),
			DataType:   domain.DataTypeADC_RAW_INT24,
			Samples24:  s,
			StartIndex: 0,
		}
	}
	t0 := time.Now()
	if err := w.WriteBlock(0, chunks); err != nil {
		t.Fatal(err)
	}
	elapsed := time.Since(t0)
	t.Logf("WriteBlock 67ch int24 @ 10000 samples (with GraphRice): %v", elapsed)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	// Should stay well under the old ~7.5s O(n²) path; allow headroom for CI.
	if elapsed > 15*time.Second {
		t.Fatalf("WriteBlock too slow: %v", elapsed)
	}
}
