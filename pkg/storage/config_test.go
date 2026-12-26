package storage

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestConfigFlushPolicy(t *testing.T) {
	path := t.TempDir()
	s, err := OpenWithOptions(path, EmbeddedOptions{Options: map[string]any{"compression": "smallest", "max_block_duration_ms": 60000, "flush_interval": "0s"}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := t.Context()
	if err = s.CreateStudy(ctx, &Study{StudyID: "policy", Name: "policy", Channels: []ChannelDef{{ChannelID: 0, Label: "C3", DataType: DataTypeADC_RAW_INT16, SampleRate: 256}}}); err != nil {
		t.Fatal(err)
	}
	for i, ms := range []int{60000, 2000} {
		if i > 0 {
			if err = s.SetConfig("max_block_duration_ms", ms, true); err != nil {
				t.Fatal(err)
			}
			if err = s.SetConfig("compression", "lz4", false); err != nil {
				t.Fatal(err)
			}
		}
		_, err = s.WriteContinuousBatch(ctx, "policy", 0, uint64(i*2), SampleBatch{DataType: DataTypeADC_RAW_INT16, Int16: []int16{1, 2}})
		if err != nil {
			t.Fatal(err)
		}
		if err = s.Flush(ctx, "policy"); err != nil {
			t.Fatal(err)
		}
		files, err := filepath.Glob(filepath.Join(path, "sstables", "policy_*"))
		if err != nil || len(files) != i+1 {
			t.Fatalf("files %v err %v", files, err)
		}
		r, err := OpenSSTableReader(files[i])
		if err != nil {
			t.Fatal(err)
		}
		got := r.Header().WindowDurationMs
		r.Close()
		if got != uint32(ms) {
			t.Fatalf("header %d want %d", got, ms)
		}
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = s.GetConfig(); err != ErrClosed {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	cfg, err := reopened.GetConfig()
	if err != nil || cfg["max_block_duration_ms"] != uint32(2000) {
		t.Fatal(cfg, err)
	}
	got, err := reopened.ReadInt16ByIndex(ctx, "policy", 0, 0, 4)
	if err != nil || !slices.Equal(got, []int16{1, 2, 1, 2}) {
		t.Fatal(got, err)
	}
}

func TestConfigInvalid(t *testing.T) {
	for _, opts := range []EmbeddedOptions{
		{Options: map[string]any{"unknown": 1}},
		{Options: map[string]any{"compression": "invalid"}},
		{Options: map[string]any{"memtable_count": 1}},
		{Options: map[string]any{"flush_interval": "-1s"}},
		{Options: map[string]any{"max_block_duration_ms": uint64(1) << 32}},
		{Options: map[string]any{"retention_days": 1}},
	} {
		if s, err := OpenWithOptions(t.TempDir(), opts); err == nil {
			s.Close()
			t.Fatal(opts)
		}
	}
}
