#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PYTHON_DIR="$ROOT_DIR/bindings/python"
NATIVE_DIR="$PYTHON_DIR/eegdb_storage/native"
OUTPUT_DIR="${1:-$ROOT_DIR/dist/python}"

mkdir -p "$NATIVE_DIR" "$OUTPUT_DIR"
trap 'rm -f "$NATIVE_DIR/libeegdb-storage.so" "$NATIVE_DIR/libeegdb-storage.h"' EXIT

cd "$ROOT_DIR"
CGO_ENABLED=1 go build -buildmode=c-shared \
  -o "$NATIVE_DIR/libeegdb-storage.so" ./bindings/native
python3 -m pip wheel --no-deps --wheel-dir "$OUTPUT_DIR" "$PYTHON_DIR"
