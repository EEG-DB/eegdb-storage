//go:build cgo

package main

/*
#include <stdint.h>
#include <stdlib.h>
*/
import "C"

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
	"unsafe"

	storage "github.com/EEG-DB/eegdb-storage/pkg/storage"
)

//export eegdb_storage_open_with_catalog
func eegdb_storage_open_with_catalog(path, dir *C.char, out *C.uint64_t, errOut **C.char) C.int {
	if path == nil || dir == nil || out == nil {
		return fail(errOut, storage.ErrInvalidArgument)
	}
	*out = 0
	c, err := storage.OpenCatalog(C.GoString(dir))
	if err != nil {
		return fail(errOut, err)
	}
	s, err := storage.OpenWithCatalog(C.GoString(path), c)
	if err != nil {
		c.Close()
		return fail(errOut, err)
	}
	return registerStore(s, c, out)
}

type researchRequest struct {
	Patch *storage.StudyMetadataUpdate `json:"patch"`
	Clone bool                         `json:"clone"`
	storage.Identifier
	storage.Resolution
	storage.DatasetRequest
	Op         string                   `json:"op"`
	Actor      string                   `json:"operator"`
	Study      string                   `json:"study_id"`
	Studies    []string                 `json:"study_ids"`
	Mode       string                   `json:"mode"`
	Merge      string                   `json:"merge_id"`
	Set        string                   `json:"set_id"`
	Revision   int64                    `json:"revision"`
	Base       int64                    `json:"base_revision"`
	Layer      *storage.AnnotationLayer `json:"layer"`
	Labels     []storage.Annotation     `json:"labels"`
	Task       string                   `json:"task_id"`
	Note       string                   `json:"note"`
	Annotators []string                 `json:"annotators"`
	Snapshot   string                   `json:"snapshot_id"`
	Windows    []storage.SignalWindow   `json:"windows"`
	Path       string                   `json:"path"`
	Dest       string                   `json:"dest"`
	Limit      int                      `json:"limit"`
	Timeout    int64                    `json:"timeout_ms"`
	State      string                   `json:"state"`
	Detail     string                   `json:"detail"`
}

func (r *researchRequest) parse(request *C.char) (context.Context, context.CancelFunc, error) {
	if request == nil {
		return nil, nil, storage.ErrInvalidArgument
	}
	d := json.NewDecoder(strings.NewReader(C.GoString(request)))
	d.DisallowUnknownFields()
	if err := d.Decode(r); err != nil {
		return nil, nil, fmt.Errorf("%w: %v", storage.ErrInvalidArgument, err)
	}
	if d.Decode(new(any)) != io.EOF || r.Timeout < 0 || r.Timeout > 86400000 || r.Limit < 0 {
		return nil, nil, storage.ErrInvalidArgument
	}
	if r.Actor == "" {
		r.Actor = "local"
	}
	if r.Timeout == 0 {
		return context.Background(), func() {}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(r.Timeout)*time.Millisecond)
	return ctx, cancel, nil
}
func (r researchRequest) run(ctx context.Context, s *storage.Store) (any, error) {
	p := s.People()
	a := s.Reviews(r.Study, r.Actor)
	switch r.Op {
	case "identity":
		return s.Identity()
	case "link":
		return p.LinkStudy(ctx, r.Study, r.Actor, r.Identifier)
	case "lookup":
		return p.LookupPerson(ctx, r.Study)
	case "unlink":
		return p.UnlinkStudy(ctx, r.Study, r.Person, r.Actor, r.Reason)
	case "merge", "distinct":
		id, err := p.ResolvePeople(ctx, r.Actor, r.Resolution, r.Op == "merge")
		return map[string]string{"decision_id": id}, err
	case "undo":
		return struct{}{}, p.UndoMerge(ctx, r.Merge, r.Actor, r.Reason)
	case "history":
		return p.PersonHistory(ctx, r.Person)
	case "assignments":
		return p.AssignmentHistory(ctx, r.Study)
	case "studies":
		return p.PersonStudies(ctx, r.Person)
	case "create":
		return a.CreateInLayer(ctx, r.Name, r.Labels, r.Layer)
	case "revise":
		return a.Revise(ctx, r.Set, r.Base, r.Labels)
	case "version":
		return a.Version(ctx, r.Set, r.Revision)
	case "versions":
		return a.History(ctx, r.Set)
	case "publish":
		return a.Publish(ctx, r.Set, r.Revision)
	case "create_task":
		return a.CreateTask(ctx, r.Name, r.Annotators)
	case "tasks":
		return a.Tasks(ctx)
	case "task":
		return a.Task(ctx, r.Task)
	case "submit":
		return a.SubmitLabels(ctx, r.Task, r.Labels)
	case "review":
		return a.ReviewLabels(ctx, r.Task, r.Note, r.Labels)
	case "consensus":
		return a.PublishConsensus(ctx, r.Task)
	case "fingerprint":
		return s.Fingerprint(ctx, r.Study)
	case "update_study_metadata":
		if r.Patch == nil {
			return nil, storage.ErrInvalidArgument
		}
		_, err := s.UpdateStudyMetadata(ctx, r.Study, *r.Patch)
		return struct{}{}, err
	case "ingest_state":
		if r.State == "" {
			state, detail, err := s.IngestState(ctx, r.Study)
			return map[string]string{"state": state, "detail": detail}, err
		}
		return struct{}{}, s.SetIngestState(ctx, r.Study, r.State, r.Detail)
	case "duplicates":
		return s.CheckDuplicates(ctx, r.Studies, r.Mode, r.Limit)
	case "freeze":
		return s.Freeze(ctx, r.Actor, r.DatasetRequest, r.Limit)
	case "list":
		return s.ListDatasets(ctx)
	case "manifest":
		return s.Manifest(ctx, r.Snapshot)
	case "check":
		return s.CheckDataset(ctx, r.Snapshot)
	case "delete":
		return struct{}{}, s.DeleteDataset(ctx, r.Snapshot)
	case "cost":
		return s.WindowCost(ctx, r.Snapshot, r.Windows)
	case "backup":
		return s.Backup(ctx, r.Dest)
	case "restore_standalone":
		return storage.RestoreStandalone(ctx, r.Path, r.Dest, r.Clone)
	case "restore":
		return storage.RestoreBackup(ctx, r.Path, r.Dest)
	case "collect":
		return struct{}{}, s.Collect(ctx)
	default:
		return nil, fmt.Errorf("%w: unknown research operation %q", storage.ErrInvalidArgument, r.Op)
	}
}

