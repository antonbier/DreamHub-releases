// The user guide's Markdown, read into plain blocks the Help panel draws with
// templates. Nothing here produces HTML: the text is shown as text, so a stray
// "<" in the guide can never become markup (no v-html anywhere).
//
// Only what the guide uses is understood: paragraphs, "-" and "1." lists,
// pipe tables, fenced code, "> " quotes, "####" headings, and inside a line
// **bold**, *italic*, `code` and [links](…).

export type Inline =
  | { t: 'text'; v: string }
  | { t: 'strong'; c: Inline[] }
  | { t: 'em'; c: Inline[] }
  | { t: 'code'; v: string }
  | { t: 'link'; href: string; c: Inline[] }

export type Block =
  | { k: 'p'; c: Inline[] }
  | { k: 'h'; c: Inline[] }
  | { k: 'ul'; items: Inline[][] }
  | { k: 'ol'; items: Inline[][] }
  | { k: 'code'; v: string }
  | { k: 'quote'; c: Inline[] }
  | { k: 'table'; head: Inline[][]; rows: Inline[][][] }

const TOKEN = /(\*\*(?:[^*]|\*(?!\*))+\*\*|\*[^*\s][^*]*\*|`[^`]+`|\[[^\]]+\]\([^)\s]+\))/g

export function inline(text: string): Inline[] {
  const out: Inline[] = []
  let last = 0
  for (const m of text.matchAll(TOKEN)) {
    const at = m.index ?? 0
    if (at > last) out.push({ t: 'text', v: text.slice(last, at) })
    const s = m[0]
    if (s.startsWith('**')) out.push({ t: 'strong', c: inline(s.slice(2, -2)) })
    else if (s.startsWith('`')) out.push({ t: 'code', v: s.slice(1, -1) })
    else if (s.startsWith('[')) {
      const close = s.indexOf('](')
      out.push({ t: 'link', href: s.slice(close + 2, -1), c: inline(s.slice(1, close)) })
    } else out.push({ t: 'em', c: inline(s.slice(1, -1)) })
    last = at + s.length
  }
  if (last < text.length) out.push({ t: 'text', v: text.slice(last) })
  return out
}

/** A link the panel may follow: a web address (opens in a new tab). Anything else is shown as text. */
export function isWebLink(href: string): boolean {
  return /^https?:\/\//i.test(href)
}

const cells = (line: string) =>
  line
    .trim()
    .replace(/^\|/, '')
    .replace(/\|$/, '')
    .split('|')
    .map((c) => c.trim())
const isRule = (line: string) => /^\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)*\|?\s*$/.test(line)

export function blocks(md: string): Block[] {
  const lines = md.replace(/<!--[\s\S]*?-->/g, '').split('\n')
  const out: Block[] = []
  let para: string[] = []
  const flush = () => {
    if (para.length) out.push({ k: 'p', c: inline(para.join(' ')) })
    para = []
  }
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i]
    if (line.trim() === '') {
      flush()
      continue
    }
    if (line.trimStart().startsWith('```')) {
      flush()
      const body: string[] = []
      // The fence may sit inside a list item (indented); the code itself is shown without that indent.
      const indent = line.length - line.trimStart().length
      for (i++; i < lines.length && !lines[i].trimStart().startsWith('```'); i++) body.push(lines[i].slice(Math.min(indent, lines[i].length - lines[i].trimStart().length)))
      out.push({ k: 'code', v: body.join('\n') })
      continue
    }
    const heading = /^#{3,6}\s+(.*)$/.exec(line)
    if (heading) {
      flush()
      out.push({ k: 'h', c: inline(heading[1]) })
      continue
    }
    if (line.startsWith('|') && i + 1 < lines.length && isRule(lines[i + 1])) {
      flush()
      const head = cells(line).map(inline)
      const rows: Inline[][][] = []
      for (i += 2; i < lines.length && lines[i].startsWith('|'); i++) rows.push(cells(lines[i]).map(inline))
      i--
      out.push({ k: 'table', head, rows })
      continue
    }
    if (/^>\s?/.test(line)) {
      flush()
      const body = [line.replace(/^>\s?/, '')]
      while (i + 1 < lines.length && /^>\s?/.test(lines[i + 1])) body.push(lines[++i].replace(/^>\s?/, ''))
      out.push({ k: 'quote', c: inline(body.join(' ')) })
      continue
    }
    const bullet = /^\s*[-*]\s+(.*)$/.exec(line)
    const number = /^\s*\d+\.\s+(.*)$/.exec(line)
    if (bullet || number) {
      flush()
      const ordered = !bullet
      const items: string[] = [(bullet ?? number)![1]]
      // A following line that is indented, or not a new item, continues the item.
      while (i + 1 < lines.length) {
        const next = lines[i + 1]
        if (next.trim() === '' || next.trimStart().startsWith('```')) break
        const nb = /^\s*[-*]\s+(.*)$/.exec(next)
        const nn = /^\s*\d+\.\s+(.*)$/.exec(next)
        if (nb && !ordered && !/^\s{2,}/.test(next)) items.push(nb[1])
        else if (nn && ordered && !/^\s{2,}/.test(next)) items.push(nn[1])
        else if (/^\s+\S/.test(next) || (!nb && !nn && !next.startsWith('#') && !next.startsWith('|') && !next.startsWith('```'))) items[items.length - 1] += ' ' + next.trim().replace(/^[-*]\s+/, '')
        else break
        i++
      }
      out.push(ordered ? { k: 'ol', items: items.map(inline) } : { k: 'ul', items: items.map(inline) })
      continue
    }
    para.push(line.trim())
  }
  flush()
  return out
}

/** The plain text of a section, for the panel's search. */
export function plain(md: string): string {
  return md
    .replace(/<!--[\s\S]*?-->/g, '')
    .replace(/```[\s\S]*?```/g, ' ')
    .replace(/\[([^\]]+)\]\([^)]*\)/g, '$1')
    .replace(/[*`#>|]/g, ' ')
    .replace(/\s+/g, ' ')
    .trim()
}
