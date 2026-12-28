# -*- coding: utf-8 -*-
# T1: every module that plugin.TV_MODULES names imports with the enigma2 stubs (on the box's Python 2.7 as well: dev/py2check.sh). A syntax
# or import error of one module would otherwise show on the box only, when the TV screen opens.
from __future__ import unicode_literals
import ast
import importlib
import io
import os
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import test_tvscreen as stubs  # noqa: E402  (its fake enigma2 modules and the package `dhpkg` over src/)

SRC = os.path.join(HERE, "..", "src")


def tv_modules():
    with io.open(os.path.join(SRC, "plugin.py"), "rb") as f:
        tree = ast.parse(f.read())
    for node in tree.body:
        if isinstance(node, ast.Assign) and any(getattr(t, "id", "") == "TV_MODULES" for t in node.targets):
            return list(ast.literal_eval(node.value))
    raise AssertionError("plugin.py has no TV_MODULES")


class ImportEveryModule(unittest.TestCase):
    def test_the_list_is_read(self):
        mods = tv_modules()
        self.assertGreater(len(mods), 40)
        self.assertIn("tvscreen", mods)
        self.assertIn("pages.folders", mods)

    def test_every_tv_module_imports(self):
        saved = stubs.install()
        try:
            failed = []
            for name in tv_modules():
                try:
                    importlib.import_module("dhpkg." + name)
                except Exception as e:  # report them all, not the first
                    failed.append("%s: %s: %s" % (name, type(e).__name__, e))
            self.assertEqual(failed, [])
        finally:
            stubs.restore(saved)


if __name__ == "__main__":
    unittest.main()
