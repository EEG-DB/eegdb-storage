package query

import "fmt"

// DownsampleInt16 aggregates samples by factor using mean, max, or min.
func DownsampleInt16(samples []int16, factor int, method string) ([]int16, error) {
	if factor <= 1 {
		out := make([]int16, len(samples))
		copy(out, samples)
		return out, nil
	}
	if len(samples) == 0 {
		return nil, nil
	}
	if method == "" {
		method = "mean"
	}
	n := len(samples) / factor
	if n == 0 {
		return []int16{}, nil
	}
	out := make([]int16, n)
	for i := 0; i < n; i++ {
		start := i * factor
		end := start + factor
		if end > len(samples) {
			end = len(samples)
		}
		window := samples[start:end]
		switch method {
		case "mean":
			var sum int64
			for _, v := range window {
				sum += int64(v)
			}
			out[i] = int16(sum / int64(len(window)))
		case "max":
			max := window[0]
			for _, v := range window[1:] {
				if v > max {
					max = v
				}
			}
			out[i] = max
		case "min":
			min := window[0]
			for _, v := range window[1:] {
				if v < min {
					min = v
				}
			}
			out[i] = min
		default:
			return nil, fmt.Errorf("unsupported downsample method: %s", method)
		}
	}
	return out, nil
}
