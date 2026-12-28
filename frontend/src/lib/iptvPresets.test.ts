import { describe, expect, it } from 'vitest'
import { presetAddress } from './iptvPresets'

describe('presetAddress', () => {
  it('builds the Tvheadend address with its default port', () => {
    expect(presetAddress('tvheadend', '192.168.1.5')).toBe('http://192.168.1.5:9981/playlist/channels.m3u')
    expect(presetAddress('tvheadend', 'tvh.local:9982')).toBe('http://tvh.local:9982/playlist/channels.m3u')
  })
  it('builds the HDHomeRun address without a port', () => {
    expect(presetAddress('hdhomerun', 'hdhomerun.local')).toBe('http://hdhomerun.local/lineup.m3u')
    expect(presetAddress('hdhomerun', 'http://10.0.0.7/')).toBe('http://10.0.0.7/lineup.m3u')
  })
  it('refuses anything that is not a plain host', () => {
    for (const bad of ['', '  ', 'user:pw@host', 'host/path', 'host?x=1', 'a b', 'host:99999', 'ftp://host/x']) {
      expect(presetAddress('tvheadend', bad)).toBe('')
    }
  })
})
