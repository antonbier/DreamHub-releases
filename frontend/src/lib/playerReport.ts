// The live-TV report: what a browser can do and how the stream played, as
// plain text a person can paste into a forum post (docs/PLAN_LIVE_TV.md, L1).
// Deliberately English and fixed in layout whatever the UI language is — it
// is read by whoever helps, not by the person who copies it. No addresses,
// no channel names, nothing about the box.
import type { PlayerStats } from '@/streaming/tsPlayer'

export interface ReportEnv {
  browser: string // "Chrome 128", "Firefox 128", "Safari 17.4" …
  userAgent: string
  secureContext: boolean
  protocol: string // "http:" / "https:"
  webCodecs: boolean // VideoDecoder exists (secure contexts only)
  videoFrame: boolean // VideoFrame exists (the player's canvas needs it; not secure-context only)
  // VideoDecoder.isConfigSupported for H.264, null where there is no WebCodecs.
  h264Hardware: boolean | null
  h264Software: boolean | null
  webAssembly: boolean
  crossOriginIsolated: boolean
  cores: number | null
  memoryGB: number | null
}

// browserName reads the browser's name and major version from a user agent.
// Order matters: Edge and Opera say "Chrome" too, Chrome says "Safari".
export function browserName(ua: string): string {
  const rules: [string, RegExp][] = [
    ['Edge', /\bEdg(?:e|A|iOS)?\/(\d+)/],
    ['Opera', /\bOPR\/(\d+)/],
    ['Waterfox', /\bWaterfox\/(\d+)/],
    ['Firefox', /\b(?:Firefox|FxiOS)\/(\d+)/],
    ['Chrome', /\b(?:Chrome|CriOS)\/(\d+)/],
    ['Safari', /\bVersion\/(\d+(?:\.\d+)?).*\bSafari\//],
  ]
  for (const [name, re] of rules) {
    const m = re.exec(ua)
    if (m) return `${name} ${m[1]}`
  }
  return 'unknown'
}

// platformName reads the system from a user agent. Browsers freeze the
// macOS version (10_15_7) and cut Windows at 10, so only the family is told.
export function platformName(ua: string): string {
  if (/\bAndroid\b/.test(ua)) return 'Android'
  if (/\b(iPhone|iPad|iPod)\b/.test(ua)) return 'iOS'
  if (/\bMac OS X\b/.test(ua)) return 'macOS'
  if (/\bWindows\b/.test(ua)) return 'Windows'
  if (/\bCrOS\b/.test(ua)) return 'ChromeOS'
  if (/\bLinux\b/.test(ua)) return 'Linux'
  return 'unknown'
}

const H264_TESTS = 'avc1.64001f' // High profile, level 3.1 — HD 720p

async function supports(hardwareAcceleration: 'prefer-hardware' | 'prefer-software'): Promise<boolean> {
  try {
    const r = await VideoDecoder.isConfigSupported({ codec: H264_TESTS, hardwareAcceleration })
    return !!r.supported
  } catch {
    return false
  }
}

// collectEnv asks the browser what it can do.
export async function collectEnv(): Promise<ReportEnv> {
  const ua = navigator.userAgent
  const webCodecs = typeof VideoDecoder !== 'undefined'
  return {
    browser: browserName(ua),
    userAgent: ua,
    secureContext: window.isSecureContext,
    protocol: location.protocol,
    webCodecs,
    videoFrame: typeof VideoFrame !== 'undefined',
    h264Hardware: webCodecs ? await supports('prefer-hardware') : null,
    h264Software: webCodecs ? await supports('prefer-software') : null,
    webAssembly: typeof WebAssembly !== 'undefined',
    crossOriginIsolated: window.crossOriginIsolated === true,
    cores: navigator.hardwareConcurrency || null,
    memoryGB: (navigator as { deviceMemory?: number }).deviceMemory ?? null,
  }
}

const yn = (v: boolean | null) => (v === null ? 'n/a' : v ? 'yes' : 'no')

// buildReport is the text to copy. `playing` is false while nothing plays;
// then only the browser's side is told.
export function buildReport(env: ReportEnv, stats: PlayerStats, playing: boolean): string {
  const lines = [
    'DreamHub live TV report',
    '',
    `Browser: ${env.browser} on ${platformName(env.userAgent)}`,
    `User agent: ${env.userAgent}`,
    `Page: ${env.protocol} · secure context: ${yn(env.secureContext)}`,
    `WebCodecs (VideoDecoder): ${yn(env.webCodecs)} · VideoFrame: ${yn(env.videoFrame)} · H.264 hardware: ${yn(env.h264Hardware)} · H.264 software: ${yn(env.h264Software)}`,
    `WebAssembly: ${yn(env.webAssembly)} · cross-origin isolated: ${yn(env.crossOriginIsolated)}`,
    `CPU threads: ${env.cores ?? 'n/a'} · memory: ${env.memoryGB !== null ? `${env.memoryGB} GB` : 'n/a'}`,
  ]
  if (playing) {
    lines.push(
      '',
      `Video: ${stats.path || stats.video || 'n/a'} · ${stats.width}×${stats.height}`,
      `Audio: ${stats.audio || 'n/a'}`,
      `Data: ${stats.kbps} kbit/s`,
      `Decode time: ${stats.decodeMs > 0 ? `${stats.decodeMs.toFixed(1)} ms per frame (software)` : 'n/a (hardware or none yet)'}`,
      `Frames shown / skipped: ${stats.shown} / ${stats.dropped} · queued: ${stats.buffered}`,
      `Audio gaps: ${stats.audioUnderruns} · A/V offset: ${stats.avOffsetMs} ms`,
      `Slow decoder flagged: ${yn(stats.slowDecoder)}`,
      '',
      `Playing for: ${stats.elapsedSec} s · ${stats.fps} pictures per second shown`,
      `Skipped: ${stats.droppedLate} late at the screen · ${stats.corruptPackets} damaged packets · ${stats.keyWaits} waits for a key frame`,
      `Stream waits: longest ${stats.readMaxWaitMs} ms · ${stats.readSlowWaits} over 250 ms`,
      `Screen refresh: ${stats.rafLongGaps} gaps over 50 ms · longest ${stats.rafMaxGapMs} ms · tab hidden at some point: ${yn(stats.wasHidden)}`,
      `Busy page: ${stats.longTasks < 0 ? 'n/a' : `${stats.longTasks} tasks over 50 ms · longest ${stats.longTaskMaxMs} ms`}`,
      `Audio gaps at (s): ${stats.audioGapTimes.length ? stats.audioGapTimes.join(', ') : 'none'}`,
      `Audio clock: largest jump between two refreshes ${stats.clockStepMs} ms`,
      `Decoder input queue: ${stats.thinned} pictures thinned · largest ${stats.wcQueueMax} · at the first waits ${stats.wcWaitQueues.length ? stats.wcWaitQueues.join(', ') : 'none'}`,
      `Hardware decoder restarts: ${stats.hwRestarts}`,
      `Last decoder error: ${stats.fallbackReason || 'none'}`,
    )
  }
  return lines.join('\n')
}
