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

	storage "github.com/EEG-DB/eegdb-storage"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/ingest"
)

var handles = struct {
	sync.Mutex
	next   uint64
	stores map[uint64]*storage.Store
}{stores: make(map[uint64]*storage.Store)}

var edbHandles = struct {
	sync.Mutex
	next    uint64
	readers map[uint64]*storage.EDBReader
}{readers: make(map[uint64]*storage.EDBReader)}

type exportJob struct {
	mu              sync.Mutex
	owner           uint64
	cancel          context.CancelFunc
	done            chan struct{}
	result          *storage.ExportResult
	err             error
	progress        ingest.ExportProgress
	cancelRequested bool
}

var exports = struct {
	sync.Mutex
	next uint64
	jobs map[uint64]*exportJob
}{jobs: make(map[uint64]*exportJob)}

type integrityJob struct {
	owner  uint64
	cancel context.CancelFunc
	done   chan struct{}
	result *storage.IntegrityCheckResult
	err    error
}

var integrityChecks = struct {
	sync.Mutex
	next uint64
	jobs map[uint64]*integrityJob
}{jobs: make(map[uint64]*integrityJob)}

type qualityScanJob struct {
	owner  uint64
	cancel context.CancelFunc
	done   chan struct{}
	result *storage.QualityScanReport
	err    error
}

type signalSnapshotJob struct {
	owner  uint64
	cancel context.CancelFunc
	done   chan struct{}
	result *storage.StudySignalSnapshot
	err    error
}

var signalSnapshots = struct {
	sync.Mutex
	next uint64
	jobs map[uint64]*signalSnapshotJob
}{jobs: make(map[uint64]*signalSnapshotJob)}

var qualityScans = struct {
	sync.Mutex
	next uint64
	jobs map[uint64]*qualityScanJob
}{jobs: make(map[uint64]*qualityScanJob)}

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

func lookupEDB(id C.uint64_t) (*storage.EDBReader, error) {
	edbHandles.Lock()
	defer edbHandles.Unlock()
	r := edbHandles.readers[uint64(id)]
	if r == nil {
		return nil, errors.New("invalid edb reader handle")
	}
	return r, nil
}

//export eegdb_edb_open
func eegdb_edb_open(path *C.char, out *C.uint64_t, errOut **C.char) C.int {
	if path == nil || out == nil {
		return fail(errOut, errors.New("path and handle output are required"))
	}
	r, err := storage.OpenEDB(C.GoString(path))
	if err != nil {
		return fail(errOut, err)
	}
	edbHandles.Lock()
	edbHandles.next++
	id := edbHandles.next
	edbHandles.readers[id] = r
	edbHandles.Unlock()
	*out = C.uint64_t(id)
	return 0
}

//export eegdb_edb_close
func eegdb_edb_close(id C.uint64_t, errOut **C.char) C.int {
	edbHandles.Lock()
	r := edbHandles.readers[uint64(id)]
	delete(edbHandles.readers, uint64(id))
	edbHandles.Unlock()
	if r == nil {
		return fail(errOut, errors.New("invalid edb reader handle"))
	}
	if err := r.Close(); err != nil {
		return fail(errOut, err)
	}
	return 0
}

//export eegdb_edb_channels_json
func eegdb_edb_channels_json(id C.uint64_t, out **C.char, errOut **C.char) C.int {
	r, err := lookupEDB(id)
	if err != nil {
		return fail(errOut, err)
	}
	return jsonResult(out, errOut, r.Channels())
}

//export eegdb_edb_read_int16
func eegdb_edb_read_int16(id C.uint64_t, channel C.uint16_t, start C.uint64_t, end C.uint64_t, out **C.int16_t, count *C.size_t, errOut **C.char) C.int {
	if out != nil {
		*out = nil
	}
	if count != nil {
		*count = 0
	}
	if out == nil || count == nil {
		return fail(errOut, errors.New("output pointers are required"))
	}
	r, err := lookupEDB(id)
	if err != nil {
		return fail(errOut, err)
	}
	values, err := r.ReadInt16(uint16(channel), uint64(start), uint64(end))
	if err != nil {
		return fail(errOut, err)
	}
	ptr := mallocSamples(values)
	if len(values) > 0 && ptr == nil {
		return fail(errOut, errors.New("allocate read buffer"))
	}
	*out = (*C.int16_t)(ptr)
	*count = C.size_t(len(values))
	return 0
}

func readEDBSamples[T any](id C.uint64_t, channel C.uint16_t, start C.uint64_t, end C.uint64_t, out *unsafe.Pointer, count *C.size_t, errOut **C.char, read func(*storage.EDBReader, uint16, uint64, uint64) ([]T, error)) C.int {
	if out != nil {
		*out = nil
	}
	if count != nil {
		*count = 0
	}
	if out == nil || count == nil {
		return fail(errOut, errors.New("output pointers are required"))
	}
	r, err := lookupEDB(id)
	if err != nil {
		return fail(errOut, err)
	}
	values, err := read(r, uint16(channel), uint64(start), uint64(end))
	if err != nil {
		return fail(errOut, err)
	}
	ptr := mallocSamples(values)
	if len(values) > 0 && ptr == nil {
		return fail(errOut, errors.New("allocate read buffer"))
	}
	*out = ptr
	*count = C.size_t(len(values))
	return 0
}

