package db

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"hash"
	"slices"
	"sort"
	"strings"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/errdefs"
)

type FingerprintSource interface {
	StudyMetadataReader
	CoverageReader
	BatchSignalReader
	TransferToken(context.Context, string) (string, error)
}

const (
	FingerprintVersion  = "eegdb-signal-v1"
	maxDuplicateStudies = 32
	fingerprintChunk    = 65536
)

var ErrStudyChanged = errdefs.Conflict("study changed while reading its fingerprint")

// StudyFingerprint separates file provenance from the current visible signal.
// TransferToken is a local consistency guard, never a persistent revision ID.
type StudyFingerprint struct {
	StudyID       string `json:"study_id"`
	SourceSHA256  string `json:"source_sha256,omitempty"`
	SignalSHA256  string `json:"signal_sha256,omitempty"`
	Samples       uint64 `json:"samples"`
	TransferToken string `json:"-"`
}

type DuplicateGroup struct {
	SHA256   string   `json:"sha256"`
	StudyIDs []string `json:"study_ids"`
}

type DuplicateReport struct {
	FingerprintVersion string             `json:"fingerprint_version"`
	Mode               string             `json:"mode"`
	Fingerprints       []StudyFingerprint `json:"fingerprints"`
	FileDuplicates     []DuplicateGroup   `json:"file_duplicates"`
	SignalDuplicates   []DuplicateGroup   `json:"signal_duplicates"`
}

// Fingerprint visits each visible sample exactly once, in channel ID and
// original index order. Each callback receives a contiguous batch. Stage any
// output until this function succeeds, as concurrent changes invalidate it.
func Fingerprint(ctx context.Context, services FingerprintSource, studyID string, visit func(channelID uint16, start uint64, batch domain.SampleBatch) error) (StudyFingerprint, error) {
	return fingerprint(ctx, services, studyID, "both", nil, visit)
}

func fingerprint(ctx context.Context, services FingerprintSource, studyID, mode string, remaining *uint64, visit func(uint16, uint64, domain.SampleBatch) error) (StudyFingerprint, error) {
	token, err := services.TransferToken(ctx, studyID)
	if err != nil {
		return StudyFingerprint{}, err
	}
	study, err := services.GetStudyMetadata(ctx, studyID)
	if err != nil {
		return StudyFingerprint{}, err
	}
	fp := StudyFingerprint{StudyID: studyID, TransferToken: token}
	if mode != "signal" && study.SourceFile != nil {
		// Older and client-provided metadata may lack a valid file digest.
		raw, err := hex.DecodeString(study.SourceFile.SHA256)
		if err == nil && len(raw) == sha256.Size {
			fp.SourceSHA256 = hex.EncodeToString(raw)
		}
	}
	if mode != "file" {
		fp.SignalSHA256, fp.Samples, err = hashSignal(ctx, services, study, remaining, visit)
		if err != nil {
			return StudyFingerprint{}, err
		}
	}
	if err := fp.checkToken(ctx, services); err != nil {
		return StudyFingerprint{}, err
	}
	return fp, nil
}

func (fp StudyFingerprint) checkToken(ctx context.Context, services FingerprintSource) error {
	current, err := services.TransferToken(ctx, fp.StudyID)
	if err != nil {
		return err
	}
	if current == "" || current != fp.TransferToken {
		return ErrStudyChanged
	}
	return nil
}

// Length-prefixed UTF-8 and fixed-width little-endian numbers make the
// byte stream independent of JSON formatting and read/compaction boundaries.
func hashField(h hash.Hash, field string) {
	h.Write(binary.LittleEndian.AppendUint64(nil, uint64(len(field))))
	h.Write([]byte(field))
}

