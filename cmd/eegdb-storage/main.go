//go:build cgo

package main

/*
#include <stdint.h>
#include <stdlib.h>
*/
import "C"

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"unsafe"

	storage "github.com/eegdb/eegdb-storage"
	"github.com/eegdb/eegdb-storage/pkg/domain"
)

var handles = struct {
	sync.Mutex
	next   uint64
	stores map[uint64]*storage.Store
}{stores: make(map[uint64]*storage.Store)}

func fail(out **C.char, err error) C.int {
	if out != nil {
		*out = C.CString(err.Error())
	}
	return -1
}

func jsonResult(out **C.char, errOut **C.char, value any) C.int {
	if out == nil {
		return fail(errOut, errors.New("JSON output pointer is required"))
	}
	data, err := json.Marshal(value)
	if err != nil {
		return fail(errOut, err)
	}
	*out = C.CString(string(data))
	return 0
}

func lookup(id C.uint64_t) (*storage.Store, error) {
	handles.Lock()
	defer handles.Unlock()
	s := handles.stores[uint64(id)]
	if s == nil {
		return nil, errors.New("invalid storage handle")
	}
	return s, nil
}

//export eegdb_storage_open
func eegdb_storage_open(path *C.char, out *C.uint64_t, errOut **C.char) C.int {
	if path == nil || out == nil {
		return fail(errOut, errors.New("path and handle output are required"))
	}
	s, err := storage.Open(C.GoString(path))
	if err != nil {
		return fail(errOut, err)
	}
	handles.Lock()
	handles.next++
	id := handles.next
	handles.stores[id] = s
	handles.Unlock()
	*out = C.uint64_t(id)
	return 0
}

//export eegdb_storage_close
func eegdb_storage_close(id C.uint64_t, errOut **C.char) C.int {
	handles.Lock()
	s := handles.stores[uint64(id)]
	delete(handles.stores, uint64(id))
	handles.Unlock()
	if s == nil {
		return fail(errOut, errors.New("invalid storage handle"))
	}
	if err := s.Close(); err != nil {
		return fail(errOut, err)
	}
	return 0
}

//export eegdb_storage_create_study_json
func eegdb_storage_create_study_json(id C.uint64_t, payload *C.char, errOut **C.char) C.int {
	s, err := lookup(id)
	if err != nil {
		return fail(errOut, err)
	}
	if payload == nil {
		return fail(errOut, errors.New("study JSON is required"))
	}
	var study storage.Study
	if err := json.Unmarshal([]byte(C.GoString(payload)), &study); err != nil {
		return fail(errOut, err)
	}
	if err := s.CreateStudy(context.Background(), &study); err != nil {
		return fail(errOut, err)
	}
	return 0
}

//export eegdb_storage_get_study_json
func eegdb_storage_get_study_json(id C.uint64_t, studyID *C.char, out **C.char, errOut **C.char) C.int {
	if out != nil {
		*out = nil
	}
	s, err := lookup(id)
	if err != nil {
		return fail(errOut, err)
	}
	if studyID == nil {
		return fail(errOut, errors.New("study ID is required"))
	}
	study, err := s.GetStudy(context.Background(), C.GoString(studyID))
	if err != nil {
		return fail(errOut, err)
	}
	return jsonResult(out, errOut, study)
}

//export eegdb_storage_list_studies_json
func eegdb_storage_list_studies_json(id C.uint64_t, out **C.char, errOut **C.char) C.int {
	if out != nil {
		*out = nil
	}
	s, err := lookup(id)
	if err != nil {
		return fail(errOut, err)
	}
	studies, err := s.ListStudies(context.Background())
	if err != nil {
		return fail(errOut, err)
	}
	if studies == nil {
		studies = []string{}
	}
	return jsonResult(out, errOut, studies)
}

//export eegdb_storage_append_events_json
func eegdb_storage_append_events_json(id C.uint64_t, studyID *C.char, payload *C.char, errOut **C.char) C.int {
	s, err := lookup(id)
	if err != nil {
		return fail(errOut, err)
	}
	if studyID == nil || payload == nil {
		return fail(errOut, errors.New("study ID and events JSON are required"))
	}
	var events []storage.Event
	if err := json.Unmarshal([]byte(C.GoString(payload)), &events); err != nil {
		return fail(errOut, err)
	}
	if err := s.AppendEvents(context.Background(), C.GoString(studyID), events); err != nil {
		return fail(errOut, err)
	}
	return 0
}

//export eegdb_storage_query_events_json
func eegdb_storage_query_events_json(id C.uint64_t, studyID *C.char, filterJSON *C.char, out **C.char, errOut **C.char) C.int {
	if out != nil {
		*out = nil
	}
	s, err := lookup(id)
	if err != nil {
		return fail(errOut, err)
	}
	if studyID == nil {
		return fail(errOut, errors.New("study ID is required"))
	}
	var filter storage.QueryEventsFilter
	if filterJSON != nil {
		if err := json.Unmarshal([]byte(C.GoString(filterJSON)), &filter); err != nil {
			return fail(errOut, err)
		}
	}
	events, err := s.QueryEvents(context.Background(), C.GoString(studyID), filter)
	if err != nil {
		return fail(errOut, err)
	}
	if events == nil {
		events = []storage.Event{}
	}
	return jsonResult(out, errOut, events)
}

