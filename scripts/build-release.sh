#!/bin/sh
# Build every package of a version into dist/: the box packages (arm64 for the
# One/Two, armhf for the DM900/DM920) and the dreamhub-server packages (arm64,
# armhf, amd64), and write dist/SHA256SUMS.
#
#   scripts/build-release.sh              the version in backend/internal/api/router.go
#   BOX_ONLY=1 scripts/build-release.sh   only the two box packages (a release candidate)
#   FLAVOR=docker scripts/build-release.sh   only the container image (amd64, needs docker;
#                                          docs/archive/PLAN_UNRAID.md). Pushing it is the workflow's job.
#
# It is the sequence of docs/RELEASE.md, step 2, in one go: the web UI is built
# right before the packages (the .deb embeds whatever is in
# backend/internal/webui/dist), and the tracked placeholder index.html is put
# back afterwards. Needs node, go, fakeroot, gettext.
set -eu
ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$ROOT"
VERSION=$(sed -n 's/^const Version = "\(.*\)"$/\1/p' backend/internal/api/router.go)
[ -n "$VERSION" ] || { echo "build-release.sh: no Version in router.go" >&2; exit 1; }
echo "== Building $VERSION"
# The license texts of the libraries inside the packages must be current (needs the Go module cache and frontend/node_modules).
python3 -I scripts/gen-third-party-licenses.py --check

# Packages already in dist/ for another version stay where they are; this
# version's are rebuilt.
mkdir -p dist
if [ "${FLAVOR:-}" = docker ]; then
  ( cd frontend && npm run build )
  trap 'git -C "$ROOT" checkout -- backend/internal/webui/dist/index.html' EXIT
  sh packaging/build-image.sh
  exit 0
fi
rm -f dist/dreamhub_"${VERSION}"_*.deb dist/dreamhub-server_"${VERSION}"_*.deb

( cd frontend && npm run build )
trap 'git -C "$ROOT" checkout -- backend/internal/webui/dist/index.html' EXIT

ARCH=arm64 sh packaging/build-deb.sh dist >/dev/null
ARCH=armhf sh packaging/build-deb.sh dist >/dev/null
if [ -z "${BOX_ONLY:-}" ]; then
  for a in arm64 armhf amd64; do
    FLAVOR=server ARCH=$a sh packaging/build-deb.sh dist >/dev/null
  done
fi

# The license and the notices must be inside every package.
sh scripts/check-package-legal.sh $(ls dist/dreamhub_"${VERSION}"_*.deb dist/dreamhub-server_"${VERSION}"_*.deb 2>/dev/null)

# Only this version's packages (the server ones are missing in a BOX_ONLY build).
( cd dist && sha256sum $(ls dreamhub_"${VERSION}"_*.deb dreamhub-server_"${VERSION}"_*.deb 2>/dev/null) > SHA256SUMS."$VERSION" )
echo "== Built:"
ls -l $(ls dist/dreamhub_"${VERSION}"_*.deb dist/dreamhub-server_"${VERSION}"_*.deb 2>/dev/null)
cat "dist/SHA256SUMS.$VERSION"
