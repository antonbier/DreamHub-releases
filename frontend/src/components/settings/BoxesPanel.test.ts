import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { computed, ref } from 'vue'
import { createI18n } from 'vue-i18n'
import { createPinia, setActivePinia } from 'pinia'
import en from '@/locales/en.json'
import BoxesPanel from './BoxesPanel.vue'
import type { BoxDetected, BoxInfo } from '@/api/types'

// The container image's first box can be paired with the DreamHub on that
// box (docs/archive/PLAN_TAKEOVER.md, T5); a full box (DreamHub's own) cannot.

const calls: { name: string; args: unknown[] }[] = []
const container = ref(true)
let main: BoxInfo
let detect: BoxDetected = { found: false }
let libShown = true
let libSelected = false
let libCapped = false
let libNever = false

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    boxes: {
      list: async () => ({ boxes: [main], default: 'main' }),
      detect: async () => detect,
      pair: async (...args: unknown[]) => {
        calls.push({ name: 'pair', args })
        main = { ...main, paired: true, peer: { state: 'ok', version: '0.13.1', compat: 'ok' } }
        return main
      },
      unpair: async (...args: unknown[]) => {
        calls.push({ name: 'unpair', args })
        main = { ...main, paired: false, peer: undefined }
        return main
      },
    },
    library: {
      boxes: async () => ({ boxes: [{ id: 'main', name: 'Living room', instance: 'box-main', full: false, selected: libSelected, shown: libShown || libSelected, capped: libCapped, online: !libNever, syncedAt: libNever ? undefined : 1700000000, entries: 1, recordings: 1, unmatched: 0 }] }),
      boxShow: async (...args: unknown[]) => {
        calls.push({ name: 'show', args })
        libShown = args[1] as boolean
        return { id: 'main', show: libShown }
      },
    },
    extensions: { list: async () => ({ extensions: [] }) },
  },
}))
vi.mock('@/stores/boxes', () => ({ useBoxesStore: () => ({ refresh: async () => {} }) }))
vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ container: computed(() => container.value) }) }))
vi.mock('@/composables/useDisplayTimeZone', () => ({ useDisplayTimeZone: () => ({ timeZone: computed(() => 'UTC') }) }))
vi.mock('vue-router', () => ({ useRoute: () => ({ query: {} }) }))

async function mountPanel() {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(BoxesPanel, { global: { plugins: [i18n] }, attachTo: document.body })
  await flushPromises()
  await w.findAll('button').find((b) => b.text() === en.boxes.manage.edit)!.trigger('click')
  await flushPromises()
  return w
}

const button = (w: VueWrapper, text: string) => w.findAll('button').find((b) => b.text() === text)

describe('Boxes: pairing the container’s first box', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    calls.length = 0
    container.value = true
    detect = { found: true, version: '0.14.0', api: 2, compat: 'ok' }
    main = { id: 'main', name: 'Living room', color: 'blue', full: false, online: true, allowed: true, capabilities: [], paired: false, wake: false, url: 'http://192.168.1.55' }
  })
  afterEach(() => {
    document.body.innerHTML = ''
  })

  it('offers pairing, pairs and unpairs', async () => {
    const w = await mountPanel()
    expect(w.text()).toContain(en.boxes.pair.hintContainer.replace('{box}', 'Living room'))
    const code = w.find('input[inputmode="numeric"]')
    await code.setValue('1234 5678')
    code.element.closest('form')!.dispatchEvent(new Event('submit'))
    await flushPromises()
    expect(calls).toEqual([{ name: 'pair', args: ['main', { code: '1234 5678', url: undefined }] }])
    expect(w.text()).toContain('Connected · DreamHub 0.13.1')
    // The container's first box is its own machine for streaming: no stream address.
    expect(w.text()).not.toContain(en.boxes.pair.advanced)

    await button(w, en.boxes.pair.unpair)!.trigger('click')
    await flushPromises()
    expect(calls[1]).toEqual({ name: 'unpair', args: ['main'] })
  })

  it('offers no pairing for the box DreamHub runs on', async () => {
    container.value = false
    main = { ...main, full: true, url: undefined }
    const w = await mountPanel()
    expect(w.find('input[inputmode="numeric"]').exists()).toBe(false)
  })
})

describe('Boxes: finding the DreamHub next to a box', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    calls.length = 0
    container.value = false
    main = { id: 'main', name: 'Living room', color: 'blue', full: false, online: true, allowed: true, capabilities: [], paired: false, wake: false, url: 'http://192.168.1.55' }
  })
  afterEach(() => {
    document.body.innerHTML = ''
  })

  it('offers to connect when a DreamHub answers, and says so in the form', async () => {
    detect = { found: true, version: '0.14.0', api: 2, compat: 'ok' }
    const w = await mountPanel()
    expect(w.text()).toContain(en.boxes.manage.dreamhubFound.replace('{version}', '0.14.0'))
    expect(w.text()).toContain(en.boxes.pair.found.replace('{box}', 'Living room').replace('{version}', '0.14.0'))
    expect(w.find('input[inputmode="numeric"]').exists()).toBe(true)
  })

  it('says that only the web interface is used when nothing answers, and keeps the way open', async () => {
    detect = { found: false }
    const w = await mountPanel()
    expect(w.text()).not.toContain(en.boxes.manage.dreamhubFound.replace('{version}', ''))
    expect(w.text()).toContain(en.boxes.pair.notFound.replace('{box}', 'Living room'))
    expect(w.text()).toContain(en.boxes.pair.connectAnyway)
  })

  it('names a DreamHub that is too old instead of offering a code that cannot work', async () => {
    detect = { found: true, version: '0.9.0', api: 0, compat: 'box_too_old' }
    const w = await mountPanel()
    expect(w.text()).toContain(en.boxes.pair.boxTooOld)
  })
})

describe('Boxes: the switch Show in the library', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    calls.length = 0
    container.value = false
    libShown = true
    libSelected = false
    main = { id: 'main', name: 'Living room', color: 'blue', full: false, online: true, allowed: true, capabilities: [], paired: false, wake: false, url: 'http://192.168.1.55' }
  })
  afterEach(() => {
    document.body.innerHTML = ''
  })

  it('switches a box off and on and shows the new state', async () => {
    const w = await mountPanel()
    const box = w.find('[data-testid="box-in-library"]')
    expect((box.element as HTMLInputElement).checked).toBe(true)
    await box.setValue(false)
    await flushPromises()
    expect(calls).toEqual([{ name: 'show', args: ['main', false] }])
    expect((w.find('[data-testid="box-in-library"]').element as HTMLInputElement).checked).toBe(false)
  })

  it('keeps the selected box on and locked', async () => {
    libSelected = true
    const w = await mountPanel()
    const box = w.find('[data-testid="box-in-library"]')
    expect((box.element as HTMLInputElement).checked).toBe(true)
    expect((box.element as HTMLInputElement).disabled).toBe(true)
  })

  it('says so when a box is switched on but past the limit of boxes the library lists', async () => {
    libCapped = true
    const w = await mountPanel()
    expect(w.find('[data-testid="box-capped"]').text()).toContain('up to 8')
    libCapped = false
  })

  it('says so for a box that is switched on but was never read because it is not reachable', async () => {
    libNever = true
    const w = await mountPanel()
    expect(w.find('[data-testid="box-never-read"]').text()).toContain('not read yet')
    libNever = false
  })
})
