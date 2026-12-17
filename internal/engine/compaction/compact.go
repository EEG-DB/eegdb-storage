package compaction

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"time"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/query"
	"github.com/EEG-DB/eegdb-storage/internal/sstable"
	"github.com/EEG-DB/eegdb-storage/internal/sstable/blockseg"
	"github.com/EEG-DB/eegdb-storage/internal/storage"
)

type openFile struct {
	ref    domain.SSTableRef
	reader *sstable.Reader
}

const (
	maxCompactionInputs     = 8
	compactionMergeWindowUS = uint64(60 * 1_000_000)
)

// Result describes an atomic replacement of compaction inputs by one or more
// non-overlapping output files.
type Result struct {
	NewRefs []domain.SSTableRef
	Removed []string
}

type ArchiveOptions struct {
	WindowDurationMs         uint32
	SharedHuffman            bool
	HuffmanFrameDurationSec  float64
	ModelTrainingDurationSec float64
	Columnar                 bool
	ColumnarBitPlanes        bool
	ColumnarFrameDurationSec float64
}

// CompactStudyL0Files compacts L0 and splits outputs after targetFileSize bytes.
// A non-positive target writes a single output file.
func CompactStudyL0Files(study *storage.StudyRecord, outDir string, blockCodec eegcodec.BlockCodec, targetFileSize int64) (Result, error) {
	return CompactStudyL0FilesWithSegmentDuration(study, outDir, blockCodec, targetFileSize, domain.DefaultSegmentDurationSec)
}

func CompactStudyL0FilesWithSegmentDuration(study *storage.StudyRecord, outDir string, blockCodec eegcodec.BlockCodec, targetFileSize int64, segmentDurationSec float64) (Result, error) {
	return compactStudyLevel(study, outDir, blockCodec, targetFileSize, segmentDurationSec, ArchiveOptions{}, 0, 1)
}

// CompactStudyL1Files compacts L1 and splits outputs after targetFileSize bytes.
func CompactStudyL1Files(study *storage.StudyRecord, outDir string, blockCodec eegcodec.BlockCodec, targetFileSize int64) (Result, error) {
	return CompactStudyL1FilesWithSegmentDuration(study, outDir, blockCodec, targetFileSize, domain.DefaultSegmentDurationSec)
}

func CompactStudyL1FilesWithSegmentDuration(study *storage.StudyRecord, outDir string, blockCodec eegcodec.BlockCodec, targetFileSize int64, segmentDurationSec float64) (Result, error) {
	return CompactArchive(study, outDir, blockCodec, targetFileSize, segmentDurationSec, ArchiveOptions{})
}

// CompactArchive supports a different physical block duration for L2. A zero
// duration inherits the input duration.
func CompactArchive(study *storage.StudyRecord, outDir string, blockCodec eegcodec.BlockCodec, targetFileSize int64, segmentDurationSec float64, options ArchiveOptions) (Result, error) {
	return compactStudyLevel(study, outDir, blockCodec, targetFileSize, segmentDurationSec, options, 1, 2)
}

// ArchiveSingle rewrites a single active L0 or L1 file with the L2 policy.
// The normal merge path keeps its two-input minimum. A larger or equal set
// of finalized output files is discarded before publication or cold upload.
func ArchiveSingle(ctx context.Context, study *storage.StudyRecord, outDir string, blockCodec eegcodec.BlockCodec, targetFileSize int64, segmentDurationSec float64, options ArchiveOptions) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	src := study.SSTableFiles
	if len(src) != 1 || src[0].Tombstone || (src[0].Level != 0 && src[0].Level != 1) {
		return Result{}, nil
	}
	return compactInputs(ctx, study, src, outDir, blockCodec, targetFileSize, segmentDurationSec, options, 2)
}

