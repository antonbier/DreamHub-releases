#!/usr/bin/env python3
"""Put a short license header into DreamHub's own source files, or check that they have one.

    scripts/spdx-headers.py --check [paths...]   list the files without a header, exit 1 when there are any
    scripts/spdx-headers.py --write [paths...]   add the header (idempotent: a file that has one is left alone)

The header is two lines (the SPDX identifier, and the copyright with a pointer to NOTICE, which holds the
additional terms of GPL section 7). It goes after a shebang and a Python coding line, and a blank line
separates it from the code, so it is never taken for a Go package comment.

Only git-tracked files of the kinds below are looked at. Left alone: generated files ("Code generated",
"DO NOT EDIT"), third-party and built files (libav, vendored code, node_modules, test data and golden files,
the website, spikes), and type definition files. Files that a test compares byte for byte with another file
are Markdown and not touched at all. Not run over the tree yet: five sessions edit it at once, so the run
(`--write`, then the test suites) is left for the end of the release work.
"""
import os
import re
import subprocess
import sys

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), ".."))
LINE1 = "SPDX-License-Identifier: GPL-3.0-only"
LINE2 = "Copyright (C) 2026 antonbier. Additional terms under GPLv3 section 7: see NOTICE."
SLASH = {".go", ".ts", ".mjs", ".cjs", ".js"}
HASH = {".py", ".sh"}
SKIP = [
    r"^frontend/public/libav/", r"(^|/)node_modules/", r"(^|/)testdata/", r"(^|/)golden/", r"^website/", r"^spikes/",
    r"^docs/", r"\.d\.ts$", r"\.min\.js$", r"^backend/internal/webui/dist/", r"^frontend/tmp-", r"^extensions/ewelink/ewelink$",
    r"^backend/internal/api/openapi\.json$",
]
GENERATED = re.compile(r"Code generated|DO NOT EDIT|@generated", re.I)


def tracked(paths):
    out = subprocess.run(["git", "ls-files", "--"] + (paths or []), cwd=ROOT, check=True, capture_output=True, text=True).stdout
    return [p for p in out.split("\n") if p]


def wanted(path):
    ext = os.path.splitext(path)[1]
    if ext not in SLASH | HASH | {".vue"} or any(re.search(s, path) for s in SKIP):
        return False
    return True


def has_header(text):
    return "SPDX-License-Identifier" in "\n".join(text.split("\n")[:8])


def add_header(path, text):
    """-> new text, or None when the file stays as it is."""
    ext = os.path.splitext(path)[1]
    if has_header(text) or GENERATED.search("\n".join(text.split("\n")[:12])):
        return None
    eol = "\r\n" if "\r\n" in text[:2000] else "\n"
    lines = text.split(eol)
    if ext == ".vue":
        head = ["<!-- " + LINE1 + " -->", "<!-- " + LINE2 + " -->"]
        return eol.join(head + lines)
    comment = "//" if ext in SLASH else "#"
    head = [f"{comment} {LINE1}", f"{comment} {LINE2}"]
    keep = 0
    if lines and lines[0].startswith("#!"):
        keep = 1
    if ext == ".py":  # a coding line (Python 2.7) must stay in the first two lines
        while keep < min(len(lines), 2) and re.match(r"^#.*coding[:=]", lines[keep]):
            keep += 1
    rest = lines[keep:]
    if ext in SLASH and ext != ".go" and rest and rest[0].startswith("/*!"):
        pass  # a license banner of its own: still ours first
    sep = [""] if rest and rest[0] != "" and ext != ".py" else ([""] if rest and rest[0] != "" else [])
    return eol.join(lines[:keep] + head + sep + rest)


def main():
    args = [a for a in sys.argv[1:] if not a.startswith("--")]
    mode = "--write" if "--write" in sys.argv else "--check" if "--check" in sys.argv else None
    if mode is None:
        sys.exit(__doc__)
    missing = []
    for rel in tracked(args):
        if not wanted(rel):
            continue
        p = os.path.join(ROOT, rel)
        try:
            text = open(p, encoding="utf-8", newline="").read()
        except (UnicodeDecodeError, OSError):
            continue
        new = add_header(rel, text)
        if new is None:
            continue
        missing.append(rel)
        if mode == "--write":
            open(p, "w", encoding="utf-8", newline="").write(new)
    for m in missing:
        print(m)
    print(f"{len(missing)} file(s) {'changed' if mode == '--write' else 'without a header'}", file=sys.stderr)
    sys.exit(1 if missing and mode == "--check" else 0)


if __name__ == "__main__":
    main()
