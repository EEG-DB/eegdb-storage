package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	domain "github.com/eegdb/eegdb-storage"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
)

func TestAlgoNameLPCRice(t *testing.T) {
	require.Equal(t, "lpc-rice", algoName(domain.CompressLPCRice))
	require.Equal(t, "frame-bitpack", algoName(domain.CompressFrameBitPack))
}

func TestBenchmarkReportPath(t *testing.T) {
	generatedAt := time.Date(2026, 9, 5, 11, 12, 13, 456000000, time.UTC)
	inputs := []benchmarkInput{{Path: "/data/recording.edf", Bytes: 10_000}}
	require.Equal(t, filepath.Join("benchmark-results", "20260905-111213.456-recording.xlsx"), benchmarkReportPath("", inputs, generatedAt))
	require.Equal(t, filepath.Join("benchmark-results", "20260905-111213.456-2-files.xlsx"), benchmarkReportPath("", append(inputs, benchmarkInput{Path: "/data/second.edf"}), generatedAt))
	require.Equal(t, "custom.xlsx", benchmarkReportPath("custom", inputs, generatedAt))
}

func TestWriteBenchmarkReport(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "result.xlsx")
	report := benchmarkReport{
		GeneratedAt: time.Date(2026, 9, 5, 11, 12, 13, 0, time.UTC),
		Inputs:      []benchmarkInput{{Path: "/data/recording.edf", Bytes: 10_000}},
		BlockMS:     10_000,
		AutoBlock:   true,
		Modes:       "lz4,best",
		Results: []benchmarkResult{
			{Source: "/data/recording.edf", SourceBytes: 10_000, Mode: "lz4", EDBBytes: 4_000, PayloadBytes: 3_500, RawBytes: 9_000, ImportDuration: 1200 * time.Millisecond, DecodeDuration: 30 * time.Millisecond, WindowDurationMS: 30_000, Algorithms: "block=30000ms, lz4:10", AlgorithmCounts: map[uint8]int{0x10: 8, 0x01: 2}},
			{Source: "/data/recording.edf", SourceBytes: 10_000, Mode: "best", ImportDuration: 2 * time.Second, Err: errors.New("encode failed")},
		},
	}
	require.NoError(t, writeBenchmarkReport(path, report))
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0644), info.Mode().Perm())

	book, err := excelize.OpenFile(path)
	require.NoError(t, err)
	defer book.Close()
	require.Equal(t, "EEGDB Compression Benchmark", cellValue(t, book, "A1"))
	require.Equal(t, "1", cellValue(t, book, "B4"))
	require.Equal(t, "10000", cellValue(t, book, "B5"))
	require.Equal(t, "/data/recording.edf", cellValue(t, book, "A13"))
	require.Equal(t, "lz4", cellValue(t, book, "B13"))
	require.Equal(t, "OK", cellValue(t, book, "C13"))
	require.Equal(t, "0.4", cellValue(t, book, "F13"))
	require.Equal(t, "30000", cellValue(t, book, "L13"))
	require.Equal(t, "ERROR", cellValue(t, book, "C14"))
	require.Equal(t, "encode failed", cellValue(t, book, "N14"))
	require.Equal(t, "delta", cellValueOnSheet(t, book, algorithmSheet, "C2"))
	require.Equal(t, "2", cellValueOnSheet(t, book, algorithmSheet, "E2"))
	require.Equal(t, "0.2", cellValueOnSheet(t, book, algorithmSheet, "F2"))
	require.Equal(t, "/data/recording.edf", cellValueOnSheet(t, book, inputSheet, "A2"))
}

func cellValue(t *testing.T, book *excelize.File, cell string) string {
	return cellValueOnSheet(t, book, reportSheet, cell)
}

func cellValueOnSheet(t *testing.T, book *excelize.File, sheet, cell string) string {
	t.Helper()
	value, err := book.GetCellValue(sheet, cell, excelize.Options{RawCellValue: true})
	require.NoError(t, err)
	return value
}
