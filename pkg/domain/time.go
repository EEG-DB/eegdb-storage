package domain

import "time"

// MicroToTime converts microseconds since epoch to time.Time
func MicroToTime(us int64) time.Time {
	return time.Unix(us/1e6, (us%1e6)*1e3).UTC()
}

// TimeToMicro converts time.Time to microseconds since epoch
func TimeToMicro(t time.Time) int64 {
	return t.Unix()*1e6 + int64(t.Nanosecond())/1e3
}
