// Package maintenance defines database administration contracts that are
// independent of storage and transport implementations.
package maintenance

// CheckIssue describes one database integrity finding.
type CheckIssue struct {
	Severity string `json:"severity"`
	StudyID  string `json:"study_id,omitempty"`
	FilePath string `json:"file_path,omitempty"`
	Message  string `json:"message"`
}

// CheckResult summarizes a read-only database integrity check.
type CheckResult struct {
	OK                     bool         `json:"ok"`
	Studies                int          `json:"studies"`
	ReferencedSSTables     int          `json:"referenced_sstables"`
	CheckedSSTables        int          `json:"checked_sstables"`
	CheckedBlocks          int          `json:"checked_blocks"`
	VerifiedChecksumBlocks int          `json:"verified_checksum_blocks"`
	MissingSSTables        int          `json:"missing_sstables"`
	CorruptSSTables        int          `json:"corrupt_sstables"`
	RemoteOnlySSTables     int          `json:"remote_only_sstables"`
	OrphanSSTables         int          `json:"orphan_sstables"`
	InvalidStudies         int          `json:"invalid_studies"`
	InvalidChannels        int          `json:"invalid_channels"`
	IndexRangeMismatches   int          `json:"index_range_mismatches"`
	BlockIndexGaps         int          `json:"block_index_gaps"`
	BlockIndexOverlaps     int          `json:"block_index_overlaps"`
	Issues                 []CheckIssue `json:"issues"`
}

// AddIssue appends an integrity finding and updates the overall status.
func (r *CheckResult) AddIssue(severity, studyID, path, message string) {
	if severity == "error" {
		r.OK = false
	}
	r.Issues = append(r.Issues, CheckIssue{
		Severity: severity,
		StudyID:  studyID,
		FilePath: path,
		Message:  message,
	})
}

// CheckOptions controls integrity check depth.
type CheckOptions struct {
	Quick bool
}
