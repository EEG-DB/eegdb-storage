#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
test_root="$(mktemp -d "${TMPDIR:-/tmp}/eegdb-c-sdk.XXXXXX")"
trap 'find "$test_root" -type f -delete; find "$test_root" -depth -type d -empty -delete' EXIT

if [[ -z "${EEGDB_REAL_EDF:-}" ]]; then
  EEGDB_REAL_EDF="$(cd "$repo_root" && go run ./cmd/gentestbindingfixture "$test_root/fixture")"
  export EEGDB_REAL_EDF
fi

"$repo_root/scripts/build_c_sdk.sh" "$test_root/lib"
case "$(uname -s)" in
  Darwin) c_library="$test_root/lib/libeegdb-storage-c.dylib" ;;
  Linux) c_library="$test_root/lib/libeegdb-storage-c.so" ;;
  *) echo "unsupported platform: $(uname -s)" >&2; exit 1 ;;
esac
python3 "$repo_root/scripts/check_c_api_surface.py" \
  "$repo_root/bindings/c/eegdb_storage.h" \
  "$c_library" "$repo_root/bindings/c/test.c"
cc -std=c11 -Wall -Wextra -Werror \
  -I"$test_root/lib" -I"$repo_root/bindings/c" \
  "$repo_root/bindings/c/example.c" \
  -L"$test_root/lib" -Wl,-rpath,"$test_root/lib" \
  -leegdb-storage-c -o "$test_root/example"

output="$("$test_root/example" "$test_root/database" 2>/dev/null)"
printf '%s\n' "$output"
case "$output" in
  *"samples 120 -30 42 7"*) ;;
  *) echo "C SDK smoke example did not return the expected samples" >&2; exit 1 ;;
esac

cc -std=c11 -Wall -Wextra -Werror -pthread \
  -I"$test_root/lib" -I"$repo_root/bindings/c" \
  "$repo_root/bindings/c/test.c" \
  -L"$test_root/lib" -Wl,-rpath,"$test_root/lib" \
  -leegdb-storage-c -o "$test_root/test"
"$test_root/test" "$test_root/test-database" 2>/dev/null

cmake -S "$repo_root/bindings/c" -B "$test_root/cmake-build" \
  -DEEGDB_STORAGE_NATIVE_DIR="$test_root/lib" \
  -DCMAKE_INSTALL_PREFIX="$test_root/install"
cmake --build "$test_root/cmake-build"
cmake --install "$test_root/cmake-build"

cc -std=c11 -Wall -Wextra -Werror \
  $(PKG_CONFIG_PATH="$test_root/install/lib/pkgconfig" \
    pkg-config --cflags eegdb-storage-c) \
  "$repo_root/bindings/c/example.c" \
  $(PKG_CONFIG_PATH="$test_root/install/lib/pkgconfig" \
    pkg-config --libs eegdb-storage-c) \
  -Wl,-rpath,"$test_root/install/lib" -o "$test_root/pkgconfig-example"
"$test_root/pkgconfig-example" "$test_root/pkgconfig-database" >/dev/null

consumer="$test_root/cmake-consumer"
mkdir -p "$consumer"
cat > "$consumer/CMakeLists.txt" <<'CMAKE'
cmake_minimum_required(VERSION 3.16)
project(eegdb_c_sdk_consumer C)
find_package(eegdb-storage-c CONFIG REQUIRED)
add_executable(example "${EEGDB_STORAGE_C_EXAMPLE}")
target_link_libraries(example PRIVATE eegdb::storage-c)
CMAKE
cmake -S "$consumer" -B "$consumer/build" \
  -DCMAKE_PREFIX_PATH="$test_root/install" \
  -DEEGDB_STORAGE_C_EXAMPLE="$repo_root/bindings/c/example.c"
cmake --build "$consumer/build"
"$consumer/build/example" "$test_root/cmake-database" >/dev/null