//export eegdb_edb_read_int24
func eegdb_edb_read_int24(id C.uint64_t, channel C.uint16_t, start C.uint64_t, end C.uint64_t, out **C.int32_t, count *C.size_t, errOut **C.char) C.int {
	return readEDBSamples(id, channel, start, end, (*unsafe.Pointer)(unsafe.Pointer(out)), count, errOut, (*storage.EDBReader).ReadInt24)
}

//export eegdb_edb_read_float32
func eegdb_edb_read_float32(id C.uint64_t, channel C.uint16_t, start C.uint64_t, end C.uint64_t, out **C.float, count *C.size_t, errOut **C.char) C.int {
	return readEDBSamples(id, channel, start, end, (*unsafe.Pointer)(unsafe.Pointer(out)), count, errOut, (*storage.EDBReader).ReadFloat32)
}

//export eegdb_edb_read_float64
func eegdb_edb_read_float64(id C.uint64_t, channel C.uint16_t, start C.uint64_t, end C.uint64_t, out **C.double, count *C.size_t, errOut **C.char) C.int {
	return readEDBSamples(id, channel, start, end, (*unsafe.Pointer)(unsafe.Pointer(out)), count, errOut, (*storage.EDBReader).ReadFloat64)
}

//export eegdb_edb_read_int64
func eegdb_edb_read_int64(id C.uint64_t, channel C.uint16_t, start C.uint64_t, end C.uint64_t, out **C.int64_t, count *C.size_t, errOut **C.char) C.int {
	return readEDBSamples(id, channel, start, end, (*unsafe.Pointer)(unsafe.Pointer(out)), count, errOut, (*storage.EDBReader).ReadInt64)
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
	cancelExportsForStore(uint64(id))
	cancelIntegrityChecksForStore(uint64(id))
	cancelQualityScansForStore(uint64(id))
	cancelSignalSnapshotsForStore(uint64(id))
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

//export eegdb_storage_import_edf
func eegdb_storage_import_edf(id C.uint64_t, path *C.char, attrsJSON *C.char, out **C.char, errOut **C.char) C.int {
	if out != nil {
		*out = nil
	}
	if path == nil || attrsJSON == nil || out == nil {
		return fail(errOut, errors.New("path, attributes, and result output are required"))
	}
	var attrs domain.StudyAttrs
	if err := json.Unmarshal([]byte(C.GoString(attrsJSON)), &attrs); err != nil {
		return fail(errOut, fmt.Errorf("parse study attributes: %w", err))
	}
	s, err := lookup(id)
	if err != nil {
		return fail(errOut, err)
	}
	study, err := s.ImportEDF(context.Background(), C.GoString(path), attrs)
	if err != nil {
		var resumable interface {
			ResumeJobID() string
			PartialStudy() *domain.Study
		}
		if errors.As(err, &resumable) {
			if status := jsonResult(out, errOut, map[string]any{
				"study": resumable.PartialStudy(), "resume_job_id": resumable.ResumeJobID(), "complete": false,
			}); status != 0 {
				return status
			}
			return 1
		}
		return fail(errOut, err)
	}
	return jsonResult(out, errOut, map[string]any{"study": study, "resume_job_id": "", "complete": true})
}

//export eegdb_storage_resume_edf_import
func eegdb_storage_resume_edf_import(id C.uint64_t, jobID *C.char, out **C.char, errOut **C.char) C.int {
	if out != nil {
		*out = nil
	}
	if jobID == nil || out == nil {
		return fail(errOut, errors.New("resume job ID and result output are required"))
	}
	s, err := lookup(id)
	if err != nil {
		return fail(errOut, err)
	}
	study, err := s.ResumeEDFImport(context.Background(), C.GoString(jobID))
	if err != nil {
		return fail(errOut, err)
	}
	return jsonResult(out, errOut, map[string]any{"study": study, "resume_job_id": "", "complete": true})
}

//export eegdb_storage_list_edf_import_jobs
func eegdb_storage_list_edf_import_jobs(id C.uint64_t, out **C.char, errOut **C.char) C.int {
	if out != nil {
		*out = nil
	}
	if out == nil {
		return fail(errOut, errors.New("result output is required"))
	}
	s, err := lookup(id)
	if err != nil {
		return fail(errOut, err)
	}
	jobs, err := s.ListEDFImportJobs(context.Background())
	if err != nil {
		return fail(errOut, err)
	}
	return jsonResult(out, errOut, jobs)
}

//export eegdb_storage_cancel_edf_import
func eegdb_storage_cancel_edf_import(id C.uint64_t, jobID *C.char, errOut **C.char) C.int {
	if jobID == nil {
		return fail(errOut, errors.New("resume job ID is required"))
	}
	s, err := lookup(id)
	if err != nil {
		return fail(errOut, err)
	}
	if err := s.CancelEDFImport(context.Background(), C.GoString(jobID)); err != nil {
		return fail(errOut, err)
	}
	return 0
}

//export eegdb_storage_export_edf
func eegdb_storage_export_edf(id C.uint64_t, studyID *C.char, outputPath *C.char, out **C.char, errOut **C.char) C.int {
	if out != nil {
		*out = nil
	}
	if studyID == nil || outputPath == nil || out == nil {
		return fail(errOut, errors.New("study ID, output path, and result output are required"))
	}
	s, err := lookup(id)
	if err != nil {
		return fail(errOut, err)
	}
	result, err := s.ExportEDF(context.Background(), C.GoString(studyID), C.GoString(outputPath))
	if err != nil {
		return fail(errOut, err)
	}
	return jsonResult(out, errOut, result)
}

//export eegdb_storage_export_edf_start
func eegdb_storage_export_edf_start(id C.uint64_t, studyID *C.char, outputPath *C.char, outJobID *C.uint64_t, errOut **C.char) C.int {
	if outJobID != nil {
		*outJobID = 0
	}
	if studyID == nil || outputPath == nil || outJobID == nil {
		return fail(errOut, errors.New("study ID, output path, and export job output are required"))
	}
	studyIDValue := C.GoString(studyID)
	outputPathValue := C.GoString(outputPath)
	handles.Lock()
	s := handles.stores[uint64(id)]
	if s == nil {
		handles.Unlock()
		return fail(errOut, errors.New("invalid storage handle"))
	}
	ctx, cancel := context.WithCancel(context.Background())
	job := &exportJob{owner: uint64(id), cancel: cancel, done: make(chan struct{})}
	exports.Lock()
	exports.next++
	jobID := exports.next
	exports.jobs[jobID] = job
	exports.Unlock()
	handles.Unlock()
	*outJobID = C.uint64_t(jobID)
	ctx = ingest.WithExportProgress(ctx, func(progress ingest.ExportProgress) {
		job.mu.Lock()
		job.progress = progress
		job.mu.Unlock()
	})
	go func() {
		job.result, job.err = s.ExportEDF(ctx, studyIDValue, outputPathValue)
		close(job.done)
	}()
	return 0
}

//export eegdb_storage_export_edf_status
func eegdb_storage_export_edf_status(id C.uint64_t, exportID C.uint64_t, out **C.char, errOut **C.char) C.int {
	if out != nil {
		*out = nil
	}
	if out == nil {
		return fail(errOut, errors.New("status output is required"))
	}
	exports.Lock()
	job := exports.jobs[uint64(exportID)]
	if job == nil || job.owner != uint64(id) {
		exports.Unlock()
		return fail(errOut, errors.New("invalid export job"))
	}
	exports.Unlock()
	job.mu.Lock()
	status := struct {
		JobID           uint64 `json:"job_id"`
		Stage           string `json:"stage"`
		Completed       uint64 `json:"completed"`
		Total           uint64 `json:"total"`
		Done            bool   `json:"done"`
		CancelRequested bool   `json:"cancel_requested"`
		Error           string `json:"error,omitempty"`
	}{JobID: uint64(exportID), Stage: job.progress.Stage, Completed: job.progress.Completed,
		Total: job.progress.Total, CancelRequested: job.cancelRequested}
	job.mu.Unlock()
	select {
	case <-job.done:
		status.Done = true
		if job.err != nil {
			status.Error = job.err.Error()
			if errors.Is(job.err, context.Canceled) {
				status.Stage = "cancelled"
			} else {
				status.Stage = "failed"
			}
		} else {
			status.Stage = "completed"
		}
	default:
	}
	return jsonResult(out, errOut, status)
}

//export eegdb_storage_export_edf_poll
func eegdb_storage_export_edf_poll(id C.uint64_t, exportID C.uint64_t, out **C.char, done *C.int, errOut **C.char) C.int {
	if out != nil {
		*out = nil
	}
	if done != nil {
		*done = 0
	}
	if out == nil || done == nil {
		return fail(errOut, errors.New("result and completion outputs are required"))
	}
	exports.Lock()
	job := exports.jobs[uint64(exportID)]
	if job == nil || job.owner != uint64(id) {
		exports.Unlock()
		return fail(errOut, errors.New("invalid export job"))
	}
	exports.Unlock()
	select {
	case <-job.done:
		*done = 1
		exports.Lock()
		if exports.jobs[uint64(exportID)] == job {
			delete(exports.jobs, uint64(exportID))
		}
		exports.Unlock()
		if job.err != nil {
			return fail(errOut, job.err)
		}
		return jsonResult(out, errOut, job.result)
	default:
		return 0
	}
}

//export eegdb_storage_cancel_edf_export
func eegdb_storage_cancel_edf_export(id C.uint64_t, exportID C.uint64_t, errOut **C.char) C.int {
	exports.Lock()
	job := exports.jobs[uint64(exportID)]
	if job == nil || job.owner != uint64(id) {
		exports.Unlock()
		return fail(errOut, errors.New("invalid export job"))
	}
	cancel := job.cancel
	job.mu.Lock()
	job.cancelRequested = true
	job.mu.Unlock()
	exports.Unlock()
	cancel()
	return 0
}

func cancelExportsForStore(owner uint64) {
	exports.Lock()
	var jobs []*exportJob
	for _, job := range exports.jobs {
		if job.owner == owner {
			jobs = append(jobs, job)
		}
	}
	exports.Unlock()
	for _, job := range jobs {
		job.cancel()
	}
	for _, job := range jobs {
		<-job.done
	}
	exports.Lock()
	for id, job := range exports.jobs {
		if job.owner == owner {
			delete(exports.jobs, id)
		}
	}
	exports.Unlock()
}

func cancelIntegrityChecksForStore(owner uint64) {
	integrityChecks.Lock()
	var jobs []*integrityJob
	for _, job := range integrityChecks.jobs {
		if job.owner == owner {
			jobs = append(jobs, job)
		}
	}
	integrityChecks.Unlock()
	for _, job := range jobs {
		job.cancel()
	}
	for _, job := range jobs {
		<-job.done
	}
	integrityChecks.Lock()
	for id, job := range integrityChecks.jobs {
		if job.owner == owner {
			delete(integrityChecks.jobs, id)
		}
	}
	integrityChecks.Unlock()
}

func cancelQualityScansForStore(owner uint64) {
	qualityScans.Lock()
	var jobs []*qualityScanJob
	for _, job := range qualityScans.jobs {
		if job.owner == owner {
			jobs = append(jobs, job)
		}
	}
	qualityScans.Unlock()
	for _, job := range jobs {
		job.cancel()
	}
	for _, job := range jobs {
		<-job.done
	}
	qualityScans.Lock()
	for id, job := range qualityScans.jobs {
		if job.owner == owner {
			delete(qualityScans.jobs, id)
		}
	}
	qualityScans.Unlock()
}

func cancelSignalSnapshotsForStore(owner uint64) {
	signalSnapshots.Lock()
	var jobs []*signalSnapshotJob
	for _, job := range signalSnapshots.jobs {
		if job.owner == owner {
			jobs = append(jobs, job)
		}
	}
	signalSnapshots.Unlock()
	for _, job := range jobs {
		job.cancel()
	}
	for _, job := range jobs {
		<-job.done
	}
	signalSnapshots.Lock()
	for id, job := range signalSnapshots.jobs {
		if job.owner == owner {
			delete(signalSnapshots.jobs, id)
		}
	}
	signalSnapshots.Unlock()
}

//export eegdb_storage_update_study_json
func eegdb_storage_update_study_json(id C.uint64_t, payload *C.char, errOut **C.char) C.int {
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
	if err := s.UpdateStudy(context.Background(), &study); err != nil {
		return fail(errOut, err)
	}
	return 0
}

//export eegdb_storage_delete_study
func eegdb_storage_delete_study(id C.uint64_t, studyID *C.char, errOut **C.char) C.int {
	s, err := lookup(id)
	if err != nil {
		return fail(errOut, err)
	}
	if studyID == nil {
		return fail(errOut, errors.New("study ID is required"))
	}
	if err := s.DeleteStudy(context.Background(), C.GoString(studyID)); err != nil {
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

//export eegdb_storage_signal_coverage_json
func eegdb_storage_signal_coverage_json(id C.uint64_t, studyID *C.char, out **C.char, errOut **C.char) C.int {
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
	coverage, err := s.SignalCoverage(context.Background(), C.GoString(studyID))
	if err != nil {
		return fail(errOut, err)
	}
	return jsonResult(out, errOut, coverage)
}

//export eegdb_storage_transfer_token_json
func eegdb_storage_transfer_token_json(id C.uint64_t, studyID *C.char, out **C.char, errOut **C.char) C.int {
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
	token, err := s.TransferToken(context.Background(), C.GoString(studyID))
	if err != nil {
		return fail(errOut, err)
	}
	return jsonResult(out, errOut, token)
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

//export eegdb_storage_query_study_signal_snapshot_json
func eegdb_storage_query_study_signal_snapshot_json(id C.uint64_t, studyID *C.char, startIndex C.uint64_t, endIndex C.uint64_t, out **C.char, errOut **C.char) C.int {
	if out != nil {
		*out = nil
	}
	if studyID == nil || out == nil {
		return fail(errOut, errors.New("study ID and snapshot output are required"))
	}
	s, err := lookup(id)
	if err != nil {
		return fail(errOut, err)
	}
	snapshot, err := s.QueryStudySignalSnapshot(context.Background(), C.GoString(studyID), uint64(startIndex), uint64(endIndex))
	if err != nil {
		return fail(errOut, err)
	}
	return jsonResult(out, errOut, snapshot)
}

//export eegdb_storage_query_study_signal_snapshot_start
func eegdb_storage_query_study_signal_snapshot_start(id C.uint64_t, studyID *C.char, startIndex C.uint64_t, endIndex C.uint64_t, outJobID *C.uint64_t, errOut **C.char) C.int {
	if outJobID != nil {
		*outJobID = 0
	}
	if studyID == nil || outJobID == nil {
		return fail(errOut, errors.New("study ID and snapshot job output are required"))
	}
	if endIndex < startIndex {
		return fail(errOut, errors.New("end index must be greater than or equal to start index"))
	}
	studyIDValue := C.GoString(studyID)
	handles.Lock()
	s := handles.stores[uint64(id)]
	if s == nil {
		handles.Unlock()
		return fail(errOut, errors.New("invalid storage handle"))
	}
	ctx, cancel := context.WithCancel(context.Background())
	job := &signalSnapshotJob{owner: uint64(id), cancel: cancel, done: make(chan struct{})}
	signalSnapshots.Lock()
	signalSnapshots.next++
	jobID := signalSnapshots.next
	signalSnapshots.jobs[jobID] = job
	signalSnapshots.Unlock()
	handles.Unlock()
	*outJobID = C.uint64_t(jobID)
	go func() {
		job.result, job.err = s.QueryStudySignalSnapshot(ctx, studyIDValue, uint64(startIndex), uint64(endIndex))
		close(job.done)
	}()
	return 0
}

//export eegdb_storage_query_study_signal_snapshot_poll
func eegdb_storage_query_study_signal_snapshot_poll(id C.uint64_t, jobID C.uint64_t, out **C.char, done *C.int, errOut **C.char) C.int {
	if out != nil {
		*out = nil
	}
	if done != nil {
		*done = 0
	}
	if out == nil || done == nil {
		return fail(errOut, errors.New("result and completion outputs are required"))
	}
	signalSnapshots.Lock()
	job := signalSnapshots.jobs[uint64(jobID)]
	if job == nil || job.owner != uint64(id) {
		signalSnapshots.Unlock()
		return fail(errOut, errors.New("invalid signal snapshot job"))
	}
	signalSnapshots.Unlock()
	select {
	case <-job.done:
		*done = 1
		signalSnapshots.Lock()
		if signalSnapshots.jobs[uint64(jobID)] == job {
			delete(signalSnapshots.jobs, uint64(jobID))
		}
		signalSnapshots.Unlock()
		if job.err != nil {
			return fail(errOut, job.err)
		}
		return jsonResult(out, errOut, job.result)
	default:
		return 0
	}
}

//export eegdb_storage_query_study_signal_snapshot_cancel
func eegdb_storage_query_study_signal_snapshot_cancel(id C.uint64_t, jobID C.uint64_t, errOut **C.char) C.int {
	signalSnapshots.Lock()
	job := signalSnapshots.jobs[uint64(jobID)]
	if job == nil || job.owner != uint64(id) {
		signalSnapshots.Unlock()
		return fail(errOut, errors.New("invalid signal snapshot job"))
	}
	cancel := job.cancel
	signalSnapshots.Unlock()
	cancel()
	return 0
}

//export eegdb_storage_scan_quality_json
func eegdb_storage_scan_quality_json(id C.uint64_t, studyID *C.char, optionsJSON *C.char, out **C.char, errOut **C.char) C.int {
	if out != nil {
		*out = nil
	}
	if studyID == nil || out == nil {
		return fail(errOut, errors.New("study ID and quality scan output are required"))
	}
	s, err := lookup(id)
	if err != nil {
		return fail(errOut, err)
	}
	var options storage.QualityDetectorOptions
	if optionsJSON != nil {
		if err := json.Unmarshal([]byte(C.GoString(optionsJSON)), &options); err != nil {
			return fail(errOut, err)
		}
	}
	report, err := s.ScanQuality(context.Background(), C.GoString(studyID), options)
	if err != nil {
		return fail(errOut, err)
	}
	return jsonResult(out, errOut, report)
}

//export eegdb_storage_scan_quality_start
func eegdb_storage_scan_quality_start(id C.uint64_t, studyID *C.char, optionsJSON *C.char, outJobID *C.uint64_t, errOut **C.char) C.int {
	if outJobID != nil {
		*outJobID = 0
	}
	if studyID == nil || outJobID == nil {
		return fail(errOut, errors.New("study ID and quality scan job output are required"))
	}
	studyIDValue := C.GoString(studyID)
	var options storage.QualityDetectorOptions
	if optionsJSON != nil {
		if err := json.Unmarshal([]byte(C.GoString(optionsJSON)), &options); err != nil {
			return fail(errOut, err)
		}
	}
	handles.Lock()
	s := handles.stores[uint64(id)]
	if s == nil {
		handles.Unlock()
		return fail(errOut, errors.New("invalid storage handle"))
	}
	ctx, cancel := context.WithCancel(context.Background())
	job := &qualityScanJob{owner: uint64(id), cancel: cancel, done: make(chan struct{})}
	qualityScans.Lock()
	qualityScans.next++
	jobID := qualityScans.next
	qualityScans.jobs[jobID] = job
	qualityScans.Unlock()
	handles.Unlock()
	*outJobID = C.uint64_t(jobID)
	go func() {
		job.result, job.err = s.ScanQuality(ctx, studyIDValue, options)
		close(job.done)
	}()
	return 0
}

//export eegdb_storage_scan_quality_poll
func eegdb_storage_scan_quality_poll(id C.uint64_t, jobID C.uint64_t, out **C.char, done *C.int, errOut **C.char) C.int {
	if out != nil {
		*out = nil
	}
	if done != nil {
		*done = 0
	}
	if out == nil || done == nil {
		return fail(errOut, errors.New("result and completion outputs are required"))
	}
	qualityScans.Lock()
	job := qualityScans.jobs[uint64(jobID)]
	if job == nil || job.owner != uint64(id) {
		qualityScans.Unlock()
		return fail(errOut, errors.New("invalid quality scan job"))
	}
	qualityScans.Unlock()
	select {
	case <-job.done:
		*done = 1
		qualityScans.Lock()
		if qualityScans.jobs[uint64(jobID)] == job {
			delete(qualityScans.jobs, uint64(jobID))
		}
		qualityScans.Unlock()
		if job.err != nil {
			return fail(errOut, job.err)
		}
		return jsonResult(out, errOut, job.result)
	default:
		return 0
	}
}

//export eegdb_storage_cancel_quality_scan
func eegdb_storage_cancel_quality_scan(id C.uint64_t, jobID C.uint64_t, errOut **C.char) C.int {
	qualityScans.Lock()
	job := qualityScans.jobs[uint64(jobID)]
	if job == nil || job.owner != uint64(id) {
		qualityScans.Unlock()
		return fail(errOut, errors.New("invalid quality scan job"))
	}
	cancel := job.cancel
	qualityScans.Unlock()
	cancel()
	return 0
}

//export eegdb_storage_query_quality_annotations_json
func eegdb_storage_query_quality_annotations_json(id C.uint64_t, filterJSON *C.char, out **C.char, errOut **C.char) C.int {
	if out != nil {
		*out = nil
	}
	if filterJSON == nil || out == nil {
		return fail(errOut, errors.New("quality filter and result output are required"))
	}
	s, err := lookup(id)
	if err != nil {
		return fail(errOut, err)
	}
	var filter storage.QualityFilter
	if err := json.Unmarshal([]byte(C.GoString(filterJSON)), &filter); err != nil {
		return fail(errOut, err)
	}
	annotations, err := s.QueryQualityAnnotations(context.Background(), filter)
	if err != nil {
		return fail(errOut, err)
	}
	if annotations == nil {
		annotations = []storage.QualityAnnotation{}
	}
	return jsonResult(out, errOut, annotations)
}

//export eegdb_storage_query_quality_overview_json
func eegdb_storage_query_quality_overview_json(id C.uint64_t, filterJSON *C.char, out **C.char, errOut **C.char) C.int {
	if out != nil {
		*out = nil
	}
	if filterJSON == nil || out == nil {
		return fail(errOut, errors.New("quality filter and result output are required"))
	}
	s, err := lookup(id)
	if err != nil {
		return fail(errOut, err)
	}
	var filter storage.QualityFilter
	if err := json.Unmarshal([]byte(C.GoString(filterJSON)), &filter); err != nil {
		return fail(errOut, err)
	}
	result, err := s.QueryQualityOverview(context.Background(), filter)
	if err != nil {
		return fail(errOut, err)
	}
	return jsonResult(out, errOut, result)
}

//export eegdb_storage_quality_summaries_json
func eegdb_storage_quality_summaries_json(id C.uint64_t, studyID *C.char, out **C.char, errOut **C.char) C.int {
	if out != nil {
		*out = nil
	}
	if studyID == nil || out == nil {
		return fail(errOut, errors.New("study ID and quality summary output are required"))
	}
	s, err := lookup(id)
	if err != nil {
		return fail(errOut, err)
	}
	summaries, err := s.QualitySummaries(context.Background(), C.GoString(studyID))
	if err != nil {
		return fail(errOut, err)
	}
	return jsonResult(out, errOut, summaries)
}

//export eegdb_storage_quality_score_json
func eegdb_storage_quality_score_json(id C.uint64_t, filterJSON *C.char, out **C.char, errOut **C.char) C.int {
	if out != nil {
		*out = nil
	}
	if filterJSON == nil || out == nil {
		return fail(errOut, errors.New("quality filter and score output are required"))
	}
	s, err := lookup(id)
	if err != nil {
		return fail(errOut, err)
	}
	var filter storage.QualityFilter
	if err := json.Unmarshal([]byte(C.GoString(filterJSON)), &filter); err != nil {
		return fail(errOut, err)
	}
	score, err := s.QualityScore(context.Background(), filter)
	if err != nil {
		return fail(errOut, err)
	}
	return jsonResult(out, errOut, score)
}

//export eegdb_storage_add_quality_annotation_json
func eegdb_storage_add_quality_annotation_json(id C.uint64_t, annotationJSON *C.char, out **C.char, errOut **C.char) C.int {
	if out != nil {
		*out = nil
	}
	if annotationJSON == nil || out == nil {
		return fail(errOut, errors.New("quality annotation and result output are required"))
	}
	s, err := lookup(id)
	if err != nil {
		return fail(errOut, err)
	}
	var annotation storage.QualityAnnotation
	if err := json.Unmarshal([]byte(C.GoString(annotationJSON)), &annotation); err != nil {
		return fail(errOut, err)
	}
	stored, err := s.AddQualityAnnotation(context.Background(), annotation)
	if err != nil {
		return fail(errOut, err)
	}
	return jsonResult(out, errOut, stored)
}

//export eegdb_storage_update_quality_annotation_json
func eegdb_storage_update_quality_annotation_json(id C.uint64_t, annotationJSON *C.char, out **C.char, errOut **C.char) C.int {
	if out != nil {
		*out = nil
	}
	if annotationJSON == nil || out == nil {
		return fail(errOut, errors.New("quality annotation and result output are required"))
	}
	s, err := lookup(id)
	if err != nil {
		return fail(errOut, err)
	}
	var annotation storage.QualityAnnotation
	if err := json.Unmarshal([]byte(C.GoString(annotationJSON)), &annotation); err != nil {
		return fail(errOut, err)
	}
	stored, err := s.UpdateQualityAnnotation(context.Background(), annotation)
	if err != nil {
		return fail(errOut, err)
	}
	return jsonResult(out, errOut, stored)
}

//export eegdb_storage_delete_quality_annotation
func eegdb_storage_delete_quality_annotation(id C.uint64_t, studyID *C.char, annotationID C.int64_t, errOut **C.char) C.int {
	s, err := lookup(id)
	if err != nil {
		return fail(errOut, err)
	}
	if studyID == nil || annotationID <= 0 {
		return fail(errOut, errors.New("study ID and positive annotation ID are required"))
	}
	if err := s.DeleteQualityAnnotation(context.Background(), C.GoString(studyID), int64(annotationID)); err != nil {
		return fail(errOut, err)
	}
	return 0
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

func writeWideSamples(id C.uint64_t, studyID *C.char, channelID C.uint16_t, start C.uint64_t, values unsafe.Pointer, count C.size_t, dataType uint8, errOut **C.char) C.int {
	s, err := lookup(id)
	if err != nil {
		return fail(errOut, err)
	}
	if studyID == nil || values == nil || count == 0 || uint64(count) > uint64(^uint(0)>>1) {
		return fail(errOut, errors.New("invalid study ID, buffer, or count"))
	}
	n := int(count)
	batch := storage.SampleBatch{DataType: dataType}
	switch dataType {
	case domain.DataTypeADC_RAW_INT24:
		batch.Int24 = append([]int32(nil), unsafe.Slice((*int32)(values), n)...)
		for _, value := range batch.Int24 {
			if value < -1<<23 || value >= 1<<23 {
				return fail(errOut, errors.New("int24 sample out of range"))
			}
		}
	case domain.DataTypeFLOAT64:
		batch.Float64 = append([]float64(nil), unsafe.Slice((*float64)(values), n)...)
	case domain.DataTypeINT64:
		batch.Int64 = append([]int64(nil), unsafe.Slice((*int64)(values), n)...)
	default:
		return fail(errOut, errors.New("unsupported sample type"))
	}
	_, err = s.WriteContinuousBatch(context.Background(), C.GoString(studyID), uint16(channelID), uint64(start), batch)
	if err != nil {
		return fail(errOut, err)
	}
	return 0
}

//export eegdb_storage_write_int24
func eegdb_storage_write_int24(id C.uint64_t, studyID *C.char, channelID C.uint16_t, start C.uint64_t, values *C.int32_t, count C.size_t, errOut **C.char) C.int {
	return writeWideSamples(id, studyID, channelID, start, unsafe.Pointer(values), count, domain.DataTypeADC_RAW_INT24, errOut)
}

//export eegdb_storage_write_float64
func eegdb_storage_write_float64(id C.uint64_t, studyID *C.char, channelID C.uint16_t, start C.uint64_t, values *C.double, count C.size_t, errOut **C.char) C.int {
	return writeWideSamples(id, studyID, channelID, start, unsafe.Pointer(values), count, domain.DataTypeFLOAT64, errOut)
}

//export eegdb_storage_write_int64
func eegdb_storage_write_int64(id C.uint64_t, studyID *C.char, channelID C.uint16_t, start C.uint64_t, values *C.int64_t, count C.size_t, errOut **C.char) C.int {
	return writeWideSamples(id, studyID, channelID, start, unsafe.Pointer(values), count, domain.DataTypeINT64, errOut)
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

func mallocSamples[T any](values []T) unsafe.Pointer {
	if len(values) == 0 {
		return nil
	}
	elementSize := C.size_t(unsafe.Sizeof(values[0]))
	if C.size_t(len(values)) > ^C.size_t(0)/elementSize {
		return nil
	}
	ptr := C.malloc(C.size_t(len(values)) * elementSize)
	if ptr != nil {
		copy(unsafe.Slice((*T)(ptr), len(values)), values)
	}
	return ptr
}

func readWideSamples(id C.uint64_t, studyID *C.char, channelID C.uint16_t, start C.uint64_t, end C.uint64_t, out *unsafe.Pointer, count *C.size_t, dataType uint8, errOut **C.char) C.int {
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
	ctx := context.Background()
	name := C.GoString(studyID)
	var ptr unsafe.Pointer
	var n int
	switch dataType {
	case domain.DataTypeADC_RAW_INT24:
		var values []int32
		values, err = s.ReadInt24ByIndex(ctx, name, uint16(channelID), uint64(start), uint64(end))
		n = len(values)
		ptr = mallocSamples(values)
	case domain.DataTypeFLOAT64:
		var values []float64
		values, err = s.ReadFloat64ByIndex(ctx, name, uint16(channelID), uint64(start), uint64(end))
		n = len(values)
		ptr = mallocSamples(values)
	case domain.DataTypeINT64:
		var values []int64
		values, err = s.ReadInt64ByIndex(ctx, name, uint16(channelID), uint64(start), uint64(end))
		n = len(values)
		ptr = mallocSamples(values)
	default:
		return fail(errOut, errors.New("unsupported sample type"))
	}
	if err != nil {
		if ptr != nil {
			C.free(ptr)
		}
		return fail(errOut, err)
	}
	if n != 0 && ptr == nil {
		return fail(errOut, errors.New("allocate read buffer"))
	}
	*out = ptr
	*count = C.size_t(n)
	return 0
}

//export eegdb_storage_read_int24
func eegdb_storage_read_int24(id C.uint64_t, studyID *C.char, channelID C.uint16_t, start C.uint64_t, end C.uint64_t, out **C.int32_t, count *C.size_t, errOut **C.char) C.int {
	return readWideSamples(id, studyID, channelID, start, end, (*unsafe.Pointer)(unsafe.Pointer(out)), count, domain.DataTypeADC_RAW_INT24, errOut)
}

//export eegdb_storage_read_float64
func eegdb_storage_read_float64(id C.uint64_t, studyID *C.char, channelID C.uint16_t, start C.uint64_t, end C.uint64_t, out **C.double, count *C.size_t, errOut **C.char) C.int {
	return readWideSamples(id, studyID, channelID, start, end, (*unsafe.Pointer)(unsafe.Pointer(out)), count, domain.DataTypeFLOAT64, errOut)
}

//export eegdb_storage_read_int64
func eegdb_storage_read_int64(id C.uint64_t, studyID *C.char, channelID C.uint16_t, start C.uint64_t, end C.uint64_t, out **C.int64_t, count *C.size_t, errOut **C.char) C.int {
	return readWideSamples(id, studyID, channelID, start, end, (*unsafe.Pointer)(unsafe.Pointer(out)), count, domain.DataTypeINT64, errOut)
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

//export eegdb_storage_check_integrity
func eegdb_storage_check_integrity(id C.uint64_t, quick C.int, out **C.char, errOut **C.char) C.int {
	if out != nil {
		*out = nil
	}
	if out == nil {
		return fail(errOut, errors.New("integrity check output is required"))
	}
	s, err := lookup(id)
	if err != nil {
		return fail(errOut, err)
	}
	result, err := s.CheckIntegrity(context.Background(), quick != 0)
	if err != nil {
		return fail(errOut, err)
	}
	return jsonResult(out, errOut, result)
}

//export eegdb_storage_check_integrity_start
func eegdb_storage_check_integrity_start(id C.uint64_t, quick C.int, outJobID *C.uint64_t, errOut **C.char) C.int {
	if outJobID != nil {
		*outJobID = 0
	}
	if outJobID == nil {
		return fail(errOut, errors.New("integrity check job output is required"))
	}
	handles.Lock()
	s := handles.stores[uint64(id)]
	if s == nil {
		handles.Unlock()
		return fail(errOut, errors.New("invalid storage handle"))
	}
	ctx, cancel := context.WithCancel(context.Background())
	job := &integrityJob{owner: uint64(id), cancel: cancel, done: make(chan struct{})}
	integrityChecks.Lock()
	integrityChecks.next++
	jobID := integrityChecks.next
	integrityChecks.jobs[jobID] = job
	integrityChecks.Unlock()
	handles.Unlock()
	*outJobID = C.uint64_t(jobID)
	go func() {
		job.result, job.err = s.CheckIntegrity(ctx, quick != 0)
		close(job.done)
	}()
	return 0
}

//export eegdb_storage_check_integrity_poll
func eegdb_storage_check_integrity_poll(id C.uint64_t, jobID C.uint64_t, out **C.char, done *C.int, errOut **C.char) C.int {
	if out != nil {
		*out = nil
	}
	if done != nil {
		*done = 0
	}
	if out == nil || done == nil {
		return fail(errOut, errors.New("result and completion outputs are required"))
	}
	integrityChecks.Lock()
	job := integrityChecks.jobs[uint64(jobID)]
	if job == nil || job.owner != uint64(id) {
		integrityChecks.Unlock()
		return fail(errOut, errors.New("invalid integrity check job"))
	}
	integrityChecks.Unlock()
	select {
	case <-job.done:
		*done = 1
		integrityChecks.Lock()
		if integrityChecks.jobs[uint64(jobID)] == job {
			delete(integrityChecks.jobs, uint64(jobID))
		}
		integrityChecks.Unlock()
		if job.err != nil {
			return fail(errOut, job.err)
		}
		return jsonResult(out, errOut, job.result)
	default:
		return 0
	}
}

//export eegdb_storage_cancel_integrity_check
func eegdb_storage_cancel_integrity_check(id C.uint64_t, jobID C.uint64_t, errOut **C.char) C.int {
	integrityChecks.Lock()
	job := integrityChecks.jobs[uint64(jobID)]
	if job == nil || job.owner != uint64(id) {
		integrityChecks.Unlock()
		return fail(errOut, errors.New("invalid integrity check job"))
	}
	cancel := job.cancel
	integrityChecks.Unlock()
	cancel()
	return 0
}

//export eegdb_storage_free
func eegdb_storage_free(ptr unsafe.Pointer) { C.free(ptr) }

func main() {}
