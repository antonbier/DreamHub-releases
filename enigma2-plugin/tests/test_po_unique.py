# -*- coding: utf-8 -*-
# A message id twice in one catalogue stops msgfmt (and with it the package build, found with rc85): every catalogue is read for duplicates.
from __future__ import unicode_literals
import glob
import os
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))


class Catalogues(unittest.TestCase):
    def test_no_message_id_is_defined_twice(self):
        for path in sorted(glob.glob(os.path.join(HERE, "..", "src", "locale", "*", "LC_MESSAGES", "DreamHub.po"))):
            seen, twice = set(), []
            with open(path, "rb") as f:
                for line in f.read().decode("utf-8").splitlines():
                    if line.startswith("msgid "):
                        if line in seen:
                            twice.append(line)
                        seen.add(line)
            self.assertEqual(twice, [], path)


if __name__ == "__main__":
    unittest.main()
