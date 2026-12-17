#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PYTHON_DIR="$ROOT_DIR/bindings/python"
OUTPUT_DIR="${1:-$ROOT_DIR/dist/python}"
case "$(uname -s)" in
  Darwin) PLATFORM=darwin; LIB_NAME=libeegdb-storage.dylib ;;
  Linux) PLATFORM=linux; LIB_NAME=libeegdb-storage.so ;;
  *) echo "unsupported platform: $(uname -s)" >&2; exit 1 ;;
esac

mkdir -p "$OUTPUT_DIR"
OUTPUT_DIR="$(cd "$OUTPUT_DIR" && pwd)"
BUILD_DIR="$(mktemp -d)"
trap 'rm -rf "$BUILD_DIR"' EXIT
PACKAGE_DIR="$BUILD_DIR/package"
NATIVE_DIR="$PACKAGE_DIR/eegdb_storage/native"
mkdir -p "$NATIVE_DIR"
cp "$PYTHON_DIR"/{README.md,pyproject.toml,setup.py} "$PACKAGE_DIR/"
cp "$PYTHON_DIR"/eegdb_storage/*.py "$PACKAGE_DIR/eegdb_storage/"
cp "$ROOT_DIR"/{LICENSE,NOTICE,COMMERCIAL_LICENSE.md} "$PACKAGE_DIR/"

cd "$ROOT_DIR"
if [[ "$PLATFORM" == "darwin" ]]; then
  for arch in arm64 amd64; do
    GOOS=darwin GOARCH="$arch" CGO_ENABLED=1 go build -buildmode=c-shared \
      -o "$BUILD_DIR/libeegdb-storage-$arch.dylib" ./bindings/native
    install_name_tool -id '@rpath/libeegdb-storage.dylib' \
      "$BUILD_DIR/libeegdb-storage-$arch.dylib"
  done
  lipo -create \
    "$BUILD_DIR/libeegdb-storage-arm64.dylib" \
    "$BUILD_DIR/libeegdb-storage-amd64.dylib" \
    -output "$NATIVE_DIR/$LIB_NAME"
else
  CGO_ENABLED=1 go build -buildmode=c-shared \
    -o "$NATIVE_DIR/$LIB_NAME" ./bindings/native
fi
CODEC_DIR="$(go list -m -f '{{.Dir}}' github.com/EEG-DB/eegdb-codec)"
cp "$CODEC_DIR/internal/codec/format/wavpack/license.txt" "$PACKAGE_DIR/WAVPACK-LICENSE"
edflib_dir="$(go list -m -f '{{.Dir}}' github.com/eegdb/go-edflib)"
cp "$edflib_dir/LICENSE" "$PACKAGE_DIR/GO-EDFLIB-LICENSE"
sed -n '1,/^[[:space:]]*\*\//p' "$edflib_dir/edflib/edflib.h" > "$PACKAGE_DIR/EDFLIB-LICENSE"
python3 -m pip wheel --no-deps --wheel-dir "$OUTPUT_DIR" "$PACKAGE_DIR"
