import { describe, expect, it } from 'vitest'
import { CARDS, cardState, itemState } from './hubCards'
import type { NavItem, Navigation } from '@/api/types'

const item = (path: string, over: Partial<NavItem> = {}): NavItem => ({ id: path, kind: 'hub', label: path, icon: 'x', path, status: 'available', ...over })
const nav = (...items: NavItem[]): Navigation => ({ labels: 'descriptive', sections: [{ id: 's', items }] })
const card = (id: string) => CARDS.find((c) => c.id === id)!

describe('setup assistant hub cards', () => {
  it('knows a page that waits for a key from one that is broken', () => {
    expect(itemState(item('/plex', { status: 'unavailable', problems: [{ code: 'connector.notConfigured' } as never] }))).toBe('notSetUp')
    expect(itemState(item('/plex', { status: 'unavailable', problems: [{ code: 'connector.unreachable' } as never] }))).toBe('problem')
    expect(itemState(item('/plex', { status: 'degraded' }))).toBe('problem')
    // Works, only an optional key is missing (Recordings without TMDB): not a problem on a fresh box
    expect(itemState(item('/media', { status: 'degraded', problems: [{ code: 'connector.notConfigured' } as never] }))).toBe('ready')
    expect(itemState(item('/media', { status: 'degraded', problems: [{ code: 'connector.notConfigured' } as never, { code: 'connector.unreachable' } as never] }))).toBe('problem')
    expect(itemState(item('/plex'))).toBe('ready')
  })

  it('takes the worst state among the pages of a task, and ignores pages this box lacks', () => {
    const n = nav(item('/media'), item('/timers', { status: 'degraded' }))
    expect(cardState(card('recordings'), n)).toBe('problem') // /guide is not here, the other two decide
    expect(cardState(card('series'), n)).toBe('absent')
    expect(cardState(card('recordings'), nav(item('/media')))).toBe('ready')
  })

  it('has no state for a task without a page, and none while the menu is not loaded', () => {
    expect(cardState(card('family'), nav())).toBeNull()
    expect(cardState(card('library'), null)).toBe('absent')
    // The library is in the menu always: a box with no server shows it as ready.
    expect(cardState(card('library'), nav(item('/library')))).toBe('ready')
  })
})
