//go:build cgo

package main

/*
#include <stdint.h>
*/
import "C"

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"

	storage "github.com/EEG-DB/eegdb-storage/pkg/storage"
)

// The JSON envelope is shared by the C, Python and .NET bindings.
type annotationRequest struct {
	Op       string                    `json:"op"`
	Study    string                    `json:"study_id"`
	Set      string                    `json:"set_id"`
	Info     storage.AnnotationSetInfo `json:"info"`
	Labels   []storage.Annotation      `json:"labels"`
	Label    storage.Annotation        `json:"annotation"`
	LabelID  string                    `json:"label_id"`
	Filter   storage.AnnotationFilter  `json:"filter"`
	Base     int64                     `json:"base_revision"`
	Revision int64                     `json:"revision"`
}

func (r annotationRequest) run(s *storage.Store) (any, error) {
	ctx := context.Background()
	if r.Study == "" {
		return nil, errors.New("study_id is required")
	}
	switch r.Op {
	case "create_set":
		return s.CreateAnnotationSet(ctx, r.Study, r.Info, r.Labels)
	case "list_sets":
		return s.ListAnnotationSets(ctx, r.Study)
	case "update_set":
		return struct{}{}, s.UpdateAnnotationSet(ctx, r.Study, r.Set, r.Info)
	case "delete_set":
		return struct{}{}, s.DeleteAnnotationSet(ctx, r.Study, r.Set)
	case "add":
		return s.AddAnnotation(ctx, r.Study, r.Set, r.Label)
	case "batch_add":
		return s.BatchAddAnnotations(ctx, r.Study, r.Set, r.Labels)
	case "update":
		return struct{}{}, s.UpdateAnnotation(ctx, r.Study, r.Set, r.Label)
	case "delete":
		return struct{}{}, s.DeleteAnnotation(ctx, r.Study, r.Set, r.LabelID)
	case "query":
		return s.QueryAnnotations(ctx, r.Study, r.Set, r.Filter)
	case "save":
		return s.SaveAnnotationRevision(ctx, r.Study, r.Set, r.Base, r.Labels)
	case "restore":
		return s.RestoreAnnotationRevision(ctx, r.Study, r.Set, r.Base, r.Revision)
	case "get":
		return s.GetAnnotationRevision(ctx, r.Study, r.Set, r.Revision)
	case "history":
		return s.AnnotationHistory(ctx, r.Study, r.Set)
	default:
		return nil, errors.New("unknown annotation operation")
	}
}

//export eegdb_storage_annotations_json
func eegdb_storage_annotations_json(id C.uint64_t, request *C.char, out, errOut **C.char) C.int {
	if out == nil {
		return fail(errOut, errors.New("annotation output is required"))
	}
	*out = nil
	if request == nil {
		return fail(errOut, errors.New("annotation request is required"))
	}
	s, err := lookup(id)
	if err != nil {
		return fail(errOut, err)
	}
	var r annotationRequest
	dec := json.NewDecoder(strings.NewReader(C.GoString(request)))
	dec.DisallowUnknownFields()
	if err = dec.Decode(&r); err != nil {
		return fail(errOut, err)
	}
	if dec.Decode(new(any)) != io.EOF {
		return fail(errOut, errors.New("expected one annotation request"))
	}
	result, err := r.run(s)
	if err != nil {
		return fail(errOut, err)
	}
	return jsonResult(out, errOut, result)
}
