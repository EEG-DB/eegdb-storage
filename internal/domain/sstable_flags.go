package domain

// SSTable file header flag bits (FileHeader.Flags).
const (
	FileFlagHasEvents        uint8 = 1 << 0
	FileFlagExplicitTS       uint8 = 1 << 1
	FileFlagExtendedMeta     uint8 = 1 << 2
	FileFlagL0Layer          uint8 = 1 << 3
	FileFlagTombstone        uint8 = 1 << 4 // logically deleted; eligible for physical GC
	FileFlagDynamicWindows   uint8 = 1 << 6 // file window duration is an upper bound
	FileFlagMillisecondIndex uint8 = 1 << 7 // block index stores start milliseconds
	FileFlagBlockTimeIndex   uint8 = 1 << 5 // every block's reserved index field stores its time-window ordinal
)
