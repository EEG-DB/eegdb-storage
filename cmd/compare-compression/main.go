package main

import (
	"encoding/binary"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	domain "github.com/eegdb/eegdb-storage"
)

type mode struct {
	name  string
	codec eegcodec.BlockCodec
}

func main() {
	blockMS := flag.Uint("block-ms", 10000, "import block duration in milliseconds")
	tmpRoot := flag.String("tmp", "", "temporary output directory (default: os temp)")
	keep := flag.Bool("keep", false, "keep generated .edb files")
	modeList := flag.String("modes", "lz4,zstd,flac,wavpack,fast,balanced,smallest", "comma-separated modes to benchmark")
	jsonReportPath := flag.String("json", "", "optional machine-readable JSON report path")
	autoBlock := flag.Bool("auto-block", false, "choose 10/30/60-second block duration from EDF characteristics")
	report := flag.String("report", "", "Excel report path (default: benchmark-results/<timestamp>-<source>.xlsx)")
	flag.Parse()

	if flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "usage: compare-compression [flags] FILE.edf|FILE.bdf [FILE.edf|FILE.bdf ...]")
		flag.PrintDefaults()
		os.Exit(2)
	}
	inputs := make([]benchmarkInput, 0, flag.NArg())
	for _, source := range flag.Args() {
		if _, err := os.Stat(source); err != nil {
			fmt.Fprintf(os.Stderr, "source %s: %v\n", source, err)
			os.Exit(1)
		}
		inputs = append(inputs, benchmarkInput{Path: source, Bytes: fileSize(source)})
	}

	workDir := *tmpRoot
	if workDir == "" {
		workDir = filepath.Join(os.TempDir(), "eegdb-compare-compression")
	}
	if !*keep {
		_ = os.RemoveAll(workDir)
		defer os.RemoveAll(workDir)
	}
	if err := os.MkdirAll(workDir, 0755); err != nil {
		fmt.Fprintf(os.Stderr, "tmp: %v\n", err)
		os.Exit(1)
	}

	modes := []mode{
		{"lz4", eegcodec.BlockCodecLZ4},
		{"zstd", eegcodec.BlockCodecZstd},
		{"flac", eegcodec.BlockCodecFLAC},
		{"wavpack", eegcodec.BlockCodecWavPack},
		{"fast", eegcodec.BlockCodecFast},
		{"balanced", eegcodec.BlockCodecBalanced},
		{"smallest", eegcodec.BlockCodecSmallest},
	}
	wanted := make(map[string]bool)
	for _, name := range strings.Split(*modeList, ",") {
		wanted[strings.TrimSpace(name)] = true
	}

	startedAt := time.Now()
	results := make([]benchmarkResult, 0, len(inputs)*len(modes))
	for inputIndex, input := range inputs {
		fmt.Printf("source: %s (%.2f MB)\n", input.Path, mb(input.Bytes))
		fmt.Printf("block_ms: %d\n\n", *blockMS)
		fmt.Println("| mode | .edb size | payload/raw | import | decode ch0 | algos |")
		fmt.Println("|------|-----------|-------------|--------|------------|-------|")
		inputWorkDir := filepath.Join(workDir, fmt.Sprintf("%03d-%s", inputIndex+1, safeName(filepath.Base(input.Path))))
		for _, m := range modes {
			if !wanted[m.name] {
				continue
			}
			result := runMode(input, inputWorkDir, uint32(*blockMS), m, *autoBlock)
			results = append(results, result)
			fmt.Println(result.markdownRow())
		}
		fmt.Println()
	}
	if *keep {
		fmt.Printf("\noutputs kept under: %s\n", workDir)
	}
	reportPath := benchmarkReportPath(*report, inputs, startedAt)
	err := writeBenchmarkReport(reportPath, benchmarkReport{
		GeneratedAt: startedAt,
		Inputs:      inputs,
		BlockMS:     uint32(*blockMS),
		AutoBlock:   *autoBlock,
		KeepOutputs: *keep,
		Modes:       *modeList,
		Results:     results,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "write Excel report: %v\n", err)
		os.Exit(1)
	}
	if *jsonReportPath != "" {
		if err := writeJSONBenchmarkReport(*jsonReportPath, benchmarkReport{
			GeneratedAt: startedAt, Inputs: inputs, BlockMS: uint32(*blockMS),
			AutoBlock: *autoBlock, KeepOutputs: *keep, Modes: *modeList, Results: results,
		}); err != nil {
			fmt.Fprintf(os.Stderr, "write JSON report: %v\n", err)
			os.Exit(1)
		}
	}
	absReportPath, err := filepath.Abs(reportPath)
	if err != nil {
		absReportPath = reportPath
	}
	fmt.Printf("\nExcel report: %s\n", absReportPath)
}

