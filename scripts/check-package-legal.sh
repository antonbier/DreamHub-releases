#!/bin/sh
# Looks inside built .deb packages and stops when one lacks the license files
# (GPL: a copy of the license travels with every binary; MIT/BSD/Apache/OFL: the notices).
#   scripts/check-package-legal.sh dist/dreamhub_0.15.0_arm64.deb [more.deb ...]
# Called by scripts/build-release.sh after the build.
set -eu
[ $# -gt 0 ] || { echo "usage: check-package-legal.sh <package.deb>..." >&2; exit 2; }
bad=0
for deb in "$@"; do
  name=$(dpkg-deb -f "$deb" Package)
  list=$(dpkg-deb -c "$deb")
  need="copyright LICENSE NOTICE"
  case "$name" in dreamhub|dreamhub-server|dreamhub-ext-*) need="$need THIRD_PARTY.md THIRD_PARTY_LICENSES.txt" ;; esac
  for f in $need; do
    echo "$list" | grep -q " \./usr/share/doc/$name/$f\$" || { echo "$deb: missing /usr/share/doc/$name/$f" >&2; bad=1; }
  done
  # the text itself, not an empty placeholder
  dpkg-deb --fsys-tarfile "$deb" | tar -xO "./usr/share/doc/$name/LICENSE" 2>/dev/null | grep -q "GNU GENERAL PUBLIC LICENSE" || { echo "$deb: LICENSE is not the GPL text" >&2; bad=1; }
done
[ "$bad" = 0 ] && echo "legal files present in $# package(s)"
exit "$bad"
