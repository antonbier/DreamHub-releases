import { describe, expect, it } from 'vitest'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { blocks, inline, isWebLink, plain, type Inline } from './helpMarkdown'

describe('help markdown', () => {
  it('reads bold, italic, code and links inside a line, and keeps markup out', () => {
    expect(inline('a **b** *c* `d` [e](https://x.test)')).toEqual([
      { t: 'text', v: 'a ' },
      { t: 'strong', c: [{ t: 'text', v: 'b' }] },
      { t: 'text', v: ' ' },
      { t: 'em', c: [{ t: 'text', v: 'c' }] },
      { t: 'text', v: ' ' },
      { t: 'code', v: 'd' },
      { t: 'text', v: ' ' },
      { t: 'link', href: 'https://x.test', c: [{ t: 'text', v: 'e' }] },
    ])
    // Angle brackets are only ever text.
    expect(inline('<script>x</script>')).toEqual([{ t: 'text', v: '<script>x</script>' }])
  })

  it('follows only web addresses', () => {
    expect(isWebLink('https://github.com')).toBe(true)
    expect(isWebLink('../README.md#boxes')).toBe(false)
    expect(isWebLink('javascript:alert(1)')).toBe(false)
  })

  it('reads paragraphs, lists, tables, code and quotes', () => {
    const md = 'one\ntwo\n\n- a\n- b\n  more\n\n1. x\n2. y\n\n| H1 | H2 |\n|---|---|\n| c1 | c2 |\n\n```\nsh -c\n```\n\n> note\n\n#### Sub\n<!-- gone -->'
    const b = blocks(md)
    expect(b.map((x) => x.k)).toEqual(['p', 'ul', 'ol', 'table', 'code', 'quote', 'h'])
    expect(b[0]).toEqual({ k: 'p', c: [{ t: 'text', v: 'one two' }] })
    expect((b[1] as { items: unknown[] }).items).toHaveLength(2)
    expect((b[3] as { rows: unknown[][] }).rows).toHaveLength(1)
    expect(b[4]).toEqual({ k: 'code', v: 'sh -c' })
  })

  it('reads an indented code fence inside a list, and bold that contains an asterisk', () => {
    const b = blocks('1. Run:\n   ```sh\n   sudo dpkg -i x.deb\n   ```\n2. Add **"dreamhub-*-feed.list"** now')
    expect(b.map((x) => x.k)).toEqual(['ol', 'code', 'ol'])
    expect(b[1]).toEqual({ k: 'code', v: 'sudo dpkg -i x.deb' })
    expect(JSON.stringify(b[2])).toContain('"strong"')
  })

  it('makes search text without markup', () => {
    expect(plain('**Hello** [guide](x.md) `code`\n```\nhidden\n```')).toBe('Hello guide code')
  })

  // The Help panel shows the real guide: no markup may be left over in what it draws.
  for (const lang of ['en', 'de']) {
    it(`leaves no raw markup in the ${lang} guide`, () => {
      const md = readFileSync(resolve(process.cwd(), '..', 'backend', 'internal', 'help', 'docs', `user-guide.${lang}.md`), 'utf8')
      const body = md.split('\n').filter((l) => !/^#{1,3} /.test(l)).join('\n')
      const texts: string[] = []
      const walk = (nodes: Inline[]) => nodes.forEach((n) => (n.t === 'text' ? texts.push(n.v) : 'c' in n ? walk(n.c) : undefined))
      for (const b of blocks(body)) {
        if ('c' in b) walk(b.c)
        if ('items' in b) b.items.forEach(walk)
        if (b.k === 'table') [b.head, ...b.rows].forEach((r) => r.forEach(walk))
      }
      expect(texts.filter((x) => /\*\*|\]\(|`/.test(x))).toEqual([])
    })
  }
})
