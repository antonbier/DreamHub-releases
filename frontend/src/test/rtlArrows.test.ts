import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join, relative } from 'node:path'
import { describe, expect, it } from 'vitest'

// RTL-ready (CLAUDE.md): an arrow that means "back", "previous" or "next"
// points the other way when the page runs right to left. An arrow that names
// a physical direction (the remote's d-pad) stays as it is.
const PHYSICAL = new Set(['components/control/RemotePad.vue'])

function vueFiles(dir: string): string[] {
  return readdirSync(dir).flatMap((n) => {
    const p = join(dir, n)
    if (statSync(p).isDirectory()) return vueFiles(p)
    return n.endsWith('.vue') ? [p] : []
  })
}

describe('reading-direction arrows (R2-9-05)', () => {
  const root = join(__dirname, '..')
  const files = vueFiles(root).filter((f) => !PHYSICAL.has(relative(root, f).replaceAll('\\', '/')))

  it('mirror every left/right chevron icon in RTL', () => {
    const bad: string[] = []
    for (const f of files) {
      for (const m of readFileSync(f, 'utf8').matchAll(/<Icon\s[^>]*name="chevron-(left|right)"[^>]*>/g)) {
        if (!m[0].includes('rtl:')) bad.push(`${relative(root, f)}: ${m[0]}`)
      }
    }
    expect(bad).toEqual([])
  })

  // ‹ and › need nothing: Unicode mirrors them in right-to-left text by itself
  // (Bidi_Mirrored). ← and → are not mirrored, so each is wrapped in a span
  // that flips it.
  it('mirror every ← and → in the markup in RTL', () => {
    const bad: string[] = []
    for (const f of files) {
      const src = readFileSync(f, 'utf8').replace(/<!--[\s\S]*?-->/g, '')
      const template = src.slice(0, src.indexOf('<script') >= 0 ? src.indexOf('<script') : undefined)
      for (const m of template.matchAll(/>[^<>]*?[←→][^<>]*?</g)) {
        const at = m.index ?? 0
        const tag = template.slice(template.lastIndexOf('<', at), at + 1)
        const alone = /^>\s*[←→]\s*</.test(m[0])
        if (!(alone && tag.includes('rtl:'))) bad.push(`${relative(root, f)}: ${m[0].trim().slice(0, 60)}`)
      }
      for (const m of template.matchAll(/\{\{\s*'[←→]'\s*\}\}/g)) bad.push(`${relative(root, f)}: ${m[0]}`)
    }
    expect(bad).toEqual([])
  })
})
