package storage

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestOpenCloseAndReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "database")
	first, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if changed, err := first.ArchiveStudy(t.Context(), "closed"); err != ErrClosed || changed {
		t.Fatalf("archive after close returned %v, %v", changed, err)
	}
	for _, name := range []string{"meta", "wal", "sstables"} {
		if _, err := os.Stat(filepath.Join(path, name)); err != nil {
			t.Fatalf("missing %s: %v", name, err)
		}
	}
	second, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestReadChannelsByIndex(t *testing.T) {
	ctx := context.Background()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	study := &Study{StudyID: "mixed", Name: "mixed", Channels: []ChannelDef{
		{ChannelID: 0, Label: "C3", DataType: DataTypeADC_RAW_INT16, SampleRate: 256},
		{ChannelID: 1, Label: "C4", DataType: DataTypeADC_RAW_INT24, SampleRate: 512},
	}}
	if err = s.CreateStudy(ctx, study); err != nil {
		t.Fatal(err)
	}
	for id, batch := range []SampleBatch{
		{DataType: DataTypeADC_RAW_INT16, Int16: []int16{-1, 2, 3}},
		{DataType: DataTypeADC_RAW_INT24, Int24: []int32{1, 2, 70000, -80000, 3, 4}},
	} {
		if _, err = s.WriteContinuousBatch(ctx, "mixed", uint16(id), 0, batch); err != nil {
			t.Fatal(err)
		}
	}
	for _, flush := range []bool{false, true} {
		if flush {
			if err = s.Flush(ctx, "mixed"); err != nil {
				t.Fatal(err)
			}
		}
		changed, err := s.ArchiveStudy(ctx, "mixed")
		if err != nil || !flush && changed {
			t.Fatalf("archive flush=%v changed=%v err=%v", flush, changed, err)
		}
		got, err := s.ReadChannelsByIndex(ctx, "mixed", map[uint16]IndexRange{0: {Start: 1, End: 3}, 1: {Start: 2, End: 6}})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got[0].Int16, []int16{2, 3}) || !slices.Equal(got[1].Int24, []int32{70000, -80000, 3, 4}) {
			t.Fatalf("flush=%v got %v", flush, got)
		}
	}
}

func TestWriteChannelsValidatesBeforeWriting(t *testing.T) {
	ctx := t.Context()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	study := &Study{StudyID: "window", Name: "window", Channels: []ChannelDef{
		{ChannelID: 0, Label: "A", DataType: DataTypeADC_RAW_INT16, SampleRate: 128},
		{ChannelID: 1, Label: "B", DataType: DataTypeADC_RAW_INT24, SampleRate: 256},
	}}
	if err = s.CreateStudy(ctx, study); err != nil {
		t.Fatal(err)
	}
	a := ChannelWrite{ChannelID: 0, Samples: SampleBatch{DataType: DataTypeADC_RAW_INT16, Int16: []int16{4}}}
	b := ChannelWrite{ChannelID: 1, Samples: SampleBatch{DataType: DataTypeADC_RAW_INT24, Int24: []int32{3, 5}}}
	revision := func() int64 {
		m, err := s.core.GetStudyMetadata(ctx, "window")
		if err != nil {
			t.Fatal(err)
		}
		return m.SignalRevision
	}
	before := revision()
	for _, bad := range []ChannelWrite{a, {ChannelID: 1, Samples: a.Samples}, {ChannelID: 2, Samples: b.Samples}, {ChannelID: 1, StartIndex: ^uint64(0), Samples: b.Samples}, {ChannelID: 1, Samples: SampleBatch{DataType: DataTypeADC_RAW_INT24, Int24: []int32{1 << 23}}}} {
		if err = s.WriteChannels(ctx, "window", []ChannelWrite{a, bad}); err == nil {
			t.Fatal("invalid group accepted")
		}
	}
	if revision() != before {
		t.Fatal("rejected group changed revision")
	}
	if err = s.WriteChannels(ctx, "window", []ChannelWrite{a, b}); err != nil {
		t.Fatal(err)
	}
	if revision() != before+1 {
		t.Fatal("expected one revision per window")
	}
	got, err := s.ReadChannelsByIndex(ctx, "window", map[uint16]IndexRange{0: {End: 1}, 1: {End: 2}})
	if err != nil || !slices.Equal(got[0].Int16, a.Samples.Int16) || !slices.Equal(got[1].Int24, b.Samples.Int24) {
		t.Fatalf("read: %v %v", got, err)
	}
}
