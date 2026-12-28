import { describe, expect, it } from 'vitest'
import { browserName, buildReport, platformName, type ReportEnv } from './playerReport'
import { emptyStats, type PlayerStats } from '@/streaming/tsPlayer'

const CHROME_MAC = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/128.0.0.0 Safari/537.36'
const EDGE = 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/128.0.0.0 Safari/537.36 Edg/128.0.2739.42'
const SAFARI = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.4 Safari/605.1.15'
const FIREFOX = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:130.0) Gecko/20100101 Firefox/130.0'
const WATERFOX = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:128.0) Gecko/20100101 Firefox/128.0 Waterfox/128.5.0'
const IPHONE = 'Mozilla/5.0 (iPhone; CPU iPhone OS 17_4 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.4 Mobile/15E148 Safari/604.1'

describe('browserName', () => {
  it('tells browsers apart that share a user agent word', () => {
    expect(browserName(CHROME_MAC)).toBe('Chrome 128')
    expect(browserName(EDGE)).toBe('Edge 128')
    expect(browserName(SAFARI)).toBe('Safari 17.4')
    expect(browserName(FIREFOX)).toBe('Firefox 130')
    expect(browserName(WATERFOX)).toBe('Waterfox 128')
    expect(browserName(IPHONE)).toBe('Safari 17.4')
    expect(browserName('curl/8')).toBe('unknown')
  })
})

describe('platformName', () => {
  it('names the family only', () => {
    expect(platformName(CHROME_MAC)).toBe('macOS')
    expect(platformName(EDGE)).toBe('Windows')
    expect(platformName(IPHONE)).toBe('iOS')
    expect(platformName('Mozilla/5.0 (Linux; Android 14; Pixel 8) Chrome/128')).toBe('Android')
  })
})

const env: ReportEnv = {
  browser: 'Chrome 128', userAgent: CHROME_MAC, secureContext: false, protocol: 'http:',
  webCodecs: false, videoFrame: true, h264Hardware: null, h264Software: null,
  webAssembly: true, crossOriginIsolated: false, cores: 4, memoryGB: 8,
}
const stats: PlayerStats = {
  ...emptyStats(),
  video: 'h264', audio: 'ac3', path: 'h264 → WebAssembly', width: 1280, height: 720, shown: 342, dropped: 1570,
  audioUnderruns: 12, avOffsetMs: 40, buffered: 3, kbps: 9000, decodeMs: 31.46, slowDecoder: true,
}

describe('buildReport', () => {
  it('leads with the facts that decide the decode path', () => {
    const r = buildReport(env, stats, true)
    expect(r).toContain('Browser: Chrome 128 on macOS')
    expect(r).toContain('secure context: no')
    expect(r).toContain('WebCodecs (VideoDecoder): no')
    expect(r).toContain('H.264 hardware: n/a')
    expect(r).toContain('Video: h264 → WebAssembly · 1280×720')
    expect(r).toContain('31.5 ms per frame (software)')
    expect(r).toContain('Frames shown / skipped: 342 / 1570')
    expect(r).toContain('queued: 3')
    expect(r).toContain('Slow decoder flagged: yes')
  })

  it('tells where a stutter comes from: network waits, screen refresh, damage, fallback', () => {
    const r = buildReport(env, {
      ...stats, elapsedSec: 61.2, fps: 18.4, droppedLate: 700, corruptPackets: 3, keyWaits: 2,
      readMaxWaitMs: 840, readSlowWaits: 5, rafLongGaps: 12, rafMaxGapMs: 130, wasHidden: false,
      longTasks: 4, longTaskMaxMs: 210, audioGapTimes: [3.2, 3.3], fallbackReason: 'decoder error: EncodingError broken',
    }, true)
    expect(r).toContain('Playing for: 61.2 s · 18.4 pictures per second shown')
    expect(r).toContain('Skipped: 700 late at the screen · 3 damaged packets · 2 waits for a key frame')
    expect(r).toContain('Stream waits: longest 840 ms · 5 over 250 ms')
    expect(r).toContain('Screen refresh: 12 gaps over 50 ms · longest 130 ms · tab hidden at some point: no')
    expect(r).toContain('Busy page: 4 tasks over 50 ms · longest 210 ms')
    expect(r).toContain('Audio gaps at (s): 3.2, 3.3')
    expect(r).toContain('Last decoder error: decoder error: EncodingError broken')
  })

  it('says n/a for what a browser cannot measure and none for a clean run', () => {
    const r = buildReport(env, emptyStats(), true)
    expect(r).toContain('Busy page: n/a')
    expect(r).toContain('Audio gaps at (s): none')
    expect(r).toContain('Last decoder error: none')
  })

  it('tells only the browser\'s side while nothing plays', () => {
    const r = buildReport(env, stats, false)
    expect(r).toContain('secure context: no')
    expect(r).not.toContain('Video:')
  })

  it('carries no address, channel or box detail', () => {
    const r = buildReport(env, stats, true)
    expect(r).not.toContain(location.host || 'no-host')
    expect(r).not.toMatch(/\b(?:10|172|192)\.\d+\.\d+\.\d+:?\d*\b/) // private addresses
    expect(r).not.toMatch(/1:0:/) // service references
  })
})
