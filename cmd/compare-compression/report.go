package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"
)

const reportSheet = "Summary"
const algorithmSheet = "Algorithms"
const inputSheet = "Inputs"

type benchmarkReport struct {
	GeneratedAt time.Time
	Inputs      []benchmarkInput
	BlockMS     uint32
	AutoBlock   bool
	KeepOutputs bool
	Modes       string
	Results     []benchmarkResult
}

type jsonBenchmarkResult struct {
	Source          string        `json:"source"`
	Mode            string        `json:"mode"`
	Status          string        `json:"status"`
	EDBBytes        int64         `json:"edb_bytes"`
	SourceBytes     int64         `json:"source_bytes"`
	EDBSourceRatio  float64       `json:"edb_source_ratio"`
	PayloadBytes    uint64        `json:"payload_bytes"`
	RawBytes        uint64        `json:"raw_bytes"`
	PayloadRawRatio float64       `json:"payload_raw_ratio"`
	ImportMillis    float64       `json:"import_millis"`
	DecodeCh0Millis float64       `json:"decode_ch0_millis"`
	ActualBlockMS   uint32        `json:"actual_block_ms"`
	Algorithms      string        `json:"algorithms"`
	AlgorithmCounts map[uint8]int `json:"algorithm_counts"`
	Error           string        `json:"error,omitempty"`
}

type jsonBenchmarkReport struct {
	GeneratedAt string                `json:"generated_at"`
	Inputs      []benchmarkInput      `json:"inputs"`
	BlockMS     uint32                `json:"requested_block_ms"`
	Modes       string                `json:"modes"`
	Results     []jsonBenchmarkResult `json:"results"`
}

func writeJSONBenchmarkReport(path string, report benchmarkReport) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("create JSON report directory: %w", err)
	}
	results := make([]jsonBenchmarkResult, 0, len(report.Results))
	for _, result := range report.Results {
		row := jsonBenchmarkResult{
			Source: result.Source, Mode: result.Mode, Status: "OK", EDBBytes: result.EDBBytes,
			SourceBytes: result.SourceBytes, EDBSourceRatio: safeRatio(result.EDBBytes, result.SourceBytes),
			PayloadBytes: result.PayloadBytes, RawBytes: result.RawBytes,
			PayloadRawRatio: safeRatio(int64(result.PayloadBytes), int64(result.RawBytes)),
			ImportMillis:    float64(result.ImportDuration.Microseconds()) / 1000,
			DecodeCh0Millis: float64(result.DecodeDuration.Microseconds()) / 1000,
			ActualBlockMS:   result.WindowDurationMS, Algorithms: result.Algorithms,
			AlgorithmCounts: result.AlgorithmCounts,
		}
		if result.Err != nil {
			row.Status = "ERROR"
			row.Error = result.Err.Error()
		}
		results = append(results, row)
	}
	payload, err := json.MarshalIndent(jsonBenchmarkReport{
		GeneratedAt: report.GeneratedAt.Format(time.RFC3339Nano), Inputs: report.Inputs,
		BlockMS: report.BlockMS, Modes: report.Modes, Results: results,
	}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode JSON report: %w", err)
	}
	payload = append(payload, '\n')
	if err := os.WriteFile(path, payload, 0644); err != nil {
		return fmt.Errorf("write JSON report: %w", err)
	}
	return nil
}

func safeRatio(numerator, denominator int64) float64 {
	if denominator == 0 {
		return 0
	}
	return float64(numerator) / float64(denominator)
}

func benchmarkReportPath(configured string, inputs []benchmarkInput, generatedAt time.Time) string {
	if configured != "" {
		if !strings.EqualFold(filepath.Ext(configured), ".xlsx") {
			configured += ".xlsx"
		}
		return configured
	}
	name := fmt.Sprintf("%d-files", len(inputs))
	if len(inputs) == 1 {
		name = safeName(strings.TrimSuffix(filepath.Base(inputs[0].Path), filepath.Ext(inputs[0].Path)))
	}
	return filepath.Join("benchmark-results", fmt.Sprintf("%s-%s.xlsx", generatedAt.Format("20060102-150405.000"), name))
}

