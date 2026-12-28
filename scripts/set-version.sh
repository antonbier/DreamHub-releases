#!/bin/sh
# Set the version in every place that carries it, so they cannot drift apart:
#
#   scripts/set-version.sh 0.13.0          a release
#   scripts/set-version.sh 0.13.0~rc1      a release candidate (Debian's "~" sorts it BEFORE 0.13.0,
#                                          so the release is a real update for a box that runs the rc)
#
# backend/internal/api/router.go (const Version), enigma2-plugin/src/__init__.py
# (PluginVersion; build-deb.sh refuses a mismatch) and frontend/package.json
# (semver spelling: 0.13.0~rc1 becomes 0.13.0-rc.1).
set -eu
VERSION="${1:?usage: set-version.sh <version>   e.g. 0.13.0 or 0.13.0~rc1}"
printf '%s' "$VERSION" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+(~rc[0-9]+)?$' || {
  echo "set-version.sh: '$VERSION' is not N.N.N or N.N.N~rcN" >&2
  exit 1
}
ROOT=$(cd "$(dirname "$0")/.." && pwd)
NPM=$(printf '%s' "$VERSION" | sed -E 's/~rc([0-9]+)$/-rc.\1/')

sed -i -E "s/^const Version = \".*\"$/const Version = \"$VERSION\"/" "$ROOT/backend/internal/api/router.go"
sed -i -E "s/^PluginVersion = \".*\"$/PluginVersion = \"$VERSION\"/" "$ROOT/enigma2-plugin/src/__init__.py"
sed -i -E "0,/\"version\": \"[^\"]*\"/s//\"version\": \"$NPM\"/" "$ROOT/frontend/package.json"
# package-lock.json repeats the root package's version at the top and under
# packages[""].
if [ -f "$ROOT/frontend/package-lock.json" ]; then
  sed -i -E "0,/\"version\": \"[^\"]*\"/s//\"version\": \"$NPM\"/" "$ROOT/frontend/package-lock.json"
  sed -i -E "/^    \"\": \{/,/\"version\"/ s/\"version\": \"[^\"]*\"/\"version\": \"$NPM\"/" "$ROOT/frontend/package-lock.json"
fi

grep -n '^const Version' "$ROOT/backend/internal/api/router.go"
grep -n '^PluginVersion' "$ROOT/enigma2-plugin/src/__init__.py"
grep -n -m1 '"version"' "$ROOT/frontend/package.json"
