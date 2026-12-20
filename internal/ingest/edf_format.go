package ingest

import (
	"fmt"
	"strings"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/eegdb/go-edflib"
)

// File format names stored on Study (from go-edflib Header.FileType).
const (
	FormatEDF     = "edf"
	FormatEDFPlus = "edfplus"
	FormatBDF     = "bdf"
	FormatBDFPlus = "bdfplus"
)

// FileTypeName returns a stable string for edflib.FileType (content-based, not file extension).
func FileTypeName(ft edflib.FileType) string {
	switch ft {
	case edflib.FileTypeEDF:
		return FormatEDF
	case edflib.FileTypeEDFPlus:
		return FormatEDFPlus
	case edflib.FileTypeBDF:
		return FormatBDF
	case edflib.FileTypeBDFPlus:
		return FormatBDFPlus
	default:
		return fmt.Sprintf("unknown(%d)", int(ft))
	}
}

// ParseFileTypeName maps a stored format name back to edflib.FileType.
func ParseFileTypeName(name string) (edflib.FileType, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case FormatEDF:
		return edflib.FileTypeEDF, true
	case FormatEDFPlus:
		return edflib.FileTypeEDFPlus, true
	case FormatBDF:
		return edflib.FileTypeBDF, true
	case FormatBDFPlus:
		return edflib.FileTypeBDFPlus, true
	default:
		return 0, false
	}
}

// RequireSourceFileType prefers explicit recording metadata. TCP and embedded
// uploads carry the decoded file format in source provenance instead.
func RequireSourceFileType(study *domain.Study) (edflib.FileType, error) {
	var format string
	if study != nil {
		format = study.SourceFileFormat
		if format == "" && study.SourceFile != nil {
			format = study.SourceFile.Format
		}
	}
	if format == "" {
		return 0, fmt.Errorf("study: source_file_format or source_file.format is required for EDF/BDF export")
	}
	ft, ok := ParseFileTypeName(format)
	if !ok {
		return 0, fmt.Errorf("study: invalid source_file_format %q", format)
	}
	return ft, nil
}

// WriterFileType keeps the source sample width. EDFlib only accepts
// EDF+ and BDF+ for writing, including for recordings without annotations.
func WriterFileType(source edflib.FileType) edflib.FileType {
	switch source {
	case edflib.FileTypeEDF:
		return edflib.FileTypeEDFPlus
	case edflib.FileTypeBDF:
		return edflib.FileTypeBDFPlus
	default:
		return source
	}
}

// ExportFileExtension returns the conventional suffix for the detected format.
func ExportFileExtension(source edflib.FileType) string {
	if edflib.IsBDF(source) {
		return ".bdf"
	}
	return ".edf"
}
