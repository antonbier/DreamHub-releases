import { afterEach, describe, expect, it } from 'vitest'
import { defineComponent, h, nextTick, ref } from 'vue'
import { mount, type VueWrapper } from '@vue/test-utils'
import { useFocusTrap } from './useFocusTrap'

// W62: with two traps active (a drawer and, on top of it, a dialog) only the topmost
// one handles Escape and Tab; the one below takes over when it is gone.
const drawerOpen = ref(false)
const dialogOpen = ref(false)
const log: string[] = []

const Drawer = defineComponent({
  setup() {
    const el = ref<HTMLElement | null>(null)
    useFocusTrap(el, { active: () => drawerOpen.value, onEscape: () => (log.push('drawer'), (drawerOpen.value = false)) })
    return () => h('aside', { ref: el, id: 'drawer' }, [h('button', { id: 'd1' }, 'one'), h('button', { id: 'd2' }, 'two')])
  },
})
const Dialog = defineComponent({
  setup() {
    const el = ref<HTMLElement | null>(null)
    useFocusTrap(el, { active: () => dialogOpen.value, onEscape: () => (log.push('dialog'), (dialogOpen.value = false)) })
    return () => h('div', { ref: el, id: 'dialog' }, [h('input', { id: 'q' })])
  },
})
// A dialog that exists only while it is open and has no `active` option (the common case).
const Plain = defineComponent({
  setup() {
    const el = ref<HTMLElement | null>(null)
    useFocusTrap(el, { onEscape: () => (log.push('plain'), (plainOpen.value = false)) })
    return () => h('div', { ref: el, id: 'plain' }, [h('button', { id: 'p1' }, 'p')])
  },
})
const plainOpen = ref(false)
const App = defineComponent({ setup: () => () => h('div', [h(Drawer), h(Dialog), plainOpen.value ? h(Plain) : null]) })

const esc = () => document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }))
const tab = (shift = false) => document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Tab', shiftKey: shift, bubbles: true, cancelable: true }))

const mounted: VueWrapper[] = []
const mountApp = () => {
  const w = mount(App, { attachTo: document.body })
  mounted.push(w)
  return w
}
afterEach(() => {
  mounted.splice(0).forEach((w) => w.unmount())
  drawerOpen.value = dialogOpen.value = plainOpen.value = false
  log.length = 0
  document.body.innerHTML = ''
})

describe('useFocusTrap stacking (W62)', () => {
  it('the drawer alone handles Escape', async () => {
    mountApp()
    drawerOpen.value = true
    await nextTick()
    esc()
    expect(log).toEqual(['drawer'])
  })

  it('with a dialog opened over the drawer, the first Escape closes only the dialog, the second the drawer', async () => {
    mountApp()
    drawerOpen.value = true
    await nextTick()
    dialogOpen.value = true
    await nextTick()
    esc()
    expect(log).toEqual(['dialog'])
    esc()
    expect(log).toEqual(['dialog', 'drawer'])
    esc() // nothing left: no handler
    expect(log).toEqual(['dialog', 'drawer'])
  })

  it('the order of opening decides, not the order of mounting: the drawer opened last is on top', async () => {
    mountApp()
    dialogOpen.value = true
    await nextTick()
    drawerOpen.value = true
    await nextTick()
    esc()
    expect(log).toEqual(['drawer'])
    esc()
    expect(log).toEqual(['drawer', 'dialog'])
  })

  it('Tab is kept by the top trap only: the one below does not pull the focus out of it', async () => {
    mountApp()
    drawerOpen.value = true
    await nextTick()
    dialogOpen.value = true
    await nextTick()
    const q = document.getElementById('q')!
    q.focus()
    tab()
    expect(document.activeElement).toBe(q) // the dialog's only field wraps onto itself; the drawer did not take it
  })

  it('a dialog without the active option counts while it is mounted and gives way when it is gone', async () => {
    mountApp()
    drawerOpen.value = true
    await nextTick()
    plainOpen.value = true
    await nextTick()
    esc()
    expect(log).toEqual(['plain'])
    await nextTick()
    esc()
    expect(log).toEqual(['plain', 'drawer'])
  })
})
