package ingest

import "math"

// SSTable stores 16-bit samples normalized to this digital range (physical mapping via channel phys min/max).
const (
	storageDigitalMin = -32768
	storageDigitalMax = 32767
)

func digitalToPhysical(digital float64, digMin, digMax int, physMin, physMax float64) float64 {
	span := float64(digMax - digMin)
	if span <= 0 {
		return physMin
	}
	return (digital-float64(digMin))*(physMax-physMin)/span + physMin
}

func physicalToDigital32(physical, physMin, physMax float64, digMin, digMax int) int32 {
	span := physMax - physMin
	if span <= 0 {
		return int32(digMin)
	}
	d := (physical-physMin)*float64(digMax-digMin)/span + float64(digMin)
	if d > float64(digMax) {
		return int32(digMax)
	}
	if d < float64(digMin) {
		return int32(digMin)
	}
	return int32(math.Round(d))
}

func physicalToDigital(physical, physMin, physMax float64, digMin, digMax int) int16 {
	return int16(physicalToDigital32(physical, physMin, physMax, digMin, digMax))
}

func physicalToStorageInt16(physical, physMin, physMax float64) int16 {
	return physicalToDigital(physical, physMin, physMax, storageDigitalMin, storageDigitalMax)
}

func storageInt16ToPhysical(sample int16, physMin, physMax float64) float64 {
	return digitalToPhysical(float64(sample), storageDigitalMin, storageDigitalMax, physMin, physMax)
}

func storageInt16ToBDFDigital(sample int16, physMin, physMax float64, digMin, digMax int) int32 {
	physical := storageInt16ToPhysical(sample, physMin, physMax)
	return physicalToDigital32(physical, physMin, physMax, digMin, digMax)
}

func bdfDigitalToStorageInt16(digital int32, sigPhysMin, sigPhysMax float64, digMin, digMax int) int16 {
	physical := digitalToPhysical(float64(digital), digMin, digMax, sigPhysMin, sigPhysMax)
	return physicalToStorageInt16(physical, sigPhysMin, sigPhysMax)
}
