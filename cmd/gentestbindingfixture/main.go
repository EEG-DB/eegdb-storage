// Command gentestbindingfixture creates a small BDF+ fixture for binding CI.
package main

import (
	"fmt"
	"os"
	"path/filepath"

	edffixture "github.com/EEG-DB/eegdb-storage/internal/testfixture/edf"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintf(os.Stderr, "usage: %s OUTPUT_DIRECTORY\n", os.Args[0])
		os.Exit(2)
	}
	directory, err := filepath.Abs(os.Args[1])
	if err != nil {
		fmt.Fprintf(os.Stderr, "resolve output directory: %v\n", err)
		os.Exit(1)
	}
	if err := os.MkdirAll(directory, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "create output directory: %v\n", err)
		os.Exit(1)
	}
	path, err := edffixture.CreateMisnamedBDFAsEDF(directory)
	if err != nil {
		fmt.Fprintf(os.Stderr, "create binding fixture: %v\n", err)
		os.Exit(1)
	}
	fmt.Println(path)
}
