// paper-edb-query runs the same sample-index query manifest as paper_hdf5.py.
package main

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"slices"
	"sort"
	"time"

	"github.com/eegdb/eegdb-storage/internal/domain"
	"github.com/eegdb/eegdb-storage/internal/sstable"
)

type querySlice struct {
	ChannelID uint16 `json:"channel_id"`
	Start     uint64 `json:"start"`
	End       uint64 `json:"end"`
	SHA256    string `json:"sha256"`
}

type query struct {
	ID            string       `json:"id"`
	Group         string       `json:"group"`
	WindowSeconds int          `json:"window_seconds"`
	Slices        []querySlice `json:"slices"`
}

type manifest struct {
	Version     int     `json:"version"`
	SampleBytes int     `json:"sample_bytes"`
	Queries     []query `json:"queries"`
}

type groupKey struct {
	Group   string
	Seconds int
}

func hash16(values []int16) string {
	bytes := make([]byte, len(values)*2)
	for i, value := range values {
		binary.LittleEndian.PutUint16(bytes[2*i:], uint16(value))
	}
	sum := sha256.Sum256(bytes)
	return hex.EncodeToString(sum[:])
}

func hash24(values []int32) string {
	bytes := make([]byte, len(values)*4)
	for i, value := range values {
		binary.LittleEndian.PutUint32(bytes[4*i:], uint32(value))
	}
	sum := sha256.Sum256(bytes)
	return hex.EncodeToString(sum[:])
}

func runQuery(reader *sstable.Reader, types map[uint16]uint8, q query, verify bool) (time.Duration, error) {
	type result struct {
		values16 []int16
		values24 []int32
	}
	values := make([]result, len(q.Slices))
	begin := time.Now()
	for i, part := range q.Slices {
		switch types[part.ChannelID] {
		case domain.DataTypeADC_RAW_INT16:
			got, err := reader.ReadChannelByIndex(part.ChannelID, part.Start, part.End)
			if err != nil {
				return 0, err
			}
			values[i].values16 = got
		case domain.DataTypeADC_RAW_INT24:
			got, err := reader.ReadChannelInt24ByIndex(part.ChannelID, part.Start, part.End)
			if err != nil {
				return 0, err
			}
			values[i].values24 = got
		default:
			return 0, fmt.Errorf("unsupported channel %d data type", part.ChannelID)
		}
	}
	duration := time.Since(begin)
	if verify {
		for i, part := range q.Slices {
			got := ""
			if types[part.ChannelID] == domain.DataTypeADC_RAW_INT16 {
				if len(values[i].values16) != int(part.End-part.Start) {
					return 0, fmt.Errorf("query %s returned wrong length for channel %d", q.ID, part.ChannelID)
				}
				got = hash16(values[i].values16)
			} else {
				if len(values[i].values24) != int(part.End-part.Start) {
					return 0, fmt.Errorf("query %s returned wrong length for channel %d", q.ID, part.ChannelID)
				}
				got = hash24(values[i].values24)
			}
			if got != part.SHA256 {
				return 0, fmt.Errorf("query %s hash mismatch for channel %d", q.ID, part.ChannelID)
			}
		}
	}
	return duration, nil
}

func main() {
	file := flag.String("edb", "", "input .edb file")
	queries := flag.String("queries", "", "shared JSON query manifest")
	output := flag.String("output", "", "JSON report path")
	flag.Parse()
	if *file == "" || *queries == "" || *output == "" {
		flag.Usage()
		os.Exit(2)
	}
	if err := execute(*file, *queries, *output); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func execute(file, queries, output string) error {
	data, err := os.ReadFile(queries)
	if err != nil {
		return err
	}
	var plan manifest
	if err := json.Unmarshal(data, &plan); err != nil {
		return err
	}
	if plan.Version != 1 || (plan.SampleBytes != 2 && plan.SampleBytes != 3) || len(plan.Queries) == 0 {
		return fmt.Errorf("invalid query manifest")
	}
	reader, err := sstable.NewReader(file)
	if err != nil {
		return err
	}
	defer reader.Close()
	types := map[uint16]uint8{}
	for _, channel := range reader.Channels() {
		types[channel.ChannelID] = channel.DataType
	}
	// Warm each workload, so the first measured query is not also its first read.
	warmed := map[groupKey]int{}
	for _, q := range plan.Queries {
		key := groupKey{q.Group, q.WindowSeconds}
		if warmed[key] < 32 {
			if _, err := runQuery(reader, types, q, true); err != nil {
				return err
			}
			warmed[key]++
		}
	}
	durations := map[groupKey][]time.Duration{}
	for _, q := range plan.Queries {
		duration, err := runQuery(reader, types, q, true)
		if err != nil {
			return err
		}
		key := groupKey{q.Group, q.WindowSeconds}
		durations[key] = append(durations[key], duration)
	}
	keys := make([]groupKey, 0, len(durations))
	for key := range durations {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].Group != keys[j].Group {
			return keys[i].Group < keys[j].Group
		}
		return keys[i].Seconds < keys[j].Seconds
	})
	rows := make([]map[string]any, 0, len(keys))
	for _, key := range keys {
		values := durations[key]
		slices.Sort(values)
		median := float64(values[len(values)/2]) / 1000
		if len(values)%2 == 0 {
			median = (float64(values[len(values)/2-1]) + float64(values[len(values)/2])) / 2000
		}
		rows = append(rows, map[string]any{
			"group": key.Group, "window_seconds": key.Seconds, "queries": len(values),
			"p50_us": median,
			"p95_us": float64(values[(len(values)*95+99)/100-1]) / 1000,
		})
	}
	info, err := os.Stat(file)
	if err != nil {
		return err
	}
	report := map[string]any{"edb": file, "edb_B": info.Size(), "queries_file": queries,
		"query_results": rows, "round_trip": true}
	encoded, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(output, append(encoded, '\n'), 0644)
}
