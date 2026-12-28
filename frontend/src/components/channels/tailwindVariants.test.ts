import { describe, expect, it } from 'vitest'

// style.css turns Tailwind's own sm:/md:/lg: screens off (DESIGN.md); only the
// below-* variants exist. A class like md:grid silently does nothing, which is
// how the "All services" column showed as tabs on a desktop.
const files = import.meta.glob(['./*.vue', '../../views/ChannelHubView.vue'], { query: '?raw', import: 'default', eager: true }) as Record<string, string>

describe('the channel list uses only the variants this project has', () => {
  it('has no sm:, md: or lg: class', () => {
    const bad: string[] = []
    for (const [file, src] of Object.entries(files)) {
      for (const m of src.matchAll(/(?<![\w-])(sm|md|lg|xl):[a-z[]/g)) bad.push(`${file}: ${m[0]}`)
    }
    expect(bad).toEqual([])
  })
})
