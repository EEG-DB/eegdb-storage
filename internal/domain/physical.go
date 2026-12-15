package domain

import "fmt"

const (
	storageDigitalMin = -32768
	storageDigitalMax = 32767
)

// StorageInt16ToPhysical maps a normalized int16 ADC sample to physical units (e.g. µV).
func StorageInt16ToPhysical(sample int16, physMin, physMax float64) float64 {
	span := float64(storageDigitalMax - storageDigitalMin)
	if span <= 0 {
		return physMin
	}
	return (float64(sample)-float64(storageDigitalMin))*(physMax-physMin)/span + physMin
}

// Int16SamplesToPhysical converts raw int16 samples using channel calibration.
func Int16SamplesToPhysical(samples []int16, physMin, physMax float64) []float64 {
	out := make([]float64, len(samples))
	for i, s := range samples {
		out[i] = StorageInt16ToPhysical(s, physMin, physMax)
	}
	return out
}

// PhysicalValues converts ADC codes without normalizing them a second time.
// Zero digital endpoints mean the full range of the declared storage type.
func (ch ChannelDef) PhysicalValues(batch SampleBatch) ([]float64, error) {
	lo, hi := ch.DigitalMin, ch.DigitalMax
	if lo == 0 && hi == 0 {
		lo, hi = -32768, 32767
		if ch.DataType == DataTypeADC_RAW_INT24 {
			lo, hi = -8388608, 8388607
		}
	}
	if hi <= lo || ch.PhysicalMax <= ch.PhysicalMin || !isFinite(ch.PhysicalMin) || !isFinite(ch.PhysicalMax) {
		return nil, fmt.Errorf("channel %d: missing or invalid ADC calibration", ch.ChannelID)
	}
	scale := (ch.PhysicalMax - ch.PhysicalMin) / (float64(hi) - float64(lo))
	convert := func(d float64) float64 { return ch.PhysicalMin + (d-float64(lo))*scale }
	switch ch.DataType {
	case DataTypeADC_RAW_INT16:
		out := make([]float64, len(batch.Int16))
		for i, d := range batch.Int16 {
			out[i] = convert(float64(d))
		}
		return out, nil
	case DataTypeADC_RAW_INT24:
		out := make([]float64, len(batch.Int24))
		for i, d := range batch.Int24 {
			out[i] = convert(float64(d))
		}
		return out, nil
	default:
		return nil, fmt.Errorf("channel %d is not an ADC channel", ch.ChannelID)
	}
}
