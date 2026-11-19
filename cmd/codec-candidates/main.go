package main

import (
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb-codec/pkg/wire"
)

type recording struct {
	channels [][]int32
	bits     int
	rate     float64
	residual int
	source   int
}
type row struct {
	Algorithm           string         `json:"algorithm"`
	WindowSeconds       int            `json:"window_seconds"`
	PayloadBytes        int            `json:"payload_bytes"`
	FramingBytes        int            `json:"framing_bytes"`
	RetainedSourceBytes int            `json:"retained_source_bytes"`
	TotalBytes          int            `json:"total_bytes"`
	Chunks              int            `json:"chunks"`
	ElapsedSeconds      float64        `json:"elapsed_seconds"`
	ActualAlgorithms    map[string]int `json:"actual_algorithms"`
}

func main() {
	selected := flag.String("algorithm", "", "run only this candidate (default: all)")
	selectedWindow := flag.Int("window", -1, "run only this window in seconds: 0 or 60 (default: both)")
	flag.Parse()
	if flag.NArg() != 1 {
		fail(fmt.Errorf("usage: codec-candidates FILE.edf"))
	}
	r, err := readEDF(flag.Arg(0))
	if err != nil {
		fail(err)
	}
	names := []string{"delta-bitpack", "delta-lz4", "delta-zstd", "predictive-rice", "lpc-rice", "adaptive-pcm", "flac", "wavpack", "multi-channel-rice", "graph-rice", "multi-channel-flac"}
	if r.bits == 24 {
		names = append(names, "frame-bitpack")
	}
	if *selected != "" {
		found := false
		for _, name := range names {
			if name == *selected {
				found = true
				break
			}
		}
		if !found {
			fail(fmt.Errorf("candidate %q is unsupported for this recording", *selected))
		}
		names = []string{*selected}
	}
	rows := make([]row, 0, len(names)*2)
	for _, window := range []int{0, 60} {
		if *selectedWindow >= 0 && window != *selectedWindow {
			continue
		}
		for _, name := range names {
			result, err := measure(r, name, window)
			if err != nil {
				fail(fmt.Errorf("%s window=%d: %w", name, window, err))
			}
			rows = append(rows, result)
		}
	}
	if err := json.NewEncoder(os.Stdout).Encode(rows); err != nil {
		fail(err)
	}
}

func measure(r recording, name string, seconds int) (row, error) {
	result := row{Algorithm: name, WindowSeconds: seconds, RetainedSourceBytes: r.residual, ActualAlgorithms: map[string]int{}}
	window := len(r.channels[0])
	if seconds > 0 {
		window = int(r.rate*float64(seconds) + 0.5)
	}
	if window < 1 {
		return result, fmt.Errorf("invalid window")
	}
	startTime := time.Now()
	for start := 0; start < len(r.channels[0]); start += window {
		end := start + window
		if end > len(r.channels[0]) {
			end = len(r.channels[0])
		}
		switch name {
		case "multi-channel-rice", "graph-rice", "multi-channel-flac":
			group := len(r.channels)
			if name == "multi-channel-flac" {
				group = 8
			}
			for first := 0; first < len(r.channels); first += group {
				last := first + group
				if last > len(r.channels) {
					last = len(r.channels)
				}
				ids := make([]uint16, last-first)
				chs16 := make([][]int16, last-first)
				chs24 := make([][]int32, last-first)
				for i := first; i < last; i++ {
					ids[i-first] = uint16(i)
					chs24[i-first] = r.channels[i][start:end]
					if r.bits == 16 {
						chs16[i-first] = to16(chs24[i-first])
					}
				}
				var payload []byte
				var err error
				if r.bits == 16 {
					switch name {
					case "multi-channel-rice":
						payload, err = codec.EncodeMCRiceInt16(chs16, ids, r.rate)
					case "graph-rice":
						payload, err = codec.EncodeGraphRiceInt16(chs16, ids, r.rate)
					default:
						payload, err = codec.EncodeMCFBInt16(chs16, ids, r.rate)
					}
				} else {
					switch name {
					case "multi-channel-rice":
						payload, err = codec.EncodeMCRiceInt24(chs24, ids, r.rate)
					case "graph-rice":
						payload, err = codec.EncodeGraphRiceInt24(chs24, ids, r.rate)
					default:
						payload, err = codec.EncodeMCFBInt24(chs24, ids, r.rate)
					}
				}
				if err != nil {
					return result, err
				}
				result.PayloadBytes += len(payload)
				result.FramingBytes += 24 + 8*(last-first)
				result.Chunks++
				result.ActualAlgorithms[name]++
			}
		default:
			algos := map[string]wire.Algo{"delta-bitpack": wire.AlgoDeltaBitPack, "delta-lz4": wire.AlgoLZ4, "delta-zstd": wire.AlgoZstd, "predictive-rice": wire.AlgoPredictiveRice, "lpc-rice": wire.AlgoLPCRice, "adaptive-pcm": wire.AlgoAdaptivePCM, "flac": wire.AlgoFLAC, "wavpack": wire.AlgoWavPack, "frame-bitpack": wire.AlgoFrameBitPack}
			for _, channel := range r.channels {
				var payload []byte
				var actual wire.Algo
				var err error
				if r.bits == 16 {
					payload, actual, err = codec.EncodeInt16SamplesPreferred(to16(channel[start:end]), algos[name], r.rate, 1)
				} else {
					payload, actual, err = codec.EncodeInt32SamplesPreferred(channel[start:end], algos[name], r.rate, 1)
				}
				if err != nil {
					return result, err
				}
				result.PayloadBytes += len(payload)
				result.FramingBytes += 16
				result.Chunks++
				result.ActualAlgorithms[actual.String()]++
			}
		}
	}
	result.ElapsedSeconds = time.Since(startTime).Seconds()
	result.TotalBytes = result.RetainedSourceBytes + result.PayloadBytes + result.FramingBytes
	return result, nil
}