func compactStudyLevel(study *storage.StudyRecord, outDir string, blockCodec eegcodec.BlockCodec, targetFileSize int64, segmentDurationSec float64, archive ArchiveOptions, srcLevel, dstLevel int) (Result, error) {
	var src []domain.SSTableRef
	for _, ref := range study.SSTableFiles {
		if ref.Tombstone || ref.Level != srcLevel {
			continue
		}
		if ref.FilePath == "" {
			return Result{}, fmt.Errorf("compaction input has no local path")
		}
		if _, statErr := os.Stat(ref.FilePath); statErr != nil {
			return Result{}, fmt.Errorf("stat compaction input %s: %w", ref.FilePath, statErr)
		}
		src = append(src, ref)
	}
	if len(src) < 2 {
		return Result{}, nil
	}

	sort.Slice(src, func(i, j int) bool { return domain.SSTableRefLess(src[i], src[j]) })
	if len(src) > maxCompactionInputs {
		src = src[:maxCompactionInputs]
	}
	return compactInputs(context.Background(), study, src, outDir, blockCodec, targetFileSize, segmentDurationSec, archive, dstLevel)
}

func compactInputs(ctx context.Context, study *storage.StudyRecord, src []domain.SSTableRef, outDir string, blockCodec eegcodec.BlockCodec, targetFileSize int64, segmentDurationSec float64, archive ArchiveOptions, dstLevel int) (Result, error) {
	var maxWriteSequence uint64
	for _, ref := range src {
		if ref.MaxWriteSequence > maxWriteSequence {
			maxWriteSequence = ref.MaxWriteSequence
		}
	}

	var files []openFile
	defer func() {
		for _, f := range files {
			if f.reader != nil {
				f.reader.Close()
			}
		}
	}()

	for _, ref := range src {
		r, openErr := sstable.NewReader(ref.FilePath)
		if openErr != nil {
			return Result{}, fmt.Errorf("open %s: %w", ref.FilePath, openErr)
		}
		files = append(files, openFile{ref: ref, reader: r})
	}

	windowDurationMs := archive.WindowDurationMs
	if windowDurationMs == 0 {
		windowDurationMs = files[0].reader.Header().WindowDurationMs
		if windowDurationMs == 0 {
			windowDurationMs = domain.DefaultWindowDurationMs
		}
	}
	blockWindowUS := uint64(windowDurationMs) * 1000
	mergeWindowUS := max(1, compactionMergeWindowUS/blockWindowUS) * blockWindowUS

	channels := study.Channels
	if len(channels) == 0 {
		channels = files[0].reader.Channels()
	}

	if err := os.MkdirAll(outDir, 0755); err != nil {
		return Result{}, err
	}
	// The manifest range is the compaction contract. In particular, an empty
	// aggregate range must remain a no-op even if a stale/corrupt input happens
	// to contain readable blocks.
	minManifestIndex := ^uint64(0)
	var maxManifestIndex uint64
	for _, ref := range src {
		if ref.IndexRange.Start < minManifestIndex {
			minManifestIndex = ref.IndexRange.Start
		}
		if ref.IndexRange.End > maxManifestIndex {
			maxManifestIndex = ref.IndexRange.End
		}
	}
	if maxManifestIndex <= minManifestIndex {
		return Result{}, nil
	}

	if !eegcodec.ValidBlockCodec(blockCodec) {
		blockCodec = eegcodec.BlockCodecZstd
	}

	minTimeUS, maxTimeUS, hasCoverage := compactionTimeRange(files, channels)
	if !hasCoverage {
		return Result{}, nil
	}
	outputs := newOutputSet(study.StudyID, outDir, dstLevel, channels, windowDurationMs, blockCodec, targetFileSize, maxWriteSequence, segmentDurationSec)
	for _, f := range files {
		if f.reader.Header().Flags&domain.FileFlagDynamicWindows != 0 {
			outputs.dynamic = true
			break
		}
	}
	if archive.SharedHuffman {
		if !eegcodec.IsAdaptiveBlockCodec(blockCodec) {
			return Result{}, fmt.Errorf("shared Huffman archive requires an adaptive codec")
		}
		outputs.huffmanFrameSec = archive.HuffmanFrameDurationSec
		if outputs.huffmanFrameSec == 0 {
			outputs.huffmanFrameSec = min(4, float64(windowDurationMs)/4000)
		}
		if math.IsNaN(outputs.huffmanFrameSec) || math.IsInf(outputs.huffmanFrameSec, 0) || outputs.huffmanFrameSec <= 0 {
			return Result{}, fmt.Errorf("invalid archive Huffman frame duration")
		}
		outputs.modelTrainingSec = archive.ModelTrainingDurationSec
		if outputs.modelTrainingSec == 0 {
			outputs.modelTrainingSec = 16
		}
		if math.IsNaN(outputs.modelTrainingSec) || math.IsInf(outputs.modelTrainingSec, 0) || outputs.modelTrainingSec <= 0 || outputs.modelTrainingSec > 60 {
			return Result{}, fmt.Errorf("invalid archive model training duration")
		}
		outputs.huffmanModels = make(map[uint16]*eegcodec.SharedHuffmanModel)
	}
	if archive.Columnar {
		if !eegcodec.IsAdaptiveBlockCodec(blockCodec) {
			return Result{}, fmt.Errorf("columnar archive requires adaptive codec")
		}
		outputs.columnarFrameSec = archive.ColumnarFrameDurationSec
		if outputs.columnarFrameSec == 0 {
			outputs.columnarFrameSec = 1
		}
		if math.IsNaN(outputs.columnarFrameSec) || math.IsInf(outputs.columnarFrameSec, 0) || outputs.columnarFrameSec <= 0 {
			return Result{}, fmt.Errorf("invalid archive columnar frame duration")
		}
		outputs.columnarBitPlanes = archive.ColumnarBitPlanes
	}
	defer func() {
		if outputs.failed {
			outputs.cleanup()
		}
	}()

	windowStart := minTimeUS / mergeWindowUS * mergeWindowUS
	for windowStart < maxTimeUS {
		if err := ctx.Err(); err != nil {
			outputs.failed = true
			return Result{}, err
		}
		windowEnd := windowStart + mergeWindowUS
		if windowEnd < windowStart || windowEnd > maxTimeUS {
			windowEnd = maxTimeUS
		}
		chunkMap := make(map[uint64][]domain.ColumnChunk)
		ranges := make(map[uint16]domain.IndexRange, len(channels))
		for _, ch := range channels {
			rate := ch.SampleRate
			if rate <= 0 {
				rate = 512
			}
			ranges[ch.ChannelID] = domain.IndexRange{Start: blockseg.FirstSampleAtOrAfterTime(windowStart, rate), End: blockseg.FirstSampleAtOrAfterTime(windowEnd, rate)}
		}
		grouped, readErr := readMergeWindow(files, ranges)
		if readErr != nil {
			outputs.failed = true
			return Result{}, readErr
		}
		for _, ch := range channels {
			rate := ch.SampleRate
			if rate <= 0 {
				rate = 512
			}
			span := ranges[ch.ChannelID]
			merged, mergeErr := mergeChannel(grouped[ch.ChannelID], ch, span.Start, span.End)
			delete(grouped, ch.ChannelID)
			if mergeErr != nil {
				outputs.failed = true
				return Result{}, mergeErr
			}
			for _, run := range merged {
				total := domain.ColumnChunkCount(run)
				for _, timed := range blockseg.TimeSpansFromRange(run.StartIndex, total, windowDurationMs, rate) {
					off := int(timed.Start - run.StartIndex)
					part := sliceColumnChunk(run, off, off+int(timed.Count))
					part.StartIndex = timed.Start
					chunkMap[timed.WindowStartUS] = append(chunkMap[timed.WindowStartUS], part)
				}
			}
		}

		windowStarts := make([]uint64, 0, len(chunkMap))
		for windowStartUS := range chunkMap {
			windowStarts = append(windowStarts, windowStartUS)
		}
		sort.Slice(windowStarts, func(i, j int) bool { return windowStarts[i] < windowStarts[j] })
		for windowIndex, windowStartUS := range windowStarts {
			if err := ctx.Err(); err != nil {
				outputs.failed = true
				return Result{}, err
			}
			if outputs.writer == nil && archive.SharedHuffman {
				if err := outputs.trainWindowModels(chunkMap, windowStarts[windowIndex:]); err != nil {
					outputs.failed = true
					return Result{}, err
				}
			}
			for _, chunks := range blockseg.GroupByUniqueChannel(chunkMap[windowStartUS]) {
				if err := outputs.writeBlock(windowStartUS, chunks); err != nil {
					outputs.failed = true
					return Result{}, fmt.Errorf("write block: %w", err)
				}
			}
			// Keep every physical block for one unified time window in the same
			// output file. This permits a bounded overshoot but avoids overlapping
			// time coverage between adjacent compacted parts.
			if err := outputs.splitAfterWindow(); err != nil {
				outputs.failed = true
				return Result{}, fmt.Errorf("split output: %w", err)
			}
		}
		windowStart = windowEnd
	}
	if err := outputs.finish(); err != nil {
		outputs.failed = true
		return Result{}, err
	}

	// Only ArchiveSingle can reach this point with one input. Compare actual
	// file sizes, including repeated directories and indexes after splitting.
	if len(src) == 1 {
		remaining := files[0].reader.FileInfo().Size()
		for _, ref := range outputs.refs {
			if ref.DataSize <= 0 {
				outputs.failed = true
				return Result{}, fmt.Errorf("missing archive output size for %s", ref.FilePath)
			}
			if ref.DataSize >= remaining {
				outputs.cleanup()
				return Result{}, ctx.Err()
			}
			remaining -= ref.DataSize
		}
	}

	var removed []string
	for _, ref := range src {
		removed = append(removed, ref.FilePath)
	}
	return Result{NewRefs: outputs.refs, Removed: removed}, nil
}

