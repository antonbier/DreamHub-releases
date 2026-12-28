import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import DropdownMenu from './DropdownMenu.vue'

const make = (placement?: 'up' | 'down') =>
  mount(DropdownMenu, {
    props: { placement },
    attachTo: document.body,
    slots: {
      trigger: '<button type="button" data-test="t">Open</button>',
      panel: '<div data-test="p"><a href="#a">A</a><a href="#b">B</a></div>',
    },
  })

describe('DropdownMenu panel (W48)', () => {
  // jsdom does no layout: the contract is the classes that cap the panel to the window and let it scroll.
  it.each([undefined, 'up'] as const)('is capped to the window height and scrolls inside itself (placement %s)', async (placement) => {
    const w = make(placement)
    await w.get('[data-test="t"]').trigger('click')
    const panel = w.get('[data-test="p"]').element.parentElement!
    expect(panel.className).toContain('max-h-[calc(100dvh-5rem)]')
    expect(panel.className).toContain('overflow-y-auto')
    w.unmount()
  })

  it('Escape closes the panel and returns focus to the trigger, even when focus was lost inside it', async () => {
    const w = make()
    const trigger = w.get('[data-test="t"]').element as HTMLElement
    await trigger.click()
    await nextTick()
    await nextTick()
    ;(document.activeElement as HTMLElement | null)?.blur()
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    await nextTick()
    expect(w.find('[data-test="p"]').exists()).toBe(false)
    expect(document.activeElement).toBe(trigger)
    w.unmount()
  })
})
