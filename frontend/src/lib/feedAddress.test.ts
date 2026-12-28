import { describe, expect, it } from 'vitest'
import { feedBase, feedUrl, guideStepCount, hideKey, hostNeedsAllowing, hostOf, tunerPortUrl, tunerUrl, xtreamLogin } from './feedAddress'

describe('feedBase', () => {
  it('uses the address DreamHub was opened with for auto', () => {
    expect(feedBase({ addressMode: 'auto', address: '' }, 'http://192.168.1.50:8765')).toBe('http://192.168.1.50:8765')
  })
  it('adds the page port to a LAN address without one', () => {
    expect(feedBase({ addressMode: 'lan', address: '192.168.1.7' }, 'http://192.168.1.50:8765')).toBe('http://192.168.1.7:8765')
    expect(feedBase({ addressMode: 'lan', address: '192.168.1.7:9000' }, 'http://x:8765')).toBe('http://192.168.1.7:9000')
  })
  it('keeps https and the port of an own address', () => {
    expect(feedBase({ addressMode: 'own', address: 'https://tv.example.org' }, 'http://x:8765')).toBe('https://tv.example.org')
    expect(feedBase({ addressMode: 'own', address: 'tv.lan:8765' }, 'http://x:8765')).toBe('http://tv.lan:8765')
  })
  it('gives the Xtream login: the same server, the feed number as user, the key as password', () => {
    expect(xtreamLogin({ addressMode: 'auto', address: '', key: 'K', id: 7 }, 'http://h:8765')).toEqual({ server: 'http://h:8765', user: '7', password: 'K' })
  })
  it('gives the network tuner under the feed door, and on its own port without the key', () => {
    expect(tunerUrl({ addressMode: 'auto', address: '', key: 'K' }, 'http://h:8765')).toBe('http://h:8765/feeds/K')
    expect(tunerPortUrl({ addressMode: 'auto', address: '' }, 'https://192.168.1.50:8766', 8767)).toBe('http://192.168.1.50:8767')
    expect(tunerPortUrl({ addressMode: 'own', address: 'https://tv.example.org' }, 'http://x:8765', 8767)).toBe('http://tv.example.org:8767')
    expect(guideStepCount('plex')).toBe(2)
  })
  it('builds the file URL with the key', () => {
    expect(feedUrl({ addressMode: 'auto', address: '', key: 'K' }, 'epg.xml', 'http://h:8765')).toBe('http://h:8765/feeds/K/epg.xml')
  })
})

describe('hostNeedsAllowing', () => {
  it('lets IPs, localhost, single labels and .local through', () => {
    for (const h of ['192.168.1.5', 'localhost', 'dm920', 'box.local', '[::1]']) expect(hostNeedsAllowing(h, [])).toBe(false)
  })
  it('asks for a real name to be listed', () => {
    expect(hostNeedsAllowing('tv.example.org', [])).toBe(true)
    expect(hostNeedsAllowing('tv.example.org', ['TV.example.org'])).toBe(false)
  })
})

describe('hostOf / hideKey', () => {
  it('takes the host out of an own address', () => {
    expect(hostOf('https://tv.example.org:8443')).toBe('tv.example.org')
    expect(hostOf('tv.lan:8765')).toBe('tv.lan')
  })
  it('shortens the key for display', () => {
    expect(hideKey('http://h/feeds/abcdefgh/epg.xml', 'abcdefgh')).toBe('http://h/feeds/abcd…/epg.xml')
  })
})
