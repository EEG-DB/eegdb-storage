//go:build cgo

package main

/*
#include <stdint.h>
*/
import "C"

import (
	"encoding/json"
	"io"
	"strings"

	"github.com/EEG-DB/eegdb-storage/pkg/storage"
)

func decodeConfig(raw *C.char, target any) error {
	if raw == nil {
		return storage.ErrInvalidArgument
	}
	dec := json.NewDecoder(strings.NewReader(C.GoString(raw)))
	dec.UseNumber()
	dec.DisallowUnknownFields()
	if err := dec.Decode(target); err != nil {
		return err
	}
	if dec.Decode(new(any)) != io.EOF {
		return storage.ErrInvalidArgument
	}
	return nil
}

//export eegdb_storage_open_config_json
func eegdb_storage_open_config_json(path, dir, request *C.char, out *C.uint64_t, errOut **C.char) C.int {
	if path == nil || out == nil {
		return fail(errOut, storage.ErrInvalidArgument)
	}
	*out = 0
	var cfg storage.EmbeddedOptions
	if err := decodeConfig(request, &cfg); err != nil {
		return fail(errOut, err)
	}
	if dir != nil {
		catalog, err := storage.OpenCatalog(C.GoString(dir))
		if err != nil {
			return fail(errOut, err)
		}
		cfg.Catalog = catalog
	}
	s, err := storage.OpenWithOptions(C.GoString(path), cfg)
	if err != nil {
		if cfg.Catalog != nil {
			cfg.Catalog.Close()
		}
		return fail(errOut, err)
	}
	return registerStore(s, cfg.Catalog, out)
}

//export eegdb_storage_config_json
func eegdb_storage_config_json(id C.uint64_t, request *C.char, out, errOut **C.char) C.int {
	if out == nil {
		return fail(errOut, storage.ErrInvalidArgument)
	}
	*out = nil
	s, err := lookup(id)
	if err != nil {
		return fail(errOut, err)
	}
	var r struct {
		Op      string `json:"op"`
		Key     string `json:"key"`
		Value   any    `json:"value"`
		Persist bool   `json:"persist"`
	}
	if err := decodeConfig(request, &r); err != nil {
		return fail(errOut, err)
	}
	switch r.Op {
	case "get":
	case "set":
		err = s.SetConfig(r.Key, r.Value, r.Persist)
	case "reset":
		err = s.ResetConfig(r.Key, r.Persist)
	default:
		err = storage.ErrInvalidArgument
	}
	if err != nil {
		return fail(errOut, err)
	}
	result, err := s.GetConfig()
	if err != nil {
		return fail(errOut, err)
	}
	return jsonResult(out, errOut, result)
}
