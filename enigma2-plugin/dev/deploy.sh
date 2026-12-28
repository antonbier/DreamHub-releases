#!/bin/sh
# Packs the TV screens of the plugin into a throw-away plugin directory,
# DreamHubTVDev, and prints the three commands that put it on a box and load
# it without restarting enigma2 (docs/TV_PROGRESS.md, S1.4; ARCHITECTURE.md,
# "Loading a plugin without restarting enigma2").
#
# This script copies nothing to a box and knows no address, user name or
# password: it only builds the archive. The commands it prints ask for the
# box's password themselves (ssh, scp and curl prompt for it); type it there,
# never into a file. Usage:
#
#   enigma2-plugin/dev/deploy.sh [box-address]     (default: the placeholder <box>)
#
# The copy has its own directory name on purpose: a plugin module stays cached in
# a running enigma2, a new directory name does not, and the real DreamHub plugin
# (the launcher, its settings and routes) is left untouched. The copy registers
# the TV entries only (plugin.py checks its directory name) and has its own
# minimal __init__.py (gettext only; it never touches config.plugins.dreamhub).
set -eu

HERE="$(cd "$(dirname "$0")" && pwd)"
SRC="$HERE/../src"
BOX="${1:-<box>}"
OUT="${DREAMHUB_TV_OUT:-${TMPDIR:-/tmp}/dreamhub-tv-pack}"
NAME="${DREAMHUB_TV_NAME:-DreamHubTVDev}"   # a running enigma2 keeps the modules of a copy it loaded: a new name, e.g. DreamHubTVDev2, gets fresh ones
PLUGINS=/usr/lib/enigma2/python/Plugins/Extensions

rm -rf "$OUT"
mkdir -p "$OUT/$NAME"
D="$OUT/$NAME"

for f in net skinfonts playconfig piconset memguard images keys texts facts portcfg plugin tvscreen observer hooks; do
    cp "$SRC/$f.py" "$D/"
done
cp "$SRC/plugin.png" "$SRC/logo.png" "$SRC/star.png" "$SRC"/hnav_*.png "$SRC"/ring_*.png "$SRC"/tile_*.png "$SRC"/ph_*.png "$D/"
cp "$HERE/probe.py" "$D/"   # the measuring probe (dev only, started by tvscreen.py while /tmp/dreamhub-tv-probe exists)
for sub in blocks pages; do
    mkdir -p "$D/$sub"
    cp "$SRC/$sub/"*.py "$D/$sub/"
    cp "$SRC/$sub/"*.xml "$D/$sub/" 2>/dev/null || true
done

cat > "$D/__init__.py" <<PY
# -*- coding: utf-8 -*-
# The throw-away copy (enigma2-plugin/dev/deploy.sh): gettext only, no config. The catalogue code is the
# real plugin's (src/__init__.py), cut out below.
import gettext
import os
import time

from Components.Language import language
from Tools.Directories import SCOPE_PLUGINS, resolveFilename

PluginVersion = "dev"
PluginLanguageDomain = "DreamHub"
PluginLanguagePath = "Extensions/$NAME/locale"


def localeInit():
    lang = language.getLanguage()
    os.environ["LANGUAGE"] = lang[:2]
    gettext.bindtextdomain(PluginLanguageDomain, resolveFilename(SCOPE_PLUGINS, PluginLanguagePath))


PY
sed -n '/^_CAT = {/,/^        return gettext.dgettext/p' "$SRC/__init__.py" >> "$D/__init__.py"
cat >> "$D/__init__.py" <<PY


localeInit()
language.addCallback(localeInit)
PY

if command -v msgfmt >/dev/null 2>&1; then
    for po in "$SRC"/locale/*/LC_MESSAGES/DreamHub.po; do
        lang="$(basename "$(dirname "$(dirname "$po")")")"
        mkdir -p "$D/locale/$lang/LC_MESSAGES"
        msgfmt "$po" -o "$D/locale/$lang/LC_MESSAGES/DreamHub.mo" 2>/dev/null
    done
else
    echo "deploy.sh: msgfmt not found: the texts will show in English" >&2
fi

# Compile once with the interpreter at hand, so a syntax slip shows here and not on the TV.
python3 -m py_compile "$D"/*.py "$D"/blocks/*.py "$D"/pages/*.py >/dev/null
find "$OUT" -name '__pycache__' -type d -prune -exec rm -rf {} +

tar -C "$OUT" -czf "$OUT/$NAME.tar.gz" "$NAME"
echo "Packed: $OUT/$NAME.tar.gz  ($(du -k "$OUT/$NAME.tar.gz" | cut -f1) kB)"
cat <<CMDS

The three commands for S1.4 (each asks for the box password itself):

  1. copy and unpack
       scp -O "$OUT/$NAME.tar.gz" root@$BOX:/tmp/ && ssh root@$BOX "tar -xzf /tmp/$NAME.tar.gz -C $PLUGINS && rm /tmp/$NAME.tar.gz"

  2. load the plugin without restarting enigma2 (the web interface's own login)
       curl -u root "http://$BOX/web/pluginlistread"

  3. reload the screen modules on every open while developing (remove the file when done)
       ssh root@$BOX "touch /tmp/dreamhub-tv-dev"

To take it away again:
       ssh root@$BOX "rm -rf $PLUGINS/$NAME /tmp/dreamhub-tv-dev"
CMDS
