# libav.js, DreamHub build

StreamHub's decoder (`src/streaming/tsPlayer.ts`): [libav.js](https://github.com/Yahweasel/libav.js)
6.10.9.0 (git tag `v6.10.9.0`, commit `c80e885c3461f7bb7ea565c9631b34243ae0dbf1`) —
FFmpeg 9.0 compiled to WebAssembly — in a variant with only what DVB broadcasts
need. FFmpeg is LGPL 2.1 or later; its license text and those of Emscripten and
musl are in the header of `libav-6.10.9.0-dreamhub.wasm.mjs` (keep it). The
wrapper `libav-6.10.9.0-dreamhub.mjs` is libav.js's own code (0-clause BSD).
These files are unmodified build output, loaded at run time as separate files,
so they can be replaced by a rebuild.

Corresponding source: FFmpeg 9.0 (<https://ffmpeg.org/releases/ffmpeg-9.0.tar.xz>)
and libav.js at the tag above (its `patches/ffmpeg/` holds what it changes), built
with the configuration below and Emscripten `emcc` 6.0.11
(`a0014542110d6078c3a1a7941fa1ddb3a2281f16`, as the header of the `.wasm.mjs` file records it). No GPL parts, no
non-free libraries. Each release carries a copy of both source archives next to its packages; their SHA-256 are
in `scripts/libav-sources.sha256` (fetched and checked by `scripts/fetch-libav-sources.sh`, never committed).
See `public/THIRD_PARTY.md`.

Variant `dreamhub` (configuration fragments):

```
["avformat","avcodec","demuxer-mpegts","parser-mpegvideo","decoder-mpeg2video","parser-h264","decoder-h264",
 "parser-hevc","parser-mpegaudio","decoder-mp2","decoder-mp3","parser-ac3","decoder-ac3",
 "decoder-eac3","parser-aac","decoder-aac","decoder-aac_latm"]
```

Rebuilding (needs [Emscripten](https://emscripten.org)):

```
git clone https://github.com/Yahweasel/libav.js && cd libav.js
(cd configs && ./mkconfig.js dreamhub '<the list above>')
make dist/libav-6.10.9.0-dreamhub.mjs dist/libav-6.10.9.0-dreamhub.wasm.mjs
cp dist/libav-6.10.9.0-dreamhub.{mjs,wasm.mjs,wasm.wasm} <here>
```

The stock libav.js packages leave out the MPEG codecs on purpose; the
patents on MPEG-2 video, MP2 and AC-3 have expired. No avfilter: its yadif
deinterlacer crashed the page in this single-threaded build, so the player
deinterlaces SD itself. See
`spikes/streamhub-player/README.md` for how the player was measured.
