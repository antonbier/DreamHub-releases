import { describe, expect, it } from 'vitest'
import { audioLine, channelLayout, containerName, summaryLine, videoLine } from './mediaInfo'

describe('mediaInfo lines', () => {
  it('names the container as people know it', () => {
    expect(containerName('matroska,webm')).toBe('Matroska')
    expect(containerName('mov,mp4,m4a,3gp,3g2,mj2')).toBe('MP4')
    expect(containerName('mpegts')).toBe('MPEG-TS')
    expect(containerName('flv')).toBe('flv')
    expect(containerName(undefined)).toBe('')
  })

  it('writes tracks short', () => {
    expect(videoLine({ kind: 'video', codec: 'h264', width: 1920, height: 1080 })).toBe('1920×1080 h264')
    expect(videoLine({ kind: 'video', codec: 'mpeg2video' })).toBe('mpeg2video')
    expect(audioLine({ kind: 'audio', codec: 'ac3', language: 'eng', channels: 6 })).toBe('eng ac3 5.1')
    expect(audioLine({ kind: 'audio', codec: 'aac' })).toBe('aac')
    expect(channelLayout(3)).toBe('3 ch')
    expect(channelLayout(0)).toBe('')
  })

  it('sums the file up and leaves out what it does not know', () => {
    expect(summaryLine({ container: 'matroska,webm', duration: 5421.5, bitRate: 3_912_000, streams: [] }, 'en')).toBe('1:30:21 · Matroska · 3.9 Mbit/s')
    expect(summaryLine({ streams: [] }, 'en')).toBe('')
  })
})
