package ingest

import (
	"testing"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEDFImportDynamicBlockSingleWhenUnderMax(t *testing.T) {
	outputDir := t.TempDir()
	edfPath := mustCreateTestEDF(t, 2, 3, 10) // 3s total, 1s records

	importer := NewEDFImporter(outputDir, 10000, eegcodec.BlockCodecBalanced, eegcodec.LossyCodecNone, eegcodec.DefaultLossyParams())
	result, err := importer.Import(edfPath, "one_block", domain.StudyAttrs{})
	require.NoError(t, err)
	assert.Equal(t, 1, result.NumBlocks)
}

func TestEDFImportDynamicBlockSplitsAtMax(t *testing.T) {
	outputDir := t.TempDir()
	edfPath := mustCreateTestEDF(t, 2, 3, 10)

	importer := NewEDFImporter(outputDir, 1000, eegcodec.BlockCodecBalanced, eegcodec.LossyCodecNone, eegcodec.DefaultLossyParams())
	result, err := importer.Import(edfPath, "three_blocks", domain.StudyAttrs{})
	require.NoError(t, err)
	assert.Equal(t, 3, result.NumBlocks)
}

func TestEDFImportAutoWindowDuration(t *testing.T) {
	tests := []struct {
		name             string
		signals          int
		records          int
		samplesPerRecord int
		wantWindowMS     uint32
		minBlocks        int
	}{
		{name: "short", signals: 2, records: 3, samplesPerRecord: 10, wantWindowMS: 7500, minBlocks: 1},
		{name: "high-rate-8ch", signals: 8, records: 40, samplesPerRecord: 1000, wantWindowMS: 7500, minBlocks: 6},
		{name: "dense-35ch", signals: 35, records: 120, samplesPerRecord: 10, wantWindowMS: 7500, minBlocks: 18},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			edfPath := mustCreateTestEDF(t, tt.signals, tt.records, tt.samplesPerRecord)
			importer := NewEDFImporter(t.TempDir(), 7500, eegcodec.BlockCodecBalanced, eegcodec.LossyCodecNone, eegcodec.DefaultLossyParams()).WithAutoWindowDuration(true)
			result, err := importer.Import(edfPath, "auto", domain.StudyAttrs{})
			require.NoError(t, err)
			assert.Equal(t, tt.wantWindowMS, result.WindowDurationMs)
			assert.GreaterOrEqual(t, result.NumBlocks, tt.minBlocks)
		})
	}
}
