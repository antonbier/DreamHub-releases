#!/usr/bin/env node
// Makes the pictures of the public README (public/README.md) that show the web interface: the mock demo with its
// invented data, in English, dark and light, plus the phone view. Output: public/img/web-<page>-<dark|light>.png.
// The pictures of the TV screens come from enigma2-plugin/dev/readme_shots.py (rendered previews).
//
//   (cd frontend && npm run build) && (cd backend && go build -o /tmp/dreamhub-demo ./cmd/dreamhub)
//   DREAMHUB_MOCK_DEMO=1 DREAMHUB_DATA_DIR=$(mktemp -d) DREAMHUB_LISTEN_ADDR=127.0.0.1:8765 /tmp/dreamhub-demo &
//   node scripts/readme-images.cjs            # SCHEMES=dark,light, ONLY=dashboard,guide to limit
//
// Before the first run the demo needs "setup done", the first-steps card hidden and a dashboard whose cards are all filled
// (the demo has no media library, so "continue watching" would be empty):
//   curl -X PATCH http://127.0.0.1:8765/api/v1/settings -H 'X-DreamHub-Request: 1' -H 'Content-Type: application/json' \
//     -d '{"values":{"general.setupDone":true,"general.firstStepsHidden":true}}'
//   PUT /api/v1/dashboard with the tiles control.nowPlaying, timers.upcoming, media.recent, guide.favourites shown
//   (the others hidden), in that order.
// The clock is fixed to the demo evening (2026-09-23, 19:50; the demo backend runs on the same clock). Nothing real is on the screen: channels, programmes and the disk are made up.
const path = require("path");
const fs = require("fs");
const ROOT = path.join(__dirname, "..");
const { chromium } = require(path.join(ROOT, "frontend/node_modules/playwright"));
const BASE = process.env.DEMO_URL || "http://127.0.0.1:8765";
const OUT = path.join(ROOT, "public/img");
const SCHEMES = (process.env.SCHEMES || "dark,light").split(",");
const ONLY = process.env.ONLY ? process.env.ONLY.split(",") : null;

// name, path, viewport (CSS px), a step to run once the page is up
const SHOTS = [
  { name: "dashboard", url: "/", w: 1280, h: 1400, fit: true },  // cut after the last card
  { name: "recordings", url: "/media", w: 1280, h: 900 },
  { name: "guide", url: "/guide", w: 1280, h: 640 },
  { name: "phone-guide", url: "/guide", w: 390, h: 770, scale: 2, tab: "Now & next" },
];

(async () => {
  const b = await chromium.launch();
  fs.mkdirSync(OUT, { recursive: true });
  for (const scheme of SCHEMES) for (const s of SHOTS) {
    if (ONLY && !ONLY.includes(s.name)) continue;
    const ctx = await b.newContext({ colorScheme: scheme, locale: "en", viewport: { width: s.w, height: s.h }, deviceScaleFactor: s.scale || 1.5, isMobile: s.w < 600, hasTouch: s.w < 600 });
    await ctx.addInitScript(`localStorage.setItem('dreamhub.appearance','${scheme}');localStorage.setItem('dreamhub.language','en')`);
    const p = await ctx.newPage();
    await p.route("**/api/v1/health", async (r) => { const j = await (await r.fetch()).json(); j.time = "2026-09-23T17:50:00Z"; await r.fulfill({ json: j }); });
    await p.clock.install({ time: new Date("2026-09-23T19:50:00+02:00") });
    await p.goto(BASE + s.url, { waitUntil: "load", timeout: 20000 });
    await p.waitForTimeout(2500);
    if (s.tab) { await p.getByRole("tab", { name: s.tab }).or(p.getByText(s.tab, { exact: true })).first().click(); await p.waitForTimeout(1200); }
    let clip;
    if (s.fit) { // the page ends under its last card (a card is a box with a border; the first ones are the sidebar's)
      const bottom = await p.evaluate(() => Math.max(...[...document.querySelectorAll("main *")].filter((e) => { const r = e.getBoundingClientRect(); return r.width > 300 && r.height > 120 && getComputedStyle(e).borderTopWidth !== "0px"; }).map((e) => e.getBoundingClientRect().bottom)));
      clip = { x: 0, y: 0, width: s.w, height: Math.ceil(bottom + 28) };
    }
    await p.screenshot({ path: `${OUT}/web-${s.name}-${scheme}.png`, clip });
    await ctx.close();
  }
  await b.close();
})();
