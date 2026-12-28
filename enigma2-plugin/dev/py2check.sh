#!/bin/sh
# Runs the plugin on a real CPython 2.7 (DreamOS runs it on 2.7.9) without a box:
#   1. py_compile of every file under src/
#   2. import of every module of plugin.TV_MODULES with the enigma2 stubs (tests/test_import_all.py)
#   3. the whole plugin test suite (tests/py2run.py: the same test files as `python3 -m unittest discover -s tests`)
#
#   enigma2-plugin/dev/py2check.sh                 # all three
#   enigma2-plugin/dev/py2check.sh -p 'test_n12*'  # only some test files (arguments go to `unittest discover`)
#
# PYTHON2 names the interpreter (default: the container's build). Exit status 0 only when all three steps pass.
PY2="${PYTHON2:-$(command -v python2 || command -v python2.7 || echo python2)}"
HERE="$(cd "$(dirname "$0")" && pwd)"
PLUGIN="$(dirname "$HERE")"

if [ ! -x "$PY2" ]; then
    echo "py2check: no Python 2.7 at $PY2 (set PYTHON2=/path/to/python2)" >&2
    exit 2
fi
"$PY2" -c 'import sys; sys.exit(0 if sys.version_info[:2] == (2, 7) else 1)' || { echo "py2check: $PY2 is not Python 2.7" >&2; exit 2; }
echo "py2check: $("$PY2" -V 2>&1)"

# Python 2 writes .pyc files next to the sources; one with the same mtime as a file that changed within the second would be stale.
find "$PLUGIN/src" "$PLUGIN/tests" -name '*.pyc' -delete
export PYTHONDONTWRITEBYTECODE=1
SCRATCH="$(mktemp -d)"
trap 'rm -rf "$SCRATCH"' EXIT
status=0

echo "== 1. py_compile src/ =="
PYTHONDONTWRITEBYTECODE=1 "$PY2" - "$PLUGIN/src" "$SCRATCH" <<'PYEOF' || status=1
import os, sys, py_compile
root, scratch = sys.argv[1], sys.argv[2]
n = bad = 0
for d, _, files in os.walk(root):
    for f in sorted(files):
        if f.endswith(".py"):
            n += 1
            try:
                py_compile.compile(os.path.join(d, f), cfile=os.path.join(scratch, "x.pyc"), doraise=True)
            except py_compile.PyCompileError as e:
                bad += 1
                print("FAILED: %s" % e.msg)
print("compiled %d files, %d failed" % (n - bad, bad))
sys.exit(1 if bad else 0)
PYEOF

echo "== 2. import of plugin.TV_MODULES =="
PYTHONDONTWRITEBYTECODE=1 "$PY2" "$PLUGIN/tests/py2run.py" -p 'test_import_all.py' > "$SCRATCH/import.log" 2>&1 || { status=1; cat "$SCRATCH/import.log"; }
grep -E "^(Ran |OK|FAILED)" "$SCRATCH/import.log"
"$PY2" - "$PLUGIN/src/plugin.py" <<'PYEOF'
import ast, sys
tree = ast.parse(open(sys.argv[1]).read())
for n in tree.body:
    if isinstance(n, ast.Assign) and getattr(n.targets[0], "id", "") == "TV_MODULES":
        print("TV_MODULES: %d modules" % len(ast.literal_eval(n.value)))
PYEOF

echo "== 3. test suite =="
PYTHONDONTWRITEBYTECODE=1 "$PY2" "$PLUGIN/tests/py2run.py" "$@" > "$SCRATCH/tests.log" 2>&1 || status=1
grep -E "^(FAIL|ERROR):" "$SCRATCH/tests.log"
grep -E "^(Ran |OK|FAILED)" "$SCRATCH/tests.log"
if [ "$status" = 0 ]; then
    echo "py2check: all green"
else
    echo "py2check: FAILED (the end of the test log follows)"
    tail -60 "$SCRATCH/tests.log"
fi
exit $status
