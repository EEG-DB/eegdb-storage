package domain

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