type benchmarkInput struct {
	Path  string
	Bytes int64
}

type benchmarkResult struct {
	Source           string
	SourceBytes      int64
	Mode             string
	EDBBytes         int64
	PayloadBytes     uint64
	RawBytes         uint64
	ImportDuration   time.Duration
	DecodeDuration   time.Duration
	WindowDurationMS uint32
	Algorithms       string
	AlgorithmCounts  map[uint8]int
	Err              error
}

func (r benchmarkResult) markdownRow() string {
	if r.Err != nil {
		return fmt.Sprintf("| %s | ERROR | | %s | | %v |", r.Mode, formatDuration(r.ImportDuration), r.Err)
	}
	ratio := "-"
	if r.RawBytes > 0 {
		ratio = fmt.Sprintf("%.2f%%", 100*float64(r.PayloadBytes)/float64(r.RawBytes))
	}
	return fmt.Sprintf("| %s | %.2f MB | %s | %s | %s | %s |",
		r.Mode, mb(r.EDBBytes), ratio, formatDuration(r.ImportDuration), formatDuration(r.DecodeDuration), r.Algorithms)
}

func runMode(input benchmarkInput, workDir string, blockMS uint32, m mode, autoBlock bool) benchmarkResult {
	result := benchmarkResult{Source: input.Path, SourceBytes: input.Bytes, Mode: m.name, WindowDurationMS: blockMS}
	outDir := filepath.Join(workDir, safeName(m.name))
	if err := os.MkdirAll(outDir, 0755); err != nil {
		result.Err = err
		return result
	}
	imp := domain.NewEDFImporter(outDir, blockMS, m.codec, eegcodec.LossyCodecNone, eegcodec.DefaultLossyParams()).WithAutoWindowDuration(autoBlock)

	start := time.Now()
	res, err := imp.Import(input.Path, "compression-bench", domain.StudyAttrs{})
	result.ImportDuration = time.Since(start)
	if err != nil {
		result.Err = err
		return result
	}
	result.WindowDurationMS = res.WindowDurationMs

	fi, err := os.Stat(res.SSTablePath)
	if err != nil {
		result.Err = err
		return result
	}
	result.EDBBytes = fi.Size()
	result.AlgorithmCounts, result.PayloadBytes, result.RawBytes = inspectPayload(res.SSTablePath)
	result.Algorithms = formatAlgoCounts(result.AlgorithmCounts)
	if autoBlock {
		result.Algorithms = fmt.Sprintf("block=%dms, %s", result.WindowDurationMS, result.Algorithms)
	}
	result.DecodeDuration = decodeFirstChannel(res.SSTablePath)
	return result
}

func inspectPayload(path string) (map[uint8]int, uint64, uint64) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, 0
	}
	r, err := domain.OpenSSTableReader(path)
	if err != nil {
		return nil, 0, 0
	}
	defer r.Close()
	return scanChunks(raw, int(r.Header().NumBlocks))
}

