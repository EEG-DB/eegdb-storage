package storage_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	storage "github.com/EEG-DB/eegdb-storage/pkg/storage"
	"github.com/stretchr/testify/require"
)

func frozenFixture(t *testing.T, dir string, c *storage.Catalog) (*storage.Store, storage.DatasetRequest) {
	t.Helper()
	ctx := t.Context()
	s := openStudyStore(t, dir, c)
	req := storage.DatasetRequest{Name: "set", Version: "v1", Seed: 42}
	for i, sid := range []string{"a", "b", "c", "duplicate"} {
		require.NoError(t, s.CreateStudy(ctx, &storage.Study{StudyID: sid, Channels: []storage.ChannelDef{{Label: "C3", SampleRate: 256, DataType: 1, Unit: "uV", DigitalMin: -32768, DigitalMax: 32767, PhysicalMin: -100, PhysicalMax: 100}, {ChannelID: 2, Label: "F3", SampleRate: 256, DataType: storage.DataTypeFLOAT32}}}))
		for _, start := range []uint64{0, 4} {
			_, err := s.WriteContinuousBatch(ctx, sid, 0, start, storage.SampleBatch{DataType: 1, Int16: []int16{0, int16(i%3 + 12)}})
			require.NoError(t, err)
		}
		_, err := s.WriteContinuousBatch(ctx, sid, 2, 1, storage.SampleBatch{DataType: storage.DataTypeFLOAT32, Float32: []float32{0.25, 0.5}})
		require.NoError(t, err)
		_, err = s.People().LinkStudy(ctx, sid, "op", storage.Identifier{Issuer: "site", Value: []string{"subject1", "subject1", "subject2", "subject3"}[i]})
		require.NoError(t, err)
		if i < 3 {
			req.Members = append(req.Members, storage.Selection{StudyID: sid, Split: []string{"train", "train", "test"}[i]})
		}
	}
	return s, req
}
func TestFrozenRoundTrip(t *testing.T) {
	for _, mode := range []string{"local", "shared"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			var catalog *storage.Catalog
			if mode == "shared" {
				catalog = openRegistry(t, t.TempDir())
			}
			dir := t.TempDir()
			s, req := frozenFixture(t, dir, catalog)
			fp, err := s.Fingerprint(ctx, "a")
			require.NoError(t, err)
			require.NoError(t, s.Flush(ctx, "a"))
			flushed, err := s.Fingerprint(ctx, "a")
			require.NoError(t, err)
			require.Equal(t, fp.SignalSHA256, flushed.SignalSHA256)
			_, err = s.Freeze(ctx, "op", req, 1)
			require.ErrorIs(t, err, storage.ErrLimitExceeded)
			req.Members[1].Split = "test"
			_, err = s.Freeze(ctx, "op", req, 0)
			require.ErrorIs(t, err, storage.ErrConflict)
			req.Members[1].Split = "train"
			req.Members[2].StudyID = "duplicate"
			_, err = s.Freeze(ctx, "op", req, 0)
			require.ErrorIs(t, err, storage.ErrConflict)
			req.Members[2].StudyID = "c"
			r := s.Reviews("a", "op")
			v, err := r.CreateInLayer(ctx, "artifact", []storage.Annotation{}, &storage.AnnotationLayer{ID: "test", Name: "test", Scope: "global", Modes: []string{"point"}, Labels: []storage.LabelDefinition{{ID: "ok", Name: "OK"}}})
			require.NoError(t, err)
			req.Members[0].SetID = v.SetID
			req.Members[0].Revision = 1
			_, err = s.Freeze(ctx, "op", req, 0)
			require.ErrorIs(t, err, storage.ErrNotFound)
			_, err = r.Publish(ctx, v.SetID, 1)
			require.NoError(t, err)
			d, err := s.Freeze(ctx, "op", req, 0)
			require.NoError(t, err)
			require.Equal(t, "test", d.Members[0].Layer.ID)
			require.Equal(t, d.Members[0].SubjectID, d.Members[1].SubjectID)
			require.NotEqual(t, d.Members[0].SubjectID, d.Members[2].SubjectID)
			_, err = s.Freeze(ctx, "op", req, 0)
			require.ErrorIs(t, err, storage.ErrConflict)
			check, err := s.CheckDataset(ctx, d.SnapshotID)
			require.NoError(t, err)
			require.True(t, check.Clear)
			req.Version = "v2"
			_, err = r.Revise(ctx, v.SetID, 1, []storage.Annotation{})
			require.NoError(t, err)
			_, err = r.Publish(ctx, v.SetID, 2)
			require.NoError(t, err)
			req.Members[0].Revision = 2
			next, err := s.Freeze(ctx, "op", req, 0)
			require.NoError(t, err)
			files, err := os.ReadDir(filepath.Join(dir, "snapshots"))
			require.NoError(t, err)
			require.Len(t, files, 3)
			lo, hi := int64(0), int64(23437)
			windows := []storage.SignalWindow{{StudyID: "a", Channels: []uint16{2, 0}, StartUS: &lo, EndUS: &hi}}
			cost, err := s.WindowCost(ctx, d.SnapshotID, windows)
			require.NoError(t, err)
			require.EqualValues(t, 12, cost)
			live, err := s.ReadWindows(ctx, "", windows, 0, 0)
			require.NoError(t, err)
			require.Equal(t, []int16{0, 12, 0, 12}, live[0].Channels[1].Samples.Values())
			require.Len(t, live[0].Channels[1].Spans, 2)
			require.NoError(t, s.DeleteStudy(ctx, "a"))
			require.NoError(t, s.Close())
			orphan := filepath.Join(dir, "snapshots", strings.Repeat("a", 64)+".tmp.edb")
			require.NoError(t, os.WriteFile(orphan, []byte("interrupted"), 0600))
			s = openStudyStore(t, dir, nil)
			require.NoFileExists(t, orphan)
			frozen, err := s.ReadWindows(ctx, d.SnapshotID, windows, 0, 0)
			require.NoError(t, err)
			require.Equal(t, live, frozen)
			if catalog != nil {
				_, err = s.CheckDataset(ctx, d.SnapshotID)
				require.ErrorIs(t, err, storage.ErrCatalogUnavailable)
			}
			backup := t.TempDir()
			_, err = s.Backup(ctx, backup)
			require.NoError(t, err)
			require.NoError(t, s.Close())
			dest := t.TempDir()
			_, err = storage.RestoreBackup(ctx, backup, dest)
			require.NoError(t, err)
			s = openStudyStore(t, dest, catalog)
			require.NoError(t, s.DeleteDataset(ctx, d.SnapshotID))
			_, err = s.Manifest(ctx, d.SnapshotID)
			require.ErrorIs(t, err, storage.ErrNotFound)
			frozen, err = s.ReadWindows(ctx, next.SnapshotID, windows, 0, 0)
			require.NoError(t, err)
			require.Equal(t, live, frozen)
			require.NoError(t, s.DeleteDataset(ctx, next.SnapshotID))
			files, err = os.ReadDir(filepath.Join(dest, "snapshots"))
			require.NoError(t, err)
			require.Empty(t, files)
		})
	}
}
func TestFrozenCorruptionAndCancellation(t *testing.T) {
	dir := t.TempDir()
	s, req := frozenFixture(t, dir, nil)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := s.Freeze(ctx, "op", req, 0)
	require.ErrorIs(t, err, context.Canceled)
	d, err := s.Freeze(t.Context(), "op", req, 0)
	require.NoError(t, err)
	require.NoError(t, os.Remove(filepath.Join(dir, "snapshots", d.Members[0].SignalSHA+".edb")))
	req.Version = "2"
	_, err = s.Freeze(t.Context(), "op", req, 0)
	require.ErrorIs(t, err, storage.ErrConflict)
	list, err := s.ListDatasets(t.Context())
	require.NoError(t, err)
	require.Len(t, list, 1)
	report, err := s.CheckIntegrity(t.Context(), false)
	require.NoError(t, err)
	require.False(t, report.OK)
}

