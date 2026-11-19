package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/klauspost/compress/zstd"
	"github.com/pierrec/lz4/v4"
)

type result struct {
	Input           string  `json:"input"`
	Output          string  `json:"output"`
	InputBytes      int     `json:"input_bytes"`
	CompressedBytes int     `json:"compressed_bytes"`
	ElapsedSeconds  float64 `json:"elapsed_seconds"`
}

func main() {
	outdir := flag.String("outdir", "", "output directory")
	algo := flag.String("algo", "zstd", "zstd, gzip, or lz4")
	flag.Parse()
	if *outdir == "" || flag.NArg() == 0 {
		fatal(fmt.Errorf("usage: file-compress -outdir DIR -algo zstd|gzip|lz4 FILE..."))
	}
	if err := os.MkdirAll(*outdir, 0755); err != nil {
		fatal(err)
	}
	var zenc *zstd.Encoder
	if *algo == "zstd" {
		var err error
		zenc, err = zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.EncoderLevelFromZstd(3)), zstd.WithEncoderConcurrency(1))
		if err != nil {
			fatal(err)
		}
		defer zenc.Close()
	} else if *algo != "gzip" && *algo != "lz4" {
		fatal(fmt.Errorf("unknown algorithm %q", *algo))
	}
	rows := make([]result, 0, flag.NArg())
	for _, input := range flag.Args() {
		data, err := os.ReadFile(input)
		if err != nil {
			fatal(err)
		}
		started := time.Now()
		var compressed []byte
		if zenc != nil {
			compressed = zenc.EncodeAll(data, nil)
		} else {
			var buf bytes.Buffer
			if *algo == "gzip" {
				writer, err := gzip.NewWriterLevel(&buf, gzip.DefaultCompression)
				if err != nil {
					fatal(err)
				}
				if _, err := writer.Write(data); err != nil {
					fatal(err)
				}
				if err := writer.Close(); err != nil {
					fatal(err)
				}
			} else {
				writer := lz4.NewWriter(&buf)
				if _, err := writer.Write(data); err != nil {
					fatal(err)
				}
				if err := writer.Close(); err != nil {
					fatal(err)
				}
			}
			compressed = buf.Bytes()
		}
		elapsed := time.Since(started).Seconds()
		output := filepath.Join(*outdir, filepath.Base(input)+"."+*algo)
		if err := os.WriteFile(output, compressed, 0644); err != nil {
			fatal(err)
		}
		rows = append(rows, result{input, output, len(data), len(compressed), elapsed})
	}
	if err := json.NewEncoder(os.Stdout).Encode(rows); err != nil {
		fatal(err)
	}
}

func fatal(err error) { fmt.Fprintln(os.Stderr, "file-compress:", err); os.Exit(1) }