func scanChunks(data []byte, numBlocks int) (map[uint8]int, uint64, uint64) {
	if len(data) < 64 {
		return nil, 0, 0
	}
	dataOff := binary.LittleEndian.Uint64(data[48:56])
	counts := map[uint8]int{}
	var payload, uncomp uint64
	pos := int(dataOff)
	for b := 0; b < numBlocks; b++ {
		if pos+32 > len(data) {
			break
		}
		numChunks := binary.LittleEndian.Uint32(data[pos+12 : pos+16])
		blockDataSize := binary.LittleEndian.Uint32(data[pos+20 : pos+24])
		reserved2 := binary.LittleEndian.Uint32(data[pos+28 : pos+32])
		bitmapBytes := binary.LittleEndian.Uint16(data[pos+16 : pos+18])
		chunkPos := pos + 32 + int(bitmapBytes)
		blockEnd := pos + 32 + int(blockDataSize)
		footerStart := blockEnd
		for c := uint32(0); c < numChunks && chunkPos+24 <= blockEnd; c++ {
			algo := data[chunkPos+3]
			compSz := binary.LittleEndian.Uint32(data[chunkPos+8 : chunkPos+12])
			uncompSz := binary.LittleEndian.Uint32(data[chunkPos+12 : chunkPos+16])
			counts[algo]++
			payload += uint64(compSz)
			uncomp += uint64(uncompSz)
			chunkPos += 24 + int(compSz)
		}
		if reserved2&1 != 0 && chunkPos < footerStart {
			payload += uint64(footerStart - chunkPos)
		}
		pos += 32 + int(blockDataSize) + 8
	}
	return counts, payload, uncomp
}

func decodeFirstChannel(path string) time.Duration {
	r, err := domain.OpenSSTableReader(path)
	if err != nil {
		return 0
	}
	defer r.Close()
	chs := r.Channels()
	if len(chs) == 0 {
		return 0
	}
	h := r.Header()
	ch := chs[0]
	start := time.Now()
	switch ch.DataType {
	case domain.DataTypeADC_RAW_INT24:
		_, _ = r.ReadChannelInt24ByIndex(ch.ChannelID, h.MinSampleIndex, h.MaxSampleIndex)
	default:
		_, _ = r.ReadChannelByIndex(ch.ChannelID, h.MinSampleIndex, h.MaxSampleIndex)
	}
	return time.Since(start)
}

func formatAlgoCounts(counts map[uint8]int) string {
	if len(counts) == 0 {
		return "?"
	}
	type pair struct {
		algo uint8
		n    int
	}
	pairs := make([]pair, 0, len(counts))
	for algo, n := range counts {
		pairs = append(pairs, pair{algo: algo, n: n})
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].n == pairs[j].n {
			return pairs[i].algo < pairs[j].algo
		}
		return pairs[i].n > pairs[j].n
	})
	parts := make([]string, 0, len(pairs))
	for _, p := range pairs {
		parts = append(parts, fmt.Sprintf("%s:%d", algoName(p.algo), p.n))
	}
	return strings.Join(parts, ", ")
}

func algoName(algo uint8) string {
	switch algo {
	case domain.CompressNone:
		return "none"
	case domain.CompressDeltaBitPack:
		return "delta"
	case domain.CompressDeltaOfDeltaS8b:
		return "delta-of-delta-s8b"
	case domain.CompressGorillaXOR:
		return "gorilla-xor"
	case domain.CompressRLE:
		return "rle"
	case domain.CompressFrameBitPack:
		return "frame-bitpack"
	case domain.CompressLZ4:
		return "lz4"
	case domain.CompressZstd:
		return "zstd"
	case domain.CompressFLAC:
		return "flac"
	case domain.CompressWavPack:
		return "wavpack"
	case domain.CompressMultiChannelFLAC:
		return "mcfb"
	case domain.CompressPredictiveRice:
		return "rice"
	case domain.CompressMultiChannelRice:
		return "mcrice"
	case domain.CompressGraphRice:
		return "grrice"
	case domain.CompressDWTLossy:
		return "dwt-lossy"
	case domain.CompressDCTLossy:
		return "dct-lossy"
	case domain.CompressUVQuantize:
		return "uv-quantize"
	case domain.CompressAdaptivePCM:
		return "adaptive"
	case domain.CompressLPCRice:
		return "lpc-rice"
	default:
		return fmt.Sprintf("0x%02x", algo)
	}
}

func fileSize(path string) int64 {
	fi, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return fi.Size()
}

func formatDuration(d time.Duration) string {
	if d == 0 {
		return "-"
	}
	if d < time.Second {
		return fmt.Sprintf("%.0fms", float64(d.Microseconds())/1000)
	}
	return fmt.Sprintf("%.2fs", d.Seconds())
}

func mb(n int64) float64 {
	return float64(n) / 1e6
}

func safeName(s string) string {
	return strings.NewReplacer("/", "_", " ", "_", "(", "", ")", "").Replace(s)
}
