# -*- coding: utf-8 -*-
# The new TV modules must be readable by Python 2.7 (the box) and the words of
# the TV screens must be in every catalogue.
from __future__ import unicode_literals
import glob
import io
import os
import re
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
SRC = os.path.join(HERE, "..", "src")
sys.path.insert(0, SRC)

# Every TV module (S1.2 on); the older launcher files are not part of this check.
TV_FILES = ["skinfonts.py", "playconfig.py", "net.py", "piconset.py", "memguard.py", "images.py", "keys.py", "texts.py", "facts.py", "tvscreen.py", "observer.py"]
# Also read by the box, but older than the TV work: checked for syntax only.
SYNTAX_ONLY = ["plugin.py"]


def tv_sources():
    files = [os.path.join(SRC, f) for f in TV_FILES]
    for sub in ("blocks", "pages"):
        files += sorted(glob.glob(os.path.join(SRC, sub, "*.py")))
    return files


FORBIDDEN = [
    (re.compile(r"""(?<![\w])[fF][rR]?(?:"|')"""), "an f-string"),
    (re.compile(r"\basync\s+(def|with|for)\b"), "async"),
    (re.compile(r"\bawait\s"), "await"),
    (re.compile(r"\)\s*->"), "a return annotation"),
    (re.compile(r"^\s*(?:def .*\(.*\w\s*:\s*[A-Za-z_\[\]\.]+\s*(?:=[^,)]*)?[,)])"), "an argument annotation"),
    (re.compile(r"^\s*\w+\s*:\s*[A-Za-z_][\w\[\], \.]*\s*=\s"), "a variable annotation"),
    (re.compile(r"\bnonlocal\b"), "nonlocal"),
    (re.compile(r"\byield from\b"), "yield from"),
    (re.compile(r"print\s*\([^)]*\bend\s*="), "print(end=)"),
    (re.compile(r"\bf\"|\bf'"), "an f-string"),
    (re.compile(r"\*,\s*\w+\s*="), "a keyword-only argument"),
]


def code_lines(path):
    """{row: the code of that row} without comments; every string becomes ""."""
    import io
    import tokenize
    with io.open(path, "r", encoding="utf-8") as f:
        src = f.read()
    out = {}
    for kind, text, (row, _), _, _ in tokenize.generate_tokens(io.StringIO(src).readline):
        if kind in (tokenize.COMMENT, tokenize.NL, tokenize.NEWLINE, tokenize.INDENT, tokenize.DEDENT, tokenize.ENDMARKER):
            continue
        if kind == tokenize.STRING:
            # An f-string prefix is the thing to catch; keep it.
            prefix = re.match(r"[A-Za-z]*", text).group(0)
            text = prefix + '""'
        out[row] = (out.get(row, "") + " " + text).strip()
    return src, out


class Python2Readable(unittest.TestCase):
    def test_files_exist(self):
        for f in tv_sources():
            self.assertTrue(os.path.exists(f), f)

    def test_no_syntax_python_2_cannot_read(self):
        for path in tv_sources() + [os.path.join(SRC, f) for f in SYNTAX_ONLY]:
            src, lines = code_lines(path)
            if os.path.basename(path) not in SYNTAX_ONLY:
                self.assertIn("from __future__ import print_function", src, path)
            for no, line in sorted(lines.items()):
                for rx, what in FORBIDDEN:
                    # A string that merely mentions it ("-> ") is not code: look at the line without quoted text.
                    if rx.search(line):
                        self.fail("%s:%d uses %s: %s" % (os.path.basename(path), no, what, line.strip()))

    def test_the_check_itself_catches_what_it_should(self):
        for bad in ('x = f"a{b}"', "async def f():", "def f(a: int):", "def f() -> int:", "x: int = 3", "await g()"):
            self.assertTrue(any(rx.search(bad) for rx, _ in FORBIDDEN), bad)
        for good in ('x = "a -> b"', "def f(a, b=1):", "d = {1: 2}", "x = a if b else c", "lambda s: s"):
            bare = re.sub(r'"[^"\n]*"|\'[^\'\n]*\'', '""', good)
            self.assertFalse(any(rx.search(bare) for rx, _ in FORBIDDEN), good)

    def test_compiles_under_this_python(self):
        for path in tv_sources() + [os.path.join(SRC, f) for f in SYNTAX_ONLY]:
            with io.open(path, "rb") as f:  # bytes: a unicode source with a coding line is a SyntaxError on Python 2
                compile(f.read(), path, "exec")


class Reload(unittest.TestCase):
    def test_every_tv_module_is_in_the_development_reload_list(self):
        # S2.4: a module missing from plugin.TV_MODULES stayed old after a hot deploy.
        with io.open(os.path.join(SRC, "plugin.py"), encoding="utf-8") as f:
            src = f.read()
        block = src[src.index("TV_MODULES = ("):]
        block = block[:block.index("\n)")]
        listed = set(re.findall(r'"([\w.]+)"', block))
        names = set()
        for path in tv_sources():
            rel = os.path.relpath(path, SRC)[:-3].replace(os.sep, ".")
            if rel.split(".")[-1] != "__init__":
                names.add(rel)
        self.assertEqual(sorted(names - listed), [])

    def test_the_deploy_script_packs_every_top_level_tv_module(self):
        with io.open(os.path.join(HERE, "..", "dev", "deploy.sh"), encoding="utf-8") as f:
            line = [l for l in f if l.startswith("for f in net")][0]
        for f in TV_FILES:
            self.assertIn(" " + f[:-3] + " ", line.replace(";", " ") + " ", f)


class Catalogues(unittest.TestCase):
    def msgids(self, lang):
        with io.open(os.path.join(SRC, "locale", lang, "LC_MESSAGES", "DreamHub.po"), encoding="utf-8") as f:
            return set(re.findall(r'^msgid "(.*)"$', f.read(), re.M))

    def test_every_word_of_the_tv_screens_is_in_de_en_it(self):
        import texts
        ids = texts.msgids()
        self.assertTrue(ids)
        for lang in ("de", "en", "it"):
            have = self.msgids(lang)
            missing = [i for i in ids if i.replace("\\", "\\\\").replace('"', '\\"') not in have]
            self.assertEqual(missing, [], lang)

    def test_a_translated_word_differs_in_de_and_it_but_not_in_en(self):
        def pairs(lang):
            with io.open(os.path.join(SRC, "locale", lang, "LC_MESSAGES", "DreamHub.po"), encoding="utf-8") as f:
                return dict(re.findall(r'^msgid "(.*)"\nmsgstr "(.*)"$', f.read(), re.M))
        self.assertEqual(pairs("de")["Films"], "Filme")
        self.assertEqual(pairs("it")["Films"], "Film")
        self.assertEqual(pairs("en")["Films"], "Films")

    def test_an_unknown_code_is_shown_as_it_is(self):
        import texts
        self.assertEqual(texts.text("tv.page.mediathek"), "Library")
        self.assertEqual(texts.text("tv.page.future"), "tv.page.future")
        self.assertEqual(texts.text("tv.tab.films", lambda s: s.upper()), "FILMS")


if __name__ == "__main__":
    unittest.main()
