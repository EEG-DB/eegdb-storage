//go:build cgo

package main

/*
#include <stdint.h>
#include <stddef.h>
typedef struct {
    uint16_t channel;
    uint8_t kind;
    uint64_t start;
    size_t count;
    void *values;
} EEGDBChannelWrite;
*/
import "C"

import (
	"context"
	"errors"
	"math"
	"unsafe"

	"github.com/EEG-DB/eegdb-storage/pkg/storage"
)

// Buffers are borrowed only during this call. The WAL encodes synchronously
// and the typed MemTable copies the values before returning.
//
//export eegdb_storage_write_channels
func eegdb_storage_write_channels(id C.uint64_t, study *C.char, items *C.EEGDBChannelWrite, n C.size_t, errOut **C.char) C.int {
	s, err := lookup(id)
	if err != nil {
		return fail(errOut, err)
	}
	if study == nil || items == nil || n == 0 || n > 65536 {
		return fail(errOut, errors.New("invalid channel window"))
	}
	writes := make([]storage.ChannelWrite, int(n))
	for i, item := range unsafe.Slice(items, int(n)) {
		if item.values == nil || item.count == 0 || uint64(item.count) > math.MaxInt/8 {
			return fail(errOut, errors.New("invalid channel buffer"))
		}
		count := int(item.count)
		b := storage.SampleBatch{DataType: uint8(item.kind)}
		switch b.DataType {
		case storage.DataTypeADC_RAW_INT16:
			b.Int16 = unsafe.Slice((*int16)(item.values), count)
		case storage.DataTypeADC_RAW_INT24:
			b.Int24 = unsafe.Slice((*int32)(item.values), count)
		case storage.DataTypeFLOAT32:
			b.Float32 = unsafe.Slice((*float32)(item.values), count)
		case storage.DataTypeFLOAT64:
			b.Float64 = unsafe.Slice((*float64)(item.values), count)
		case storage.DataTypeINT64:
			b.Int64 = unsafe.Slice((*int64)(item.values), count)
		default:
			return fail(errOut, errors.New("unsupported channel type"))
		}
		writes[i] = storage.ChannelWrite{ChannelID: uint16(item.channel), StartIndex: uint64(item.start), Samples: b}
	}
	if err := s.WriteChannels(context.Background(), C.GoString(study), writes); err != nil {
		return fail(errOut, err)
	}
	return 0
}
