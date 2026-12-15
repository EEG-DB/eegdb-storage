package domain

import (
	"fmt"
	"strings"
)

type physicalCursor struct {
	spans  []IndexRange
	values []float64
}

func (c *physicalCursor) at(index uint64) (float64, bool) {
	for len(c.spans) > 0 {
		span := c.spans[0]
		if index < span.Start {
			return 0, false
		}
		if index < span.End {
			return c.values[index-span.Start], true
		}
		c.values = c.values[span.End-span.Start:]
		c.spans = c.spans[1:]
	}
	return 0, false
}

func referenceUnit(unit string) string {
	switch strings.TrimSpace(unit) {
	case "", "µV", "μV", "uV":
		return "uV"
	default:
		return strings.TrimSpace(unit)
	}
}

// Rereference subtracts the average of the selected physical reference
// channels only where every channel has a sample on the same clock.
func (target ChannelDef) Rereference(refs []ChannelDef, batches map[uint16]SampleBatch, start uint64) ([]float64, []IndexRange, error) {
	if len(refs) == 0 {
		return nil, nil, fmt.Errorf("reference channels required")
	}
	cursor := func(ch ChannelDef) (physicalCursor, error) {
		if ch.DataType != DataTypeADC_RAW_INT16 || ch.SampleRate != target.SampleRate || referenceUnit(ch.Unit) != referenceUnit(target.Unit) {
			return physicalCursor{}, fmt.Errorf("incompatible reference channel %d: expected INT16, %g Hz, %s", ch.ChannelID, target.SampleRate, referenceUnit(target.Unit))
		}
		b := batches[ch.ChannelID]
		values, err := ch.PhysicalValues(b)
		if err != nil {
			return physicalCursor{}, err
		}
		spans := b.Spans
		if len(spans) == 0 && len(values) > 0 {
			spans = []IndexRange{{Start: start, End: start + uint64(len(values))}}
		}
		remaining := uint64(len(values))
		last := start
		for _, span := range spans {
			if span.Start < last || span.End <= span.Start || span.End-span.Start > remaining {
				return physicalCursor{}, fmt.Errorf("invalid sample spans")
			}
			remaining -= span.End - span.Start
			last = span.End
		}
		if remaining != 0 {
			return physicalCursor{}, fmt.Errorf("incomplete sample spans")
		}
		return physicalCursor{spans, values}, nil
	}
	source, err := cursor(target)
	if err != nil {
		return nil, nil, err
	}
	cursors := make([]physicalCursor, len(refs))
	for i, ref := range refs {
		cursors[i], err = cursor(ref)
		if err != nil {
			return nil, nil, err
		}
	}
	out := source.values[:0]
	var spans []IndexRange
	pos := 0
	for _, span := range source.spans {
	samples:
		for index := span.Start; index < span.End; index++ {
			value := source.values[pos]
			pos++
			var sum float64
			for j := range cursors {
				ref, ok := cursors[j].at(index)
				if !ok {
					continue samples
				}
				sum += ref
			}
			out = append(out, value-sum/float64(len(refs)))
			if n := len(spans); n > 0 && spans[n-1].End == index {
				spans[n-1].End++
			} else {
				spans = append(spans, IndexRange{Start: index, End: index + 1})
			}
		}
	}
	return out, spans, nil
}
