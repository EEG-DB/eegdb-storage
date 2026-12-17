package edffixture

import (
	"encoding/binary"
	"fmt"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"math"
	"os"
	"strconv"
	"strings"
)

// Recording retains original digital samples for storage benchmarks. It does
// not invoke the production import path or calibrate/quantize source values.
type Recording struct {
	SourceSignals int
	SourceSeconds float64

	Channels []domain.ChannelDef
	Int16    [][]int16
	Int24    [][]int32
	Seconds  float64
	RawBytes int64
}

func ReadRecording(path string, maxSeconds int) (*Recording, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) < 256 {
		return nil, fmt.Errorf("short EDF header")
	}
	integer := func(a, z int) (int, error) { return strconv.Atoi(strings.TrimSpace(string(data[a:z]))) }
	n, err := integer(252, 256)
	if err != nil || n < 1 || n > 65535 {
		return nil, fmt.Errorf("invalid EDF signals")
	}
	header, err := integer(184, 192)
	if err != nil || header < 256+n*256 || header > len(data) {
		return nil, fmt.Errorf("invalid EDF header size")
	}
	sec, err := strconv.ParseFloat(strings.TrimSpace(string(data[244:252])), 64)
	if err != nil || sec <= 0 || math.IsNaN(sec) || math.IsInf(sec, 0) {
		return nil, fmt.Errorf("invalid EDF duration")
	}
	width := 2
	if string(data[:8]) == "\xffBIOSEMI" {
		width = 3
	} else if strings.TrimSpace(string(data[:8])) != "0" {
		return nil, fmt.Errorf("unsupported EDF version")
	}
	counts := make([]int, n)
	offsets := make([]int, n)
	recordBytes := 0
	for ch := 0; ch < n; ch++ {
		count, e := integer(256+216*n+ch*8, 256+216*n+(ch+1)*8)
		if e != nil || count < 1 {
			return nil, fmt.Errorf("invalid EDF samples per record")
		}
		counts[ch] = count
		offsets[ch] = recordBytes
		recordBytes += count * width
	}
	if (len(data)-header)%recordBytes != 0 {
		return nil, fmt.Errorf("invalid EDF data size")
	}
	records := (len(data) - header) / recordBytes
	declared, err := integer(236, 244)
	if err != nil || declared != -1 && declared != records {
		return nil, fmt.Errorf("EDF record count mismatch")
	}
	sourceSeconds := float64(records) * sec
	if maxSeconds > 0 {
		records = min(records, int(math.Ceil(float64(maxSeconds)/sec)))
	}
	if records == 0 {
		return nil, fmt.Errorf("empty EDF recording")
	}
	r := &Recording{Seconds: float64(records) * sec, SourceSignals: n, SourceSeconds: sourceSeconds}
	for ch := 0; ch < n; ch++ {
		label := strings.TrimSpace(string(data[256+ch*16 : 256+(ch+1)*16]))
		if label == "EDF Annotations" || label == "BDF Annotations" {
			continue
		}
		count := counts[ch]
		samples := records * count
		def := domain.ChannelDef{ChannelID: uint16(ch), Label: label, SampleRate: float64(count) / sec, ScaleFactor: 1, PhysicalMin: -1, PhysicalMax: 1, DigitalMin: -1 << (width*8 - 1), DigitalMax: 1<<(width*8-1) - 1}
		var values16 []int16
		var values24 []int32
		if width == 2 {
			def.DataType = domain.DataTypeADC_RAW_INT16
			values16 = make([]int16, samples)
		} else {
			def.DataType = domain.DataTypeADC_RAW_INT24
			values24 = make([]int32, samples)
		}
		for rec := 0; rec < records; rec++ {
			start := header + rec*recordBytes + offsets[ch]
			for j := 0; j < count; j++ {
				off := start + j*width
				if width == 2 {
					values16[rec*count+j] = int16(binary.LittleEndian.Uint16(data[off:]))
				} else {
					values24[rec*count+j] = int32(uint32(data[off])|uint32(data[off+1])<<8|uint32(data[off+2])<<16) << 8 >> 8
				}
			}
		}
		r.Channels = append(r.Channels, def)
		r.Int16 = append(r.Int16, values16)
		r.Int24 = append(r.Int24, values24)
		r.RawBytes += int64(samples * width)
	}
	if len(r.Channels) == 0 {
		return nil, fmt.Errorf("no EDF signal channels")
	}
	return r, nil
}

// AutomaticWindowDurationMs reproduces the existing EDF header window policy
// for a controlled benchmark without invoking or changing the import path.
// This is a physical storage cap, not a fixed duration for codec partitions.
func (r *Recording) AutomaticWindowDurationMs() uint32 {
	if r.SourceSeconds <= 10 || r.SourceSignals <= 0 {
		return 10000
	}
	if r.SourceSignals >= 32 && r.SourceSeconds >= 60 {
		return 60000
	}
	if r.SourceSeconds >= 30 {
		return 30000
	}
	return 10000
}
