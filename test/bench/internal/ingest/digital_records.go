package ingest

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"hash"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/eegdb/go-edflib"
)

// EDFlib validates metadata and parses events, but its digital API clips
// samples to the declared calibration range. Read the signed PCM separately.
type digitalRecords struct {
	file   *os.File
	info   os.FileInfo
	offset int64
	data   []byte
	batch  []byte
	first  int
	count  int
	starts []int
	width  int
}

func openDigitalRecords(ctx context.Context, path string, sourceHash hash.Hash) (*digitalRecords, edflib.Header, error) {
	var h edflib.Header
	f, err := os.Open(path)
	if err != nil {
		return nil, h, err
	}
	ok := false
	defer func() {
		if !ok {
			f.Close()
		}
	}()
	r := &digitalRecords{file: f, width: 2}
	if sourceHash != nil {
		r.info, _ = f.Stat()
	}
	fixed := make([]byte, 256)
	if _, err = io.ReadFull(f, fixed); err != nil {
		return nil, h, err
	}
	number := func(b []byte) int {
		v, e := strconv.Atoi(strings.TrimSpace(string(b)))
		if e != nil {
			return -1
		}
		return v
	}
	n := number(fixed[252:])
	if n <= 0 || n > 9999 || number(fixed[184:192]) != 256*(n+1) {
		return nil, h, fmt.Errorf("invalid EDF header length")
	}
	fields := make([]byte, 256*n)
	if _, err = io.ReadFull(f, fields); err != nil {
		return nil, h, err
	}
	if sourceHash != nil {
		// Hash before normalizing annotation fields for EDFlib.
		sourceHash.Write(fixed)
		sourceHash.Write(fields)
	}
	r.offset = int64(256 + len(fields))
	if fixed[0] == 0xff {
		r.width = 3
	}
	plus := string(fixed[192:196])
	normalize := false
	var counts []int
	size := 0
	for i := 0; i < n; i++ {
		label := string(fields[16*i : 16*(i+1)])
		signal := true
		if (plus == "EDF+" && label == "EDF Annotations ") || (plus == "BDF+" && label == "BDF Annotations ") {
			// Annotations have no physical filter. Some writers repeat signal
			// settings here. Only ignore printable padding in this specific field.
			signal = false
			start := 136*n + 80*i
			pre := fields[start : start+80]
			if len(bytes.Trim(pre, " ")) != 0 && bytes.IndexFunc(pre, func(c rune) bool { return c < 32 || c > 126 }) < 0 {
				copy(pre, strings.Repeat(" ", 80))
				normalize = true
			}
		} else {
			r.starts = append(r.starts, size)
		}
		j := 216*n + 8*i
		samples := number(fields[j : j+8])
		if samples <= 0 || samples > ((64<<20)-size)/r.width {
			return nil, h, fmt.Errorf("invalid EDF record size")
		}
		if signal {
			counts = append(counts, samples)
		}
		size += samples * r.width
	}
	libraryPath, representable := edfLibraryPath(path)
	if normalize || !representable {
		// EDFlib needs a path and scans annotations in the data records.
		// Also use this private copy when Windows has no lossless path alias.
		tmp, e := os.CreateTemp("", "eegdb-header-*.edf")
		if e != nil {
			return nil, h, e
		}
		defer os.Remove(tmp.Name())
		defer tmp.Close()
		libraryPath, representable = edfLibraryPath(tmp.Name())
		if !representable {
			return nil, h, fmt.Errorf("EDFlib cannot represent the temporary directory path")
		}
		if _, e = tmp.Write(fixed); e != nil {
			return nil, h, e
		}
		if _, e = tmp.Write(fields); e != nil {
			return nil, h, e
		}
		buf := make([]byte, 128<<10)
		for {
			if e = ctx.Err(); e != nil {
				return nil, h, e
			}
			copied, e := io.CopyBuffer(tmp, io.LimitReader(f, 1<<20), buf)
			if e != nil {
				return nil, h, e
			}
			if copied < 1<<20 {
				break
			}
		}
		if e = tmp.Close(); e != nil {
			return nil, h, e
		}
	}
	h, err = edflib.ReadHeader(libraryPath, true)
	if err != nil {
		return nil, h, err
	}
	if len(r.starts) != h.NumSignals || edflib.IsBDF(h.FileType) != (r.width == 3) {
		return nil, h, fmt.Errorf("EDF signal layout mismatch")
	}
	for i, c := range counts {
		if c != h.Signals[i].SamplesPerRecord {
			return nil, h, fmt.Errorf("EDF sample count mismatch")
		}
	}
	// Amortize ReadAt calls for short records. Bound read-ahead independently
	// of the storage window and keep a single buffer even for large records.
	batchRecords := min(max(1, (128<<10)/size), max(1, int(h.DataRecords)))
	r.batch = make([]byte, batchRecords*size)
	r.data = r.batch[:size:size]
	ok = true
	return r, h, nil
}

func (r *digitalRecords) read(index int) error {
	size := len(r.data)
	if index < r.first || index-r.first >= r.count {
		n, err := r.file.ReadAt(r.batch, r.offset+int64(index)*int64(size))
		// Only complete records are available for decoding or checkpointing.
		r.first, r.count = index, n/size
		if r.count == 0 {
			return err
		}
	}
	start := (index - r.first) * size
	r.data = r.batch[start : start+size : start+size]
	return nil
}

// An unexpected trailer or a changed source requires the database's whole-file
// hash fallback. Never report a hash of only a prefix or of mixed file versions.
func (r *digitalRecords) completeSource(records int) bool {
	if r.info == nil || r.info.Size() != r.offset+int64(records)*int64(len(r.data)) {
		return false
	}
	info, err := os.Stat(r.file.Name())
	return err == nil && os.SameFile(r.info, info) && r.info.Size() == info.Size() && r.info.ModTime().Equal(info.ModTime())
}

func (r *digitalRecords) append16(dst []int16, sig, count int) []int16 {
	data := r.data[r.starts[sig]:]
	start := len(dst)
	dst = slices.Grow(dst, count)[:start+count]
	for i := 0; i < count; i++ {
		dst[start+i] = int16(binary.LittleEndian.Uint16(data[2*i:]))
	}
	return dst
}

func (r *digitalRecords) append24(dst []int32, sig, count int) []int32 {
	data := r.data[r.starts[sig]:]
	start := len(dst)
	dst = slices.Grow(dst, count)[:start+count]
	for i := 0; i < count; i++ {
		j := 3 * i
		dst[start+i] = int32(data[j]) | int32(data[j+1])<<8 | int32(int8(data[j+2]))<<16
	}
	return dst
}
