#!/bin/sh
# Publish the packages to the apt feed of the public repository (GitHub Pages,
# branch gh-pages): a flat repository per architecture, which is what the
# Dreambox plugin feeds look like (`deb [trusted=yes] <url> ./`).
#
#   scripts/publish-feed.sh <version>     e.g. 0.12.1  (needs dist/dreamhub_<version>_{arm64,armhf}.deb)
#   FEED_DIR=<folder> scripts/publish-feed.sh <version>   builds the feed there and publishes nothing
#
# The newest three versions stay in the feed; older ones go (they stay on the
# releases page). Run it after publish-public.sh.
set -eu
VERSION="${1:?usage: publish-feed.sh <version>}"
PUBLIC="${PUBLIC_REPO:-antonbier/DreamHub-releases}"
KEEP=3
ROOT=$(cd "$(dirname "$0")/.." && pwd)
DIST="${DIST_DIR:-$ROOT/dist}"
DIST=$(cd "$DIST" 2>/dev/null && pwd) || { echo "no such folder: ${DIST_DIR:-$ROOT/dist}" >&2; exit 1; }
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT

for a in arm64 armhf; do
  [ -f "$DIST/dreamhub_${VERSION}_$a.deb" ] || { echo "missing $DIST/dreamhub_${VERSION}_$a.deb" >&2; exit 1; }
done
command -v dpkg-scanpackages >/dev/null || { echo "dpkg-scanpackages is needed (package dpkg-dev)" >&2; exit 1; }

if [ -n "${FEED_DIR:-}" ]; then
  SITE="$FEED_DIR"; mkdir -p "$SITE"
else
  git clone -q "https://github.com/$PUBLIC.git" "$WORK/repo" 2>/dev/null
  cd "$WORK/repo"
  if git ls-remote --exit-code --heads origin gh-pages >/dev/null 2>&1; then
    git fetch -q origin gh-pages && git checkout -q -B gh-pages origin/gh-pages
  else
    git checkout -q --orphan gh-pages && git rm -rq --cached . 2>/dev/null || true
    find . -mindepth 1 -maxdepth 1 ! -name .git -exec rm -rf {} +
  fi
  SITE="$WORK/repo"
fi

for a in arm64 armhf; do
  d="$SITE/apt/$a"
  mkdir -p "$d"
  cp "$DIST/dreamhub_${VERSION}_$a.deb" "$d/"
  # keep the newest $KEEP versions
  ls "$d"/dreamhub_*_"$a".deb | sed -e 's#.*/dreamhub_##' -e "s#_$a.deb##" | sort -V | head -n "-$KEEP" 2>/dev/null | while read -r old; do
    rm -f "$d/dreamhub_${old}_$a.deb"
  done
  ( cd "$d" && dpkg-scanpackages -m . /dev/null > Packages 2>/dev/null && gzip -9 -c Packages > Packages.gz )
  {
    echo "Origin: DreamHub"
    echo "Label: DreamHub"
    echo "Suite: stable"
    echo "Architectures: $a"
    echo "Date: $(LC_ALL=C date -u '+%a, %d %b %Y %H:%M:%S UTC')"
    echo "SHA256:"
    for f in Packages Packages.gz; do
      printf ' %s %s %s\n' "$(sha256sum "$d/$f" | cut -d' ' -f1)" "$(wc -c < "$d/$f" | tr -d ' ')" "$f"
    done
  } > "$d/Release"
done

: > "$SITE/.nojekyll"
# A page in every folder of the feed: the folders themselves are what people
# paste into a browser, and GitHub Pages answers 404 for a folder without one.
BASE="https://${PUBLIC%%/*}.github.io/${PUBLIC##*/}"
for dir in "$SITE" "$SITE/apt" "$SITE/apt/arm64" "$SITE/apt/armhf"; do
  case "$dir" in
    */arm64) ARCH=arm64 ;;
    */armhf) ARCH=armhf ;;
    *) ARCH=arm64 ;;
  esac
  cat > "$dir/index.html" <<HTML
<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>DreamHub apt feed</title>
<h1>DreamHub apt feed</h1>
<p>This is not a web page: it is the package feed for a Dreambox, read by <code>apt</code>. Nothing to see here.</p>
<p>To use it, on the box (Dreambox One/Two: <code>arm64</code>; DM900/DM920: <code>armhf</code>):</p>
<pre>echo "deb [trusted=yes] $BASE/apt/$ARCH ./" > /etc/apt/sources.list.d/dreamhub.list
apt-get update &amp;&amp; apt-get install dreamhub</pre>
<p>The feed is not signed, like the other Dreambox plugin feeds: add only this address. More in <a href="https://github.com/$PUBLIC#install">the README</a>, the packages and release notes are on the <a href="https://github.com/$PUBLIC/releases">releases page</a>.</p>
HTML
done

if [ -n "${FEED_DIR:-}" ]; then
  echo "feed built in $SITE"; exit 0
fi
cd "$SITE"
git add -A
if git diff --cached --quiet; then echo "the feed is up to date"; exit 0; fi
git commit -q -m "Feed: DreamHub $VERSION"
git push -q origin gh-pages
echo "feed published: https://${PUBLIC%%/*}.github.io/${PUBLIC##*/}/apt/arm64/"
