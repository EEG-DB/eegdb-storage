package domain

// AttributeIndexStats describes the metadata attribute index.
type AttributeIndexStats struct {
	NumStudies  int `json:"num_studies"`
	NumPostings int `json:"num_postings"`
}

// StorageStats summarizes persisted SSTable references.
type StorageStats struct {
	ReferencedSSTables int   `json:"referenced_sstables"`
	TombstonedSSTables int   `json:"tombstoned_sstables"`
	RemoteOnlySSTables int   `json:"remote_only_sstables"`
	ReferencedBytes    int64 `json:"referenced_bytes"`
}

// MemTableStats summarizes in-memory data by study.
type MemTableStats struct {
	StudyCount int              `json:"study_count"`
	Sizes      map[string]int64 `json:"sizes"`
	Records    map[string]int64 `json:"records"`
}

// RuntimeStats is the public operational snapshot for one database.
type RuntimeStats struct {
	Studies      int                 `json:"studies"`
	IndexStats   AttributeIndexStats `json:"index_stats"`
	StorageStats StorageStats        `json:"storage_stats"`
	DataDir      string              `json:"data_dir"`
}
