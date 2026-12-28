#!/bin/sh
# Builds the DreamHub container image (FLAVOR=docker, docs/archive/PLAN_UNRAID.md): the
# amd64 binary of the server flavor, with the web UI embedded, goes into a
# build context next to packaging/docker/Dockerfile, then `docker build`.
#
#   packaging/build-image.sh            image ghcr.io/antonbier/dreamhub-releases/dreamhub:<version> and :latest
#   IMAGE=name packaging/build-image.sh another image name (without tag)
#   STAGE_ONLY=1 packaging/build-image.sh   only compile and stage the context (no Docker needed)
#   SOURCE=url packaging/build-image.sh  the repository the package is linked to on ghcr.io
#                                        (default: the public releases repository)
#
# Like build-deb.sh it embeds whatever is in backend/internal/webui/dist, so
# run `npm run build` in frontend/ right before (scripts/build-release.sh does).
# amd64 only for now.
set -eu
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
VERSION="$(sed -n 's/^const Version = "\(.*\)"$/\1/p' "$ROOT/backend/internal/api/router.go")"
[ -n "$VERSION" ] || { echo "build-image.sh: no Version in router.go" >&2; exit 1; }
# A docker tag may not hold "~" (a release candidate, 0.14.0~rc110): the tag spells it "-" (0.14.0-rc110);
# the label and DreamHub's own version keep the real one.
TAG="$(printf '%s' "$VERSION" | tr '~' '-')"
IMAGE="${IMAGE:-ghcr.io/antonbier/dreamhub-releases/dreamhub}"
SOURCE="${SOURCE:-https://github.com/antonbier/DreamHub-releases}"

# The same stale-index check as build-deb.sh: a blank web UI in the image would
# only show on Unraid.
DIST="$ROOT/backend/internal/webui/dist"
ASSETS="$(grep -o '/assets/[^"]*' "$DIST/index.html" || true)"
[ -n "$ASSETS" ] || { echo "build-image.sh: $DIST/index.html names no assets — run 'npm run build' in frontend/ first" >&2; exit 1; }
for a in $ASSETS; do
    [ -f "$DIST$a" ] || { echo "build-image.sh: $DIST/index.html names $a, which doesn't exist — run 'npm run build' in frontend/ right before this" >&2; exit 1; }
done

CTX="$(mktemp -d)"
trap 'rm -rf "$CTX"' EXIT
echo "Building the image for dreamhub $VERSION (docker, amd64)..."
(cd "$ROOT/backend" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o "$CTX/dreamhub" ./cmd/dreamhub)
cp "$ROOT/packaging/docker/Dockerfile" "$ROOT/packaging/docker/.dockerignore" "$CTX/"
# The license travels with the image (/usr/share/doc/dreamhub/, as in the packages).
# In the exported source tree these files sit at the root; in the working repository they are in public/.
LEGAL_DIR="$ROOT/public"; [ -f "$LEGAL_DIR/THIRD_PARTY.md" ] || LEGAL_DIR="$ROOT"
mkdir -p "$CTX/legal"
{ printf 'DreamHub, copyright (C) 2026 antonbier. The full text of the license is in LICENSE next to this file,\nthe additional terms are in NOTICE, the licenses of the libraries inside are in THIRD_PARTY.md and\nTHIRD_PARTY_LICENSES.txt.\n\n'; cat "$ROOT/NOTICE"; } > "$CTX/legal/copyright"
cp "$ROOT/LICENSE" "$ROOT/NOTICE" "$LEGAL_DIR/THIRD_PARTY.md" "$LEGAL_DIR/THIRD_PARTY_LICENSES.txt" "$CTX/legal/"

if [ -n "${STAGE_ONLY:-}" ]; then
    echo "Staged the build context (STAGE_ONLY, no docker build): $(ls "$CTX" | tr '\n' ' ')"
    exit 0
fi
command -v docker >/dev/null 2>&1 || { echo "build-image.sh: docker not found (STAGE_ONLY=1 compiles without it)" >&2; exit 1; }
docker build --platform linux/amd64 -t "$IMAGE:$TAG" -t "$IMAGE:latest" \
    --label "org.opencontainers.image.version=$VERSION" \
    --label "org.opencontainers.image.source=$SOURCE" "$CTX"
echo "Built $IMAGE:$TAG"