func TestPrivateRecovery(t *testing.T) {
	ctx := t.Context()
	c := openRegistry(t, t.TempDir())
	s, req := frozenFixture(t, t.TempDir(), c)
	d, err := s.Freeze(ctx, "test", req, 0)
	require.NoError(t, err)
	original, err := s.People().LookupPerson(ctx, "a")
	require.NoError(t, err)
	backup := t.TempDir()
	manifest, err := s.Backup(ctx, backup)
	require.NoError(t, err)
	raw, err := os.ReadFile(filepath.Join(backup, "manifest.json"))
	require.NoError(t, err)
	require.NotContains(t, string(raw), original.PersonID)
	for _, clone := range []bool{false, true} {
		dest := t.TempDir()
		_, err = storage.RestoreStandalone(ctx, backup, dest, clone)
		require.NoError(t, err)
		copy := openStudyStore(t, dest, nil)
		id, err := copy.Identity()
		require.NoError(t, err)
		require.Empty(t, id.CatalogID)
		require.Equal(t, clone, id.InstanceID != manifest.Identity.InstanceID)
		a, err := copy.People().LookupPerson(ctx, "a")
		require.NoError(t, err)
		b, err := copy.People().LookupPerson(ctx, "b")
		require.NoError(t, err)
		require.NotEmpty(t, a.PersonID)
		require.NotEqual(t, original.PersonID, a.PersonID)
		require.Equal(t, a.PersonID, b.PersonID)
		got, err := copy.Manifest(ctx, d.SnapshotID)
		require.NoError(t, err)
		require.Equal(t, *d, got)
	}
}