//export eegdb_storage_write_int16
func eegdb_storage_write_int16(id C.uint64_t, studyID *C.char, channelID C.uint16_t, start C.uint64_t, values *C.int16_t, count C.size_t, errOut **C.char) C.int {
	s, err := lookup(id)
	if err != nil {
		return fail(errOut, err)
	}
	if studyID == nil || (values == nil && count != 0) || uint64(count) > uint64(^uint(0)>>1) {
		return fail(errOut, errors.New("invalid study ID, buffer, or count"))
	}
	var samples []int16
	if count != 0 {
		samples = append([]int16(nil), unsafe.Slice((*int16)(unsafe.Pointer(values)), int(count))...)
	}
	_, err = s.WriteContinuousBatch(context.Background(), C.GoString(studyID), uint16(channelID), uint64(start), storage.SampleBatch{DataType: domain.DataTypeADC_RAW_INT16, Int16: samples})
	if err != nil {
		return fail(errOut, err)
	}
	return 0
}

//export eegdb_storage_write_float32
func eegdb_storage_write_float32(id C.uint64_t, studyID *C.char, channelID C.uint16_t, start C.uint64_t, values *C.float, count C.size_t, errOut **C.char) C.int {
	s, err := lookup(id)
	if err != nil {
		return fail(errOut, err)
	}
	if studyID == nil || values == nil || count == 0 || uint64(count) > uint64(^uint(0)>>1) {
		return fail(errOut, errors.New("invalid study ID, buffer, or count"))
	}
	samples := append([]float32(nil), unsafe.Slice((*float32)(unsafe.Pointer(values)), int(count))...)
	_, err = s.WriteContinuousBatch(context.Background(), C.GoString(studyID), uint16(channelID), uint64(start), storage.SampleBatch{DataType: domain.DataTypeFLOAT32, Float32: samples})
	if err != nil {
		return fail(errOut, err)
	}
	return 0
}

//export eegdb_storage_read_int16
func eegdb_storage_read_int16(id C.uint64_t, studyID *C.char, channelID C.uint16_t, start C.uint64_t, end C.uint64_t, out **C.int16_t, count *C.size_t, errOut **C.char) C.int {
	s, err := lookup(id)
	if err != nil {
		return fail(errOut, err)
	}
	if studyID == nil || out == nil || count == nil {
		return fail(errOut, errors.New("study ID and output pointers are required"))
	}
	*out = nil
	*count = 0
	samples, err := s.ReadInt16ByIndex(context.Background(), C.GoString(studyID), uint16(channelID), uint64(start), uint64(end))
	if err != nil {
		return fail(errOut, err)
	}
	if len(samples) == 0 {
		return 0
	}
	size := C.size_t(len(samples)) * C.size_t(unsafe.Sizeof(C.int16_t(0)))
	ptr := C.malloc(size)
	if ptr == nil {
		return fail(errOut, fmt.Errorf("allocate %d bytes", size))
	}
	copy(unsafe.Slice((*int16)(ptr), len(samples)), samples)
	*out = (*C.int16_t)(ptr)
	*count = C.size_t(len(samples))
	return 0
}

//export eegdb_storage_read_float32
func eegdb_storage_read_float32(id C.uint64_t, studyID *C.char, channelID C.uint16_t, start C.uint64_t, end C.uint64_t, out **C.float, count *C.size_t, errOut **C.char) C.int {
	if out != nil {
		*out = nil
	}
	if count != nil {
		*count = 0
	}
	s, err := lookup(id)
	if err != nil {
		return fail(errOut, err)
	}
	if studyID == nil || out == nil || count == nil {
		return fail(errOut, errors.New("study ID and output pointers are required"))
	}
	samples, err := s.ReadFloat32ByIndex(context.Background(), C.GoString(studyID), uint16(channelID), uint64(start), uint64(end))
	if err != nil {
		return fail(errOut, err)
	}
	if len(samples) == 0 {
		return 0
	}
	size := C.size_t(len(samples)) * C.size_t(unsafe.Sizeof(C.float(0)))
	ptr := C.malloc(size)
	if ptr == nil {
		return fail(errOut, fmt.Errorf("allocate %d bytes", size))
	}
	copy(unsafe.Slice((*float32)(ptr), len(samples)), samples)
	*out = (*C.float)(ptr)
	*count = C.size_t(len(samples))
	return 0
}

//export eegdb_storage_flush
func eegdb_storage_flush(id C.uint64_t, studyID *C.char, errOut **C.char) C.int {
	s, err := lookup(id)
	if err != nil {
		return fail(errOut, err)
	}
	if studyID == nil {
		return fail(errOut, errors.New("study ID is required"))
	}
	if err := s.Flush(context.Background(), C.GoString(studyID)); err != nil {
		return fail(errOut, err)
	}
	return 0
}

//export eegdb_storage_free
func eegdb_storage_free(ptr unsafe.Pointer) { C.free(ptr) }

func main() {}
