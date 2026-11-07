#!/usr/bin/env python3
"""Fail when a public C header declaration is missing from the native library."""

from pathlib import Path
import re
import subprocess
import sys


def main() -> int:
    if len(sys.argv) not in (3, 4):
        print(f"usage: {sys.argv[0]} HEADER LIBRARY [TEST_SOURCE]", file=sys.stderr)
        return 2
    header, library = map(Path, sys.argv[1:3])
    declarations = set(re.findall(
        r"\b(eegdb_(?:storage|edb)_[A-Za-z0-9_]+)\s*\(",
        header.read_text(encoding="utf-8"),
    ))
    output = subprocess.run(
        ["nm", "-g", str(library)], check=True, text=True,
        stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
    ).stdout
    exports = set(re.findall(r"\b_?(eegdb_(?:storage|edb)_[A-Za-z0-9_]+)\b", output))
    missing = sorted(declarations - exports)
    if missing:
        print("public C API declarations missing from library:", file=sys.stderr)
        print("\n".join(f"  {name}" for name in missing), file=sys.stderr)
        return 1
    if not declarations:
        print("no public C API declarations found", file=sys.stderr)
        return 1
    if len(sys.argv) == 4:
        test_source = Path(sys.argv[3]).read_text(encoding="utf-8")
        calls = set(re.findall(
            r"\b(eegdb_(?:storage|edb)_[A-Za-z0-9_]+)\s*\(", test_source,
        ))
        untested = sorted(declarations - calls)
        if untested:
            print("public C APIs not called by the runtime test:", file=sys.stderr)
            print("\n".join(f"  {name}" for name in untested), file=sys.stderr)
            return 1
    print(f"C API surface check passed: {len(declarations)} public functions exported")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
