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
RUN = re.compile(r"^<!-- run(?:: ([^\n]+))? -->\n" + FENCE.pattern, re.M | re.S)


def signatures(language):
    key = language.lower()
    intro = f"# {language} API\n\n[中文说明](../zh-CN/reference/{key}.md) · [English](../en/reference/{key}.md)\n"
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
    files = [
        *ROOT.glob("README*.md"),
        *DOCS.rglob("*.md"),
        *(ROOT / "test/bench").glob("README*.md"),
        *(ROOT / "bindings").glob("*/README*.md"),
    ]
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


def check_navigation(path, other):
    body = path.read_text()
    switch = Path(os.path.relpath(other, path.parent)).as_posix()
    if f"]({switch})" not in body:
        raise SystemExit(f"Missing language switch in {path}")
    if path.parent == ROOT:
        return body
    # Chapter indexes belong to their parent index. Other pages belong to their chapter.
    parent = path.parent.parent if path.name == "README.md" else path.parent
    index = parent / "README.md"
    if parent in (DOCS / "en", DOCS / "zh-CN"):
        index = ROOT / ("README.en.md" if parent.name == "en" else "README.md")
    link = path.relative_to(index.parent).as_posix()
    if not index.exists() or f"]({link})" not in FENCE.sub("", index.read_text()):
        raise SystemExit(f"Missing navigation link to {link} in {index}")
    return body


def check_translations():
    en, zh = DOCS / "en", DOCS / "zh-CN"
    pages = {p.relative_to(en) for p in en.rglob("*.md")}
    missing = pages ^ {p.relative_to(zh) for p in zh.rglob("*.md")}
    if missing:
        raise SystemExit(f"Unpaired documents: {sorted(map(str, missing))}")
    tasks = []
    for rel in [Path("README.md"), *sorted(pages)]:
        names = rel.parent.parts if rel.name == "README.md" else (*rel.parent.parts, rel.stem)
        for name in names:
            if not re.fullmatch(r"[a-z0-9]+(?:-[a-z0-9]+)*", name):
                raise SystemExit(f"Use lowercase names with hyphens: {rel}")
        if rel == Path("README.md"):
            english, chinese = ROOT / "README.en.md", ROOT / "README.md"
        else:
            english, chinese = en / rel, zh / rel
        a = check_navigation(english, chinese)
        b = check_navigation(chinese, english)
        examples = RUN.findall(a)
        if FENCE.findall(a) != FENCE.findall(b) or examples != RUN.findall(b):
            raise SystemExit(f"Divergent code or example markers in {rel}")
        for body in (a, b):
            if len(re.findall(r"^<!-- run", body, re.M)) != len(examples):
                raise SystemExit(f"Invalid example marker in {rel}")
        for expected, lang, code in examples:
            if (lang, bool(expected)) not in (("python", False), ("go", True)):
                raise SystemExit(f"Expected a Python example or Go with expected output in {rel}")
            tasks.append((english, lang, code, expected))
    if not tasks:
        raise SystemExit("No runnable examples found")
    print(f"{len(pages) + 1} bilingual page pairs checked")
    return tasks


def run_examples(tasks):
    # Only execute marked programs, once per translation pair.
    env = os.environ.copy()
    env["PYTHONPATH"] = os.pathsep.join(
        str(Path(p).resolve()) for p in env.get("PYTHONPATH", "").split(os.pathsep) if p
    )
    for path, lang, code, expected in tasks:
        print(f"Running {path.relative_to(ROOT)}", flush=True)
        with TemporaryDirectory() as tmp:
            if lang == "python":
                subprocess.run([sys.executable, "-c", code], cwd=tmp, env=env, check=True)
            else:
                program = Path(tmp) / "main.go"
                program.write_text(code)
                result = subprocess.run(["go", "run", str(program)], cwd=ROOT, text=True,
                                        stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
                if result.returncode or not any(line.endswith(expected) for line in result.stdout.splitlines()):
                    raise SystemExit(result.stdout)
    print(f"{len(tasks)} examples passed")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--update", action="store_true", help="refresh method indexes")
    parser.add_argument("--examples", action="store_true", help="execute trusted guide examples")
    args = parser.parse_args()
    for language in ("Python", "Go"):
        dest = DOCS / "generated" / (language.lower() + "-api.md")
        body = signatures(language)
        if args.update:
            dest.parent.mkdir(exist_ok=True)
            dest.write_text(body)
        elif not dest.exists() or dest.read_text() != body:
            raise SystemExit(f"Run python3 scripts/check_docs.py --update for {dest}")
    check_links()
    tasks = check_translations()
    if args.examples:
        run_examples(tasks)


if __name__ == "__main__":
    main()
