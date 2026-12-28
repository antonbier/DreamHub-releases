# -*- coding: utf-8 -*-
# Runs the plugin test suite under the box's Python 2.7 (dev/py2check.sh calls this; Python 3 does not need it).
#
# The plugin's screen words are native `str` on purpose (facts.native: bytes on 2, text on 3), while the tests write the same words as
# text. This runner compares the two as text: bytes that are valid UTF-8 are decoded before assertEqual / assertIn / assertNotIn
# compare them. Nothing else is relaxed: a value that is not UTF-8 stays bytes and stays unequal.
import os
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import compat  # noqa: E402,F401

if sys.version_info[0] != 2:
    raise SystemExit("py2run.py is for Python 2.7; use python3 -m unittest discover -s tests")


def norm(x):
    if isinstance(x, str):
        try:
            return x.decode("utf-8") if any(ord(c) > 127 for c in x) else x
        except UnicodeDecodeError:
            return x
    if isinstance(x, tuple):
        return tuple(norm(i) for i in x)
    if isinstance(x, list):
        return [norm(i) for i in x]
    if isinstance(x, dict):
        return dict((norm(k), norm(v)) for k, v in x.items())
    return x


def _wrap(name):
    orig = getattr(unittest.TestCase, name)

    def wrapped(self, a, b, *rest, **kw):
        return orig(self, norm(a), norm(b), *rest, **kw)
    wrapped.__name__ = name
    setattr(unittest.TestCase, name, wrapped)


for _name in ("assertEqual", "assertIn", "assertNotIn", "assertListEqual", "assertTupleEqual", "assertSequenceEqual", "assertDictEqual"):
    _wrap(_name)

# Python 3 names the tests use
if not hasattr(unittest.TestCase, "assertRegex"):
    unittest.TestCase.assertRegex = unittest.TestCase.assertRegexpMatches
if not hasattr(unittest.TestCase, "assertNotRegex"):
    unittest.TestCase.assertNotRegex = unittest.TestCase.assertNotRegexpMatches
if not hasattr(unittest.TestCase, "assertCountEqual"):
    unittest.TestCase.assertCountEqual = unittest.TestCase.assertItemsEqual

if __name__ == "__main__":
    unittest.main(module=None, argv=[sys.argv[0], "discover", "-s", HERE] + sys.argv[1:])
