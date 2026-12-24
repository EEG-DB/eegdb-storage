package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	domain "github.com/EEG-DB/eegdb-storage/pkg/storage"
	"github.com/EEG-DB/eegdb-storage/internal/sstable"
	"github.com/EEG-DB/eegdb-storage/test/bench/internal/ingest"
	"github.com/eegdb/go-edflib"
)

type mode struct {
	name  string
	codec eegcodec.BlockCodec
	lossy eegcodec.LossyCodec
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: compare-lossy recording.edf")
		os.Exit(2)
	}
	edfPath := os.Args[1]
	tmp, err := os.MkdirTemp("", "eegdb-compare-lossy-*")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(tmp)
	modes := []mode{
		{"balanced (lossless)", eegcodec.BlockCodecBalanced, eegcodec.LossyCodecNone},
		{"flac (lossless)", eegcodec.BlockCodecFLAC, eegcodec.LossyCodecNone},
		{"dwt (lossy)", eegcodec.BlockCodecBalanced, eegcodec.LossyCodecDWT},
		{"dct (lossy)", eegcodec.BlockCodecBalanced, eegcodec.LossyCodecDCT},
	}

	fmt.Printf("source: %s (%.2f MB)\n\n", edfPath, mb(fileSize(edfPath)))
	fmt.Printf("| mode | .edb size | payload/raw | algo | SNR ch0 (dB) |\n")
	fmt.Printf("|------|-----------|-------------|------|-------------|\n")

	for _, m := range modes {
		outDir := filepath.Join(tmp, m.name)
		if err := os.MkdirAll(outDir, 0755); err != nil {
			panic(err)
		}
		imp := ingest.NewEDFImporter(outDir, 0, m.codec, m.lossy, eegcodec.DefaultLossyParams())
		res, err := imp.Import(edfPath, "cmp", domain.StudyAttrs{})
		if err != nil {
			fmt.Printf("| %s | ERROR: %v |\n", m.name, err)
			continue
		}
		algo, payload, uncomp, err := inspectPayload(res.SSTablePath)
		if err != nil {
			fmt.Printf("| %s | ERROR: %v |\n", m.name, err)
			continue
		}
		ratio := float64(payload) / float64(uncomp)
		snr := snrChannel0(edfPath, res.SSTablePath)
		fmt.Printf("| %s | %.2f MB | %.1f%% | %s | %.1f |\n",
			m.name, mb(fileSize(res.SSTablePath)), 100*ratio, algo, snr)
	}
}

func fileSize(path string) int64 {
	fi, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return fi.Size()
}

func mb(n int64) float64 { return float64(n) / 1e6 }

// Count encoded data once per block, including shared bundles. The raw
// denominator is the original EDF (2 bytes) or BDF (3 bytes) digital payload.
func inspectPayload(path string) (string, uint64, uint64, error) {
	r, err := sstable.NewReader(path)
	if err != nil {
		return "", 0, 0, err
	}
	defer r.Close()
	f, err := os.Open(path)
	if err != nil {
		return "", 0, 0, err
	}
	defer f.Close()
	var counts [256]int
	var payload, raw uint64
	var top uint8
	for _, entry := range r.BlockIndexEntries() {
		buf := make([]byte, entry.Size)
		if _, err := f.ReadAt(buf, int64(entry.Offset)); err != nil {
			return "", 0, 0, err
		}
		var h sstable.BlockHeader
		if err := h.Deserialize(buf); err != nil {
			return "", 0, 0, err
		}
		size := int(h.BlockDataSize)
		if size < int(h.ChunkBitmapBytes) || sstable.BlockHeaderSize+size > len(buf) {
			return "", 0, 0, fmt.Errorf("invalid block size")
		}
		data := buf[sstable.BlockHeaderSize+int(h.ChunkBitmapBytes) : sstable.BlockHeaderSize+size]
		blockBytes := len(data)
		for i := uint32(0); i < h.NumChunks; i++ {
			var c sstable.ChunkHeader
			if err := c.Deserialize(data); err != nil {
				return "", 0, 0, err
			}
			end := sstable.ChunkHeaderSize + int(c.CompressedSize)
			if end > len(data) {
				return "", 0, 0, fmt.Errorf("invalid chunk size")
			}
			data = data[end:]
			blockBytes -= sstable.ChunkHeaderSize
			counts[c.CompressAlgo]++
			if counts[c.CompressAlgo] > counts[top] {
				top = c.CompressAlgo
			}
			width := uint64(2)
			if c.DataType == uint8(domain.DataTypeADC_RAW_INT24) {
				width = 3
			}
			raw += width * uint64(c.NumSamples)
		}
		payload += uint64(blockBytes)
	}
	if raw == 0 {
		return "", 0, 0, fmt.Errorf("no samples")
	}
	return fmt.Sprintf("0x%02x×%d", top, counts[top]), payload, raw, nil
}

func snrChannel0(edfPath, edbPath string) float64 {
	r, err := edflib.OpenRead(edfPath, true)
	if err != nil {
		return math.NaN()
	}
	defer r.Close()

	reader, err := domain.OpenSSTableReader(edbPath)
	if err != nil {
		return math.NaN()
	}
	defer reader.Close()

	h := reader.Header()
	chs := reader.Channels()
	if len(chs) == 0 {
		return math.NaN()
	}
	ch := chs[0]
	n := int(h.MaxSampleIndex - h.MinSampleIndex)

	raw, err := r.ReadDigitalAt(0, 0, n)
	if err != nil {
		return math.NaN()
	}
	orig := make([]float64, len(raw))
	for i, v := range raw {
		orig[i] = float64(v)
	}

	var recon []float64
	switch ch.DataType {
	case domain.DataTypeADC_RAW_INT24:
		got, err := reader.ReadChannelInt24ByIndex(ch.ChannelID, h.MinSampleIndex, h.MaxSampleIndex)
		if err != nil {
			return math.NaN()
		}
		recon = make([]float64, len(got))
		for i, v := range got {
			recon[i] = float64(v)
		}
	default:
		got, err := reader.ReadChannelByIndex(ch.ChannelID, h.MinSampleIndex, h.MaxSampleIndex)
		if err != nil {
			return math.NaN()
		}
		recon = make([]float64, len(got))
		for i, v := range got {
			recon[i] = float64(v)
		}
	}
	return snrDB(orig, recon)
}

func snrDB(orig, recon []float64) float64 {
	if len(orig) != len(recon) || len(orig) == 0 {
		return math.NaN()
	}
	var sig, err float64
	for i := range orig {
		d := orig[i] - recon[i]
		err += d * d
		sig += orig[i] * orig[i]
	}
	if err == 0 {
		return math.Inf(1)
	}
	return 10 * math.Log10(sig/err)
}
