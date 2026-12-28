import { describe, expect, it } from 'vitest'
import { boxStreamHost, isBoxChannel, channelPlaylist, channelStreamUrl, playlistFileName, slowDecoderReason } from './externalPlayer'

describe('boxStreamHost', () => {
  it('uses the page host for the box DreamHub runs on', () => {
    expect(boxStreamHost({ full: true }, '192.168.1.20')).toBe('192.168.1.20')
    expect(boxStreamHost({ full: true }, 'dreambox.local')).toBe('dreambox.local')
  })
  it('uses the address of another box where it is known', () => {
    expect(boxStreamHost({ full: false, url: 'http://192.168.1.30:80' }, 'x')).toBe('192.168.1.30')
    expect(boxStreamHost({ full: false, url: 'http://[fe80::1]/' }, 'x')).toBe('[fe80::1]')
  })
  it('says nothing where the viewer cannot be told the address', () => {
    expect(boxStreamHost({ full: false }, 'x')).toBe('')
    expect(boxStreamHost({ full: false, url: 'not a url' }, 'x')).toBe('')
    expect(boxStreamHost(undefined, 'x')).toBe('')
  })
  it('never offers loopback', () => {
    expect(boxStreamHost({ full: true }, 'localhost')).toBe('')
    expect(boxStreamHost({ full: true }, '127.0.0.1')).toBe('')
    expect(boxStreamHost({ full: true }, '[::1]')).toBe('')
    expect(boxStreamHost({ full: false, url: 'http://127.0.0.1:8080' }, 'x')).toBe('')
  })
})

describe('channelStreamUrl', () => {
  it('points at port 8001 with the reference as it is', () => {
    expect(channelStreamUrl('box', '1:0:19:283D:3FB:1:C00000:0:0:0:')).toBe('http://box:8001/1:0:19:283D:3FB:1:C00000:0:0:0:')
  })
  it('adds the trailing colon', () => {
    expect(channelStreamUrl('box', '1:0:1:1:2:3:4:0:0:0')).toBe('http://box:8001/1:0:1:1:2:3:4:0:0:0:')
  })
})

describe('channelPlaylist', () => {
  it('is one titled entry', () => {
    expect(channelPlaylist('http://b:8001/1:0:', 'Das Erste HD')).toBe('#EXTM3U\n#EXTINF:-1,Das Erste HD\nhttp://b:8001/1:0:\n')
  })
  it('keeps line breaks and commas out of the title', () => {
    expect(channelPlaylist('u', 'A,\nB')).toBe('#EXTM3U\n#EXTINF:-1,A B\nu\n')
  })
})

describe('playlistFileName', () => {
  it('is safe and never empty', () => {
    expect(playlistFileName('ZDF HD / Süd')).toBe('ZDF_HD_Süd.m3u')
    expect(playlistFileName('///')).toBe('channel.m3u')
  })
})

describe('slowDecoderReason', () => {
  it('blames the plain http page when the browser has no WebCodecs there', () => {
    expect(slowDecoderReason({ secureContext: false, webCodecs: false })).toBe('insecure')
  })
  it('does not, where WebCodecs exists or the page is secure or nothing is known', () => {
    expect(slowDecoderReason({ secureContext: true, webCodecs: true })).toBe('slow')
    expect(slowDecoderReason({ secureContext: true, webCodecs: false })).toBe('slow')
    expect(slowDecoderReason(null)).toBe('slow')
  })
})

describe('isBoxChannel', () => {
  it('is true for tuner channels only', () => {
    expect(isBoxChannel('1:0:19:2B66:3F3:1:C00000:0:0:0:')).toBe(true)
    expect(isBoxChannel('1:0:1:2EE3:441:1:C00000:0:0:0:')).toBe(true)
    expect(isBoxChannel('4097:0:1:0:0:0:0:0:0:0:rtsp%3a//user%3apass@192.0.2.80%3a554//stream1:Cam')).toBe(false)
    expect(isBoxChannel('1:7:1:0:0:0:0:0:0:0:FROM BOUQUET "userbouquet.favourites.tv" ORDER BY bouquet')).toBe(false)
  })
})