func compactionTimeRange(files []openFile, channels []domain.ChannelDef) (uint64, uint64, bool) {
	minTime := ^uint64(0)
	var maxTime uint64
	found := false
	for _, ch := range channels {
		rate := ch.SampleRate
		if rate <= 0 {
			rate = 512
		}
		for _, file := range files {
			indexRange, ok := file.reader.ChannelIndexRange(ch.ChannelID)
			if !ok || indexRange.End <= indexRange.Start {
				continue
			}
			startTime := blockseg.SampleTimeUS(indexRange.Start, rate)
			endTime := blockseg.SampleTimeUS(indexRange.End, rate) + 1
			if startTime < minTime {
				minTime = startTime
			}
			if endTime > maxTime {
				maxTime = endTime
			}
			found = true
		}
	}
	return minTime, maxTime, found
}

type outputSet struct {
	dynamic            bool
	studyID, outDir    string
	dstLevel           int
	channels           []domain.ChannelDef
	windowDurationMs   uint32
	blockCodec         eegcodec.BlockCodec
	targetFileSize     int64
	maxSequence        uint64
	segmentDurationSec float64
	modelTrainingSec   float64
	columnarFrameSec   float64
	columnarBitPlanes  bool
	huffmanFrameSec    float64
	huffmanModels      map[uint16]*eegcodec.SharedHuffmanModel
	stamp              int64
	part               int
	writer             *sstable.Writer
	paths              []string
	refs               []domain.SSTableRef
	failed             bool
}

