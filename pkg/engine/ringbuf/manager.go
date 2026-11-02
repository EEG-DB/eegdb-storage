package ringbuf

import (
	"sort"
	"sync"
)

// WriteFunc persists a contiguous int16 batch (bypasses ring buffer).
type WriteFunc func(studyID string, channelID uint16, startIndex uint64, values []int16) error

// Manager aligns multi-channel int16 writes into fixed windows before flush.
type Manager struct {
	mu            sync.Mutex
	studies       map[string]*studyBuffer
	windowSamples uint64
	write         WriteFunc
}

// NewManager creates a ring buffer with windowSamples per aligned flush window.
func NewManager(windowSamples uint64, write WriteFunc) *Manager {
	if windowSamples == 0 {
		windowSamples = 512
	}
	return &Manager{
		studies:       make(map[string]*studyBuffer),
		windowSamples: windowSamples,
		write:         write,
	}
}

// WriteInt16 queues int16 samples; may flush completed aligned windows.
func (m *Manager) WriteInt16(studyID string, channelID uint16, startIndex uint64, values []int16) error {
	if len(values) == 0 {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	sb := m.studies[studyID]
	if sb == nil {
		sb = &studyBuffer{
			windowSamples:   m.windowSamples,
			nextWindowStart: (startIndex / m.windowSamples) * m.windowSamples,
			channels:        make(map[uint16]*channelBuffer),
		}
		m.studies[studyID] = sb
	}
	sb.add(channelID, startIndex, values)
	return sb.tryFlush(studyID, m.write)
}

// Flush drains all pending data for a study.
func (m *Manager) Flush(studyID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	sb := m.studies[studyID]
	if sb == nil {
		return nil
	}
	if err := sb.flushAll(studyID, m.write); err != nil {
		return err
	}
	delete(m.studies, studyID)
	return nil
}

// RegisterStudy sets expected channels for multi-channel alignment.
func (m *Manager) RegisterStudy(studyID string, channelIDs []uint16) {
	m.mu.Lock()
	defer m.mu.Unlock()
	sb := m.studies[studyID]
	if sb == nil {
		sb = &studyBuffer{
			windowSamples: m.windowSamples,
			channels:      make(map[uint16]*channelBuffer),
		}
		m.studies[studyID] = sb
	}
	sb.expected = make(map[uint16]struct{}, len(channelIDs))
	for _, id := range channelIDs {
		sb.expected[id] = struct{}{}
	}
}

// DropStudy removes buffered state without writing.
func (m *Manager) DropStudy(studyID string) {
	m.mu.Lock()
	delete(m.studies, studyID)
	m.mu.Unlock()
}

type studyBuffer struct {
	windowSamples   uint64
	nextWindowStart uint64
	channels        map[uint16]*channelBuffer
	started         map[uint16]bool
	expected        map[uint16]struct{}
}

type channelBuffer struct {
	segments []segment
}

type segment struct {
	start  uint64
	values []int16
}

func (sb *studyBuffer) add(channelID uint16, startIndex uint64, values []int16) {
	if sb.started == nil {
		sb.started = make(map[uint16]bool)
	}
	sb.started[channelID] = true
	cb := sb.channels[channelID]
	if cb == nil {
		cb = &channelBuffer{}
		sb.channels[channelID] = cb
	}
	cb.segments = append(cb.segments, segment{start: startIndex, values: append([]int16(nil), values...)})
}

func (sb *studyBuffer) tryFlush(studyID string, write WriteFunc) error {
	for {
		var check []uint16
		if len(sb.expected) > 0 {
			check = make([]uint16, 0, len(sb.expected))
			for ch := range sb.expected {
				check = append(check, ch)
			}
		} else if len(sb.started) > 0 {
			check = make([]uint16, 0, len(sb.started))
			for ch := range sb.started {
				check = append(check, ch)
			}
		} else {
			return nil
		}
		sort.Slice(check, func(i, j int) bool { return check[i] < check[j] })
		end := sb.nextWindowStart + sb.windowSamples
		ready := true
		windowData := make(map[uint16][]int16, len(check))
		for _, ch := range check {
			cb := sb.channels[ch]
			if cb == nil {
				ready = false
				break
			}
			samples, ok := cb.extract(sb.nextWindowStart, end)
			if !ok {
				ready = false
				break
			}
			windowData[ch] = samples
		}
		if !ready {
			return nil
		}
		for _, ch := range check {
			data := windowData[ch]
			if err := write(studyID, ch, sb.nextWindowStart, data); err != nil {
				return err
			}
			sb.channels[ch].consume(sb.nextWindowStart, end)
		}
		sb.nextWindowStart = end
	}
}

func (sb *studyBuffer) flushAll(studyID string, write WriteFunc) error {
	channels := make([]uint16, 0, len(sb.channels))
	for ch := range sb.channels {
		channels = append(channels, ch)
	}
	sort.Slice(channels, func(i, j int) bool { return channels[i] < channels[j] })
	for _, ch := range channels {
		cb := sb.channels[ch]
		for _, seg := range cb.segments {
			if len(seg.values) == 0 {
				continue
			}
			if err := write(studyID, ch, seg.start, seg.values); err != nil {
				return err
			}
		}
	}
	sb.channels = make(map[uint16]*channelBuffer)
	sb.started = nil
	return nil
}

func (cb *channelBuffer) extract(windowStart, windowEnd uint64) ([]int16, bool) {
	want := int(windowEnd - windowStart)
	if want <= 0 {
		return nil, false
	}
	out := make([]int16, want)
	covered := make([]bool, want)
	filled := 0
	for _, seg := range cb.segments {
		segEnd := seg.start + uint64(len(seg.values))
		if segEnd <= windowStart || seg.start >= windowEnd {
			continue
		}
		overlapStart := windowStart
		if seg.start > overlapStart {
			overlapStart = seg.start
		}
		overlapEnd := windowEnd
		if segEnd < overlapEnd {
			overlapEnd = segEnd
		}
		for idx := overlapStart; idx < overlapEnd; idx++ {
			position := idx - windowStart
			out[position] = seg.values[idx-seg.start]
			if !covered[position] {
				covered[position] = true
				filled++
			}
		}
	}
	if filled != want {
		return nil, false
	}
	return out, true
}

func (cb *channelBuffer) consume(windowStart, windowEnd uint64) {
	var next []segment
	for _, seg := range cb.segments {
		segEnd := seg.start + uint64(len(seg.values))
		if segEnd <= windowStart {
			next = append(next, seg)
			continue
		}
		if seg.start >= windowEnd {
			next = append(next, seg)
			continue
		}
		if seg.start < windowStart {
			leftCount := int(windowStart - seg.start)
			next = append(next, segment{start: seg.start, values: append([]int16(nil), seg.values[:leftCount]...)})
		}
		if segEnd > windowEnd {
			rightOffset := int(windowEnd - seg.start)
			next = append(next, segment{start: windowEnd, values: append([]int16(nil), seg.values[rightOffset:]...)})
		}
	}
	cb.segments = next
}

// WindowSamplesForMs converts a time window and sample rate to samples.
func WindowSamplesForMs(windowMs int, sampleRate float64) uint64 {
	if windowMs <= 0 {
		windowMs = 100
	}
	if sampleRate <= 0 {
		sampleRate = 512
	}
	n := uint64(sampleRate * float64(windowMs) / 1000.0)
	if n < 1 {
		return 1
	}
	return n
}
