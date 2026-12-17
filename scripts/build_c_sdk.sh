#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
output_dir="${1:-${repo_root}/dist/c}"
build_dir="$(mktemp -d)"
trap 'rm -rf "$build_dir"' EXIT

case "$(uname -s)" in
  Linux) LIB_EXT=so; SHARED_FLAGS=(-fPIC -shared); RPATH_FLAG='-Wl,-rpath,$ORIGIN' ;;
  Darwin) LIB_EXT=dylib; SHARED_FLAGS=(-dynamiclib); RPATH_FLAG='-Wl,-rpath,@loader_path' ;;
  *) echo "unsupported platform: $(uname -s)" >&2; exit 1 ;;
esac

mkdir -p "$output_dir"
cd "$repo_root"
native_lib="$build_dir/libeegdb-storage.$LIB_EXT"
wrapper_lib="$output_dir/libeegdb-storage-c.$LIB_EXT"
go build -buildmode=c-shared -o "$native_lib" ./bindings/native
if [[ "$LIB_EXT" == "dylib" ]]; then
  install_name_tool -id '@rpath/libeegdb-storage.dylib' "$native_lib"
fi
cp "$native_lib" "$build_dir/libeegdb-storage.h" "$output_dir/"
cp bindings/c/eegdb_storage.h LICENSE NOTICE COMMERCIAL_LICENSE.md "$output_dir/"
codec_dir="$(go list -m -f '{{.Dir}}' github.com/EEG-DB/eegdb-codec)"
cp "$codec_dir/internal/codec/format/wavpack/license.txt" "$output_dir/WAVPACK-LICENSE"
edflib_dir="$(go list -m -f '{{.Dir}}' github.com/eegdb/go-edflib)"
cp "$edflib_dir/LICENSE" "$output_dir/GO-EDFLIB-LICENSE"
sed -n '1,/^[[:space:]]*\*\//p' "$edflib_dir/edflib/edflib.h" > "$output_dir/EDFLIB-LICENSE"

cc -std=c11 -Wall -Wextra -Werror "${SHARED_FLAGS[@]}" \
  -I"$build_dir" -Ibindings/c \
  bindings/c/eegdb_storage.c \
  -L"$output_dir" -leegdb-storage "$RPATH_FLAG" \
  -o "$wrapper_lib"

echo "C SDK files written to $output_dir"
