package ingest

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/eegdb/eegdb-storage/internal/domain"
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

// RequireSourceFileType returns the on-disk format for export from study metadata (set at import by EDFlib).
func RequireSourceFileType(study *domain.Study) (edflib.FileType, error) {
	if study == nil || study.SourceFileFormat == "" {
		return 0, fmt.Errorf("study: source_file_format is required for export (import the recording via POST /api/v1/import/edf)")
	}
	ft, ok := ParseFileTypeName(study.SourceFileFormat)
	if !ok {
		return 0, fmt.Errorf("study: invalid source_file_format %q", study.SourceFileFormat)
	}
	return ft, nil
}

// WriterFileType picks the EDFlib writer variant matching the source (EDF vs BDF, + for annotations).
func WriterFileType(source edflib.FileType) edflib.FileType {
	switch source {
	case edflib.FileTypeEDF:
		return edflib.FileTypeEDF
	case edflib.FileTypeEDFPlus:
		return edflib.FileTypeEDFPlus
	case edflib.FileTypeBDF:
		return edflib.FileTypeBDF
	case edflib.FileTypeBDFPlus:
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

// ExtensionMismatchMessage reports when the filename suffix disagrees with EDFlib-detected content.
func ExtensionMismatchMessage(path string, detected edflib.FileType) string {
	ext := strings.ToLower(filepath.Ext(path))
	contentBDF := edflib.IsBDF(detected)
	contentName := FileTypeName(detected)

	if contentBDF && ext != ".bdf" {
		return fmt.Sprintf("filename extension %q does not match file content (%s detected by EDFlib); use .bdf or rename after export",
			ext, contentName)
	}
	if !contentBDF && ext == ".bdf" {
		return fmt.Sprintf("filename extension .bdf does not match file content (%s detected by EDFlib); use .edf or rename after export",
			contentName)
	}
	return ""
}