func to16(values []int32) []int16 {
	out := make([]int16, len(values))
	for i, v := range values {
		out[i] = int16(v)
	}
	return out
}

func readEDF(path string) (recording, error) {
	d, err := os.ReadFile(path)
	if err != nil {
		return recording{}, err
	}
	if len(d) < 256 {
		return recording{}, fmt.Errorf("short header")
	}
	integer := func(a, b int) (int, error) { return strconv.Atoi(strings.TrimSpace(string(d[a:b]))) }
	ns, err := integer(252, 256)
	if err != nil || ns < 1 {
		return recording{}, fmt.Errorf("signal count")
	}
	header, err := integer(184, 192)
	if err != nil || header < 256+ns*256 || header > len(d) {
		return recording{}, fmt.Errorf("header length")
	}
	duration, err := strconv.ParseFloat(strings.TrimSpace(string(d[244:252])), 64)
	if err != nil || duration <= 0 {
		return recording{}, fmt.Errorf("record duration")
	}
	width := 2
	if string(d[:8]) == "\xffBIOSEMI" {
		width = 3
	}
	counts := make([]int, ns)
	kept := make([]int, 0, ns)
	recordBytes := 0
	common := 0
	for ch := 0; ch < ns; ch++ {
		n, e := integer(256+216*ns+ch*8, 256+216*ns+(ch+1)*8)
		if e != nil || n <= 0 {
			return recording{}, fmt.Errorf("samples per record")
		}
		counts[ch] = n
		recordBytes += n * width
		label := strings.TrimSpace(string(d[256+ch*16 : 256+(ch+1)*16]))
		if label != "EDF Annotations" && label != "BDF Annotations" {
			if common != 0 && common != n {
				return recording{}, fmt.Errorf("mixed signal rates")
			}
			common = n
			kept = append(kept, ch)
		}
	}
	if common == 0 || recordBytes == 0 || (len(d)-header)%recordBytes != 0 {
		return recording{}, fmt.Errorf("record layout")
	}
	records := (len(d) - header) / recordBytes
	declared, err := integer(236, 244)
	if err != nil || (declared != -1 && declared != records) {
		return recording{}, fmt.Errorf("record count")
	}
	channels := make([][]int32, len(kept))
	for i := range channels {
		channels[i] = make([]int32, records*common)
	}
	pos := header
	for rec := 0; rec < records; rec++ {
		for ch, n := range counts {
			for i, idx := range kept {
				if idx != ch {
					continue
				}
				for j := 0; j < n; j++ {
					off := pos + j*width
					v := int32(int16(binary.LittleEndian.Uint16(d[off:])))
					if width == 3 {
						v = int32(uint32(d[off])|uint32(d[off+1])<<8|uint32(d[off+2])<<16) << 8 >> 8
					}
					channels[i][rec*common+j] = v
				}
			}
			pos += n * width
		}
	}
	return recording{channels, width * 8, float64(common) / duration, len(d) - len(kept)*records*common*width, len(d)}, nil
}
func fail(err error) { fmt.Fprintln(os.Stderr, err); os.Exit(1) }