func hashSignal(ctx context.Context, services FingerprintSource, study *domain.StudyMetadata, remaining *uint64, visit func(uint16, uint64, domain.SampleBatch) error) (string, uint64, error) {
	coverage, err := services.SignalCoverage(ctx, study.StudyID)
	if err != nil {
		return "", 0, err
	}
	channels := slices.Clone(study.Channels)
	sort.Slice(channels, func(i, j int) bool { return channels[i].ChannelID < channels[j].ChannelID })
	h := sha256.New()
	hashField(h, FingerprintVersion)
	h.Write(binary.LittleEndian.AppendUint64(nil, uint64(len(channels))))
	var count uint64
	var buf []byte
	for _, ch := range channels {
		if err := ctx.Err(); err != nil {
			return "", 0, err
		}
		// Storage returns the sorted union of intervals, including unflushed
		// writes. Hash whole intervals so reads can be split arbitrarily.
		spans := coverage[ch.ChannelID]
		hashField(h, ch.Label)
		hashField(h, ch.Type)
		hashField(h, ch.Unit)
		// TCP and native imports share calibration endpoints. Derived scale
		// and offset fields need not be populated on a TCP import.
		header := struct {
			ID                                   uint16
			DataType                             uint8
			SampleRate, PhysicalMin, PhysicalMax float64
			DigitalMin, DigitalMax               int32
			NumSpans                             uint64
		}{ch.ChannelID, ch.DataType, ch.SampleRate, ch.PhysicalMin, ch.PhysicalMax, ch.DigitalMin, ch.DigitalMax, uint64(len(spans))}
		if err := binary.Write(h, binary.LittleEndian, header); err != nil {
			return "", 0, err
		}
		for _, span := range spans {
			n := span.End - span.Start
			if span.End <= span.Start || n > ^uint64(0)-count {
				return "", 0, fmt.Errorf("invalid coverage on channel %d", ch.ChannelID)
			}
			if remaining != nil {
				if n > *remaining {
					return "", 0, errdefs.LimitExceeded("duplicate check exceeds query.max_read_samples")
				}
				*remaining -= n
			}
			count += n
			h.Write(binary.LittleEndian.AppendUint64(nil, span.Start))
			h.Write(binary.LittleEndian.AppendUint64(nil, span.End))
			for start := span.Start; start < span.End; {
				if err := ctx.Err(); err != nil {
					return "", 0, err
				}
				end := start + min(span.End-start, fingerprintChunk)
				window := domain.IndexRange{Start: start, End: end}
				batches, err := services.QueryChannelsByIndex(ctx, study.StudyID, map[uint16]domain.IndexRange{ch.ChannelID: window})
				if err != nil {
					return "", 0, err
				}
				batch := batches[ch.ChannelID]
				if batch.DataType != ch.DataType || uint64(batch.Count()) != end-start || len(batch.Spans) != 1 || batch.Spans[0] != window {
					return "", 0, errdefs.Conflict("sample data do not match study coverage")
				}
				buf, err = binary.Append(buf[:0], binary.LittleEndian, batch.Values())
				if err != nil {
					return "", 0, err
				}
				h.Write(buf)
				if visit != nil {
					if err := visit(ch.ChannelID, start, batch); err != nil {
						return "", 0, err
					}
				}
				start = end
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil)), count, nil
}

// CheckDuplicates compares a bounded, explicitly selected set in one database.
func CheckDuplicates(ctx context.Context, services FingerprintSource, ids []string, mode string, maxReadSamples int) (DuplicateReport, error) {
	if mode == "" {
		mode = "both"
	}
	if mode != "file" && mode != "signal" && mode != "both" {
		return DuplicateReport{}, errdefs.InvalidArgument("mode must be file, signal or both")
	}
	if len(ids) == 0 || len(ids) > maxDuplicateStudies {
		return DuplicateReport{}, errdefs.InvalidArgument("provide 1 to 32 study_ids")
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if strings.TrimSpace(id) == "" || seen[id] {
			return DuplicateReport{}, errdefs.InvalidArgument("study_ids must be non-empty and distinct")
		}
		seen[id] = true
	}
	var remaining *uint64
	if maxReadSamples > 0 {
		budget := uint64(maxReadSamples)
		remaining = &budget
	}
	result := DuplicateReport{FingerprintVersion: FingerprintVersion, Mode: mode}
	files, signals := map[string][]string{}, map[string][]string{}
	for _, id := range ids {
		fp, err := fingerprint(ctx, services, id, mode, remaining, nil)
		if err != nil {
			return DuplicateReport{}, err
		}
		result.Fingerprints = append(result.Fingerprints, fp)
		if fp.SourceSHA256 != "" {
			files[fp.SourceSHA256] = append(files[fp.SourceSHA256], id)
		}
		if fp.Samples > 0 {
			signals[fp.SignalSHA256] = append(signals[fp.SignalSHA256], id)
		}
	}
	// Earlier studies may have changed while reading subsequent ones.
	for _, fp := range result.Fingerprints[:len(ids)-1] {
		if err := fp.checkToken(ctx, services); err != nil {
			return DuplicateReport{}, err
		}
	}
	result.FileDuplicates = duplicateGroups(files)
	result.SignalDuplicates = duplicateGroups(signals)
	return result, nil
}

func (d *Database) CheckDuplicates(ctx context.Context, ids []string, mode string, limit int) (DuplicateReport, error) {
	return CheckDuplicates(ctx, d, ids, mode, limit)
}

func duplicateGroups(groups map[string][]string) []DuplicateGroup {
	out := make([]DuplicateGroup, 0)
	for digest, ids := range groups {
		if len(ids) > 1 {
			slices.Sort(ids)
			out = append(out, DuplicateGroup{SHA256: digest, StudyIDs: ids})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SHA256 < out[j].SHA256 })
	return out
}
