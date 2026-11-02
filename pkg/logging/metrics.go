package logging

import (
	"sync"
	"time"
)

var operationMetrics = struct {
	sync.RWMutex
	count    map[string]uint64
	duration map[string]time.Duration
}{
	count:    make(map[string]uint64),
	duration: make(map[string]time.Duration),
}

// ObserveOperation records aggregate operation count and elapsed time.
func ObserveOperation(name string, elapsed time.Duration) {
	operationMetrics.Lock()
	operationMetrics.count[name]++
	operationMetrics.duration[name] += elapsed
	operationMetrics.Unlock()
}

// OperationMetrics returns snapshots of operation counts and total durations.
func OperationMetrics() (map[string]uint64, map[string]time.Duration) {
	operationMetrics.RLock()
	defer operationMetrics.RUnlock()
	count := make(map[string]uint64, len(operationMetrics.count))
	duration := make(map[string]time.Duration, len(operationMetrics.duration))
	for key, value := range operationMetrics.count {
		count[key] = value
	}
	for key, value := range operationMetrics.duration {
		duration[key] = value
	}
	return count, duration
}
