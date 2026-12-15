package domain

import (
	"fmt"
	"math"
	"math/big"
	"strconv"
)

// IndexAtOrAfter maps a relative microsecond boundary to the first included
// index. Use the decimal rate to match Python Fraction(str(rate)).
func (ch ChannelDef) IndexAtOrAfter(us int64) (uint64, error) {
	if us < 0 || ch.SampleRate <= 0 || !isFinite(ch.SampleRate) {
		return 0, fmt.Errorf("invalid sample clock or negative time")
	}
	if ch.SampleRate == math.Trunc(ch.SampleRate) && ch.SampleRate < 1<<53 && uint64(us) <= (^uint64(0)-999999)/uint64(ch.SampleRate) {
		return (uint64(us)*uint64(ch.SampleRate) + 999999) / 1000000, nil
	}
	rate, ok := new(big.Rat).SetString(strconv.FormatFloat(ch.SampleRate, 'g', -1, 64))
	if !ok {
		return 0, fmt.Errorf("invalid sample rate")
	}
	rate.Mul(rate, big.NewRat(us, 1000000))
	var q, r big.Int
	q.QuoRem(rate.Num(), rate.Denom(), &r)
	if r.Sign() > 0 {
		q.Add(&q, big.NewInt(1))
	}
	if !q.IsUint64() {
		return 0, fmt.Errorf("sample index overflow")
	}
	return q.Uint64(), nil
}

func (ch ChannelDef) TimeRange(start, end int64) (uint64, uint64, error) {
	if end < start {
		return 0, 0, fmt.Errorf("invalid time interval")
	}
	lo, err := ch.IndexAtOrAfter(start)
	if err != nil {
		return 0, 0, err
	}
	hi, err := ch.IndexAtOrAfter(end)
	return lo, hi, err
}
