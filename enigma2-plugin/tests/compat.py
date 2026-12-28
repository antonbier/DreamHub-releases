# -*- coding: utf-8 -*-
# Helpers that let the same test files run under Python 3 (the CI) and under the box's Python 2.7 (dev/py2check.sh).
import io
import os
import sys
import types

try:
    from urllib.parse import parse_qs, unquote_plus  # noqa: F401
except ImportError:  # Python 2
    from urlparse import parse_qs  # noqa: F401
    from urllib import unquote_plus  # noqa: F401

try:
    import builtins  # noqa: F401
except ImportError:  # Python 2
    import __builtin__ as builtins  # noqa: F401

try:
    ConnectionRefusedError = ConnectionRefusedError  # noqa: F821,F401
except NameError:  # Python 2: a refused connection is a plain socket.error
    import socket
    ConnectionRefusedError = socket.error


if not hasattr(types, "SimpleNamespace"):  # Python 2
    class SimpleNamespace(object):
        def __init__(self, **kw):
            self.__dict__.update(kw)

        def __repr__(self):
            return "namespace(%s)" % ", ".join("%s=%r" % kv for kv in sorted(self.__dict__.items()))

        def __eq__(self, other):
            return isinstance(other, SimpleNamespace) and self.__dict__ == other.__dict__

    types.SimpleNamespace = SimpleNamespace  # the tests say types.SimpleNamespace


def ModuleType(name):
    """types.ModuleType; Python 2 wants a byte string for the name and the tests write unicode literals."""
    return types.ModuleType(str(name))


def text(x):
    """`x` as text: native str on Python 2 is UTF-8 bytes, which cannot be compared (startswith ...) with text that holds a non-ASCII letter."""
    return x.decode("utf-8") if isinstance(x, bytes) else x


def read_text(path):
    """The whole file as text (utf-8): open(path, encoding=...) exists only on Python 3."""
    with io.open(path, "r", encoding="utf-8") as f:
        return f.read()


def open_text(path):
    return io.open(path, "r", encoding="utf-8")


def load_module(name, path, package=None):
    """Execute the file `path` as module `name` (registered in sys.modules before it runs, `package` set for relative imports)."""
    mod = ModuleType(name)
    mod.__file__ = path
    if package is not None:
        mod.__package__ = package
    sys.modules[name] = mod
    with io.open(path, "rb") as f:  # bytes: the file's own coding line applies (Python 2 refuses a unicode source with one)
        src = f.read()
    exec(compile(src, path, "exec"), mod.__dict__)
    return mod