// A second SQLite connection reserves the writer. Once the final .edb
// appears the child cannot publish until we release it. Kill it in this gap.
func TestCrashBeforePublication(t *testing.T) {
	if dir := os.Getenv("EEGDB_FREEZE_TEST_ROOT"); dir != "" {
		s := openStudyStore(t, dir, nil)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "ready"), nil, 0600))
		var start [1]byte
		_, err := os.Stdin.Read(start[:])
		require.NoError(t, err)
		_, err = s.Freeze(t.Context(), "op", storage.DatasetRequest{Name: "set", Version: "v1", Members: []storage.Selection{{StudyID: "a", Split: "train"}}}, 0)
		t.Fatalf("child did not stop at publication: %v", err)
	}
	ctx := t.Context()
	dir := t.TempDir()
	s, req := frozenFixture(t, dir, nil)
	fp, err := s.Fingerprint(ctx, "a")
	require.NoError(t, err)
	require.NoError(t, s.Close())
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCrashBeforePublication$")
	child.Env = append(os.Environ(), "EEGDB_FREEZE_TEST_ROOT="+dir)
	pipe, err := child.StdinPipe()
	require.NoError(t, err)
	defer pipe.Close()
	require.NoError(t, child.Start())
	defer func() {
		if child.ProcessState == nil {
			child.Process.Kill()
			child.Wait()
		}
	}()
	exists := func(path string) func() bool { return func() bool { _, err := os.Stat(path); return err == nil } }
	require.Eventually(t, exists(filepath.Join(dir, "ready")), 10*time.Second, 10*time.Millisecond)
	lock, err := sql.Open("sqlite", filepath.Join(dir, "meta", "meta.db"))
	require.NoError(t, err)
	defer lock.Close()
	conn, err := lock.Conn(ctx)
	require.NoError(t, err)
	defer conn.Close()
	_, err = conn.ExecContext(ctx, "BEGIN IMMEDIATE")
	require.NoError(t, err)
	_, err = pipe.Write([]byte{1})
	require.NoError(t, err)
	file := filepath.Join(dir, "snapshots", fp.SignalSHA256+".edb")
	require.Eventually(t, exists(file), 5*time.Second, 5*time.Millisecond)
	require.NoError(t, child.Process.Kill())
	require.Error(t, child.Wait())
	_, err = conn.ExecContext(ctx, "ROLLBACK")
	require.NoError(t, err)
	s = openStudyStore(t, dir, nil)
	require.NoFileExists(t, file)
	list, err := s.ListDatasets(ctx)
	require.NoError(t, err)
	require.Empty(t, list)
	req.Members = req.Members[:1]
	errs := make(chan error, 2)
	for range 2 {
		go func() { _, err := s.Freeze(ctx, "op", req, 0); errs <- err }()
	}
	successes := 0
	for range 2 {
		err := <-errs
		if err == nil {
			successes++
		} else {
			require.True(t, errors.Is(err, storage.ErrBusy) || errors.Is(err, storage.ErrConflict), "%v", err)
		}
	}
	require.Equal(t, 1, successes)
	list, err = s.ListDatasets(ctx)
	require.NoError(t, err)
	require.Len(t, list, 1)
}

func TestFrozenArchiveSubstitution(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	s, req := frozenFixture(t, dir, nil)
	d, err := s.Freeze(ctx, "op", req, 0)
	require.NoError(t, err)
	m := d.Members[0]
	path := filepath.Join(dir, "snapshots", m.SignalSHA+".edb")
	require.NoError(t, os.Rename(filepath.Join(dir, "snapshots", d.Members[1].SignalSHA+".edb"), path))
	lo, hi := uint64(0), uint64(6)
	windows := []storage.SignalWindow{{StudyID: m.StudyID, Channels: []uint16{0}, IndexStart: &lo, IndexEnd: &hi}}
	for _, kind := range []string{"swapped", "missing"} {
		if kind == "missing" {
			require.NoError(t, os.Remove(path))
		}
		_, err = s.ReadWindows(ctx, d.SnapshotID, windows, 1, 1)
		require.ErrorIs(t, err, storage.ErrLimitExceeded)
		got, err := s.ReadWindows(ctx, d.SnapshotID, windows, 0, 0)
		require.Nil(t, got)
		require.ErrorIs(t, err, storage.ErrConflict)
		require.ErrorContains(t, err, "snapshot "+d.SnapshotID+" study a archive "+m.SignalSHA)
		if kind == "swapped" {
			require.ErrorContains(t, err, "identity mismatch")
		}
		report, err := s.CheckIntegrity(ctx, true)
		require.NoError(t, err)
		require.False(t, report.OK)
	}
}

