"""Verify local Markdown links, published SDK signatures and runnable examples."""
import argparse
import ast
import os
from pathlib import Path
import re
import subprocess
import sys
from tempfile import TemporaryDirectory
from urllib.parse import unquote, urlsplit

ROOT = Path(__file__).resolve().parents[1]
DOCS = ROOT / "docs"
FENCE = re.compile(r"^```(\w*)\n(.*?)^```[ \t]*$", re.M | re.S)


def signatures(language):
    key = language.lower()
    intro = f"# {language} API\n\n[中文说明](../zh-CN/{key}.md) · [English](../en/{key}.md)\n"
    groups = {}
    if language == "Python":
        tree = ast.parse((ROOT / "bindings/python/eegdb_storage/__init__.py").read_text())
        for cls in tree.body:
            if isinstance(cls, ast.ClassDef) and cls.name in ("Storage", "EDBFile"):
                methods = []
                for fn in cls.body:
                    if not isinstance(fn, ast.FunctionDef):
                        continue
                    args = ast.unparse(fn.args).removeprefix("self, ").removeprefix("self")
                    if fn.name == "__init__":
                        groups[cls.name] = [f"{cls.name}({args})"]
                    elif not fn.name.startswith("_"):
                        methods.append(f"{fn.name}({args})")
                groups[cls.name].extend(sorted(methods))
    else:
        for name in ("Store", "EDBReader"):
            output = subprocess.check_output(
                ["go", "doc", "-all", f"./pkg/storage.{name}"], cwd=ROOT, text=True
            )
            groups[name] = [line for line in output.splitlines() if line.startswith("func ")]
    for name, lines in groups.items():
        intro += f"\n## {name}\n\n" + "\n".join(f"- `{line}`" for line in lines) + "\n"
    return intro


def check_links():
    files = [*ROOT.glob("README*.md"), *DOCS.rglob("*.md"), *(ROOT / "test/bench").glob("README*.md"), *(ROOT / "bindings").glob("*/README*.md")]
    for path in files:
        source = FENCE.sub("", path.read_text())
        if DOCS / "en" in path.parents or path.name == "README.en.md":
            if re.search("[一-龥]", source.replace("[简体中文]", "")):
                raise SystemExit(f"Unexpected Chinese text in {path}")
        for link in re.findall(r"\]\(([^)]+)\)", source):
            url = urlsplit(link)
            if url.scheme or url.netloc:
                continue
            dest = path.parent / unquote(url.path) if url.path else path
            if not dest.exists():
                raise SystemExit(f"{path}: missing {link}")
            if url.fragment and dest.suffix == ".md":
                body = FENCE.sub("", dest.read_text())
                ids = set(re.findall(r'<a id="([^"]+)"', body))
                for title in re.findall(r"^#+ (.+)$", body, re.M):
                    ids.add(re.sub(r"[^\w -]", "", title.lower()).replace(" ", "-"))
                if unquote(url.fragment) not in ids:
                    raise SystemExit(f"{path}: missing anchor in {link}")
    print(f"Local links checked in {len(files)} files")


def run_examples():
    # Both languages share the same runnable blocks. Never run arbitrary shell snippets.
    tasks = []
    for path in sorted((DOCS / "en").glob("*.md")):
        tasks.extend((path, lang, code) for lang, code in FENCE.findall(path.read_text())
                     if lang in ("python", "go"))
    for filename, language in [("quickstart.md", "go"), ("RESEARCH.md", "python")]:
        path = DOCS / filename
        code = next(body for lang, body in FENCE.findall(path.read_text()) if lang == language)
        tasks.append((path, language, code))
    env = os.environ.copy()
    env["PYTHONPATH"] = os.pathsep.join(
        str(Path(p).resolve()) for p in env.get("PYTHONPATH", "").split(os.pathsep) if p
    )
    for path, lang, code in tasks:
        print(f"Running {path.relative_to(ROOT)}", flush=True)
        with TemporaryDirectory() as tmp:
            if lang == "python":
                subprocess.run([sys.executable, "-c", code], cwd=tmp, env=env, check=True)
            else:
                program = Path(tmp) / "main.go"
                program.write_text(code)
                result = subprocess.run(["go", "run", str(program)], cwd=ROOT, text=True,
                                        stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
                expected = "[1 2 3]" if path.name == "quickstart.md" else "6 6"
                if result.returncode or not any(line.endswith(expected) for line in result.stdout.splitlines()):
                    raise SystemExit(result.stdout)
    print(f"{len(tasks)} examples passed")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--update", action="store_true", help="refresh method indexes")
    parser.add_argument("--examples", action="store_true", help="execute trusted guide examples")
    args = parser.parse_args()
    for language in ("Python", "Go"):
        dest = DOCS / "reference" / (language.lower() + ".md")
        body = signatures(language)
        if args.update:
            dest.parent.mkdir(exist_ok=True)
            dest.write_text(body)
        elif not dest.exists() or dest.read_text() != body:
            raise SystemExit(f"Run python3 scripts/check_docs.py --update for {dest}")
    check_links()
    for lang in ("zh-CN", "en"):
        for path in (DOCS / lang).glob("*.md"):
            other = DOCS / ("en" if lang == "zh-CN" else "zh-CN") / path.name
            if f"../{'en' if lang == 'zh-CN' else 'zh-CN'}/{path.name}" not in path.read_text():
                raise SystemExit(f"Missing language switch in {path}")
            if not other.exists() or FENCE.findall(path.read_text()) != FENCE.findall(other.read_text()):
                raise SystemExit(f"Missing translation or divergent examples for {path}")
    if args.examples:
        run_examples()


if __name__ == "__main__":
    main()
