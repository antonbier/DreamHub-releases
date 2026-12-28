#!/bin/sh
# Fetches the two public source archives of the libav.js build the web interface ships (frontend/public/libav/README.md,
# public/THIRD_PARTY.md) into <folder> and checks each against the pinned SHA-256 in scripts/libav-sources.sha256.
# scripts/publish-public.sh attaches them to the release next to the packages (the LGPL asks for the corresponding source;
# a copy next to the packages does not depend on the upstream servers staying online). They are never committed.
#
#   scripts/fetch-libav-sources.sh <folder>      the folder must not exist or must be empty
#   scripts/fetch-libav-sources.sh --list        only prints name, SHA-256 and address of each archive (no network; the DRY_RUN of
#                                                publish-public.sh shows this)
#
# Only two plain downloads of public files; nothing about this project or its owner is sent anywhere.
# LIBAV_FFMPEG_URL / LIBAV_JS_URL / LIBAV_PINS replace the addresses and the checksum file (the test uses local files).
set -eu
OUT="${1:?usage: fetch-libav-sources.sh <folder> | --list}"
HERE=$(cd "$(dirname "$0")" && pwd)
PINS="${LIBAV_PINS:-$HERE/libav-sources.sha256}"
FFMPEG_URL="${LIBAV_FFMPEG_URL:-https://ffmpeg.org/releases/ffmpeg-9.0.tar.xz}"
JS_URL="${LIBAV_JS_URL:-https://github.com/Yahweasel/libav.js/archive/refs/tags/v6.10.9.0.tar.gz}"

if [ "$OUT" = "--list" ]; then
  awk -v f="$FFMPEG_URL" -v j="$JS_URL" '{print $2 "  sha256 " $1 "  from " ($2 ~ /^ffmpeg/ ? f : j)}' "$PINS"
  exit 0
fi

[ -f "$PINS" ] || { echo "no pinned checksums at $PINS" >&2; exit 1; }
for n in ffmpeg-9.0.tar.xz libav.js-v6.10.9.0.tar.gz; do
  awk -v n="$n" '$2 == n && length($1) == 64 {f = 1} END {exit !f}' "$PINS" || { echo "$n has no pinned checksum in $PINS" >&2; exit 1; }
done
mkdir -p "$OUT"
[ -z "$(ls -A "$OUT")" ] || { echo "$OUT is not empty" >&2; exit 1; }
fail() { rm -f "$OUT"/*; echo "$1" >&2; exit 1; }
get() { # <name> <url>
  curl -fsSL --retry 3 -o "$OUT/$1" "$2" || fail "could not fetch $1"
  want=$(awk -v n="$1" '$2 == n {print $1}' "$PINS")
  [ -n "$want" ] || fail "$1 has no pinned checksum in $PINS"
  have=$(sha256sum "$OUT/$1" | cut -d' ' -f1)
  [ "$have" = "$want" ] || fail "$1: checksum $have is not the pinned $want"
}
get ffmpeg-9.0.tar.xz "$FFMPEG_URL"
get libav.js-v6.10.9.0.tar.gz "$JS_URL"
echo "libav sources checked against $PINS: $(ls "$OUT" | tr '\n' ' ')"