func TestPrivateRecoveryRequiresCompleteMapping(t *testing.T) {
	ctx := t.Context()
	s, _ := frozenFixture(t, t.TempDir(), openRegistry(t, t.TempDir()))
	backup := t.TempDir()
	m, err := s.Backup(ctx, backup)
	require.NoError(t, err)
	delete(m.Links.Groups, "duplicate")
	for _, rev := range [][]string{nil, {"duplicate", "a"}, {"duplicate", "duplicate"}, {"duplicate", "foreign"}, {"duplicate"}} {
		m.Links.Review = rev
		raw, err := json.Marshal(m)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(backup, "manifest.json"), raw, 0600))
		dest := t.TempDir()
		_, err = storage.RestoreStandalone(ctx, backup, dest, true)
		if len(rev) != 1 {
			require.ErrorContains(t, err, "study")
			entries, err := os.ReadDir(dest)
			require.NoError(t, err)
			require.Empty(t, entries)
			continue
		}
		require.NoError(t, err)
		copy := openStudyStore(t, dest, nil)
		pending, err := copy.People().LookupPerson(ctx, "duplicate")
		require.NoError(t, err)
		require.Equal(t, "unassigned", pending.State)
	}
}

func TestFrozenMetadataDamage(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	s, req := frozenFixture(t, dir, nil)
	d, err := s.Freeze(ctx, "op", req, 0)
	require.NoError(t, err)
	req.Version = "2"
	_, err = s.Freeze(ctx, "op", req, 0)
	require.NoError(t, err)
	db, err := sql.Open("sqlite", filepath.Join(dir, "meta", "meta.db"))
	require.NoError(t, err)
	defer db.Close()
	// Damage only one manifest. Both versions use the same physical files.
	var raw string
	require.NoError(t, db.QueryRow("SELECT manifest FROM datasets WHERE id=?", d.SnapshotID).Scan(&raw))
	_, err = db.Exec("UPDATE datasets SET manifest=? WHERE id=?", strings.Replace(raw, "train", "test", 1), d.SnapshotID)
	require.NoError(t, err)
	_, err = s.Manifest(ctx, d.SnapshotID)
	require.ErrorIs(t, err, storage.ErrConflict)
	require.ErrorContains(t, err, d.SnapshotID)
	_, err = s.Backup(ctx, t.TempDir())
	require.ErrorContains(t, err, d.SnapshotID)
	_, err = db.Exec("UPDATE datasets SET manifest=? WHERE id=?", raw, d.SnapshotID)
	require.NoError(t, err)
	_, err = db.Exec("DELETE FROM dataset_members WHERE study='a'")
	require.NoError(t, err)
	require.ErrorIs(t, s.Collect(ctx), storage.ErrConflict)
	file := filepath.Join(dir, "snapshots", d.Members[0].SignalSHA+".edb")
	require.FileExists(t, file)
	require.NoError(t, s.Close())
	_, err = storage.Open(dir)
	require.ErrorIs(t, err, storage.ErrConflict)
	require.FileExists(t, file)
}

func TestFrozenBlockCRCCheckedOnlyDuringFullCheck(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	s, req := frozenFixture(t, dir, nil)
	d, err := s.Freeze(ctx, "op", req, 0)
	require.NoError(t, err)
	m := d.Members[0]
	lo, hi := uint64(0), uint64(6)
	windows := []storage.SignalWindow{{StudyID: m.StudyID, Channels: []uint16{0}, IndexStart: &lo, IndexEnd: &hi}}
	want, err := s.ReadWindows(ctx, d.SnapshotID, windows, 0, 0)
	require.NoError(t, err)
	path := filepath.Join(dir, "snapshots", m.SignalSHA+".edb")
	r, err := storage.OpenSSTableReader(path)
	require.NoError(t, err)
	entries := r.BlockIndexEntries()
	require.NoError(t, r.Close())
	require.NotEmpty(t, entries)
	b := entries[0]
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	data[b.Offset+uint64(b.Size)-1] ^= 1
	require.NoError(t, os.WriteFile(path, data, 0600))

	got, err := s.ReadWindows(ctx, d.SnapshotID, windows, 0, 0)
	require.NoError(t, err)
	require.Equal(t, want, got)
	for _, quick := range []bool{true, false} {
		report, err := s.CheckIntegrity(ctx, quick)
		require.NoError(t, err)
		require.Equal(t, quick, report.OK)
		if !quick {
			require.Contains(t, fmt.Sprint(report), "CRC mismatch")
		}
	}
}