func writeBenchmarkReport(path string, report benchmarkReport) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("create report directory: %w", err)
	}
	book := excelize.NewFile()
	defer book.Close()
	if err := book.SetSheetName("Sheet1", reportSheet); err != nil {
		return err
	}

	set := func(cell string, value any) error {
		return book.SetCellValue(reportSheet, cell, value)
	}
	metadata := [][2]any{
		{"Generated at", report.GeneratedAt.Format(time.RFC3339Nano)},
		{"Input files", len(report.Inputs)},
		{"Total source bytes", totalInputBytes(report.Inputs)},
		{"Requested block ms", report.BlockMS},
		{"Automatic block", report.AutoBlock},
		{"Keep EDB outputs", report.KeepOutputs},
		{"Modes", report.Modes},
		{"Go / platform", fmt.Sprintf("%s / %s/%s / %d CPUs", runtime.Version(), runtime.GOOS, runtime.GOARCH, runtime.NumCPU())},
	}
	if err := set("A1", "EEGDB Compression Benchmark"); err != nil {
		return err
	}
	if err := book.MergeCell(reportSheet, "A1", "N1"); err != nil {
		return err
	}
	for index, entry := range metadata {
		row := index + 3
		if err := set(fmt.Sprintf("A%d", row), entry[0]); err != nil {
			return err
		}
		if err := set(fmt.Sprintf("B%d", row), entry[1]); err != nil {
			return err
		}
	}

	const headerRow = 12
	headers := []string{"Source", "Mode", "Status", "EDB bytes", "EDB MB", "EDB/source", "Payload bytes", "Raw bytes", "Payload/raw", "Import ms", "Decode ch0 ms", "Actual block ms", "Algorithms", "Error"}
	for column, header := range headers {
		cell, _ := excelize.CoordinatesToCellName(column+1, headerRow)
		if err := set(cell, header); err != nil {
			return err
		}
	}
	for index, result := range report.Results {
		row := headerRow + index + 1
		status, errText := "OK", ""
		if result.Err != nil {
			status, errText = "ERROR", result.Err.Error()
		}
		values := []any{
			result.Source, result.Mode, status, result.EDBBytes, float64(result.EDBBytes) / 1e6,
			ratio(result.EDBBytes, result.SourceBytes), result.PayloadBytes, result.RawBytes,
			ratioUint64(result.PayloadBytes, result.RawBytes), float64(result.ImportDuration.Microseconds()) / 1000,
			float64(result.DecodeDuration.Microseconds()) / 1000, result.WindowDurationMS, result.Algorithms, errText,
		}
		for column, value := range values {
			cell, _ := excelize.CoordinatesToCellName(column+1, row)
			if err := set(cell, value); err != nil {
				return err
			}
		}
	}
	if err := styleBenchmarkReport(book, len(report.Results)); err != nil {
		return err
	}
	if err := writeAlgorithmSheet(book, report.Results); err != nil {
		return err
	}
	if err := writeInputSheet(book, report.Inputs); err != nil {
		return err
	}
	if err := book.SaveAs(path); err != nil {
		return fmt.Errorf("save workbook: %w", err)
	}
	if err := os.Chmod(path, 0644); err != nil {
		return fmt.Errorf("set workbook permissions: %w", err)
	}
	return nil
}

func writeAlgorithmSheet(book *excelize.File, results []benchmarkResult) error {
	if _, err := book.NewSheet(algorithmSheet); err != nil {
		return err
	}
	headers := []string{"Source", "Mode", "Algorithm", "Wire code", "Chunks", "Share"}
	for column, header := range headers {
		cell, _ := excelize.CoordinatesToCellName(column+1, 1)
		if err := book.SetCellValue(algorithmSheet, cell, header); err != nil {
			return err
		}
	}
	row := 2
	for _, result := range results {
		codes := make([]int, 0, len(result.AlgorithmCounts))
		total := 0
		for code, count := range result.AlgorithmCounts {
			codes = append(codes, int(code))
			total += count
		}
		sort.Ints(codes)
		for _, code := range codes {
			count := result.AlgorithmCounts[uint8(code)]
			values := []any{result.Source, result.Mode, algoName(uint8(code)), fmt.Sprintf("0x%02x", code), count, ratio(int64(count), int64(total))}
			for column, value := range values {
				cell, _ := excelize.CoordinatesToCellName(column+1, row)
				if err := book.SetCellValue(algorithmSheet, cell, value); err != nil {
					return err
				}
			}
			row++
		}
	}
	headerStyle, err := book.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "FFFFFF"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"4472C4"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center"},
	})
	if err != nil {
		return err
	}
	percentStyle, err := book.NewStyle(&excelize.Style{NumFmt: 10})
	if err != nil {
		return err
	}
	if err := book.SetCellStyle(algorithmSheet, "A1", "F1", headerStyle); err != nil {
		return err
	}
	if row > 2 {
		if err := book.SetCellStyle(algorithmSheet, "F2", fmt.Sprintf("F%d", row-1), percentStyle); err != nil {
			return err
		}
		if err := book.AutoFilter(algorithmSheet, fmt.Sprintf("A1:F%d", row-1), nil); err != nil {
			return err
		}
	}
	for column, width := range map[string]float64{"A": 42, "B": 14, "C": 22, "D": 12, "E": 14, "F": 12} {
		if err := book.SetColWidth(algorithmSheet, column, column, width); err != nil {
			return err
		}
	}
	return book.SetPanes(algorithmSheet, &excelize.Panes{Freeze: true, Split: false, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})
}

