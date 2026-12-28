import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import { axeViolations } from '@/test/axe'
import IptvWatchPlayer from './IptvWatchPlayer.vue'

let answer: Record<string, unknown> | 'throws'
const hls = { loaded: '', attached: false, destroyed: false, fatal: undefined as undefined | (() => void) }

vi.mock('@/api/client', () => ({
  api: {
    netcast: {
      watchStream: async () => {
        if (answer === 'throws') throw new Error('x')
        return answer
      },
    },
  },
}))
vi.mock('hls.js', () => ({
  default: class {
    static isSupported() {
      return true
    }
    loadSource(url: string) {
      hls.loaded = url
    }
    attachMedia() {
      hls.attached = true
    }
    on(_e: string, cb: (e: string, d: { fatal: boolean }) => void) {
      hls.fatal = () => cb('hlsError', { fatal: true })
    }
    destroy() {
      hls.destroyed = true
    }
  },
}))

const mounted: { unmount(): void }[] = []
async function mountPlayer(canPlay = true) {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  // jsdom has no media playback
  HTMLMediaElement.prototype.play = vi.fn().mockResolvedValue(undefined)
  HTMLMediaElement.prototype.pause = vi.fn()
  HTMLMediaElement.prototype.load = vi.fn()
  const w = mount(IptvWatchPlayer, {
    attachTo: document.body,
    props: { provider: 'netcast:s', channel: 't:news', name: 'News', canPlay },
    global: { plugins: [i18n] },
  })
  mounted.push(w)
  await flushPromises()
  return w
}

beforeEach(() => {
  Object.assign(hls, { loaded: '', attached: false, destroyed: false, fatal: undefined })
})

afterEach(() => {
  // a media element left in the document keeps axe from finishing in happy-dom
  for (const w of mounted.splice(0)) w.unmount()
})

describe('IptvWatchPlayer', () => {
  it('plays a video file straight from the relay address', async () => {
    answer = { playable: true, kind: 'video', url: '/api/v1/netcast/watch/abc/0' }
    const w = await mountPlayer()
    expect(w.find('video').attributes('src')).toBe('/api/v1/netcast/watch/abc/0')
    expect(w.text()).toContain('nothing is converted')
    // axe cannot inspect a <video> in happy-dom (it never finishes), and a live
    // stream has no caption track to offer: the panel around it is checked
    const around = w.element.cloneNode(true) as Element
    around.querySelector('video')?.remove()
    w.unmount() // the live <video> in the document is what stops axe
    expect(await axeViolations(around)).toEqual([])
  })

  it('plays an audio stream in an audio element', async () => {
    answer = { playable: true, kind: 'audio', url: '/api/v1/netcast/watch/abc/0' }
    const w = await mountPlayer()
    expect(w.find('audio').attributes('src')).toBe('/api/v1/netcast/watch/abc/0')
    expect(w.find('video').exists()).toBe(false)
  })

  it('hands HLS to hls.js, says why when playing fails for good, and cleans up', async () => {
    answer = { playable: true, kind: 'hls', url: '/api/v1/netcast/watch/abc/0' }
    const w = await mountPlayer()
    expect(hls.loaded).toBe('/api/v1/netcast/watch/abc/0')
    expect(hls.attached).toBe(true)
    hls.fatal!()
    await flushPromises()
    expect(w.text()).toContain('could not play this stream')
    expect(hls.destroyed).toBe(true)
  })

  it('names the reason and offers the TV when the stream cannot play here', async () => {
    answer = { playable: false, why: 'encrypted' }
    const w = await mountPlayer()
    expect(w.find('video').exists()).toBe(false)
    expect(w.find('[role="alert"]').text()).toContain('protected')
    await w.findAll('button').find((b) => b.text() === 'Play on the TV')!.trigger('click')
    expect(w.emitted('tv')).toHaveLength(1)
    expect(await axeViolations(w.element)).toEqual([])
  })

  it('does not offer the TV to someone who may not control it, and survives a failed request', async () => {
    answer = 'throws'
    const w = await mountPlayer(false)
    expect(w.text()).toContain('could not be opened')
    expect(w.findAll('button').map((b) => b.text())).toEqual(['Stop'])
  })

  it('stops reading when it goes away', async () => {
    answer = { playable: true, kind: 'hls', url: '/x/0' }
    const w = await mountPlayer()
    w.unmount()
    expect(hls.destroyed).toBe(true)
  })
})