func newOutputSet(studyID, outDir string, dstLevel int, channels []domain.ChannelDef, windowDurationMs uint32, blockCodec eegcodec.BlockCodec, targetFileSize int64, maxSequence uint64, segmentDurationSec float64) *outputSet {
	return &outputSet{studyID: studyID, outDir: outDir, dstLevel: dstLevel, channels: channels, windowDurationMs: windowDurationMs, blockCodec: blockCodec, targetFileSize: targetFileSize, maxSequence: maxSequence, segmentDurationSec: segmentDurationSec, stamp: time.Now().UnixNano()}
}

func (o *outputSet) trainHuffmanModels(chunks []domain.ColumnChunk) error {
	for _, chunk := range chunks {
		if o.huffmanModels[chunk.ChannelID] != nil {
			continue
		}
		var rate float64
		for _, channel := range o.channels {
			if channel.ChannelID == chunk.ChannelID {
				rate = channel.SampleRate
				break
			}
		}
		frameSamples := math.Round(rate * o.huffmanFrameSec)
		count := domain.ColumnChunkCount(chunk)
		if math.IsNaN(frameSamples) || frameSamples < 1 || frameSamples > 65536 || count < int(frameSamples)*4 || count > 1<<20 {
			continue
		}
		var model *eegcodec.SharedHuffmanModel
		var err error
		switch chunk.DataType {
		case domain.DataTypeADC_RAW_INT16:
			training := chunk.Samples[:min(count, 32768)]
			model, err = eegcodec.TrainInt16SharedHuffmanModel(training, len(training))
		case domain.DataTypeADC_RAW_INT24:
			training := chunk.Samples24[:min(count, 32768)]
			model, err = eegcodec.TrainInt24SharedHuffmanModel(training, len(training))
		default:
			continue
		}
		if err != nil {
			return fmt.Errorf("train archive shared Huffman model for channel %d: %w", chunk.ChannelID, err)
		}
		o.huffmanModels[chunk.ChannelID] = model
	}
	return nil
}