func writeInputSheet(book *excelize.File, inputs []benchmarkInput) error {
	if _, err := book.NewSheet(inputSheet); err != nil {
		return err
	}
	rows := [][]any{{"Source", "Source bytes", "Source MB"}}
	for _, input := range inputs {
		rows = append(rows, []any{input.Path, input.Bytes, float64(input.Bytes) / 1e6})
	}
	for rowIndex, row := range rows {
		for column, value := range row {
			cell, _ := excelize.CoordinatesToCellName(column+1, rowIndex+1)
			if err := book.SetCellValue(inputSheet, cell, value); err != nil {
				return err
			}
		}
	}
	headerStyle, err := book.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true, Color: "FFFFFF"},
		Fill: excelize.Fill{Type: "pattern", Color: []string{"4472C4"}, Pattern: 1},
	})
	if err != nil {
		return err
	}
	decimalStyle, err := book.NewStyle(&excelize.Style{NumFmt: 2})
	if err != nil {
		return err
	}
	if err := book.SetCellStyle(inputSheet, "A1", "C1", headerStyle); err != nil {
		return err
	}
	if len(inputs) > 0 {
		lastRow := len(inputs) + 1
		if err := book.SetCellStyle(inputSheet, "C2", fmt.Sprintf("C%d", lastRow), decimalStyle); err != nil {
			return err
		}
		if err := book.AutoFilter(inputSheet, fmt.Sprintf("A1:C%d", lastRow), nil); err != nil {
			return err
		}
	}
	if err := book.SetColWidth(inputSheet, "A", "A", 60); err != nil {
		return err
	}
	if err := book.SetColWidth(inputSheet, "B", "C", 18); err != nil {
		return err
	}
	return book.SetPanes(inputSheet, &excelize.Panes{Freeze: true, Split: false, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})
}

func styleBenchmarkReport(book *excelize.File, resultCount int) error {
	titleStyle, err := book.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Size: 16, Color: "FFFFFF"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"1F4E78"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
	})
	if err != nil {
		return err
	}
	headerStyle, err := book.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "FFFFFF"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"4472C4"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
	})
	if err != nil {
		return err
	}
	decimalStyle, err := book.NewStyle(&excelize.Style{NumFmt: 2})
	if err != nil {
		return err
	}
	percentStyle, err := book.NewStyle(&excelize.Style{NumFmt: 10})
	if err != nil {
		return err
	}
	if err := book.SetCellStyle(reportSheet, "A1", "N1", titleStyle); err != nil {
		return err
	}
	if err := book.SetCellStyle(reportSheet, "A12", "N12", headerStyle); err != nil {
		return err
	}
	if resultCount > 0 {
		lastRow := 12 + resultCount
		if err := book.SetCellStyle(reportSheet, "E13", fmt.Sprintf("E%d", lastRow), decimalStyle); err != nil {
			return err
		}
		if err := book.SetCellStyle(reportSheet, "F13", fmt.Sprintf("F%d", lastRow), percentStyle); err != nil {
			return err
		}
		if err := book.SetCellStyle(reportSheet, "I13", fmt.Sprintf("I%d", lastRow), percentStyle); err != nil {
			return err
		}
		if err := book.SetCellStyle(reportSheet, "J13", fmt.Sprintf("K%d", lastRow), decimalStyle); err != nil {
			return err
		}
		if err := book.AutoFilter(reportSheet, fmt.Sprintf("A12:N%d", lastRow), nil); err != nil {
			return err
		}
	}
	for column, width := range map[string]float64{"A": 42, "B": 14, "C": 10, "D": 16, "E": 12, "F": 14, "G": 16, "H": 16, "I": 14, "J": 13, "K": 15, "L": 16, "M": 52, "N": 42} {
		if err := book.SetColWidth(reportSheet, column, column, width); err != nil {
			return err
		}
	}
	if err := book.SetRowHeight(reportSheet, 1, 26); err != nil {
		return err
	}
	return book.SetPanes(reportSheet, &excelize.Panes{Freeze: true, Split: false, YSplit: 12, TopLeftCell: "A13", ActivePane: "bottomLeft"})
}

func ratio(numerator, denominator int64) float64 {
	if denominator <= 0 {
		return 0
	}
	return float64(numerator) / float64(denominator)
}

func ratioUint64(numerator, denominator uint64) float64 {
	if denominator == 0 {
		return 0
	}
	return float64(numerator) / float64(denominator)
}

func totalInputBytes(inputs []benchmarkInput) int64 {
	var total int64
	for _, input := range inputs {
		total += input.Bytes
	}
	return total
}
