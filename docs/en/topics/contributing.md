# Maintaining the guides

[简体中文](../../contributing.md)

Use matching filenames in both languages and link each new page from both indexes. Explain the task, inputs and prerequisites before giving a self-contained example, expected result, a common failure and a next step. Specify clock origin, units, bounds, types and setting lifetime. Keep implementation details and experiments in linked technical notes.

## Checks

Run from the repository root with Python 3.10+ and Go 1.25. Regenerate the shared signature indexes only when public methods change. The link check covers local inline Markdown links and simple heading anchors.

```bash
python3 scripts/check_docs.py --update
python3 scripts/check_docs.py
```

[Install the wheel](../install.md) and NumPy first. Review changes before running examples. The checker compares both language trees and runs one copy of each Python and Go example plus the first original Go program and Python freeze walkthrough. Shell commands and other legacy snippets are excluded.

```bash
python3 scripts/check_docs.py --examples
```