func (o *outputSet) open() error {
	path := filepath.Join(o.outDir, fmt.Sprintf("%s_L%d_%d_p%04d%s", o.studyID, o.dstLevel, o.stamp, o.part, domain.SSTableFileExt))
	writer, err := sstable.NewWriterWithCodecLossyParamsAndSegmentDuration(path, o.windowDurationMs, o.blockCodec, eegcodec.LossyCodecNone, eegcodec.DefaultLossyParams(), o.segmentDurationSec)
	if err != nil {
		return err
	}
	if o.dynamic {
		writer.EnableDynamicWindows()
	}
	o.paths = append(o.paths, path)
	if o.columnarFrameSec > 0 {
		if err := writer.EnableColumnar(o.columnarFrameSec, o.columnarBitPlanes); err != nil {
			_ = writer.Close()
			return err
		}
	}
	if o.huffmanFrameSec > 0 {
		if err := writer.EnableSharedHuffman(o.huffmanFrameSec); err != nil {
			_ = writer.Close()
			return err
		}
		for _, channel := range o.channels {
			if model := o.huffmanModels[channel.ChannelID]; model != nil {
				if err := writer.SetSharedHuffmanModel(channel.ChannelID, channel.DataType, model); err != nil {
					_ = writer.Close()
					return err
				}
			}
		}
	}
	if err := writer.WriteChannelDirectory(o.channels); err != nil {
		_ = writer.Close()
		_ = os.Remove(path)
		return err
	}
	o.writer = writer
	o.part++
	return nil
}

func (o *outputSet) writeBlock(windowStartOffsetUS uint64, chunks []domain.ColumnChunk) error {
	if o.writer == nil {
		if err := o.open(); err != nil {
			return err
		}
	}
	if err := o.writer.WriteBlock(int64(windowStartOffsetUS), chunks); err != nil {
		return err
	}
	return nil
}

func (o *outputSet) splitAfterWindow() error {
	if o.writer != nil && o.targetFileSize > 0 && o.writer.EstimatedSize() >= o.targetFileSize {
		return o.finalizeCurrent()
	}
	return nil
}

func (o *outputSet) finish() error {
	return o.finalizeCurrent()
}

func (o *outputSet) finalizeCurrent() error {
	if o.writer == nil {
		return nil
	}
	path := o.writer.Path()
	if err := o.writer.Close(); err != nil {
		return err
	}
	o.writer = nil
	if o.huffmanModels != nil {
		o.huffmanModels = make(map[uint16]*eegcodec.SharedHuffmanModel)
	}
	ref := domain.SSTableRef{FilePath: path, Level: o.dstLevel, MaxWriteSequence: o.maxSequence, CreatedAt: time.Now().UTC()}
	if info, err := os.Stat(path); err == nil {
		ref.DataSize = info.Size()
	}
	header, err := sstable.ReadHeader(path)
	if err != nil {
		return err
	}
	ref.IndexRange = domain.IndexRange{Start: header.MinSampleIndex, End: header.MaxSampleIndex}
	ref.NumBlocks = int(header.NumBlocks)
	o.refs = append(o.refs, ref)
	return nil
}

func (o *outputSet) cleanup() {
	if o.writer != nil {
		_ = o.writer.Close()
		o.writer = nil
	}
	for _, path := range o.paths {
		_ = os.Remove(path)
	}
}

