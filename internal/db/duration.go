package db

import (
	"fmt"
	"math"
)

// The SSTable header stores whole milliseconds. Reject values that would
// silently round, overflow, or turn into the zero/default sentinel.
func ValidateBlockDuration(blockSec float64) error {
	ms := math.Round(blockSec * 1000)
	if !(ms >= 1 && ms <= math.MaxUint32 && ms/1000 == blockSec) {
		return fmt.Errorf("max_block_duration_sec must be 0.001–4294967.295 in whole milliseconds")
	}
	return nil
}

func (o Options) blockMillis() uint32 { return uint32(math.Round(o.MaxBlockDurationSec * 1000)) }
