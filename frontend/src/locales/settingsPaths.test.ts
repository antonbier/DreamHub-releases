import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'
import { SETTINGS_TABS } from '../lib/settingsTabs'
import de from './de.json'
import en from './en.json'
import it_ from './it.json'

function strings(v: unknown, path: string, out: [string, string][]) {
  if (typeof v === 'string') out.push([path, v])
  else if (v && typeof v === 'object') for (const [k, x] of Object.entries(v)) strings(x, `${path}.${k}`, out)
}

// The AI provider is under Connections & services; a hint that sends people to
// the library group for an AI key leads nowhere (media.suggest.needsKey.ai did).
describe('settings paths in texts', () => {
  const words = { en: ['Settings', /\b(OpenAI|AI)\b/], de: ['Einstellungen', /\b(OpenAI|KI)\b/], it: ['Impostazioni', /\b(OpenAI|IA)\b/] } as const
  for (const [name, messages] of [['de', de], ['en', en], ['it', it_]] as const) {
    it(`${name}: AI hints point to the AI card, not to the library group`, () => {
      const [settings, ai] = words[name]
      const library = `${settings} → ${messages.settings.group.media.title}`
      const all: [string, string][] = []
      strings(messages, name, all)
      expect(all.filter(([, s]) => s.includes(library) && ai.test(s.slice(0, s.indexOf(library)))).map(([p]) => p)).toEqual([])
    })
  }
})

// The manual lists the settings groups; it named tabs that had gone (Hubs) and
// missed four (Profiles, Boxes, AI …) until the second QA run.
describe('the manual names every settings group', () => {
  for (const [file, messages] of [['USER_GUIDE.md', en], ['User_Guide_de.md', de]] as const) {
    it(file, () => {
      const guide = readFileSync(resolve(__dirname, '../../../docs', file), 'utf8')
      const line = guide.split('\n').find((l) => l.includes(messages.settings.group.general.title) && l.includes(messages.settings.group.access.title) && l.includes('Ctrl+K'.replace('Ctrl', file.endsWith('de.md') ? 'Strg' : 'Ctrl')))
      expect(line, 'the sentence that lists the groups').toBeDefined()
      for (const id of SETTINGS_TABS) expect(line).toContain(messages.settings.group[id].title)
    })
  }
})
