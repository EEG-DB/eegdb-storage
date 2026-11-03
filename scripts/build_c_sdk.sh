#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
output_dir="${1:-${repo_root}/dist/c}"
build_dir="$(mktemp -d)"
trap 'rm -rf "$build_dir"' EXIT

case "$(uname -s)" in
  Linux) ;;
  *) echo "C SDK packaging currently supports Linux only" >&2; exit 1 ;;
esac

mkdir -p "$output_dir"
cd "$repo_root"
go build -buildmode=c-shared -o "$build_dir/libeegdb-storage.so" ./bindings/native
cp "$build_dir/libeegdb-storage.so" "$build_dir/libeegdb-storage.h" "$output_dir/"
cp bindings/c/eegdb_storage.h "$output_dir/"

cc -std=c11 -Wall -Wextra -Werror -fPIC -shared \
  -I"$build_dir" -Ibindings/c \
  bindings/c/eegdb_storage.c \
  -L"$output_dir" -leegdb-storage \
  -Wl,-rpath,'$ORIGIN' \
  -o "$output_dir/libeegdb-storage-c.so"

echo "C SDK files written to $output_dir"