func sliceColumnChunk(c domain.ColumnChunk, from, to int) domain.ColumnChunk {
	out := domain.ColumnChunk{ChannelID: c.ChannelID, DataType: c.DataType}
	switch c.DataType {
	case domain.DataTypeADC_RAW_INT16:
		out.Samples = c.Samples[from:to]
	case domain.DataTypeADC_RAW_INT24:
		out.Samples24 = c.Samples24[from:to]
	case domain.DataTypeFLOAT32:
		out.Float32 = c.Float32[from:to]
	case domain.DataTypeFLOAT64:
		out.Float64 = c.Float64[from:to]
	case domain.DataTypeINT64:
		out.Int64 = c.Int64[from:to]
	}
	return out
}

// Visit each input in write sequence order so later chunks still overlay
// earlier ones. Decode shared blocks once for the entire time window.
func readMergeWindow(files []openFile, ranges map[uint16]domain.IndexRange) (map[uint16][]domain.ColumnChunk, error) {
	grouped := make(map[uint16][]domain.ColumnChunk, len(ranges))
	for _, f := range files {
		if f.ref.Tombstone {
			continue
		}
		selected := make(map[uint16]domain.IndexRange, len(ranges))
		for id, span := range ranges {
			if coverage, ok := f.reader.ChannelIndexRange(id); ok && coverage.End > span.Start && coverage.Start < span.End {
				selected[id] = span
			}
		}
		if len(selected) == 0 {
			continue
		}
		decoded, err := f.reader.ReadChannelsByIndex(selected)
		if err != nil {
			return nil, err
		}
		for _, c := range decoded {
			grouped[c.ChannelID] = append(grouped[c.ChannelID], c)
		}
	}
	return grouped, nil
}

func mergeChannel(chunks []domain.ColumnChunk, ch domain.ChannelDef, startIndex, endIndex uint64) ([]domain.ColumnChunk, error) {
	switch ch.DataType {
	case domain.DataTypeADC_RAW_INT16:
		return mergeSpans[int16](ch, chunks, startIndex, endIndex, func(c domain.ColumnChunk) []int16 { return c.Samples }, func(c *domain.ColumnChunk, v []int16) { c.Samples = v }), nil
	case domain.DataTypeADC_RAW_INT24:
		return mergeSpans[int32](ch, chunks, startIndex, endIndex, func(c domain.ColumnChunk) []int32 { return c.Samples24 }, func(c *domain.ColumnChunk, v []int32) { c.Samples24 = v }), nil
	case domain.DataTypeFLOAT32:
		return mergeSpans[float32](ch, chunks, startIndex, endIndex, func(c domain.ColumnChunk) []float32 { return c.Float32 }, func(c *domain.ColumnChunk, v []float32) { c.Float32 = v }), nil
	case domain.DataTypeFLOAT64:
		return mergeSpans[float64](ch, chunks, startIndex, endIndex, func(c domain.ColumnChunk) []float64 { return c.Float64 }, func(c *domain.ColumnChunk, v []float64) { c.Float64 = v }), nil
	case domain.DataTypeINT64:
		return mergeSpans[int64](ch, chunks, startIndex, endIndex, func(c domain.ColumnChunk) []int64 { return c.Int64 }, func(c *domain.ColumnChunk, v []int64) { c.Int64 = v }), nil
	default:
		return nil, fmt.Errorf("unsupported channel data type %d", ch.DataType)
	}
}

func mergeSpans[T any](ch domain.ChannelDef, chunks []domain.ColumnChunk, startIndex, endIndex uint64, values func(domain.ColumnChunk) []T, set func(*domain.ColumnChunk, []T)) []domain.ColumnChunk {
	spans := query.MergeChunkSpans(chunks, startIndex, endIndex, values)
	out := make([]domain.ColumnChunk, 0, len(spans))
	for _, span := range spans {
		run := domain.ColumnChunk{ChannelID: ch.ChannelID, DataType: ch.DataType, StartIndex: span.StartIndex}
		set(&run, span.Values)
		out = append(out, run)
	}
	return out
}