//export eegdb_storage_research_json
func eegdb_storage_research_json(id C.uint64_t, request *C.char, out, errOut **C.char) C.int {
	if out == nil {
		return fail(errOut, storage.ErrInvalidArgument)
	}
	*out = nil
	s, err := lookup(id)
	if err != nil {
		return fail(errOut, err)
	}
	var r researchRequest
	ctx, cancel, err := r.parse(request)
	if err != nil {
		return fail(errOut, err)
	}
	defer cancel()
	v, err := r.run(ctx, s)
	if err != nil {
		return fail(errOut, err)
	}
	return jsonResult(out, errOut, v)
}

type packedChannel struct {
	ID     uint16               `json:"channel_id"`
	Count  int                  `json:"sample_count"`
	Offset int                  `json:"byte_offset"`
	Type   string               `json:"data_type"`
	Unit   string               `json:"unit"`
	Spans  []storage.IndexRange `json:"spans"`
}
type packedWindow struct {
	storage.WindowResult
	Channels []packedChannel `json:"channels"`
}

//export eegdb_storage_windows
func eegdb_storage_windows(id C.uint64_t, request *C.char, out **C.char, data *unsafe.Pointer, size *C.size_t, errOut **C.char) C.int {
	if out == nil || data == nil || size == nil {
		return fail(errOut, storage.ErrInvalidArgument)
	}
	*out, *data, *size = nil, nil, 0
	s, err := lookup(id)
	if err != nil {
		return fail(errOut, err)
	}
	var r researchRequest
	ctx, cancel, err := r.parse(request)
	if err != nil {
		return fail(errOut, err)
	}
	defer cancel()
	windows, err := s.ReadWindows(ctx, r.Snapshot, r.Windows, r.Limit, r.Limit)
	if err != nil {
		return fail(errOut, err)
	}
	var buf bytes.Buffer
	result := make([]packedWindow, len(windows))
	for i, w := range windows {
		result[i].WindowResult = w
		for _, c := range w.Channels {
			if err := ctx.Err(); err != nil {
				return fail(errOut, err)
			}
			result[i].Channels = append(result[i].Channels, packedChannel{c.ChannelID, c.SampleCount, buf.Len(), c.DataType, c.Unit, c.Spans})
			if err := binary.Write(&buf, binary.LittleEndian, c.Samples.Values()); err != nil {
				return fail(errOut, err)
			}
		}
	}
	if status := jsonResult(out, errOut, result); status != 0 {
		return status
	}
	if buf.Len() > 0 {
		*data = C.CBytes(buf.Bytes())
		*size = C.size_t(buf.Len())
	}
	return 0
}
